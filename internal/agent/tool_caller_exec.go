package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/raykavin/nexus/internal/models"
)

// execTool invokes a tool by name and returns its output with a structured log entry.
func (tc *ToolCaller) execTool(
	ctx context.Context,
	name, args string,
) (string, models.ToolCallLog, error) {
	def, ok := tc.tools[name]
	if !ok {
		log := models.ToolCallLog{
			Name:    name,
			Input:   args,
			Output:  toolNotFoundErrTmpl,
			Success: false,
		}
		return log.Output, log, nil
	}

	toolCtx, cancel := context.WithTimeout(ctx, defToolTimeout)
	defer cancel()

	start := time.Now()
	output, err := def.Tool.Call(toolCtx, args)

	log := models.ToolCallLog{
		Name:     name,
		Input:    args,
		Output:   truncateToolOutput(output, DefaultMaxToolOutputBytes),
		Duration: time.Since(start),
		Success:  err == nil,
	}
	if err != nil {
		log.Output = MustJSON(map[string]any{"success": false, "error": err.Error()})
	}

	return log.Output, log, nil
}

// validateToolCallArgs checks that all required fields are present in the provided args.
func (tc *ToolCaller) validateToolCallArgs(name string, args json.RawMessage) ([]string, bool) {
	def, ok := tc.tools[name]
	if !ok || len(def.Schema.Required) == 0 {
		return nil, true
	}

	missing := missingRequiredFields(def.Schema, args)
	if len(missing) == 0 {
		return nil, true
	}
	return missing, false
}

func (tc *ToolCaller) appendMissingArgsLog(
	toolCallLogs *[]models.ToolCallLog,
	toolName string,
	args json.RawMessage,
	missing []string,
) {
	if toolCallLogs == nil {
		return
	}
	message := "campos obrigatórios ausentes: " + strings.Join(missing, ", ")
	*toolCallLogs = append(*toolCallLogs, models.ToolCallLog{
		Name:    toolName,
		Input:   strings.TrimSpace(string(args)),
		Output:  MustJSON(map[string]any{"success": false, "error": message}),
		Success: false,
	})
}

func (tc *ToolCaller) appendToolValidationMessage(
	working *[]models.Message,
	toolName string,
	missing []string,
) {
	*working = append(*working, models.Message{
		Role: "system",
		Content: fmt.Sprintf(
			"A chamada da ferramenta %s foi ignorada porque faltam campos obrigatórios: %s. "+
				"Peça essas informações ao usuário antes de chamar a ferramenta.",
			toolName,
			strings.Join(missing, ", "),
		),
	})
}

func missingRequiredFields(schema models.JSONSchema, args json.RawMessage) []string {
	if len(schema.Required) == 0 {
		return nil
	}
	if len(args) == 0 {
		return append([]string(nil), schema.Required...)
	}

	var payload map[string]any
	if err := json.Unmarshal(args, &payload); err != nil {
		return append([]string(nil), schema.Required...)
	}

	missing := make([]string, 0, len(schema.Required))
	for _, field := range schema.Required {
		if value, ok := payload[field]; !ok || isEmptyValue(value) {
			missing = append(missing, field)
		}
	}
	return missing
}

func isEmptyValue(value any) bool {
	switch v := value.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(v) == ""
	case []any:
		return len(v) == 0
	case map[string]any:
		return len(v) == 0
	default:
		return false
	}
}
