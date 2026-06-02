package config

import "github.com/raykavin/nexus/internal/port"

type llmProviderConfig struct {
	Name                     string   `mapstructure:"-"`
	APIKey                   string   `mapstructure:"api_key"`
	SiteURL                  string   `mapstructure:"site_url"`
	AppName                  string   `mapstructure:"app_name"`
	BaseURL                  string   `mapstructure:"base_url"`
	SystemPrompt             string   `mapstructure:"system_prompt"`
	ToolPrompt               string   `mapstructure:"tool_prompt"`
	ToolRouterPrompt         string   `mapstructure:"tool_router_prompt"`
	DocumentIdentifierPrompt string   `mapstructure:"document_identifier_prompt"`
	SchemaTemplate           string   `mapstructure:"schema_template"`
	UserPromptPrefix         string   `mapstructure:"user_prompt_prefix"`
	NativeToolCaller         bool     `mapstructure:"native_tool_caller"`
	Model                    string   `mapstructure:"model"`
	EmbeddingModel           string   `mapstructure:"embedding_model"`
	NumCtx                   int      `mapstructure:"num_ctx"`
	NumPredict               int      `mapstructure:"num_predict"`
	Temperature              float64  `mapstructure:"temperature"`
	TopK                     int      `mapstructure:"top_k"`
	TopP                     float64  `mapstructure:"top_p"`
	RepeatPenalty            float64  `mapstructure:"repeat_penalty"`
	MaxTokens                int      `mapstructure:"max_tokens"`
	Capabilities             []string `mapstructure:"capabilities"`
}

var _ port.LLMProviderConfig = llmProviderConfig{}

func (c llmProviderConfig) GetName() string { return c.Name }

func (c llmProviderConfig) GetAPIKey() string { return c.APIKey }

func (c llmProviderConfig) GetSiteURL() string { return c.SiteURL }

func (c llmProviderConfig) GetAppName() string { return c.AppName }

func (c llmProviderConfig) GetBaseURL() string { return c.BaseURL }

func (c llmProviderConfig) GetModel() string { return c.Model }

func (c llmProviderConfig) GetEmbeddingModel() string { return c.EmbeddingModel }

func (c llmProviderConfig) GetTemperature() float64 { return c.Temperature }

func (c llmProviderConfig) GetTopP() float64 { return c.TopP }

func (c llmProviderConfig) GetTopK() int { return c.TopK }

func (c llmProviderConfig) GetRepeatPenalty() float64 { return c.RepeatPenalty }

func (c llmProviderConfig) GetNumCtx() int { return c.NumCtx }

func (c llmProviderConfig) GetNumPredict() int { return c.NumPredict }

func (c llmProviderConfig) GetMaxTokens() int { return c.MaxTokens }

func (c llmProviderConfig) GetSystemPromptPath() string     { return c.SystemPrompt }
func (c llmProviderConfig) GetToolPromptPath() string       { return c.ToolPrompt }
func (c llmProviderConfig) GetToolRouterPromptPath() string { return c.ToolRouterPrompt }
func (c llmProviderConfig) GetDocumentIdentifierPromptPath() string {
	return c.DocumentIdentifierPrompt
}

func (c llmProviderConfig) GetSchemaTemplatePath() string { return c.SchemaTemplate }

func (c llmProviderConfig) GetUserPromptPrefix() string { return c.UserPromptPrefix }

func (c llmProviderConfig) GetNativeToolCaller() bool { return c.NativeToolCaller }

func (c llmProviderConfig) GetCapabilities() []port.LLMCapability {
	if len(c.Capabilities) == 0 {
		return []port.LLMCapability{port.LLMCapabilityText}
	}

	out := make([]port.LLMCapability, 0, len(c.Capabilities))
	seen := make(map[port.LLMCapability]struct{}, len(c.Capabilities))
	for _, raw := range c.Capabilities {
		capability, ok := port.NormalizeLLMCapability(raw)
		if !ok {
			continue
		}
		if _, exists := seen[capability]; exists {
			continue
		}
		seen[capability] = struct{}{}
		out = append(out, capability)
	}
	if len(out) == 0 {
		return []port.LLMCapability{port.LLMCapabilityText}
	}
	return out
}
