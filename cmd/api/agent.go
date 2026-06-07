package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	mcpserver "github.com/raykavin/gomcp/server"
	"github.com/raykavin/gorag/cache"
	"github.com/raykavin/gorag/engine"
	"github.com/raykavin/nexus/internal/agent"
	"github.com/raykavin/nexus/internal/knowledge"
	ollamaadapter "github.com/raykavin/nexus/internal/ollama"
	openaiadapter "github.com/raykavin/nexus/internal/openai"
	openrouteradapter "github.com/raykavin/nexus/internal/openrouter"
	"github.com/raykavin/nexus/internal/port"
	"github.com/raykavin/nexus/internal/tools"
	"github.com/tmc/langchaingo/embeddings"
	"github.com/tmc/langchaingo/vectorstores"
)

// Agent construction

func buildAgent(
	ctx context.Context,
	cfg port.ConfigProvider,
	adapters []port.ChatModelProviderAdapter,
	log port.Logger,
) (*agent.Agent, *mcpserver.MCPServer, *engine.RAGEngine, error) {
	ragCfg := cfg.GetRAG()
	ragEnabled := ragCfg.IsEnabled()

	respCache, embCache := buildCaches(cfg.GetCache(), ragEnabled)

	var (
		ragEngine     *engine.RAGEngine
		ragStore      vectorstores.VectorStore
		ragVectorSize int
		ragEmbedder   embeddings.Embedder
	)
	if ragEnabled {
		embedderProvider := resolvedDefaultEmbedderProvider(cfg, adapters)
		if embedderProvider == "" {
			return nil, nil, nil, errors.New("default embedder provider is not configured")
		}

		embedderCfg := cfg.GetLLMProvider(embedderProvider)
		if embedderCfg == nil {
			return nil, nil, nil, fmt.Errorf("embedder provider config not found: %s", embedderProvider)
		}
		if !hasCapability(embedderCfg.GetCapabilities(), port.LLMCapabilityEmbedder) {
			return nil, nil, nil, fmt.Errorf("provider %s does not declare embedder capability", embedderProvider)
		}

		embedderAdapter := findEmbeddingProviderAdapter(adapters, embedderProvider)
		if embedderAdapter == nil {
			return nil, nil, nil, fmt.Errorf("embedding adapter not found for provider: %s", embedderProvider)
		}

		rawEmbedder, err := buildEmbedder(embedderAdapter, embedderCfg)
		if err != nil {
			return nil, nil, nil, err
		}

		cachedEmbedder, err := engine.NewCacheEmbedder(rawEmbedder, embCache)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("failed to initialize embedding cache: %w", err)
		}
		ragEmbedder = cachedEmbedder

		startupCtx, cancel := context.WithTimeout(ctx, startupTimeout)
		defer cancel()

		var ragErr error
		ragEngine, ragStore, ragVectorSize, ragErr = buildRAGEngine(startupCtx, ragCfg, cachedEmbedder, embCache, log)
		if ragErr != nil {
			return nil, nil, nil, ragErr
		}
	}

	definitions, cacheTTL, err := tools.LoadDefinitions(ctx, cfg.GetTools(), log)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("failed to load toolpacks: %w", err)
	}

	toolDefs := toAgentToolDefs(definitions)
	mcpSrv, err := buildMCPServer(toolDefs)
	if err != nil {
		return nil, nil, nil, err
	}

	a, err := agent.NewAgent(
		ragEngine,
		respCache,
		toolDefs,
		cacheTTL,
		adapters,
		buildAgentConfig(cfg),
		log,
	)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("failed to initialize agent: %w", err)
	}

	if ragEnabled && ragStore != nil {
		ingestor, ingestErr := knowledge.NewKnowledgeIngestor(ragStore, ragEmbedder, ragVectorSize)
		if ingestErr != nil {
			return nil, nil, nil, fmt.Errorf("failed to initialize knowledge ingestor: %w", ingestErr)
		}
		a.SetKnowledgeIngestor(ingestor)
		a.SetRAGStore(ragStore, ragCfg.GetTopK(), ragCfg.GetMinScore(), ragCfg.GetForceAlways())
	}

	return a, mcpSrv, ragEngine, nil
}

func registeredLLMAdapters() []port.ChatModelProviderAdapter {
	return []port.ChatModelProviderAdapter{
		ollamaadapter.New(),
		openaiadapter.New(),
		openrouteradapter.New(),
	}
}

// Adapter lookup

func findProviderAdapter(
	adapters []port.ChatModelProviderAdapter,
	name string,
) port.ChatModelProviderAdapter {
	normalized := strings.ToLower(strings.TrimSpace(name))
	if normalized == "" {
		return nil
	}
	for _, adapter := range adapters {
		if adapter != nil && strings.ToLower(strings.TrimSpace(adapter.Name())) == normalized {
			return adapter
		}
	}
	return nil
}

