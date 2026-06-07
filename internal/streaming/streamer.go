package streaming

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/raykavin/nexus/internal/agent"
	"github.com/raykavin/nexus/internal/models"

	"github.com/tmc/langchaingo/llms"
)

var (
	ErrNilLLM                = errors.New("llm is not initialized")
	ErrNilToolCaller         = errors.New("tool caller is not initialized")
	ErrWriterWithoutFlusher  = errors.New("response writer does not support flush")
	ErrEmptyModelResponse    = errors.New("empty model response")
	ErrIterationLimitReached = errors.New("iteration limit exceeded")
)

type Streamer struct {
	llm llms.Model
}

func NewStreamer(llm llms.Model) *Streamer {
	return &Streamer{llm: llm}
}

// StreamResponse streams SSE tokens and executes tool calls when detected.
func (s *Streamer) StreamResponse(
	ctx context.Context,
	w http.ResponseWriter,
	messages []models.Message,
	toolCaller *agent.ToolCaller,
) error {
	flusher, err := s.validate(w, toolCaller)
	if err != nil {
		return err
	}

	// Inject per-request tool-result store so execTool can offload large
	// outputs from the working-messages context (Topic 1).
	ctx = agent.WithToolResultStore(ctx)
	// Inject SSE emitter so execTool can emit tool_approval_required events
	// for tools that require human approval (Topic 4).
	ctx = agent.WithSSEEmitter(ctx, func(event map[string]any) error {
		return writeProgressSSE(w, flusher, event)
	})

	start := time.Now()
	working := append([]models.Message(nil), messages...)
	toolLogs := make([]models.ToolCallLog, 0, 4)

	for iter := 0; iter < toolCaller.MaxIterations(); iter++ {
		if err := ctx.Err(); err != nil {
			_ = writeErrorSSE(w, flusher, err, toolLogs, start)
			return err
		}

		resp, text, err := s.generateStep(ctx, w, flusher, working, toolCaller)
		if err != nil {
			_ = writeErrorSSE(w, flusher, err, toolLogs, start)
			return err
		}

		usedTool, err := executeToolCalls(ctx, toolCaller, resp.Choices[0], text, &working, &toolLogs, w, flusher)
		if err != nil {
			_ = writeErrorSSE(w, flusher, err, toolLogs, start)
			return err
		}
		if usedTool {
			continue
		}

		return writeFinalSSE(w, flusher, start, toolLogs)
	}

	_ = writeErrorSSE(w, flusher, ErrIterationLimitReached, toolLogs, start)
	return ErrIterationLimitReached
}

func (s *Streamer) validate(w http.ResponseWriter, toolCaller *agent.ToolCaller) (http.Flusher, error) {
	if s == nil || s.llm == nil {
		return nil, ErrNilLLM
	}
	if toolCaller == nil {
		return nil, ErrNilToolCaller
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		return nil, ErrWriterWithoutFlusher
	}
	return flusher, nil
}

func (s *Streamer) generateStep(
	ctx context.Context,
	w http.ResponseWriter,
	flusher http.Flusher,
	working []models.Message,
	toolCaller *agent.ToolCaller,
) (*llms.ContentResponse, string, error) {
	promptMsgs := toolCaller.PromptMessages(working)
	var streamed strings.Builder

	callOpts := append(toolCaller.CallOptions(),
		llms.WithStreamingFunc(func(_ context.Context, chunk []byte) error {
			token := string(chunk)
			_, _ = streamed.WriteString(token)
			return writeProgressSSE(w, flusher, map[string]any{"token": token, "done": false})
		}),
	)

	if toolCaller.NativeMode() {
		callOpts = append(callOpts,
			llms.WithTools(toolCaller.LLMTools()),
			llms.WithToolChoice("auto"),
		)
	}

	resp, err := s.llm.GenerateContent(ctx, agent.ToLLMMessages(promptMsgs, toolCaller.Provider()), callOpts...)
	if err != nil {
		return nil, "", err
	}
	if resp == nil || len(resp.Choices) == 0 {
		return nil, "", ErrEmptyModelResponse
	}

	text := strings.TrimSpace(resp.Choices[0].Content)
	if text == "" {
		text = strings.TrimSpace(streamed.String())
	}

	return resp, text, nil
}

func executeToolCalls(
	ctx context.Context,
	toolCaller *agent.ToolCaller,
	choice *llms.ContentChoice,
	text string,
	working *[]models.Message,
	toolLogs *[]models.ToolCallLog,
	w http.ResponseWriter,
	flusher http.Flusher,
) (bool, error) {
	if choice == nil {
		return false, nil
	}

	if used, err := executeNativeToolCalls(ctx, toolCaller, choice, working, toolLogs, w, flusher); used || err != nil {
		return used, err
	}

	return executeJSONToolCall(ctx, toolCaller, text, working, toolLogs, w, flusher)
}

