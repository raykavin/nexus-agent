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
//
// Three cross-cutting concerns are applied in order:
//
//  1. Approval gate (Topic 4): if the tool's manifest declares
//     requires_approval=true, execution is paused until a human approves or
//     rejects via POST /tools/approvals/:id/{approve,reject}. A rejection
//     returns a structured error payload without calling the underlying tool.
//
//  2. Checkpoint (Topic 3b): for tools that do NOT require approval, the
//     result is looked up in the global CheckpointStore before calling the
//     tool. On a hit the cached output is returned immediately, preventing
//     duplicate side effects when the client retries an identical request.
//     On a miss the result is stored after a successful call.
//
//  3. Result offload (Topic 1): outputs larger than
//     DefaultToolResultOffloadThreshold are moved to a per-request
//     toolResultStore (attached to ctx by Execute / StreamResponse) and
//     replaced inline with a compact reference + preview. This keeps the
//     working-messages context lean regardless of payload size.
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

	// ── Topic 4: Human-in-the-loop approval gate ──────────────────────────
	if def.RequiresApproval {
		if !tc.waitForApproval(ctx, name, args) {
			log := models.ToolCallLog{
				Name:    name,
				Input:   args,
				Output:  MustJSON(map[string]any{"success": false, "error": "ação rejeitada pelo operador"}),
				Success: false,
			}
			return log.Output, log, nil
		}
	}

	// ── Topic 3b: Checkpoint ──────────────────────────────────────────────
	// Tools requiring manual approval are intentionally excluded from the
	// checkpoint: the approval decision is a human act that should not be
	// replayed automatically on retry.
	var (
		scope *requestScope
		seq   int = -1
	)
	if !def.RequiresApproval {
		scope = requestScopeFromContext(ctx)
		if scope != nil {
			seq = scope.nextSeq()
			if cached, hit := globalCheckpointStore.Get(scope.hash, seq); hit {
				log := models.ToolCallLog{
					Name:    name,
					Input:   args,
					Output:  cached,
					Success: true,
				}
				return cached, log, nil
			}
		}
	}

	// ── Execute ───────────────────────────────────────────────────────────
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
		return log.Output, log, nil
	}

	// Save checkpoint on success (before offload, so the full output is stored).
	if seq >= 0 {
		globalCheckpointStore.Set(scope.hash, seq, log.Output)
	}

	// ── Topic 1: Result offload ───────────────────────────────────────────
	log.Output = tc.offloadLargeOutput(ctx, name, log.Output)

	return log.Output, log, nil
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
