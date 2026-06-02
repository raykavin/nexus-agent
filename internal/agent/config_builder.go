package agent

import "github.com/raykavin/nexus/internal/port"

// LLMProviderConfig stores provider-specific runtime options.
type LLMProviderConfig struct {
	Model                        string
	APIKey                       string
	SiteURL                      string
	AppName                      string
	BaseURL                      string
	SystemPromptPath             string
	ToolPromptPath               string
	ToolRouterPromptPath         string
	DocumentIdentifierPromptPath string
	SchemaTemplatePath           string
	UserPromptPrefix             string
	NativeToolCaller             bool
	EmbeddingModel               string
	NumCtx                       int
	NumPredict                   int
	Temperature                  float64
	TopK                         int
	TopP                         float64
	RepeatPenalty                float64
	MaxTokens                    int
}

var _ port.LLMProviderConfig = (*LLMProviderConfig)(nil)

func (c *LLMProviderConfig) GetName() string {
	if c == nil {
		return ""
	}
	return ""
}

func (c *LLMProviderConfig) GetAPIKey() string {
	if c == nil {
		return ""
	}
	return c.APIKey
}

func (c *LLMProviderConfig) GetSiteURL() string {
	if c == nil {
		return ""
	}
	return c.SiteURL
}

func (c *LLMProviderConfig) GetAppName() string {
	if c == nil {
		return ""
	}
	return c.AppName
}

func (c *LLMProviderConfig) GetBaseURL() string {
	if c == nil {
		return ""
	}
	return c.BaseURL
}

func (c *LLMProviderConfig) GetModel() string {
	if c == nil {
		return ""
	}
	return c.Model
}

func (c *LLMProviderConfig) GetEmbeddingModel() string {
	if c == nil {
		return ""
	}
	return c.EmbeddingModel
}

func (c *LLMProviderConfig) GetTemperature() float64 {
	if c == nil {
		return 0
	}
	return c.Temperature
}

func (c *LLMProviderConfig) GetTopP() float64 {
	if c == nil {
		return 0
	}
	return c.TopP
}

func (c *LLMProviderConfig) GetTopK() int {
	if c == nil {
		return 0
	}
	return c.TopK
}

func (c *LLMProviderConfig) GetRepeatPenalty() float64 {
	if c == nil {
		return 0
	}
	return c.RepeatPenalty
}

func (c *LLMProviderConfig) GetNumCtx() int {
	if c == nil {
		return 0
	}
	return c.NumCtx
}

func (c *LLMProviderConfig) GetNumPredict() int {
	if c == nil {
		return 0
	}
	return c.NumPredict
}

func (c *LLMProviderConfig) GetMaxTokens() int {
	if c == nil {
		return 0
	}
	return c.MaxTokens
}

func (c *LLMProviderConfig) GetSystemPromptPath() string {
	if c == nil {
		return ""
	}
	return c.SystemPromptPath
}

func (c *LLMProviderConfig) GetToolPromptPath() string {
	if c == nil {
		return ""
	}
	return c.ToolPromptPath
}

func (c *LLMProviderConfig) GetToolRouterPromptPath() string {
	if c == nil {
		return ""
	}
	return c.ToolRouterPromptPath
}

func (c *LLMProviderConfig) GetDocumentIdentifierPromptPath() string {
	if c == nil {
		return ""
	}
	return c.DocumentIdentifierPromptPath
}

func (c *LLMProviderConfig) GetSchemaTemplatePath() string {
	if c == nil {
		return ""
	}
	return c.SchemaTemplatePath
}

func (c *LLMProviderConfig) GetUserPromptPrefix() string {
	if c == nil {
		return ""
	}
	return c.UserPromptPrefix
}

func (c *LLMProviderConfig) GetNativeToolCaller() bool {
	if c == nil {
		return false
	}
	return c.NativeToolCaller
}

func (c *LLMProviderConfig) GetCapabilities() []port.LLMCapability {
	return nil
}

func cloneProviderConfig(cfg *LLMProviderConfig) *LLMProviderConfig {
	if cfg == nil {
		return nil
	}
	copy := *cfg
	return &copy
}

func cloneProviderConfigMap(input map[LLMProvider]*LLMProviderConfig) map[LLMProvider]*LLMProviderConfig {
	if len(input) == 0 {
		return nil
	}

	out := make(map[LLMProvider]*LLMProviderConfig, len(input))
	for provider, cfg := range input {
		if !provider.IsValid() || cfg == nil {
			continue
		}
		out[provider] = cloneProviderConfig(cfg)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// ProviderConfig returns the provider-specific config when present.
func (c Config) ProviderConfig(provider LLMProvider) *LLMProviderConfig {
	if !provider.IsValid() || len(c.LLMProviders) == 0 {
		return nil
	}
	return c.LLMProviders[provider]
}

// ConfigBuilder incrementally builds an Agent Config.
type ConfigBuilder struct {
	cfg Config
}

// NewConfigBuilder returns a builder with initialized provider map.
func NewConfigBuilder() *ConfigBuilder {
	return &ConfigBuilder{
		cfg: Config{LLMProviders: map[LLMProvider]*LLMProviderConfig{}},
	}
}

// WithBaseConfig sets the base config and clones provider entries.
func (b *ConfigBuilder) WithBaseConfig(cfg Config) *ConfigBuilder {
	if b == nil {
		return nil
	}

	b.cfg = cfg
	b.cfg.LLMProviders = cloneProviderConfigMap(cfg.LLMProviders)
	if b.cfg.LLMProviders == nil {
		b.cfg.LLMProviders = map[LLMProvider]*LLMProviderConfig{}
	}
	return b
}

// AddLLMProvider appends or overrides a provider config entry.
func (b *ConfigBuilder) AddLLMProvider(provider LLMProvider, cfg *LLMProviderConfig) *ConfigBuilder {
	if b == nil || !provider.IsValid() || cfg == nil {
		return b
	}

	if b.cfg.LLMProviders == nil {
		b.cfg.LLMProviders = map[LLMProvider]*LLMProviderConfig{}
	}
	b.cfg.LLMProviders[provider] = cloneProviderConfig(cfg)
	return b
}

// Build returns an immutable copy of the assembled config.
func (b *ConfigBuilder) Build() Config {
	if b == nil {
		return Config{}
	}

	cfg := b.cfg
	cfg.LLMProviders = cloneProviderConfigMap(b.cfg.LLMProviders)
	return cfg
}
