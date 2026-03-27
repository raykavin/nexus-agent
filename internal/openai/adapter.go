package openai

import (
	"context"

	"github.com/raykavin/nexus/internal/models"
	"github.com/raykavin/nexus/internal/port"
	"github.com/raykavin/nexus/internal/shared"
	"github.com/raykavin/nexus/internal/shared/openaicompat"
	"github.com/tmc/langchaingo/llms"
)

const (
	name           = "openai"
	defaultBaseURL = "https://api.openai.com/v1"
)

// Adapter implements the OpenAI communication boundary.
type Adapter struct{}

func New() *Adapter { return &Adapter{} }

func (a *Adapter) Name() string { return name }

func (a *Adapter) GetCapabilities(cfg port.LLMProviderConfig) []port.LLMCapability {
	if cfg == nil {
		return []port.LLMCapability{port.LLMCapabilityText}
	}
	return cfg.GetCapabilities()
}

func (a *Adapter) NewLLM(cfg port.LLMProviderConfig) (llms.Model, error) {
	model, err := openaicompat.NewLLM(name, cfg, defaultBaseURL, nil)
	if err != nil {
		return nil, err
	}
	return shared.WrapRoleAliasModel(model), nil
}

func (a *Adapter) CallOptions(cfg port.LLMProviderConfig) []llms.CallOption {
	return openaicompat.CallOptions(cfg)
}

func (a *Adapter) TranscribeAudio(
	ctx context.Context,
	cfg port.LLMProviderConfig,
	media models.MessageMedia,
) (string, error) {
	return openaicompat.TranscribeAudio(ctx, name, cfg, media, defaultBaseURL, nil)
}

func (a *Adapter) DefaultSchemaTemplate() string {
	return `{
  "generated_at": "{{ .GeneratedAt }}",
  "provider": "{{ .Provider }}",
  "model": "{{ .Model }}",
  "stage": "{{ .Stage }}",
  "stream": {{ .Stream }},
  "request": {
    "endpoint": "/chat/completions",
    "model": "{{ .Options.Model }}",
    "temperature": {{ .Options.Temperature }},
    "max_tokens": {{ .Options.MaxTokens }}
  },
  "messages": []
}
`
}
