package agent

import "time"

// Agent-level defaults

// DefaultMaxToolIterations is the default maximum number of tool-call
// reasoning iterations per request when not specified in config.
const DefaultMaxToolIterations = 6

// DefaultMaxContextTokens is the default token budget for the assembled
// prompt (system + RAG + history + user message) when not configured.
const DefaultMaxContextTokens = 3_000

// DefaultMaxHistoryTurns is the default number of prior conversation turns
// retained by the ContextManager before compression.
const DefaultMaxHistoryTurns = 4

// Tool-caller defaults

// DefaultToolTimeout is the default per-tool execution deadline.
// Kept short so that a hung Python subprocess cannot hold a goroutine for
// more than one minute; the Python worker pool is drained on shutdown.
const DefaultToolTimeout = 45 * time.Second

// DefaultMaxCallTokens is the default token limit for tool-call LLM responses.
// 512 was too low — truncated responses caused unnecessary extra iterations.
const DefaultMaxCallTokens = 2048

// DefaultRouteMaxTokens is the token limit used during the fallback
// tool-routing recovery step.
const DefaultRouteMaxTokens = 256

// Retry defaults

// DefaultMaxRetries is the default number of retries on transient provider errors.
const DefaultMaxRetries = 2

// DefaultRetryBaseDelay is the initial delay for exponential backoff retries.
const DefaultRetryBaseDelay = 500 * time.Millisecond

// Circuit-breaker defaults

// DefaultCircuitBreakerThreshold is the number of consecutive failures that
// trips the circuit breaker, pausing routing to the affected provider.
const DefaultCircuitBreakerThreshold = 5

// DefaultCircuitBreakerOpenDuration is how long a provider is excluded from
// routing after the circuit breaker trips.
const DefaultCircuitBreakerOpenDuration = 30 * time.Second

// Tool output defaults

// DefaultMaxToolOutputBytes is the maximum byte length of a single tool's
// output before it is truncated. Prevents runaway tool responses from
// filling the LLM context window.
const DefaultMaxToolOutputBytes = 16 * 1024 // 16 KB

// DefaultToolResultOffloadThreshold is the maximum inline size for a tool
// output kept inside the working messages context. Outputs exceeding this are
// stored in a per-request side-store and replaced with a compact reference +
// preview, preventing large payloads from diluting the model's attention.
const DefaultToolResultOffloadThreshold = 2 * 1024 // 2 KB

// Checkpoint defaults

// DefaultCheckpointTTL is how long a tool-call checkpoint is retained.
// Long enough to cover transient retries; short enough to avoid stale replays.
const DefaultCheckpointTTL = 5 * time.Minute

// Approval defaults

// DefaultApprovalTimeout is the maximum time a tool call waits for a human
// to approve or reject it before auto-rejecting.
const DefaultApprovalTimeout = 5 * time.Minute

// unexported aliases used internally by context_manager.go and tool_caller.go
const (
	defaultMaxHistoryTurns  = DefaultMaxHistoryTurns
	defaultMaxContextTokens = DefaultMaxContextTokens

	defMaxIter        = DefaultMaxToolIterations
	defMaxCallTokens  = DefaultMaxCallTokens
	defRouteMaxTokens = DefaultRouteMaxTokens
	defToolTimeout    = DefaultToolTimeout
	routeNoTool       = "NO_TOOL"
)
