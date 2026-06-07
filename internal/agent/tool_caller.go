package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"

	"github.com/raykavin/nexus/internal/models"
	"github.com/raykavin/nexus/internal/port"

	"github.com/tmc/langchaingo/llms"
	"github.com/tmc/langchaingo/tools"
)

// Templates

const (
	toolNotFoundErrTmpl = `{"success":false,"error":"ferramenta não encontrada"}`
	toolCallTmpl        = `{"tool_call":{"name":"%s","arguments":%s}}`
)

// Errors

var (
	ErrNilLLM          = errors.New("llm não pode ser nulo")
	ErrNilToolCallLogs = errors.New("toolCallLogs não pode ser nulo")
	toolOrTextFormat   = map[string]any{
		"oneOf": []any{
			map[string]any{
				"type":        "string",
				"description": "assistant final text response",
			},
			map[string]any{
				"type": "object",
				"properties": map[string]any{
					"tool_call": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"name":      map[string]any{"type": "string"},
							"arguments": map[string]any{"type": "object"},
						},
						"required": []string{"name", "arguments"},
					},
				},
				"required": []string{"tool_call"},
			},
		},
	}
)

// Types

type JSONSchema = models.JSONSchema
type SchemaField = models.SchemaField

// InferenceStrategy abstracts a single step of the tool-calling reasoning loop.
// Both native function-calling and JSON-fallback modes implement this contract,
// which makes it possible to add new strategies (e.g. ReAct, chain-of-thought)
// without modifying ToolCaller.Execute.
type InferenceStrategy interface {
	// Step performs one inference iteration. It appends tool results to working
	// and logs to toolCallLogs, then returns:
	//   - final:    the model's text when no tool was called
	//   - usedTool: true when at least one tool call was executed
	//   - err:      a terminal error that should abort the loop
	Step(
		ctx context.Context,
		llm llms.Model,
		working *[]models.Message,
		toolCallLogs *[]models.ToolCallLog,
	) (final string, usedTool bool, err error)
}

// ToolCaller manages tool definitions and drives the reasoning loop.
type ToolCaller struct {
	provider         LLMProvider
	tools            map[string]ToolDef
	nativeMode       bool
	maxIter          int
	callOpts         []llms.CallOption
	toolPrompt       string
	toolRouterPrompt string
	// cachedSchemaPrompt is the fully-rendered tool instruction block injected
	// into the system message in fallback-JSON mode. It is computed once at
	// construction time rather than on every loop iteration (previously this
	// re-serialised the full tool schema on every LLM call, wasting ~2 000
	// tokens per iteration with 10 tools).
	cachedSchemaPrompt string
	onRequest          func(stage string, messages []llms.MessageContent, options []llms.CallOption)
	approvalStore      *ApprovalStore
}

// ToolDef associates a tool implementation with its JSON schema and description.
type ToolDef struct {
	Tool             tools.Tool
	Schema           JSONSchema
	Description      string
	RequiresApproval bool
}

// NewToolCaller creates a ToolCaller from a slice of ToolDef entries.
func NewToolCaller(
	toolDefs []ToolDef,
	provider LLMProvider,
	nativeMode bool,
	maxIter int,
) *ToolCaller {
	if maxIter <= 0 {
		maxIter = defMaxIter
	}

	toolMap := make(map[string]ToolDef, len(toolDefs))
	for _, td := range toolDefs {
		toolMap[td.Tool.Name()] = td
	}

	tc := &ToolCaller{
		provider:      provider,
		tools:         toolMap,
		nativeMode:    nativeMode,
		maxIter:       maxIter,
		callOpts:      []llms.CallOption{llms.WithMaxTokens(defMaxCallTokens)},
		approvalStore: DefaultApprovalStore(),
	}
	// Pre-compute schema prompt so fallback-mode iterations reuse the same
	// string instead of re-serialising the tool schema on every LLM call.
	// SetToolPrompt updates this via rebuildCachedSchemaPrompt when called.
	tc.cachedSchemaPrompt = buildSchemaPrompt(toolMap, "")
	return tc
}

// Configuration