func findEmbeddingProviderAdapter(
	adapters []port.ChatModelProviderAdapter,
	name string,
) port.EmbeddingProviderAdapter {
	adapter := findProviderAdapter(adapters, name)
	if adapter == nil {
		return nil
	}
	embedder, _ := adapter.(port.EmbeddingProviderAdapter)
	return embedder
}

func buildEmbedder(
	adapter port.EmbeddingProviderAdapter,
	providerCfg port.LLMProviderConfig,
) (embeddings.Embedder, error) {
	embedder, err := adapter.NewEmbedder(providerCfg)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize embedding model: %w", err)
	}
	return embedder, nil
}

// Cache constructio

func buildCaches(
	cacheCfg port.CacheConfigProvider,
	ragEnabled bool,
) (*cache.ResponseCache, *cache.Embedding) {
	respCache := cache.NewResponseCache(
		cacheCfg.GetResponseTTLInterval(),
		cacheCfg.GetResponseCleanupInterval(),
		cacheCfg.GetMaxResponse(),
	)
	if !ragEnabled {
		return respCache, nil
	}
	embCache := cache.NewEmbedding(
		cacheCfg.GetEmbeddingTTLInterval(),
		cacheCfg.GetEmbeddingCleanupInterval(),
	)
	return respCache, embCache
}

// Agent confi

func buildAgentConfig(cfg port.ConfigProvider) agent.Config {
	llmRoutingCfg := cfg.GetLLMRouting()
	lbCfg := llmRoutingCfg.GetLoadBalancing()
	contextCfg := cfg.GetContext()
	serverCfg := cfg.GetServer()
	ragCfg := cfg.GetRAG()
	providerPriority := resolvedRoutingProviders(cfg)

	approvalCfg := cfg.GetApproval()
	// Configure the global approval store with the application timeout before
	// building providers, so all ToolCallers pick up the right timeout.
	if approvalCfg.IsEnabled() {
		agent.ConfigureDefaultApprovalStore(approvalCfg.GetTimeout())
	}

	builder := agent.
		NewConfigBuilder().
		WithBaseConfig(agent.Config{
			LLMRoutingPriority:              providerPriority,
			LLMRoutingMode:                  lbCfg.GetMode(),
			LLMRoutingEnabled:               lbCfg.IsEnabled(),
			LLMRoutingLoadBalancingTimeout:  lbCfg.GetTimeout(),
			RAGEnabled:                      ragCfg.IsEnabled(),
			LLMRoutingLoadBalancingSessions: lbCfg.GetSessions(),
			MaxToolIter:                     contextCfg.GetMaxToolIter(),
			RequestTimeout:                  serverCfg.GetRequestTimeout(),
			LLMRoutingPinningSession:        llmRoutingCfg.IsPinningSession(),
			MaxHistoryTurns:                 contextCfg.GetMaxHistoryTurns(),
			MaxTokens:                       contextCfg.GetMaxContextTokens(),
			LLMRoutingProviderCapabilities:  buildRoutingCapabilitiesMap(cfg, registeredLLMAdapters()),
			ApprovalEnabled:                 approvalCfg.IsEnabled(),
		})

	for _, provider := range configuredLLMProviders(cfg) {
		providerCfg := cfg.GetLLMProvider(string(provider))
		if providerCfg == nil {
			continue
		}
		builder.AddLLMProvider(provider, &agent.LLMProviderConfig{
			Model:                providerCfg.GetModel(),
			APIKey:               providerCfg.GetAPIKey(),
			SiteURL:              providerCfg.GetSiteURL(),
			AppName:              providerCfg.GetAppName(),
			BaseURL:              providerCfg.GetBaseURL(),
			SystemPromptPath:     providerCfg.GetSystemPromptPath(),
			ToolPromptPath:       providerCfg.GetToolPromptPath(),
			ToolRouterPromptPath: providerCfg.GetToolRouterPromptPath(),
			SchemaTemplatePath:   providerCfg.GetSchemaTemplatePath(),
			UserPromptPrefix:     providerCfg.GetUserPromptPrefix(),
			NativeToolCaller:     providerCfg.GetNativeToolCaller(),
			EmbeddingModel:       providerCfg.GetEmbeddingModel(),
			NumCtx:               providerCfg.GetNumCtx(),
			NumPredict:           providerCfg.GetNumPredict(),
			Temperature:          providerCfg.GetTemperature(),
			TopK:                 providerCfg.GetTopK(),
			TopP:                 providerCfg.GetTopP(),
			RepeatPenalty:        providerCfg.GetRepeatPenalty(),
			MaxTokens:            providerCfg.GetMaxTokens(),
		})
	}

	return builder.Build()
}

func configuredLLMProviders(cfg port.ConfigProvider) []port.LLMProvider {
	allProviders := port.AllLLMProviders()
	out := make([]port.LLMProvider, 0, len(allProviders))
	for _, provider := range allProviders {
		if cfg.GetLLMProvider(string(provider)) != nil {
			out = append(out, provider)
		}
	}
	return out
}

