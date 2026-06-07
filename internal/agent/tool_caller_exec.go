package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/raykavin/nexus/internal/models"
)

// execTool routes a single tool call through the approval gate (if required),
// the checkpoint layer (for idempotent retry), and the result-offload layer.
func (tc *ToolCaller) execTool(
	ctx context.Context,
	name, args string,
) (string, models.ToolCallLog, error) {
	def, ok := tc.tools[name]
	if !ok {
		entry := models.ToolCallLog{Name: name, Input: args, Output: toolNotFoundErrTmpl}
		return entry.Output, entry, nil
	}
	if def.RequiresApproval {
		return tc.execWithApprovalGate(ctx, def, name, args)
	}
	return tc.execWithCheckpoint(ctx, def, name, args)
}

// execWithApprovalGate pauses execution until a human approves or rejects the
// tool call. A rejection returns a structured error without invoking the tool.
// Approval-gated calls are excluded from the checkpoint to avoid replaying
// human decisions on retry.
func (tc *ToolCaller) execWithApprovalGate(
	ctx context.Context,
	def ToolDef,
	name, args string,
) (string, models.ToolCallLog, error) {
	if !tc.waitForApproval(ctx, name, args) {
		entry := models.ToolCallLog{
			Name:    name,
			Input:   args,
			Output:  MustJSON(map[string]any{"success": false, "error": "ação rejeitada pelo operador"}),
			Success: false,
		}
		return entry.Output, entry, nil
	}
	return tc.execAndOffload(ctx, def, name, args)
}

// execWithCheckpoint looks up a previously-stored result for this request+seq
// slot before calling the tool. On a cache miss it calls execAndOffload and
// saves the result so identical retries skip re-execution.
func (tc *ToolCaller) execWithCheckpoint(
	ctx context.Context,
	def ToolDef,
	name, args string,
) (string, models.ToolCallLog, error) {
	scope := requestScopeFromContext(ctx)
	seq := -1
	if scope != nil {
		seq = scope.nextSeq()
		if cached, hit := globalCheckpointStore.Get(scope.hash, seq); hit {
			entry := models.ToolCallLog{Name: name, Input: args, Output: cached, Success: true}
			return cached, entry, nil
		}
	}

	output, entry, err := tc.execAndOffload(ctx, def, name, args)
	if err == nil && seq >= 0 {
		globalCheckpointStore.Set(scope.hash, seq, entry.Output)
	}
	return output, entry, err
}

// execAndOffload calls the tool with a deadline, builds the log entry, and
// moves the output to the per-request side-store when it exceeds the offload
// threshold. It does not apply the approval gate or checkpoint.
func (tc *ToolCaller) execAndOffload(
	ctx context.Context,
	def ToolDef,
	name, args string,
) (string, models.ToolCallLog, error) {
	toolCtx, cancel := context.WithTimeout(ctx, defToolTimeout)
	defer cancel()

	start := time.Now()
	output, err := def.Tool.Call(toolCtx, args)

	entry := models.ToolCallLog{
		Name:     name,
		Input:    args,
		Output:   truncateToolOutput(output, DefaultMaxToolOutputBytes),
		Duration: time.Since(start),
		Success:  err == nil,
	}
	if err != nil {
		entry.Output = MustJSON(map[string]any{"success": false, "error": err.Error()})
		return entry.Output, entry, nil
	}

	entry.Output = tc.offloadLargeOutput(ctx, name, entry.Output)
	return entry.Output, entry, nil
}

// waitForApproval registers a pending approval, optionally emits a
// tool_approval_required SSE event (streaming requests only), then blocks
// until the human resolves it or the timeout / context fires.
func (tc *ToolCaller) waitForApproval(ctx context.Context, name, args string) bool {
	store := tc.approvalStore
	if store == nil {
		return true // no store configured → no gate
	}

	id, waitCh := store.Request(name, args)

	if emit := sseEmitterFromContext(ctx); emit != nil {
		_ = emit(map[string]any{
			"type":      "tool_approval_required",
			"id":        id,
			"tool":      name,
			"arguments": args,
			"done":      false,
		})
	}

	timer := time.NewTimer(store.Timeout())
	defer timer.Stop()

	select {
	case approved := <-waitCh:
		return approved
	case <-timer.C:
		_ = store.Resolve(id, false) // best-effort cleanup; ignore ErrNotFound
		return false
	case <-ctx.Done():
		_ = store.Resolve(id, false)
		return false
	}
}

// offloadLargeOutput moves output to the per-request toolResultStore when it
// exceeds DefaultToolResultOffloadThreshold. The inline replacement is a JSON
// object with a reference ID, a 300-char preview, and the total byte count.
// Returns output unchanged when it fits within the threshold or no store is
// available in ctx.
func (tc *ToolCaller) offloadLargeOutput(ctx context.Context, toolName, output string) string {
	if len(output) <= DefaultToolResultOffloadThreshold {
		return output
	}
	store := toolResultStoreFromContext(ctx)
	if store == nil {
		return output // no store → keep inline (streaming without injection)
	}

	refID := store.put(toolName, output)

	preview := output
	if len(preview) > 300 {
		preview = preview[:300] + "..."
	}
	return fmt.Sprintf(
		`{"_ref":%s,"_preview":%s,"_size":%d}`,
		MustJSON(refID),
		MustJSON(preview),
		len(output),
	)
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