// SetCallOptions replaces the current LLM call options.
func (tc *ToolCaller) SetCallOptions(opts ...llms.CallOption) {
	if len(opts) == 0 {
		return
	}
	tc.callOpts = append(tc.callOpts[:0], opts...)
}

// SetApprovalStore overrides the approval store used by this ToolCaller.
// Defaults to DefaultApprovalStore() when not explicitly set.
func (tc *ToolCaller) SetApprovalStore(store *ApprovalStore) {
	tc.approvalStore = store
}

// SetRequestObserver registers a callback invoked before each GenerateContent call.
func (tc *ToolCaller) SetRequestObserver(
	observer func(stage string, messages []llms.MessageContent, options []llms.CallOption),
) {
	tc.onRequest = observer
}

// SetToolPrompt sets the tool instruction prompt template (must contain %s for the schema)
// and rebuilds the cached schema prompt string.
func (tc *ToolCaller) SetToolPrompt(prompt string) {
	tc.toolPrompt = strings.TrimSpace(prompt)
	tc.cachedSchemaPrompt = buildSchemaPrompt(tc.tools, tc.toolPrompt)
}

// SetToolRouterPrompt sets the tool router prompt.
func (tc *ToolCaller) SetToolRouterPrompt(prompt string) {
	tc.toolRouterPrompt = strings.TrimSpace(prompt)
}

func (tc *ToolCaller) getToolPrompt() string {
	if tc != nil && tc.toolPrompt != "" {
		return tc.toolPrompt
	}
	return ""
}

func (tc *ToolCaller) getToolRouterPrompt() string {
	if tc != nil && tc.toolRouterPrompt != "" {
		return tc.toolRouterPrompt
	}
	return ""
}

// NativeMode reports whether native tool calling is enabled.
func (tc *ToolCaller) NativeMode() bool { return tc.nativeMode }

// Provider reports which provider this tool caller is bound to.
func (tc *ToolCaller) Provider() LLMProvider { return tc.provider }

// MaxIterations returns the maximum number of reasoning loop iterations.
func (tc *ToolCaller) MaxIterations() int { return tc.maxIter }

// CallOptions returns a copy of the current LLM call options.
func (tc *ToolCaller) CallOptions() []llms.CallOption {
	return append([]llms.CallOption(nil), tc.callOpts...)
}

func (tc *ToolCaller) fallbackCallOptions() []llms.CallOption {
	if tc == nil {
		return nil
	}

	opts := append([]llms.CallOption(nil), tc.callOpts...)
	if !tc.provider.IsOllama() {
		return opts
	}

	resolved := resolveCallOptions(opts)
	metadata := make(map[string]any, len(resolved.Metadata)+1)
	maps.Copy(metadata, resolved.Metadata)
	metadata[port.StructuredOutputSchemaMetadataKey] = toolOrTextFormat

	return append(opts, llms.WithMetadata(metadata))
}

// PromptMessages injects tool schema instructions into the message slice when not in native mode.
// Uses the pre-computed cachedSchemaPrompt to avoid re-serialising the tool schema.
func (tc *ToolCaller) PromptMessages(messages []models.Message) []models.Message {
	if tc.nativeMode {
		return messages
	}
	return appendCachedSchemaPrompt(messages, tc.cachedSchemaPrompt)
}

// ParseToolCall attempts to extract a tool name and arguments from raw text.
func (tc *ToolCaller) ParseToolCall(text string) (string, json.RawMessage, bool) {
	return parseToolCallFromText(text)
}

// ExecuteTool runs a single tool by name with the given JSON arguments.
func (tc *ToolCaller) ExecuteTool(
	ctx context.Context,
	name string,
	args json.RawMessage,
) (string, models.ToolCallLog, error) {
	if len(args) == 0 {
		args = json.RawMessage(`{}`)
	}
	return tc.execTool(ctx, name, string(args))
}

// LLMTools returns the tool definitions formatted for the LLM API.
func (tc *ToolCaller) LLMTools() []llms.Tool { return tc.llmTools() }

// Reasoning loop

// nativeStrategy wraps stepNative as an InferenceStrategy.
type nativeStrategy struct{ tc *ToolCaller }

func (s nativeStrategy) Step(ctx context.Context, llm llms.Model, working *[]models.Message, logs *[]models.ToolCallLog) (string, bool, error) {
	return s.tc.stepNative(ctx, llm, working, logs)
}

