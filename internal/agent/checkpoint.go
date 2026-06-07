package agent

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

// requestScope is the per-request mutable state carried in context.
// hash identifies the request for checkpoint lookups; seq is an atomic
// counter that assigns a unique position to each tool call within the request.
type requestScope struct {
	hash string
	seq  atomic.Int32
}

// nextSeq atomically increments the counter and returns the previous value,
// giving each tool call a unique, stable sequence number within the request.
func (s *requestScope) nextSeq() int {
	return int(s.seq.Add(1) - 1)
}

// checkpointEntry holds a cached tool output with its expiry time.
type checkpointEntry struct {
	output    string
	expiresAt time.Time
}

// CheckpointStore persists tool-call results keyed by request hash + call
// sequence number. When the same request is retried within the TTL window,
// already-executed tool calls return their cached output instead of re-running,
// preventing duplicate side effects (e.g. creating an order twice).
type CheckpointStore struct {
	mu      sync.Mutex
	entries map[string]checkpointEntry
	ttl     time.Duration
}

var globalCheckpointStore = newCheckpointStore(DefaultCheckpointTTL)

func newCheckpointStore(ttl time.Duration) *CheckpointStore {
	s := &CheckpointStore{
		entries: make(map[string]checkpointEntry),
		ttl:     ttl,
	}
	go s.runCleanup()
	return s
}

func (s *CheckpointStore) entryKey(reqHash string, seq int) string {
	return fmt.Sprintf("%s:%d", reqHash, seq)
}

// Get returns the cached output for a given request hash + sequence number,
// or ("", false) if no valid checkpoint exists.
func (s *CheckpointStore) Get(reqHash string, seq int) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.entries[s.entryKey(reqHash, seq)]
	if !ok || time.Now().After(entry.expiresAt) {
		return "", false
	}
	return entry.output, true
}

// Set saves the output of a tool call so retries can skip re-execution.
func (s *CheckpointStore) Set(reqHash string, seq int, output string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entries[s.entryKey(reqHash, seq)] = checkpointEntry{
		output:    output,
		expiresAt: time.Now().Add(s.ttl),
	}
}

func (s *CheckpointStore) runCleanup() {
	ticker := time.NewTicker(s.ttl)
	defer ticker.Stop()
	for range ticker.C {
		s.mu.Lock()
		now := time.Now()
		for k, v := range s.entries {
			if now.After(v.expiresAt) {
				delete(s.entries, k)
			}
		}
		s.mu.Unlock()
	}
}

// WithRequestScope attaches a new requestScope (keyed by reqHash) to ctx.
// Called in Agent.Run so that all tool calls within the request share the same
// hash and get monotonically increasing sequence numbers.
func WithRequestScope(ctx context.Context, reqHash string) context.Context {
	return context.WithValue(ctx, requestScopeCtxKey, &requestScope{hash: reqHash})
}

func requestScopeFromContext(ctx context.Context) *requestScope {
	s, _ := ctx.Value(requestScopeCtxKey).(*requestScope)
	return s
}
