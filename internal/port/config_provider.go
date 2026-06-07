package port

import "time"

// ConfigProvider centralizes all parameters of the application.
type ConfigProvider interface {
	// GetLLMProvider returns provider configuration by name.
	// Returns nil when the provider does not exist.
	GetLLMProvider(name string) LLMProviderConfig
	// GetLLMRouting returns provider routing and balancing configuration.
	GetLLMRouting() LLMRoutingConfigProvider
	// GetServer returns HTTP server configuration.
	GetServer() ServerConfigProvider
	// GetCache returns cache configuration.
	GetCache() CacheConfigProvider
	// GetRAG returns retrieval-augmented generation configuration.
	GetRAG() RAGConfigProvider
	// GetMCP returns MCP server integration configuration.
	GetMCP() MCPConfigProvider
	// GetContext returns conversation context limits and behavior configuration.
	GetContext() ContextConfigProvider
	// GetTelemetry returns telemetry configuration.
	GetTelemetry() TelemetryConfigProvider
	// GetTools returns external toolpack loading configuration.
	GetTools() ToolsConfigProvider
	// GetApproval returns human-in-the-loop approval configuration.
	GetApproval() ApprovalConfigProvider
	// GetLogLevel returns the application log level.
	GetLogLevel() string
	// GetEnv returns the current environment name (for example, dev or prod).
	GetEnv() string
}

// ToolsConfigProvider exposes settings for loading manifest-based external tools.
type ToolsConfigProvider interface {
	// GetToolpacksDir returns the filesystem path that contains toolpack manifests.
	GetToolpacksDir() string
}

// ApprovalConfigProvider exposes human-in-the-loop approval settings.
type ApprovalConfigProvider interface {
	// IsEnabled indicates whether the approval gate is active.
	// When false, tools with requires_approval=true execute without waiting,
	// and the approval endpoints are not registered on the HTTP server.
	IsEnabled() bool
	// GetTimeout returns the maximum time to wait for a human decision before
	// auto-rejecting a pending approval.
	GetTimeout() time.Duration
}

// OllamaProviderConfig exposes Ollama-specific generation parameters.
// Consumers that only need these fields can depend on this narrower interface
// instead of the full LLMProviderConfig.
type OllamaProviderConfig interface {
	// GetNumCtx returns the context window size in tokens.
	GetNumCtx() int
	// GetNumPredict returns the maximum number of tokens to generate.
	GetNumPredict() int
}

// OpenRouterProviderConfig exposes the attribution headers required by OpenRouter.
// Consumers that only need site attribution can depend on this narrower interface.
type OpenRouterProviderConfig interface {
	// GetSiteURL returns the site URL sent in the HTTP-Referer header.
	GetSiteURL() string
	// GetAppName returns the application name sent in the X-Title header.
	GetAppName() string
}

// EmbeddingProviderConfig exposes settings used exclusively when building an
// embedding model. Consumers that only perform embedding can depend on this
// narrower interface instead of the full LLMProviderConfig.
type EmbeddingProviderConfig interface {
	// GetEmbeddingModel returns the embedding model name.
	GetEmbeddingModel() string
	// GetBaseURL returns the provider base URL.
	GetBaseURL() string
}

