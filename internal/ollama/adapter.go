package ollama

import (
	"fmt"

	"github.com/raykavin/nexus/internal/port"
	"github.com/raykavin/nexus/internal/shared"
	"github.com/tmc/langchaingo/embeddings"
	"github.com/tmc/langchaingo/llms"
	lcollama "github.com/tmc/langchaingo/llms/ollama"
)

const name = "ollama"

// Adapter implements the Ollama communication boundary.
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
	model, err := lcollama.New(
		lcollama.WithModel(cfg.GetModel()),
		lcollama.WithServerURL(cfg.GetBaseURL()),
		lcollama.WithRunnerNumCtx(cfg.GetNumCtx()),
	)
	if err != nil {
		return nil, fmt.Errorf("provider %s: %w", name, err)
	}
	return newStructuredOutputModel(
		shared.WrapRoleAliasModel(model),
		cfg.GetModel(),
		cfg.GetBaseURL(),
	), nil
}

func (a *Adapter) CallOptions(cfg port.LLMProviderConfig) []llms.CallOption {
	opts := make([]llms.CallOption, 0, 6)
	if model := cfg.GetModel(); model != "" {
		opts = append(opts, llms.WithModel(model))
	}
	opts = append(opts,
		llms.WithTopP(cfg.GetTopP()),
		llms.WithTopK(cfg.GetTopK()),
		llms.WithMaxTokens(cfg.GetNumPredict()),
		llms.WithTemperature(cfg.GetTemperature()),
		llms.WithRepetitionPenalty(cfg.GetRepeatPenalty()),
	)
	return opts
}

func (a *Adapter) NewEmbedder(cfg port.LLMProviderConfig) (embeddings.Embedder, error) {
	model, err := lcollama.New(
		lcollama.WithModel(cfg.GetEmbeddingModel()),
		lcollama.WithServerURL(cfg.GetBaseURL()),
	)
	if err != nil {
		return nil, fmt.Errorf("provider %s embedding: %w", name, err)
	}
	embedder, err := embeddings.NewEmbedder(model)
	if err != nil {
		return nil, fmt.Errorf("provider %s embedding: %w", name, err)
	}
	return embedder, nil
}

func (a *Adapter) DefaultSchemaTemplate() string {
	return `{
  "generated_at": "{{ .GeneratedAt }}",
  "provider": "{{ .Provider }}",
  "model": "{{ .Model }}",
  "stage": "{{ .Stage }}",
  "stream": {{ .Stream }},
  "options": {{ .Options | toJson }},
  "messages": []
}
`
}
