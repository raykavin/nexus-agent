package agent

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"
)

// ErrApprovalNotFound is returned when Resolve is called with an ID that no
// longer exists (already resolved, rejected by timeout, or never created).
var ErrApprovalNotFound = errors.New("approval not found or already resolved")

// PendingApproval represents a tool call that is paused waiting for human review.
type PendingApproval struct {
	ID        string    `json:"id"`
	ToolName  string    `json:"tool_name"`
	Arguments string    `json:"arguments"`
	CreatedAt time.Time `json:"created_at"`
	ch        chan bool
}

// ApprovalStore is the registry of tool calls that are pending human approval.
// It is safe for concurrent use; the global default is used by all ToolCallers
// unless explicitly overridden via ToolCaller.SetApprovalStore.
type ApprovalStore struct {
	mu      sync.Mutex
	pending map[string]*PendingApproval
	timeout time.Duration
}

// defaultApprovalStore is the package-level singleton. Exposed via
// DefaultApprovalStore() so both the ToolCaller and the HTTP handlers share
// the same instance without explicit wiring.
var defaultApprovalStore = newApprovalStore(DefaultApprovalTimeout)

// DefaultApprovalStore returns the package-level singleton approval store.
func DefaultApprovalStore() *ApprovalStore { return defaultApprovalStore }

// NewApprovalStore creates a new ApprovalStore with the given per-request timeout.
func NewApprovalStore(timeout time.Duration) *ApprovalStore {
	return newApprovalStore(timeout)
}

// ConfigureDefaultApprovalStore replaces the package-level singleton with a new
// instance using the given timeout. Call this once at startup (before any request
// is processed) to apply a custom timeout from the application configuration.
// All ToolCallers that use DefaultApprovalStore() and the HTTP approval handlers
// will automatically use the new instance because they call DefaultApprovalStore()
// lazily — except for ToolCallers already created before this call.
// To avoid ordering issues, call this before building the agent.
func ConfigureDefaultApprovalStore(timeout time.Duration) {
	if timeout <= 0 {
		timeout = DefaultApprovalTimeout
	}
	defaultApprovalStore = newApprovalStore(timeout)
}

func newApprovalStore(timeout time.Duration) *ApprovalStore {
	return &ApprovalStore{
		pending: make(map[string]*PendingApproval),
		timeout: timeout,
	}
}

// Timeout returns the maximum time the store will wait for human input before
// auto-rejecting a pending approval.
func (s *ApprovalStore) Timeout() time.Duration { return s.timeout }

// Request registers a new pending approval and returns its unique ID and a
// read-only channel. The caller blocks on that channel until the approval is
// resolved (approved = true) or the timeout/context fires (approved = false).
func (s *ApprovalStore) Request(toolName, args string) (string, <-chan bool) {
	id := newApprovalID()
	ch := make(chan bool, 1)
	s.mu.Lock()
	s.pending[id] = &PendingApproval{
		ID:        id,
		ToolName:  toolName,
		Arguments: args,
		CreatedAt: time.Now(),
		ch:        ch,
	}
	s.mu.Unlock()
	return id, ch
}

// Resolve signals the pending approval identified by id. Returns
// ErrApprovalNotFound when the id is unknown or already resolved.
func (s *ApprovalStore) Resolve(id string, approved bool) error {
	s.mu.Lock()
	pending, ok := s.pending[id]
	if ok {
		delete(s.pending, id)
	}
	s.mu.Unlock()
	if !ok {
		return fmt.Errorf("%w: %s", ErrApprovalNotFound, id)
	}
	pending.ch <- approved
	return nil
}

// ListPending returns a point-in-time snapshot of all unresolved approvals.
// The returned slice does not include internal channel fields.
func (s *ApprovalStore) ListPending() []PendingApproval {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]PendingApproval, 0, len(s.pending))
	for _, p := range s.pending {
		out = append(out, PendingApproval{
			ID:        p.ID,
			ToolName:  p.ToolName,
			Arguments: p.Arguments,
			CreatedAt: p.CreatedAt,
		})
	}
	return out
}

func newApprovalID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
