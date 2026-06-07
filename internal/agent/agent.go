package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/raykavin/gorag/cache"
	"github.com/raykavin/gorag/engine"
	"github.com/raykavin/nexus/internal/knowledge"
	"github.com/raykavin/nexus/internal/models"
	"github.com/raykavin/nexus/internal/port"
	"github.com/tmc/langchaingo/llms"
	"github.com/tmc/langchaingo/vectorstores"
	"golang.org/x/sync/singleflight"
)

var (
	ErrEmptyConfig         = errors.New("config cannot be empty")
	ErrMissingSystemPrompt = errors.New("missing system prompt")
	ErrNilRAGEngine        = errors.New("rag engine cannot be nil")
	ErrNilResponseCache    = errors.New("response cache cannot be nil")
	ErrNilLog              = errors.New("log cannot be nil")
	ErrNilRequest          = errors.New("request cannot be nil")
	ErrEmptyHistory        = errors.New("history must contain at least one entry")
	ErrEmptyInput          = errors.New("request must include text or media")
	ErrEmptyToolsDefs      = errors.New("no tools defined")
	ErrInitializingLLM     = errors.New("error initializing LLM")
	ErrUnsupportedProvider = errors.New("unsupported llm provider")
	ErrInvalidRoutingMode  = errors.New("invalid llm routing mode")
	ErrReadingSystemPrompt = errors.New("error reading system prompt")
	ErrReadingSchema       = errors.New("error reading provider schema template")
	ErrNoProviderForCaps   = errors.New("no llm provider supports required capabilities")
	ErrMissingProviderCfg  = errors.New("missing llm provider config")
	ErrMissingProviderImpl = errors.New("missing llm provider adapter")
)

// Config holds all tunable parameters for the Agent.
type Config struct {
	// MaxToolIter defines the maximum number of tool-call iterations
	// that the agent is allowed to perform within a single request.
	// Once this limit is reached the agent stops calling tools and
	// returns the last generated output, even if the model would
	// have requested more calls.
	//
	// A value of 0 disables tool calls entirely.
	// Recommended: 3–10 depending on task complexity.
	MaxToolIter int

	// RequestTimeout is the end-to-end deadline applied to each
	// request, from the moment the LLM is first called until the
	// final response is produced (including all tool iterations).
	// When the timeout is exceeded the context is cancelled and
	// an error is returned to the caller.
	//
	// Recommended: 30s–120s depending on model speed and MaxToolIter.
	RequestTimeout time.Duration

	// LLMProviders stores the runtime configuration for each supported provider.
	// Only providers present in this map can be initialized and routed.
	LLMProviders map[LLMProvider]*LLMProviderConfig

	// LLMRoutingPriority defines provider selection order.
	// The first valid entry is treated as the default provider.
	// Supported values: "ollama", "openai", "openrouter".
	LLMRoutingPriority []string

	// LLMRoutingProviderCapabilities defines the declared capability set
	// for each provider key ("openai", "ollama", "openrouter"), such as:
	// text, image, audio.
	LLMRoutingProviderCapabilities map[string][]port.LLMCapability

	// LLMRoutingEnabled enables provider routing behavior.
	LLMRoutingEnabled bool

	// LLMRoutingPinningSession keeps each session pinned to the last
	// provider that answered successfully.
	LLMRoutingPinningSession bool

	// LLMRoutingMode selects routing behavior:
	// both, timeout, sessions.
	LLMRoutingMode string

	// LLMRoutingLoadBalancingTimeout is the per-provider timeout used
	// when timeout-based fallback is active.
	LLMRoutingLoadBalancingTimeout time.Duration

	// LLMRoutingLoadBalancingSessions is the active-session threshold
	// used when session-based routing is active.
	LLMRoutingLoadBalancingSessions int

	// MaxTokens is the maximum token budget for the fully assembled
	// prompt sent to the LLM (system prompt + RAG context +
	// compressed history + current user message).
	// The ContextManager trims history to stay within this limit.
	//
	// For Ollama providers this is capped by provider NumCtx when configured.
	MaxTokens int

	// MaxHistoryTurns defines how many prior conversation turns
	// (user + assistant message pairs) the ContextManager retains
	// before compressing or discarding older entries.
	//
	// Higher values preserve more conversational context at the
	// cost of a larger prompt. Recommended: 5–20.
	MaxHistoryTurns int

	// RAGEnabled indicates whether RAG retrieval is active for this agent.
	RAGEnabled bool

	// ApprovalEnabled indicates whether the human-in-the-loop gate is active.
	// When false, tools marked requires_approval=true execute without waiting
	// for human confirmation, and the approval endpoints are not registered.
	ApprovalEnabled bool
}