func providerNames(providers []port.LLMProvider) []string {
	if len(providers) == 0 {
		return nil
	}
	out := make([]string, 0, len(providers))
	for _, p := range providers {
		out = append(out, string(p))
	}
	return out
}

func resolvedRoutingProviders(cfg port.ConfigProvider) []string {
	if providers := cfg.GetLLMRouting().GetPriority(); len(providers) > 0 {
		return append([]string(nil), providers...)
	}
	if configured := providerNames(configuredLLMProviders(cfg)); len(configured) > 0 {
		return configured
	}
	return []string{string(port.LLMProviderOllama)}
}

// Routing capabilities

func buildRoutingCapabilitiesMap(cfg port.ConfigProvider, adapters []port.ChatModelProviderAdapter) map[string][]port.LLMCapability {
	providers := resolvedRoutingProviders(cfg)
	if len(providers) == 0 {
		return nil
	}

	out := make(map[string][]port.LLMCapability, len(providers))
	for _, provider := range providers {
		if caps := providerCapabilitiesFor(cfg, adapters, provider); len(caps) > 0 {
			out[provider] = caps
		}
	}
	return out
}

func providerCapabilitiesFor(
	cfg port.ConfigProvider,
	adapters []port.ChatModelProviderAdapter,
	provider string,
) []port.LLMCapability {
	providerCfg := cfg.GetLLMProvider(provider)
	if providerCfg == nil {
		return nil
	}
	adapter := findProviderAdapter(adapters, provider)
	if adapter == nil {
		return nil
	}
	return append([]port.LLMCapability(nil), adapter.GetCapabilities(providerCfg)...)
}

func capabilityNames(caps []port.LLMCapability) []string {
	if len(caps) == 0 {
		return nil
	}
	out := make([]string, 0, len(caps))
	for _, c := range caps {
		out = append(out, string(c))
	}
	return out
}

func hasCapability(caps []port.LLMCapability, required port.LLMCapability) bool {
	for _, c := range caps {
		if c == required {
			return true
		}
	}
	return false
}

// System prompt management
func ensureProviderSystemPrompts(cfg port.ConfigProvider, adapters []port.ChatModelProviderAdapter) error {
	for _, provider := range resolvedRoutingProviders(cfg) {
		adapter := findProviderAdapter(adapters, provider)
		if adapter == nil {
			return fmt.Errorf("provider adapter not found for %s", provider)
		}

		path := providerConfigField(cfg, provider, port.LLMProviderConfig.GetSystemPromptPath)
		if strings.TrimSpace(path) == "" {
			return fmt.Errorf("system prompt path cannot be empty for provider %s", provider)
		}
		if err := ensureSystemPrompt(path); err != nil {
			return fmt.Errorf("provider %s: %w", provider, err)
		}

		if schemaPath := strings.TrimSpace(providerConfigField(
			cfg,
			provider,
			port.LLMProviderConfig.GetSchemaTemplatePath,
		)); schemaPath != "" {
			if err := ensureSchemaTemplate(adapter, schemaPath); err != nil {
				return fmt.Errorf("provider %s schema template: %w", provider, err)
			}
		}
	}
	return nil
}

// providerConfigField retrieves a string field from a provider's config, returning ""
// when the provider config is not found.
func providerConfigField(
	cfg port.ConfigProvider,
	provider string,
	field func(port.LLMProviderConfig) string,
) string {
	providerCfg := cfg.GetLLMProvider(provider)
	if providerCfg == nil {
		return ""
	}
	return field(providerCfg)
}

func ensureSystemPrompt(path string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return errors.New("system prompt path cannot be empty")
	}
	if _, err := os.Stat(path); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	return os.WriteFile(path, []byte("You are a helpful assistant."), 0o644)
}

func ensureSchemaTemplate(adapter port.ChatModelProviderAdapter, path string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return errors.New("schema template path cannot be empty")
	}
	if adapter == nil {
		return errors.New("provider adapter cannot be nil")
	}
	if _, err := os.Stat(path); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	return os.WriteFile(path, []byte(adapter.DefaultSchemaTemplate()), 0o644)
}

func defaultSchemaTemplateForProvider(
	provider string,
	adapters []port.ChatModelProviderAdapter,
) string {
	adapter := findProviderAdapter(adapters, provider)
	if adapter == nil {
		return ""
	}
	return adapter.DefaultSchemaTemplate()
}

// Embedder resolution

func resolvedDefaultEmbedderProvider(
	cfg port.ConfigProvider,
	adapters []port.ChatModelProviderAdapter,
) string {
	if provider := strings.TrimSpace(cfg.GetLLMRouting().GetDefaultEmbedder()); provider != "" {
		return provider
	}
	for _, provider := range resolvedRoutingProviders(cfg) {
		if caps := providerCapabilitiesFor(cfg, adapters, provider); hasCapability(caps, port.LLMCapabilityEmbedder) {
			return provider
		}
	}
	return ""
}
