package agent

import (
	"context"
	"errors"

	"github.com/raykavin/nexus/internal/models"
	"github.com/raykavin/nexus/internal/port"
	"github.com/tmc/langchaingo/embeddings"
	"github.com/tmc/langchaingo/llms"
)

type adapterStub struct {
	name            string
	capabilities    []port.LLMCapability
	callOptions     []llms.CallOption
	transcribeText  string
	transcribeErr   error
	defaultTemplate string
}

var _ port.ChatModelProviderAdapter = (*adapterStub)(nil)
var _ port.AudioTranscriptionProviderAdapter = (*adapterStub)(nil)
var _ port.EmbeddingProviderAdapter = (*adapterStub)(nil)

func (a *adapterStub) Name() string { return a.name }

func (a *adapterStub) GetCapabilities(cfg port.LLMProviderConfig) []port.LLMCapability {
	if len(a.capabilities) > 0 {
		return append([]port.LLMCapability(nil), a.capabilities...)
	}
	if cfg == nil {
		return []port.LLMCapability{port.LLMCapabilityText}
	}
	return cfg.GetCapabilities()
}

func (a *adapterStub) NewLLM(port.LLMProviderConfig) (llms.Model, error) { return nil, nil }

func (a *adapterStub) CallOptions(port.LLMProviderConfig) []llms.CallOption {
	return append([]llms.CallOption(nil), a.callOptions...)
}

func (a *adapterStub) TranscribeAudio(
	context.Context,
	port.LLMProviderConfig,
	models.MessageMedia,
) (string, error) {
	if a.transcribeErr != nil {
		return "", a.transcribeErr
	}
	return a.transcribeText, nil
}

func (a *adapterStub) NewEmbedder(port.LLMProviderConfig) (embeddings.Embedder, error) {
	return nil, errors.New("unsupported")
}

func (a *adapterStub) DefaultSchemaTemplate() string {
	if a.defaultTemplate != "" {
		return a.defaultTemplate
	}
	return "{}"
}