// Agent orchestrates LLM calls, RAG retrieval,
// tool use, caching and MCP integration.
type Agent struct {
	cfg                  Config
	cacheTTL             CacheTTLPolicy
	log                  port.Logger
	startedAt            time.Time
	routingMode          port.LLMRoutingMode
	providers            map[LLMProvider]*providerRuntime
	providerPriority     []LLMProvider
	providerCapabilities map[LLMProvider]map[port.LLMCapability]struct{}
	sessionProviders     *boundedSessionCache

	// P3: pre-filtered provider lists keyed by capability set string.
	capabilityCache sync.Map // capabilityKey → []LLMProvider

	// P2: bounded compressed-history cache keyed by sessionKey+":"+historyLen+":"+maxTokens.
	// Uses a fixed-size FIFO eviction so memory usage is O(maxSize) rather than unbounded.
	historyCache *boundedHistoryCache

	// P7: in-flight deduplication , collapses concurrent identical requests.
	inflight singleflight.Group

	// P14: per-provider health state for the /health endpoint.
	providerHealth sync.Map // LLMProvider → *ProviderHealthStatus

	// ragStore is used for direct similarity search with relevance scores.
	ragStore       vectorstores.VectorStore
	ragTopK        int
	ragMinScore    float32
	ragForceAlways bool

	// ingestor handles dynamic knowledge ingestion at runtime.
	ingestor *knowledge.KnowledgeIngestor

	ragQuerier  port.RAGQuerier      // abstracts the RAG engine (DIP: no pkg/gorag import needed)
	ragEngine   *engine.RAGEngine    // retained only for EmbeddingCacheStats until health types migrate
	respCache   *cache.ResponseCache // retained: Get/Set return gorag types not yet abstracted
	metrics     *metrics
	otelMetrics *otelMetrics
}

// NewAgent constructs an Agent from the given dependencies.
// The mcpServer is no longer owned by the agent; it is managed independently
// in the composition root (cmd/api or internal/bootstrap).
func NewAgent(
	ragEngine *engine.RAGEngine,
	respCache *cache.ResponseCache,
	toolDefs []ToolDef,
	cacheTTL CacheTTLPolicy,
	adapters []port.ChatModelProviderAdapter,
	cfg Config,
	log port.Logger,
) (*Agent, error) {
	if err := validateNewAgentDeps(ragEngine, respCache, toolDefs, cfg, adapters, log); err != nil {
		return nil, err
	}

	priority, err := normalizeProviderPriority(cfg.LLMRoutingPriority)
	if err != nil {
		return nil, err
	}

	mode, err := normalizeRoutingMode(cfg.LLMRoutingMode)
	if err != nil {
		return nil, err
	}

	providers, err := buildProviderRuntimes(cfg, toolDefs, priority, adapters)
	if err != nil {
		return nil, err
	}

	if firstAvailableProvider(priority, providers) == nil {
		return nil, fmt.Errorf("%w: no llm provider initialized", ErrInitializingLLM)
	}

	a := &Agent{
		cfg:                  cfg,
		providers:            providers,
		providerPriority:     priority,
		ragQuerier:           newRAGQuerierAdapter(ragEngine),
		ragEngine:            ragEngine,
		respCache:            respCache,
		metrics:              &metrics{},
		routingMode:          mode,
		log:                  log,
		startedAt:            time.Now(),
		cacheTTL:             normalizeCacheTTLPolicy(cacheTTL),
		providerCapabilities: normalizeProviderCapabilities(cfg.LLMRoutingProviderCapabilities, priority),
		historyCache:         newBoundedHistoryCache(0),
		sessionProviders:     newBoundedSessionCache(0, 0),
	}
	a.initOTELMetrics()
	return a, nil
}

// LLM returns the underlying language model for the default provider.
func (a *Agent) LLM() llms.Model {
	if p := a.defaultProvider(); p != nil {
		return p.llm
	}
	return nil
}

// ToolCaller returns the tool caller for the default provider.
func (a *Agent) ToolCaller() *ToolCaller {
	if p := a.defaultProvider(); p != nil {
		return p.toolCaller
	}
	return nil
}