// fallbackStrategy wraps stepFallbackJSON as an InferenceStrategy.
type fallbackStrategy struct{ tc *ToolCaller }

func (s fallbackStrategy) Step(ctx context.Context, llm llms.Model, working *[]models.Message, logs *[]models.ToolCallLog) (string, bool, error) {
	return s.tc.stepFallbackJSON(ctx, llm, working, logs)
}

// strategy returns the InferenceStrategy to use for this ToolCaller's mode.
func (tc *ToolCaller) strategy() InferenceStrategy {
	if tc.nativeMode {
		return nativeStrategy{tc}
	}
	return fallbackStrategy{tc}
}

// Execute runs the reasoning loop until a final answer is produced or the iteration limit is reached.
func (tc *ToolCaller) Execute(
	ctx context.Context,
	llm llms.Model,
	messages []models.Message,
	toolCallLogs *[]models.ToolCallLog,
) (string, error) {
	if llm == nil {
		return "", ErrNilLLM
	}
	if toolCallLogs == nil {
		return "", ErrNilToolCallLogs
	}

	// Attach a per-request tool-result store so execTool can offload large
	// outputs from the working messages. The store lives only for this call.
	ctx = WithToolResultStore(ctx)

	working := append([]models.Message(nil), messages...)
	strategy := tc.strategy()

	for i := 0; i < tc.maxIter; i++ {
		final, usedTool, err := strategy.Step(ctx, llm, &working, toolCallLogs)
		if err != nil {
			return "", err
		}
		if !usedTool {
			if tc.shouldRetryPlainText(final) {
				retried, retryErr := tc.retryPlainText(ctx, llm, &working)
				if retryErr != nil {
					return "", retryErr
				}
				return cleanFinalOutput(retried), nil
			}
			return cleanFinalOutput(final), nil
		}
	}

	return "", fmt.Errorf("limite de iterações de ferramenta atingido (%d)", tc.maxIter)
}

func (tc *ToolCaller) shouldRetryPlainText(output string) bool {
	trimmed := strings.TrimSpace(output)
	return trimmed == "" ||
		strings.EqualFold(trimmed, "{}") ||
		strings.EqualFold(trimmed, "[]")
}

func (tc *ToolCaller) retryPlainText(
	ctx context.Context,
	llm llms.Model,
	working *[]models.Message,
) (string, error) {
	retryMessages := append([]models.Message(nil), *working...)
	retryMessages = append(retryMessages, models.Message{
		Role: "system",
		Content: "Responda ao usuário em texto simples. " +
			"Não retorne JSON nem chamadas de ferramenta.",
	})

	llmMessages := toLLMMessages(retryMessages, tc.provider)
	tc.notifyRequest("retry_plain_text", llmMessages, tc.callOpts)

	resp, err := llm.GenerateContent(ctx, llmMessages, tc.callOpts...)
	if err != nil {
		return "", fmt.Errorf("falha na geração (re-tentativa de texto simples): %w", err)
	}
	if resp == nil || len(resp.Choices) == 0 {
		return "", errors.New("resposta vazia do modelo (re-tentativa de texto simples)")
	}
	return strings.TrimSpace(resp.Choices[0].Content), nil
}

// Observer

func (tc *ToolCaller) notifyRequest(
	stage string,
	messages []llms.MessageContent,
	options []llms.CallOption,
) {
	if tc == nil || tc.onRequest == nil {
		return
	}
	tc.onRequest(stage, cloneLLMMessages(messages), append([]llms.CallOption(nil), options...))
}

func cloneLLMMessages(messages []llms.MessageContent) []llms.MessageContent {
	if len(messages) == 0 {
		return nil
	}

	out := make([]llms.MessageContent, len(messages))
	for i, msg := range messages {
		out[i].Role = msg.Role
		out[i].Parts = append([]llms.ContentPart(nil), msg.Parts...)
	}
	return out
}

func resolveCallOptions(options []llms.CallOption) llms.CallOptions {
	resolved := llms.CallOptions{}
	for _, apply := range options {
		if apply == nil {
			continue
		}
		apply(&resolved)
	}
	return resolved
}