// LLMProviderConfig exposes common configuration values for any LLM provider.
type LLMProviderConfig interface {
	// GetName returns the normalized provider name (for example: openai, ollama).
	GetName() string
	// GetAPIKey returns the provider API key when applicable.
	GetAPIKey() string
	// GetSiteURL returns the provider site URL when applicable.
	// Used by providers that require attribution headers.
	GetSiteURL() string
	// GetAppName returns the provider application name when applicable.
	// Used by providers that require attribution headers.
	GetAppName() string
	// GetBaseURL returns the provider base URL.
	GetBaseURL() string
	// GetModel returns the chat/completion model name.
	GetModel() string
	// GetEmbeddingModel returns the embedding model name when applicable.
	GetEmbeddingModel() string
	// GetTemperature returns the sampling temperature.
	GetTemperature() float64
	// GetTopP returns the nucleus sampling probability threshold.
	GetTopP() float64
	// GetTopK returns the top-k token sampling limit.
	GetTopK() int
	// GetRepeatPenalty returns the penalty applied to repeated tokens.
	GetRepeatPenalty() float64
	// GetNumCtx returns the context window size when applicable.
	GetNumCtx() int
	// GetNumPredict returns the maximum number of tokens to generate when applicable.
	GetNumPredict() int
	// GetMaxTokens returns the global output token cap.
	GetMaxTokens() int
	// GetSystemPromptPath returns the filesystem path to the system prompt.
	GetSystemPromptPath() string
	// GetToolPromptPath returns the filesystem path to the tool instruction prompt.
	// Optional: when empty, the built-in default is used.
	GetToolPromptPath() string
	// GetToolRouterPromptPath returns the filesystem path to the tool router prompt.
	// Optional: when empty, the built-in default is used.
	GetToolRouterPromptPath() string
	// GetDocumentIdentifierPromptPath returns the filesystem path to the document identifier prompt.
	// Optional: when empty, the document identifier step is skipped.
	GetDocumentIdentifierPromptPath() string
	// GetSchemaTemplatePath returns the filesystem path to the request schema template.
	GetSchemaTemplatePath() string
	// GetUserPromptPrefix returns the prefix to prepend to user prompts.
	GetUserPromptPrefix() string
	// GetNativeToolCaller indicates whether native tool calling is enabled for this provider.
	GetNativeToolCaller() bool
	// GetCapabilities returns the supported capability list for this provider.
	GetCapabilities() []LLMCapability
}

// LLMRoutingConfigProvider exposes provider selection and load balancing configuration.
type LLMRoutingConfigProvider interface {
	// GetPriority returns provider priority order (first item is the default provider).
	GetPriority() []string
	// GetDefaultEmbedder returns the provider used for embeddings when RAG is enabled.
	GetDefaultEmbedder() string
	// IsPinningSession indicates whether a session should stick to the last healthy provider.
	IsPinningSession() bool
	// GetLoadBalancing returns load balancing configuration.
	GetLoadBalancing() LLMRoutingLoadBalancingConfigProvider
}

// LLMRoutingLoadBalancingConfigProvider exposes load balancing behavior.
type LLMRoutingLoadBalancingConfigProvider interface {
	// IsEnabled indicates whether load balancing is enabled.
	IsEnabled() bool
	// GetMode returns the load balancing mode: both, timeout, or sessions.
	GetMode() string
	// GetTimeout returns the timeout used to trigger provider fallback.
	GetTimeout() time.Duration
	// GetSessions returns the active-session threshold used for overflow.
	GetSessions() int
}

// ServerConfigProvider exposes HTTP server configuration values.
type ServerConfigProvider interface {
	// GetPort returns the TCP port for the HTTP server.
	GetPort() uint16
	// GetReadTimeout returns the maximum duration for reading requests.
	GetReadTimeout() time.Duration
	// GetWriteTimeout returns the maximum duration for writing responses.
	GetWriteTimeout() time.Duration
	// GetIdleTimeout returns the maximum keep-alive idle duration.
	GetIdleTimeout() time.Duration
	// GetRequestTimeout returns the end-to-end timeout per request.
	GetRequestTimeout() time.Duration
	// GetAllowedOrigins returns the list of origins permitted by the CORS policy.
	// An empty slice or a slice containing "*" allows all origins.
	GetAllowedOrigins() []string
	// GetMaxBodyBytes returns the maximum allowed request body size in bytes.
	// Zero means no limit is enforced.
	GetMaxBodyBytes() int64
}

// CacheConfigProvider exposes cache sizing and lifecycle configuration values.
type CacheConfigProvider interface {
	// GetResponseTTLInterval returns the TTL duration for cached responses.
	GetResponseTTLInterval() time.Duration
	// GetResponseCleanupInterval returns the cleanup interval for response cache entries.
	GetResponseCleanupInterval() time.Duration
	// GetMaxResponse returns the maximum number of cached responses.
	GetMaxResponse() int
	// GetEmbeddingTTLInterval returns the TTL duration for cached embeddings.
	GetEmbeddingTTLInterval() time.Duration
	// GetEmbeddingCleanupInterval returns the cleanup interval for embedding cache entries.
	GetEmbeddingCleanupInterval() time.Duration
}