// RAGChunksLoaded returns the number of knowledge chunks loaded into the vector store.
func (a *Agent) RAGChunksLoaded() int {
	if a == nil || a.ragQuerier == nil {
		return 0
	}
	return a.ragQuerier.ChunksLoaded()
}

// ResponseCacheStats returns statistics for the response cache.
func (a *Agent) ResponseCacheStats() port.CacheStats {
	s := a.respCache.Stats()
	return port.CacheStats{Hits: s.Hits, Misses: s.Misses, Size: s.Size, HitRate: s.HitRate}
}

// EmbeddingCacheStats returns statistics for the embedding cache.
func (a *Agent) EmbeddingCacheStats() port.CacheStats {
	if a == nil || a.ragQuerier == nil {
		return port.CacheStats{}
	}
	return a.ragQuerier.EmbeddingCacheStats()
}

// Run processes a chat request and returns the agent's response.
func (a *Agent) Run(ctx context.Context, req *models.ChatRequest) (*models.ChatResponse, error) {
	if err := validateRequest(req); err != nil {
		return nil, err
	}

	start := time.Now()
	a.metrics.totalRequests.Add(1)

	if resp, ok := a.checkCache(ctx, req, start); ok {
		return resp, nil
	}

	// Attach a request scope so tool calls within this request can store
	// checkpoints (keyed by request hash + call sequence number), enabling
	// retried requests to skip re-executing tools that already ran.
	ctx = WithRequestScope(ctx, buildRequestCacheKey(req))

	// P7: deduplicate concurrent identical requests via singleflight.
	cacheKey := buildRequestCacheKey(req)
	type sfResult struct {
		resp *models.ChatResponse
	}
	v, err, _ := a.inflight.Do(cacheKey, func() (any, error) {
		prep, ragUsed, prepErr := a.prepareInputs(ctx, req)
		if prepErr != nil {
			a.recordOTELAgentRequest(ctx, "prepare", "error", time.Since(start), nil)
			return nil, prepErr
		}
		if ragUsed {
			a.metrics.ragHits.Add(1)
			a.recordOTELRAGHit(ctx)
		}
		resp, runErr := a.runInference(ctx, req, prep, ragUsed, start)
		if runErr != nil {
			return nil, runErr
		}
		return &sfResult{resp: resp}, nil
	})
	if err != nil {
		return nil, err
	}
	return v.(*sfResult).resp, nil
}

// PrepareMessages builds the full message slice for the default provider, including RAG context.
func (a *Agent) PrepareMessages(ctx context.Context, req *models.ChatRequest) ([]models.Message, bool, error) {
	prep, ragUsed, err := a.prepareInputs(ctx, req)
	if err != nil {
		return nil, false, err
	}

	provider := a.defaultProvider()
	if provider == nil {
		return nil, ragUsed, ErrInitializingLLM
	}

	messages, err := a.buildMessages(provider, prep)
	if err != nil {
		return nil, ragUsed, err
	}

	return messages, ragUsed, nil
}

// AllProvidersUnhealthy returns true when every configured provider has been
// tried at least once and all of them have a 100% error rate (no successful
// request ever completed). If any provider has never been tried, it is treated
// as healthy (unknown state) and the method returns false.
func (a *Agent) AllProvidersUnhealthy() bool {
	if len(a.providerPriority) == 0 {
		return false
	}
	for _, name := range a.providerPriority {
		raw, ok := a.providerHealth.Load(name)
		if !ok {
			return false // never tried → assume healthy
		}
		s := raw.(*ProviderHealthStatus)
		if s.TotalRequests == 0 {
			return false // never tried → assume healthy
		}
		if s.Errors < s.TotalRequests {
			return false // at least one success → healthy
		}
	}
	return true
}

// ProviderHealthSnapshot returns a point-in-time snapshot of per-provider health state.
func (a *Agent) ProviderHealthSnapshot() map[string]ProviderHealthStatus {
	out := make(map[string]ProviderHealthStatus, len(a.providerPriority))
	for _, name := range a.providerPriority {
		if raw, ok := a.providerHealth.Load(name); ok {
			s := raw.(*ProviderHealthStatus)
			out[string(name)] = s.snapshot()
		} else {
			out[string(name)] = ProviderHealthStatus{}
		}
	}
	return out
}

