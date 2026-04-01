package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/raykavin/nexus/internal/models"

	"github.com/tmc/langchaingo/llms"
)

// stepFallbackJSON performs one JSON-based tool-call reasoning step.
func (tc *ToolCaller) stepFallbackJSON(
	ctx context.Context,
	llm llms.Model,
	working *[]models.Message,
	toolCallLogs *[]models.ToolCallLog,
) (string, bool, error) {
	promptMsgs := appendCachedSchemaPrompt(*working, tc.cachedSchemaPrompt)
	opts := tc.fallbackCallOptions()

	llmMessages := toLLMMessages(promptMsgs, tc.provider)
	tc.notifyRequest("fallback_json_step", llmMessages, opts)

	resp, err := llm.GenerateContent(ctx, llmMessages, opts...)
	if err != nil {
		return "", false, fmt.Errorf("falha na geração (fallback): %w", err)
	}
	if resp == nil || len(resp.Choices) == 0 {
		return "", false, errors.New("resposta vazia do modelo")
	}

	raw := normalizeFallbackText(resp.Choices[0].Content)
	toolName, args, ok := parseToolCallFromText(raw)
	if !ok {
		recoveredName, recoveredArgs, recovered, recoveryErr := tc.recoverToolCall(ctx, llm, *working, raw)
		if recoveryErr != nil {
			return "", false, recoveryErr
		}
		if !recovered {
			return raw, false, nil
		}
		toolName, args = recoveredName, recoveredArgs
	}

	if missing, valid := tc.validateToolCallArgs(toolName, args); !valid {
		tc.appendToolValidationMessage(working, toolName, missing)
		tc.appendMissingArgsLog(toolCallLogs, toolName, args, missing)
		reply, err := tc.retryPlainText(ctx, llm, working)
		if err != nil {
			return "", false, err
		}
		return reply, false, nil
	}

	output, logItem, err := tc.execTool(ctx, toolName, string(args))
	*toolCallLogs = append(*toolCallLogs, logItem)
	if err != nil {
		return "", false, err
	}

	toolCallText := fmt.Sprintf(toolCallTmpl, toolName, string(args))
	*working = append(*working,
		models.Message{Role: "assistant", Content: toolCallText},
		models.Message{Role: "tool", Name: toolName, Content: WrapToolOutput(output)},
	)
	return "", true, nil
}

// recoverToolCall attempts to recover a tool call from an ambiguous LLM response
// by running a lightweight routing prompt.
func (tc *ToolCaller) recoverToolCall(
	ctx context.Context,
	llm llms.Model,
	working []models.Message,
	assistantDraft string,
) (string, json.RawMessage, bool, error) {
	resolverMessages := []models.Message{
		{
			Role: "system",
			Content: tc.getToolRouterPrompt() +
				"\n\nFerramentas disponíveis:\n" +
				buildToolSchemaJSON(tc.tools),
		},
		{
			Role:    "user",
			Content: buildRoutingContext(working, assistantDraft),
		},
	}

	opts := append(append([]llms.CallOption(nil), tc.callOpts...), llms.WithMaxTokens(defRouteMaxTokens))
	llmMessages := toLLMMessages(resolverMessages, tc.provider)
	tc.notifyRequest("recover_tool_call", llmMessages, opts)

	resp, err := llm.GenerateContent(ctx, llmMessages, opts...)
	if err != nil {
		return "", nil, false, fmt.Errorf("falha na geração (recuperação de ferramenta): %w", err)
	}
	if resp == nil || len(resp.Choices) == 0 {
		return "", nil, false, errors.New("resposta vazia do modelo (recuperação de ferramenta)")
	}

	raw := strings.TrimSpace(resp.Choices[0].Content)
	if strings.EqualFold(raw, routeNoTool) {
		return "", nil, false, nil
	}

	name, args, ok := parseToolCallFromText(raw)
	if !ok {
		return "", nil, false, nil
	}
	return name, args, true, nil
}

// normalizeFallbackText unwraps a JSON-string-encoded response if present.
func normalizeFallbackText(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}

	var decoded string
	if err := json.Unmarshal([]byte(trimmed), &decoded); err == nil {
		return strings.TrimSpace(decoded)
	}

	return trimmed
}
