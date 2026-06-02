package agent

import (
	"sync"
	"sync/atomic"
	"time"
)

// ProviderHealthStatus holds the runtime health state of a single LLM provider.
// TotalRequests and Errors are updated atomically; all other fields are protected
// by mu to prevent data races under concurrent provider attempts.
//
// Circuit-breaker state:
//   - While consecutiveFailures < circuitBreakerThreshold the provider is CLOSED (normal).
//   - When the threshold is reached, openUntil is set to now+circuitBreakerOpenDuration
//     and the provider is OPEN (skipped by routing).
//   - A success resets consecutiveFailures to 0 and clears openUntil (CLOSED again).
type ProviderHealthStatus struct {
	mu                  sync.Mutex
	TotalRequests       int64
	Errors              int64
	LastErrorMsg        string
	LastErrorAt         time.Time
	consecutiveFailures int
	openUntil           time.Time
}

// isOpen reports whether the circuit breaker is currently open (provider paused).
func (s *ProviderHealthStatus) isOpen() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return time.Now().Before(s.openUntil)
}

// snapshot returns a copy of the health status with all fields consistent.
func (s *ProviderHealthStatus) snapshot() ProviderHealthStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	return ProviderHealthStatus{
		TotalRequests: atomic.LoadInt64(&s.TotalRequests),
		Errors:        atomic.LoadInt64(&s.Errors),
		LastErrorMsg:  s.LastErrorMsg,
		LastErrorAt:   s.LastErrorAt,
		openUntil:     s.openUntil,
	}
}
