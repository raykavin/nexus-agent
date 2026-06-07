package openrouter

import (
	"context"
	"strings"

	"github.com/raykavin/nexus/internal/models"
	"github.com/raykavin/nexus/internal/port"
	"github.com/raykavin/nexus/internal/shared"
	"github.com/raykavin/nexus/internal/shared/openaicompat"
	"github.com/tmc/langchaingo/llms"
)

const (
	name           = "openrouter"
	defaultBaseURL = "https://openrouter.ai/api/v1"
)

// Adapter implements the OpenRouter communication boundary.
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
	model, err := openaicompat.NewLLM(name, cfg, defaultBaseURL, providerHeaders(cfg))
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
	return openaicompat.TranscribeAudio(ctx, name, cfg, media, defaultBaseURL, providerHeaders(cfg))
}

func (a *Adapter) DefaultSchemaTemplate() string {
	return openaicompat.DefaultOpenAICompatSchemaTemplate
}

// providerHeaders accepts only the OpenRouter-specific attribution fields.
// port.LLMProviderConfig satisfies this interface, so call sites are unchanged.
func providerHeaders(cfg port.OpenRouterProviderConfig) map[string]string {
	if cfg == nil {
		return nil
	}
	headers := map[string]string{}
	if siteURL := strings.TrimSpace(cfg.GetSiteURL()); siteURL != "" {
		headers["HTTP-Referer"] = siteURL
	}
	if appName := strings.TrimSpace(cfg.GetAppName()); appName != "" {
		headers["X-Title"] = appName
	}
	if len(headers) == 0 {
		return nil
	}
	return headers
}
