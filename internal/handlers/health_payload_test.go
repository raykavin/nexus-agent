package handlers

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/raykavin/gorag/cache"
	"github.com/raykavin/nexus/internal/port"
)

type stubLLMProviderConfig struct {
	model        string
	baseURL      string
	capabilities []port.LLMCapability
}

func (c stubLLMProviderConfig) GetName() string                         { return "" }
func (c stubLLMProviderConfig) GetAPIKey() string                       { return "" }
func (c stubLLMProviderConfig) GetSiteURL() string                      { return "" }
func (c stubLLMProviderConfig) GetAppName() string                      { return "" }
func (c stubLLMProviderConfig) GetBaseURL() string                      { return c.baseURL }
func (c stubLLMProviderConfig) GetModel() string                        { return c.model }
func (c stubLLMProviderConfig) GetEmbeddingModel() string               { return "" }
func (c stubLLMProviderConfig) GetTemperature() float64                 { return 0 }
func (c stubLLMProviderConfig) GetTopP() float64                        { return 0 }
func (c stubLLMProviderConfig) GetTopK() int                            { return 0 }
func (c stubLLMProviderConfig) GetRepeatPenalty() float64               { return 0 }
func (c stubLLMProviderConfig) GetNumCtx() int                          { return 0 }
func (c stubLLMProviderConfig) GetNumPredict() int                      { return 0 }
func (c stubLLMProviderConfig) GetMaxTokens() int                       { return 0 }
func (c stubLLMProviderConfig) GetSystemPromptPath() string             { return "" }
func (c stubLLMProviderConfig) GetToolPromptPath() string               { return "" }
func (c stubLLMProviderConfig) GetToolRouterPromptPath() string         { return "" }
func (c stubLLMProviderConfig) GetDocumentIdentifierPromptPath() string { return "" }
func (c stubLLMProviderConfig) GetSchemaTemplatePath() string           { return "" }
func (c stubLLMProviderConfig) GetUserPromptPrefix() string             { return "" }
func (c stubLLMProviderConfig) GetNativeToolCaller() bool               { return false }
func (c stubLLMProviderConfig) GetCapabilities() []port.LLMCapability {
	return c.capabilities
}

type stubConfigProvider struct {
	providers map[string]port.LLMProviderConfig
}

func (c stubConfigProvider) GetLLMProvider(name string) port.LLMProviderConfig {
	return c.providers[name]
}
func (c stubConfigProvider) GetLLMRouting() port.LLMRoutingConfigProvider { return nil }
func (c stubConfigProvider) GetServer() port.ServerConfigProvider         { return nil }
func (c stubConfigProvider) GetCache() port.CacheConfigProvider           { return nil }
func (c stubConfigProvider) GetRAG() port.RAGConfigProvider               { return nil }
func (c stubConfigProvider) GetMCP() port.MCPConfigProvider               { return nil }
func (c stubConfigProvider) GetContext() port.ContextConfigProvider       { return nil }
func (c stubConfigProvider) GetTelemetry() port.TelemetryConfigProvider   { return nil }
func (c stubConfigProvider) GetTools() port.ToolsConfigProvider           { return nil }
func (c stubConfigProvider) GetApproval() port.ApprovalConfigProvider     { return nil }
func (c stubConfigProvider) GetLogLevel() string                          { return "" }
func (c stubConfigProvider) GetEnv() string                               { return "" }

func TestResolveDefaultProvider(t *testing.T) {
	if got := resolveDefaultProvider(nil); got != "ollama" {
		t.Fatalf("resolveDefaultProvider(nil) = %q, want %q", got, "ollama")
	}

	if got := resolveDefaultProvider([]string{" OpenAI "}); got != "openai" {
		t.Fatalf("resolveDefaultProvider() = %q, want %q", got, "openai")
	}
}

func TestDefaultModelForProvider(t *testing.T) {
	ollamaCfg := stubLLMProviderConfig{model: "llama3"}
	openAICfg := stubLLMProviderConfig{model: "gpt-4o-mini"}
	openRouterCfg := stubLLMProviderConfig{model: "openrouter/model"}

	if got := defaultModelForProvider("openai", ollamaCfg, openAICfg, openRouterCfg); got != "gpt-4o-mini" {
		t.Fatalf("defaultModelForProvider(openai) = %q, want %q", got, "gpt-4o-mini")
	}
	if got := defaultModelForProvider("openrouter", ollamaCfg, openAICfg, openRouterCfg); got != "openrouter/model" {
		t.Fatalf("defaultModelForProvider(openrouter) = %q, want %q", got, "openrouter/model")
	}
	if got := defaultModelForProvider("ollama", ollamaCfg, openAICfg, openRouterCfg); got != "llama3" {
		t.Fatalf("defaultModelForProvider(ollama) = %q, want %q", got, "llama3")
	}
}

func TestBuildProviderCapabilities(t *testing.T) {
	cfg := stubConfigProvider{
		providers: map[string]port.LLMProviderConfig{
			"ollama": stubLLMProviderConfig{},
			"openai": stubLLMProviderConfig{
				capabilities: []port.LLMCapability{
					port.LLMCapabilityText,
					port.LLMCapabilityImage,
				},
			},
		},
	}

	got := buildProviderCapabilities(cfg, []string{"ollama", "openai", "openrouter"})
	want := map[string][]string{
		"openai": {"text", "image"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("buildProviderCapabilities() = %#v, want %#v", got, want)
	}
}

func TestHealthPayloadJSONTags(t *testing.T) {
	payload := healthPayload{
		Status:    healthStatusOK,
		Model:     "gpt-4o-mini",
		OllamaURL: "http://localhost:11434",
		Models: healthModelsPayload{
			Ollama:     "llama3",
			OpenAI:     "gpt-4o-mini",
			OpenRouter: "openrouter/model",
		},
		LLMRouting: healthLLMRoutingPayload{
			Default:         "openai",
			DefaultEmbedder: "openai",
			Priority:        []string{"openai", "ollama"},
			Capabilities: map[string][]string{
				"openai": {"text", "image"},
			},
			PinningSession: true,
			LoadBalancing: healthLoadBalancingPayload{
				Enabled:  true,
				Mode:     "timeout",
				Timeout:  (5 * time.Second).String(),
				Sessions: 2,
			},
		},
		UptimeSeconds: 42,
		CacheStats: healthCacheStatsPayload{
			Response:  cache.CacheStats{Hits: 1, Misses: 2, Size: 3, HitRate: 0.5},
			Embedding: cache.CacheStats{Hits: 4, Misses: 5, Size: 6, HitRate: 0.4},
		},
		RAGChunksLoaded: 7,
		MCPEnabled:      true,
	}

	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("Marshal() error: %v", err)
	}

	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("Unmarshal() error: %v", err)
	}

	for _, field := range []string{
		"status",
		"model",
		"ollama_url",
		"models",
		"llm_routing",
		"uptime_seconds",
		"cache_stats",
		"rag_chunks_loaded",
		"mcp_enabled",
	} {
		if _, ok := parsed[field]; !ok {
			t.Fatalf("expected JSON field %q in payload: %s", field, string(raw))
		}
	}
}
