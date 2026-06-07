package agent

import (
	"context"
	"fmt"
	"sync/atomic"
)

type agentContextKey int

const (
	toolResultStoreCtxKey agentContextKey = iota
	requestScopeCtxKey
	sseEmitterCtxKey
)

// SSEEmitFunc is the signature for emitting an SSE event from within tool
// execution. Set in context by the streaming layer; nil for sync requests.
type SSEEmitFunc func(event map[string]any) error

// toolResultStore holds large tool outputs that were offloaded from the
// working-messages slice. Each entry is accessed via a compact reference ID
// that the LLM sees inline instead of the full payload.
type toolResultStore struct {
	entries map[string]string
	counter atomic.Int32
}

func newToolResultStore() *toolResultStore {
	return &toolResultStore{entries: make(map[string]string)}
}

// put stores output and returns a short reference ID of the form
// "ref_<toolName>_<seq>".
func (s *toolResultStore) put(toolName, output string) string {
	id := fmt.Sprintf("ref_%s_%d", toolName, s.counter.Add(1))
	s.entries[id] = output
	return id
}

// get retrieves a previously stored result by its reference ID.
func (s *toolResultStore) get(id string) (string, bool) {
	v, ok := s.entries[id]
	return v, ok
}

// WithToolResultStore attaches a fresh per-request toolResultStore to ctx.
// Called at the start of Execute (sync) and StreamResponse (streaming) so
// that execTool can offload large outputs without changing its signature.
func WithToolResultStore(ctx context.Context) context.Context {
	return context.WithValue(ctx, toolResultStoreCtxKey, newToolResultStore())
}

func toolResultStoreFromContext(ctx context.Context) *toolResultStore {
	s, _ := ctx.Value(toolResultStoreCtxKey).(*toolResultStore)
	return s
}

// WithSSEEmitter attaches fn to ctx so that execTool can emit SSE events
// (e.g. tool_approval_required) when running inside a streaming request.
func WithSSEEmitter(ctx context.Context, fn SSEEmitFunc) context.Context {
	return context.WithValue(ctx, sseEmitterCtxKey, fn)
}

func sseEmitterFromContext(ctx context.Context) SSEEmitFunc {
	fn, _ := ctx.Value(sseEmitterCtxKey).(SSEEmitFunc)
	return fn
}
