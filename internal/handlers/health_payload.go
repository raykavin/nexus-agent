package handlers

import (
	"fmt"
	"strings"
	"time"

	"github.com/raykavin/gorag/cache"
	"github.com/raykavin/nexus/internal/agent"
	"github.com/raykavin/nexus/internal/port"
)

type healthPayload struct {
	Status          string                         `json:"status"`
	Model           string                         `json:"model"`
	OllamaURL       string                         `json:"ollama_url"`
	Models          healthModelsPayload            `json:"models"`
	LLMRouting      healthLLMRoutingPayload        `json:"llm_routing"`
	UptimeSeconds   int64                          `json:"uptime_seconds"`
	CacheStats      healthCacheStatsPayload        `json:"cache_stats"`
	RAGChunksLoaded int                            `json:"rag_chunks_loaded"`
	MCPEnabled      bool                           `json:"mcp_enabled"`
	ProviderHealth  map[string]providerHealthEntry `json:"provider_health,omitempty"`
}

// providerHealthEntry is the health payload for a single LLM provider.
type providerHealthEntry struct {
	TotalRequests int64  `json:"total_requests"`
	Errors        int64  `json:"errors"`
	ErrorRatePct  string `json:"error_rate_pct"`
	LastErrorMsg  string `json:"last_error,omitempty"`
	LastErrorAt   string `json:"last_error_at,omitempty"`
}

type healthModelsPayload struct {
	Ollama     string `json:"ollama"`
	OpenAI     string `json:"openai"`
	OpenRouter string `json:"openrouter"`
}

type healthLLMRoutingPayload struct {
	Default         string                     `json:"default"`
	DefaultEmbedder string                     `json:"default_embedder"`
	Priority        []string                   `json:"priority"`
	Capabilities    map[string][]string        `json:"capabilities"`
	PinningSession  bool                       `json:"pinning_session"`
	LoadBalancing   healthLoadBalancingPayload `json:"load_balancing"`
}

type healthLoadBalancingPayload struct {
	Enabled  bool   `json:"enabled"`
	Mode     string `json:"mode"`
	Timeout  string `json:"timeout"`
	Sessions int    `json:"sessions"`
}

type healthCacheStatsPayload struct {
	Response  cache.CacheStats `json:"response"`
	Embedding cache.CacheStats `json:"embedding"`
}

func buildHealthPayload(
	cfg port.ConfigProvider,
	agentInstance *agent.Agent,
	startedAt time.Time,
) healthPayload {
	ollamaCfg := cfg.GetLLMProvider(string(port.LLMProviderOllama))
	openAICfg := cfg.GetLLMProvider(string(port.LLMProviderOpenAI))
	openRouterCfg := cfg.GetLLMProvider(string(port.LLMProviderOpenRouter))
	llmRoutingCfg := cfg.GetLLMRouting()
	loadBalancingCfg := llmRoutingCfg.GetLoadBalancing()
	mcpCfg := cfg.GetMCP()
	providerPriority := llmRoutingCfg.GetPriority()

	return healthPayload{
		Status:    healthStatusOK,
		Model:     defaultModelForProvider(resolveDefaultProvider(providerPriority), ollamaCfg, openAICfg, openRouterCfg),
		OllamaURL: providerBaseURL(ollamaCfg),
		Models: healthModelsPayload{
			Ollama:     providerModel(ollamaCfg),
			OpenAI:     providerModel(openAICfg),
			OpenRouter: providerModel(openRouterCfg),
		},
		LLMRouting: healthLLMRoutingPayload{
			Default:         resolveDefaultProvider(providerPriority),
			DefaultEmbedder: llmRoutingCfg.GetDefaultEmbedder(),
			Priority:        providerPriority,
			Capabilities:    buildProviderCapabilities(cfg, providerPriority),
			PinningSession:  llmRoutingCfg.IsPinningSession(),
			LoadBalancing: healthLoadBalancingPayload{
				Enabled:  loadBalancingCfg.IsEnabled(),
				Mode:     loadBalancingCfg.GetMode(),
				Timeout:  loadBalancingCfg.GetTimeout().String(),
				Sessions: loadBalancingCfg.GetSessions(),
			},
		},
		UptimeSeconds: int64(time.Since(startedAt).Seconds()),
		CacheStats: healthCacheStatsPayload{
			Response:  agentInstance.ResponseCacheStats(),
			Embedding: agentInstance.EmbeddingCacheStats(),
		},
		RAGChunksLoaded: agentInstance.RAGChunksLoaded(),
		MCPEnabled:      mcpCfg.IsServerEnabled(),
		ProviderHealth:  buildProviderHealthPayload(agentInstance),
	}
}

// buildProviderHealthPayload converts the agent's per-provider health snapshot
// into the JSON-serialisable format returned by the /health endpoint.
func buildProviderHealthPayload(a *agent.Agent) map[string]providerHealthEntry {
	snapshot := a.ProviderHealthSnapshot()
	if len(snapshot) == 0 {
		return nil
	}

	out := make(map[string]providerHealthEntry, len(snapshot))
	for name, s := range snapshot {
		var ratePct string
		if s.TotalRequests > 0 {
			rate := float64(s.Errors) / float64(s.TotalRequests) * 100
			ratePct = fmt.Sprintf("%.1f%%", rate)
		} else {
			ratePct = "0.0%"
		}

		entry := providerHealthEntry{
			TotalRequests: s.TotalRequests,
			Errors:        s.Errors,
			ErrorRatePct:  ratePct,
		}
		if !s.LastErrorAt.IsZero() {
			entry.LastErrorMsg = s.LastErrorMsg
			entry.LastErrorAt = s.LastErrorAt.UTC().Format(time.RFC3339)
		}
		out[name] = entry
	}
	return out
}

func buildProviderCapabilities(cfg port.ConfigProvider, providerPriority []string) map[string][]string {
	providerCapabilities := make(map[string][]string, len(providerPriority))
	for _, provider := range providerPriority {
		capabilities := providerCapabilitiesFor(cfg, provider)
		if len(capabilities) == 0 {
			continue
		}
		providerCapabilities[provider] = capabilities
	}
	return providerCapabilities
}

func resolveDefaultProvider(providerPriority []string) string {
	if len(providerPriority) == 0 {
		return "ollama"
	}
	return strings.ToLower(strings.TrimSpace(providerPriority[0]))
}

func defaultModelForProvider(
	defaultProvider string,
	ollamaCfg port.LLMProviderConfig,
	openAICfg port.LLMProviderConfig,
	openRouterCfg port.LLMProviderConfig,
) string {
	switch defaultProvider {
	case "openai":
		return providerModel(openAICfg)
	case "openrouter":
		return providerModel(openRouterCfg)
	default:
		return providerModel(ollamaCfg)
	}
}

func providerModel(cfg port.LLMProviderConfig) string {
	if cfg == nil {
		return ""
	}
	return cfg.GetModel()
}

func providerBaseURL(cfg port.LLMProviderConfig) string {
	if cfg == nil {
		return ""
	}
	return cfg.GetBaseURL()
}

func providerCapabilitiesFor(cfg port.ConfigProvider, provider string) []string {
	providerCfg := cfg.GetLLMProvider(provider)
	if providerCfg == nil {
		return nil
	}
	return capabilityNames(providerCfg.GetCapabilities())
}

func capabilityNames(capabilities []port.LLMCapability) []string {
	if len(capabilities) == 0 {
		return nil
	}
	out := make([]string, 0, len(capabilities))
	for _, capability := range capabilities {
		out = append(out, string(capability))
	}
	return out
}
