package port

// LLMRoutingMode defines the strategy used to route
// and balance requests across multiple LLM instances.
type LLMRoutingMode string

const (
	// LLMRoutingModeBoth enables both session-based and timeout-based
	// routing/load balancing strategies.
	LLMRoutingModeBoth LLMRoutingMode = "both"

	// LLMRoutingModeTimeout enables timeout-based routing,
	// typically retrying or switching instances on request timeout.
	LLMRoutingModeTimeout LLMRoutingMode = "timeout"

	// LLMRoutingModeSessions enables session-based routing,
	// keeping related requests pinned to the same LLM instance.
	LLMRoutingModeSessions LLMRoutingMode = "sessions"
)

// IsBoth returns true if the routing mode uses both strategies.
func (m LLMRoutingMode) IsBoth() bool { return m == LLMRoutingModeBoth }

// IsSessions returns true if the routing mode is session-based.
func (m LLMRoutingMode) IsSessions() bool { return m == LLMRoutingModeSessions }

// IsTimeout returns true if the routing mode is timeout-based.
func (m LLMRoutingMode) IsTimeout() bool { return m == LLMRoutingModeTimeout }

// IsValid returns true if the routing mode is one of the supported modes.
func (m LLMRoutingMode) IsValid() bool {
	return m.IsBoth() || m.IsSessions() || m.IsTimeout()
}
