package config

import "github.com/raykavin/nexus/internal/port"

type config struct {
	LLMProviders map[string]llmProviderConfig `mapstructure:"llm_providers"`
	LLMRouting   llmRoutingConfig             `mapstructure:"llm_routing"`
	Cache        cacheConfig                  `mapstructure:"cache"`
	Context      contextConfig                `mapstructure:"context"`
	MCP          mcpConfig                    `mapstructure:"mcp"`
	Tools        toolsConfig                  `mapstructure:"tools"`
	RAG          ragConfig                    `mapstructure:"rag"`
	Telemetry    telemetryConfig              `mapstructure:"telemetry"`
	Server       serverConfig                 `mapstructure:"server"`
	Approval     approvalConfig               `mapstructure:"approval"`
	Env          string                       `mapstructure:"env"`
	LogLevel     string                       `mapstructure:"log_level"`
}

var _ port.ConfigProvider = config{}

// GetCache implements [port.Config].
func (c config) GetCache() port.CacheConfigProvider { return &c.Cache }

// GetContext implements [port.Config].
func (c config) GetContext() port.ContextConfigProvider { return &c.Context }

// GetLLMRouting implements [port.Config].
func (c config) GetLLMRouting() port.LLMRoutingConfigProvider { return &c.LLMRouting }

// GetMCP implements [port.Config].
func (c config) GetMCP() port.MCPConfigProvider { return &c.MCP }

// GetTelemetry implements [port.Config].
func (c config) GetTelemetry() port.TelemetryConfigProvider { return &c.Telemetry }

// GetTools implements [port.Config].
func (c config) GetTools() port.ToolsConfigProvider { return &c.Tools }

// GetApproval implements [port.Config].
func (c config) GetApproval() port.ApprovalConfigProvider { return &c.Approval }

// GetLLMProvider implements [port.Config].
func (c config) GetLLMProvider(name string) port.LLMProviderConfig {
	normalized := normalize(name)
	if normalized == "" || len(c.LLMProviders) == 0 {
		return nil
	}

	for key, provider := range c.LLMProviders {
		if normalize(key) != normalized {
			continue
		}
		copy := provider
		copy.Name = normalized
		return copy
	}
	return nil
}

// GetRAG implements [port.Config].
func (c config) GetRAG() port.RAGConfigProvider { return &c.RAG }

// GetServer implements [port.Config].
func (c config) GetServer() port.ServerConfigProvider { return &c.Server }

// GetEnv implements [port.Config].
func (c config) GetEnv() string { return c.Env }

// GetLogLevel implements [port.Config].
func (c config) GetLogLevel() string { return c.LogLevel }