func executeNativeToolCalls(
	ctx context.Context,
	toolCaller *agent.ToolCaller,
	choice *llms.ContentChoice,
	working *[]models.Message,
	toolLogs *[]models.ToolCallLog,
	w http.ResponseWriter,
	flusher http.Flusher,
) (bool, error) {
	if len(choice.ToolCalls) == 0 {
		return false, nil
	}

	used := false
	for i, call := range choice.ToolCalls {
		if call.FunctionCall == nil {
			continue
		}

		fn := call.FunctionCall

		// P13: emit tool_start event before execution.
		_ = writeProgressSSE(w, flusher, map[string]any{
			"type": "tool_start",
			"tool": fn.Name,
			"done": false,
		})

		output, logItem, err := toolCaller.ExecuteTool(
			ctx,
			fn.Name,
			json.RawMessage([]byte(fn.Arguments)),
		)
		*toolLogs = append(*toolLogs, logItem)

		// P13: emit tool_end event after execution.
		_ = writeProgressSSE(w, flusher, map[string]any{
			"type":    "tool_end",
			"tool":    fn.Name,
			"success": logItem.Success,
			"done":    false,
		})

		if err != nil {
			return true, err
		}

		toolCallID := strings.TrimSpace(call.ID)
		if toolCallID == "" {
			toolCallID = fmt.Sprintf("tool_call_%d", i+1)
		}

		*working = append(*working,
			models.Message{
				Role:          "assistant",
				Name:          fn.Name,
				ToolCallID:    toolCallID,
				ToolArguments: fn.Arguments,
			},
			models.Message{
				Role:       "tool",
				Name:       fn.Name,
				Content:    agent.WrapToolOutput(output),
				ToolCallID: toolCallID,
			},
		)
		used = true
	}

	return used, nil
}

func executeJSONToolCall(
	ctx context.Context,
	toolCaller *agent.ToolCaller,
	text string,
	working *[]models.Message,
	toolLogs *[]models.ToolCallLog,
	w http.ResponseWriter,
	flusher http.Flusher,
) (bool, error) {
	toolName, args, isToolCall := toolCaller.ParseToolCall(text)
	if !isToolCall {
		return false, nil
	}

	// P13: emit tool_start event before execution.
	_ = writeProgressSSE(w, flusher, map[string]any{
		"type": "tool_start",
		"tool": toolName,
		"done": false,
	})

	output, logItem, err := toolCaller.ExecuteTool(ctx, toolName, args)
	*toolLogs = append(*toolLogs, logItem)

	// P13: emit tool_end event after execution.
	_ = writeProgressSSE(w, flusher, map[string]any{
		"type":    "tool_end",
		"tool":    toolName,
		"success": logItem.Success,
		"done":    false,
	})

	if err != nil {
		return true, err
	}

	*working = append(*working,
		models.Message{Role: "assistant", Content: text},
		models.Message{Role: "tool", Name: toolName, Content: agent.WrapToolOutput(output)},
	)
	return true, nil
}

func writeFinalSSE(
	w http.ResponseWriter,
	flusher http.Flusher,
	start time.Time,
	toolLogs []models.ToolCallLog,
) error {
	return writeSSE(w, flusher, sseEvent{
		Token:      "",
		Done:       true,
		ToolCalls:  toolLogs,
		LatencyMs:  time.Since(start).Milliseconds(),
	})
}

func writeErrorSSE(
	w http.ResponseWriter,
	flusher http.Flusher,
	err error,
	toolLogs []models.ToolCallLog,
	start time.Time,
) error {
	msg := err.Error()
	return writeSSE(w, flusher, sseEvent{
		Error:     &msg,
		Done:      true,
		ToolCalls: toolLogs,
		LatencyMs: time.Since(start).Milliseconds(),
	})
}

// sseEvent is the canonical SSE payload shape for both success and error events.
// Having a single struct guarantees the client always receives the same fields.
type sseEvent struct {
	Token     string               `json:"token"`
	Done      bool                 `json:"done"`
	ToolCalls []models.ToolCallLog `json:"tool_calls"`
	LatencyMs int64                `json:"latency_ms"`
	Error     *string              `json:"error,omitempty"`
}

func writeSSE(w http.ResponseWriter, flusher http.Flusher, event sseEvent) error {
	b, err := json.Marshal(event)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil {
		return fmt.Errorf("sse write: %w", err)
	}
	flusher.Flush()
	return nil
}

func writeProgressSSE(w http.ResponseWriter, flusher http.Flusher, fields map[string]any) error {
	b, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil {
		return fmt.Errorf("sse write: %w", err)
	}
	flusher.Flush()
	return nil
}