// recordProviderHealth updates the per-provider health counters after each
// inference attempt and drives the circuit breaker state machine:
//   - Success  → reset consecutiveFailures, clear openUntil (CLOSED)
//   - Failure  → increment consecutiveFailures; trip breaker (OPEN) when
//     DefaultCircuitBreakerThreshold is reached
func (a *Agent) recordProviderHealth(provider LLMProvider, err error) {
	raw, _ := a.providerHealth.LoadOrStore(provider, &ProviderHealthStatus{})
	s := raw.(*ProviderHealthStatus)
	atomic.AddInt64(&s.TotalRequests, 1)

	s.mu.Lock()
	defer s.mu.Unlock()

	if err != nil {
		atomic.AddInt64(&s.Errors, 1)
		s.LastErrorMsg = err.Error()
		s.LastErrorAt = time.Now()
		s.consecutiveFailures++
		if s.consecutiveFailures >= DefaultCircuitBreakerThreshold {
			s.openUntil = time.Now().Add(DefaultCircuitBreakerOpenDuration)
			a.log.
				WithField("provider", string(provider)).
				WithField("open_until", s.openUntil.Format(time.RFC3339)).
				Warn("Circuit breaker tripped: provider paused")
		}
	} else {
		s.consecutiveFailures = 0
		s.openUntil = time.Time{}
	}
}

// capabilitySetKey returns a deterministic string key for a capability set,
// used as the lookup key for the pre-filtered provider cache.
func capabilitySetKey(caps map[port.LLMCapability]struct{}) string {
	names := make([]string, 0, len(caps))
	for c := range caps {
		names = append(names, string(c))
	}
	// stable sort for deterministic key
	for i := 0; i < len(names)-1; i++ {
		for j := i + 1; j < len(names); j++ {
			if names[i] > names[j] {
				names[i], names[j] = names[j], names[i]
			}
		}
	}
	var result strings.Builder
	for i, n := range names {
		if i > 0 {
			_, _ = result.WriteString(",")
		}
		_, _ = result.WriteString(n)
	}
	return result.String()
}

// SetKnowledgeIngestor attaches a KnowledgeIngestor for runtime document ingestion.
func (a *Agent) SetKnowledgeIngestor(ingestor *knowledge.KnowledgeIngestor) {
	a.ingestor = ingestor
}

// SetRAGStore configures the vector store used for score-aware similarity search.
// When set, RAG queries include relevance scores in the context block.
func (a *Agent) SetRAGStore(
	store vectorstores.VectorStore,
	topK int,
	minScore float32,
	forceAlways bool,
) {
	a.ragStore = store
	a.ragTopK = topK
	a.ragMinScore = minScore
	a.ragForceAlways = forceAlways
}

// IngestKnowledge delegates a dynamic text ingestion request to the configured ingestor.
// Returns an error when no ingestor is configured or RAG is not enabled.
func (a *Agent) IngestKnowledge(ctx context.Context, text, category, source string) (int, error) {
	if a.ingestor == nil {
		return 0, errors.New("knowledge ingestion is not available: RAG is not enabled")
	}
	return a.ingestor.IngestText(ctx, text, category, source)
}

// IngestFile chunks the provided file content by extension and indexes it into
// the vector store. Accepted extensions: .md, .txt, .markdown, .csv.
func (a *Agent) IngestFile(ctx context.Context, filename string, content []byte, category, source string) (int, error) {
	if a.ingestor == nil {
		return 0, errors.New("knowledge ingestion is not available: RAG is not enabled")
	}
	return a.ingestor.IngestFile(ctx, filename, content, category, source)
}

// MetricsSnapshot returns a point-in-time snapshot of the agent's runtime counters.
func (a *Agent) MetricsSnapshot() map[string]any {
	total := a.metrics.totalRequests.Load()
	totalLatency := a.metrics.totalLatencyMs.Load()

	avgLatency := 0.0
	if total > 0 {
		avgLatency = float64(totalLatency) / float64(total)
	}

	sessions := make(map[string]int64, len(a.providers))
	for _, p := range a.providerOrder() {
		if p != nil {
			sessions[string(p.name)] = p.activeSession.Load()
		}
	}

	return map[string]any{
		"total_requests":           total,
		"cache_hits":               a.metrics.cacheHits.Load(),
		"rag_hits":                 a.metrics.ragHits.Load(),
		"tool_calls_total":         a.metrics.toolCallsTotal.Load(),
		"avg_latency_ms":           avgLatency,
		"uptime_seconds":           int64(time.Since(a.startedAt).Seconds()),
		"provider_active_sessions": sessions,
	}
}
