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

// stepNative performs one native tool-call reasoning step.
func (tc *ToolCaller) stepNative(
	ctx context.Context,
	llm llms.Model,
	working *[]models.Message,
	toolCallLogs *[]models.ToolCallLog,
) (string, bool, error) {
	opts := append(append([]llms.CallOption(nil), tc.callOpts...),
		llms.WithTools(tc.llmTools()),
		llms.WithToolChoice("auto"),
	)

	llmMessages := toLLMMessages(*working, tc.provider)
	tc.notifyRequest("native_step", llmMessages, opts)

	resp, err := llm.GenerateContent(ctx, llmMessages, opts...)
	if err != nil {
		return "", false, fmt.Errorf("falha na geração (nativo): %w", err)
	}
	if resp == nil || len(resp.Choices) == 0 {
		return "", false, errors.New("resposta vazia do modelo")
	}

	choice := resp.Choices[0]
	if len(choice.ToolCalls) == 0 {
		return choice.Content, false, nil
	}

	missingArgs := false
	for i, call := range choice.ToolCalls {
		if call.FunctionCall == nil {
			continue
		}
		fn := call.FunctionCall
		if missing, valid := tc.validateToolCallArgs(fn.Name, json.RawMessage(fn.Arguments)); !valid {
			tc.appendToolValidationMessage(working, fn.Name, missing)
			tc.appendMissingArgsLog(toolCallLogs, fn.Name, json.RawMessage(fn.Arguments), missing)
			missingArgs = true
			continue
		}
		output, logItem, err := tc.execTool(ctx, fn.Name, fn.Arguments)
		*toolCallLogs = append(*toolCallLogs, logItem)
		if err != nil {
			return "", false, err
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
				Content:    WrapToolOutput(output),
				ToolCallID: toolCallID,
			},
		)
	}

	if missingArgs {
		reply, err := tc.retryPlainText(ctx, llm, working)
		if err != nil {
			return "", false, err
		}
		return reply, false, nil
	}

	return "", true, nil
}