// RAGConfigProvider exposes retrieval-augmented generation and vector store settings.
type RAGConfigProvider interface {
	// IsEnabled indicates whether RAG should be used.
	IsEnabled() bool
	// GetRAGTopK returns the number of retrieved items to include.
	GetTopK() int
	// GetMinScore returns the minimum similarity score for retrieved items.
	GetMinScore() float32
	// GetKnowledgePath returns the path to the local knowledge source.
	GetKnowledgePath() string
	// GetRetrievalMode returns the retrieval strategy or mode.
	GetRetrievalMode() string
	// GetForceAlways indicates whether retrieval is always enforced.
	GetForceAlways() bool
	// GetEmbedWorkers returns the number of workers for embedding jobs.
	GetEmbedWorkers() int
	// GetReRankerURL returns the re-ranker service base URL.
	GetReRankerURL() string
	// GetReRankerPath returns the re-ranker endpoint path.
	GetReRankerPath() string
	// GetReRankerAPIKey returns the API key for the re-ranker service.
	GetReRankerAPIKey() string
	// GetReRankerModel returns the model used by the re-ranker.
	GetReRankerModel() string
	// GetReRankerCandidates returns the number of candidates sent to re-ranking.
	GetReRankerCandidates() int
	// GetReRankerTimeout returns the timeout for re-ranker requests.
	GetReRankerTimeout() time.Duration
	// GetQdrantURL returns the Qdrant service URL.
	GetQdrantURL() string
	// GetQdrantAPIKey returns the API key for Qdrant.
	GetQdrantAPIKey() string
	// GetQdrantCollection returns the target Qdrant collection name.
	GetQdrantCollection() string
	// IsQdrantReIndexOnBoot indicates whether reindexing runs at startup.
	IsQdrantReIndexOnBoot() bool
}

// ContextConfigProvider exposes limits for conversation context management.
type ContextConfigProvider interface {
	// GetMaxHistoryTurns returns the maximum number of prior turns to retain.
	GetMaxHistoryTurns() int
	// GetMaxContextTokens returns the maximum token budget for assembled context.
	GetMaxContextTokens() int
	// GetMaxToolIter returns the maximum number of tool-call iterations per request.
	GetMaxToolIter() int
}

// MCPConfigProvider exposes settings for the MCP server integration.
type MCPConfigProvider interface {
	// IsMCPServerEnabled indicates whether the MCP server is enabled.
	IsServerEnabled() bool
	// GetMCPServerAddr returns the bind/listen address for the MCP server.
	GetServerAddr() string
	// GetRequestTimeout returns the maximum duration for a single request.
	GetRequestTimeout() time.Duration
	// GetToken returns the Bearer token required to authenticate MCP requests.
	// An empty string disables token authentication.
	GetToken() string
}

// TelemetryConfigProvider exposes OpenTelemetry and metrics endpoint settings.
type TelemetryConfigProvider interface {
	// IsEnabled indicates whether telemetry should be initialized.
	IsEnabled() bool
	// IsOTLPEnabled indicates whether OTLP trace export is active.
	// When false, a no-op trace provider is used and no connection to the
	// OTLP collector is attempted. Prometheus metrics are unaffected.
	IsOTLPEnabled() bool
	// GetServiceName returns the telemetry service name.
	GetServiceName() string
	// GetServiceVersion returns the telemetry service version.
	GetServiceVersion() string
	// GetEnvironment returns the telemetry environment label.
	GetEnvironment() string
	// GetOTLPEndpoint returns the OTLP exporter endpoint.
	GetOTLPEndpoint() string
	// IsOTLPInsecure indicates whether OTLP should use insecure transport.
	IsOTLPInsecure() bool
	// GetMetricsHost returns the bind host for the Prometheus endpoint.
	GetMetricsHost() string
	// GetMetricsPort returns the bind port for the Prometheus endpoint.
	GetMetricsPort() int
	// GetMetricsPath returns the HTTP path for Prometheus metrics.
	GetMetricsPath() string
}
