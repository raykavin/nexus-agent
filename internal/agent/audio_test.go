package agent

import (
	"testing"

	"github.com/raykavin/nexus/internal/port"
	"github.com/tmc/langchaingo/llms"
)

type chatOnlyAdapterStub struct {
	name         string
	capabilities []port.LLMCapability
}

func (a *chatOnlyAdapterStub) Name() string { return a.name }

func (a *chatOnlyAdapterStub) GetCapabilities(cfg port.LLMProviderConfig) []port.LLMCapability {
	if len(a.capabilities) > 0 {
		return append([]port.LLMCapability(nil), a.capabilities...)
	}
	if cfg == nil {
		return []port.LLMCapability{port.LLMCapabilityText}
	}
	return cfg.GetCapabilities()
}

func (a *chatOnlyAdapterStub) NewLLM(port.LLMProviderConfig) (llms.Model, error) { return nil, nil }

func (a *chatOnlyAdapterStub) CallOptions(port.LLMProviderConfig) []llms.CallOption { return nil }

func (a *chatOnlyAdapterStub) DefaultSchemaTemplate() string { return "{}" }

func TestSelectAudioTranscriptionProviderRespectsCapabilityAndPriority(t *testing.T) {
	a := &Agent{
		providerPriority: []LLMProvider{LLMProviderOpenRouter, LLMProviderOpenAI},
		providers: map[LLMProvider]*providerRuntime{
			LLMProviderOpenRouter: {name: LLMProviderOpenRouter, adapter: &chatOnlyAdapterStub{name: "openrouter"}},
			LLMProviderOpenAI:     {name: LLMProviderOpenAI, adapter: &adapterStub{name: "openai"}},
		},
		providerCapabilities: map[LLMProvider]map[port.LLMCapability]struct{}{
			LLMProviderOpenRouter: {
				port.LLMCapabilityText: {},
			},
			LLMProviderOpenAI: {
				port.LLMCapabilityText:  {},
				port.LLMCapabilityAudio: {},
			},
		},
		cfg: Config{LLMProviders: map[LLMProvider]*LLMProviderConfig{
			LLMProviderOpenRouter: {APIKey: "or-key"},
			LLMProviderOpenAI:     {APIKey: "oa-key"},
		}},
	}

	provider, cfg, ok := a.selectAudioTranscriptionProvider()
	if !ok {
		t.Fatalf("expected a provider for transcription")
	}
	if provider == nil || provider.name != LLMProviderOpenAI {
		t.Fatalf("expected openai provider, got %+v", provider)
	}
	if cfg == nil || cfg.GetAPIKey() != "oa-key" {
		t.Fatalf("unexpected provider config: %+v", cfg)
	}
}

func TestSelectAudioTranscriptionProviderSkipsUnsupportedBackend(t *testing.T) {
	a := &Agent{
		providerPriority: []LLMProvider{LLMProviderOllama, LLMProviderOpenAI},
		providers: map[LLMProvider]*providerRuntime{
			LLMProviderOllama: {name: LLMProviderOllama, adapter: &chatOnlyAdapterStub{name: "ollama"}},
			LLMProviderOpenAI: {name: LLMProviderOpenAI, adapter: &adapterStub{name: "openai"}},
		},
		providerCapabilities: map[LLMProvider]map[port.LLMCapability]struct{}{
			LLMProviderOllama: {
				port.LLMCapabilityText:  {},
				port.LLMCapabilityAudio: {},
			},
			LLMProviderOpenAI: {
				port.LLMCapabilityText:  {},
				port.LLMCapabilityAudio: {},
			},
		},
		cfg: Config{LLMProviders: map[LLMProvider]*LLMProviderConfig{
			LLMProviderOllama: {APIKey: ""},
			LLMProviderOpenAI: {APIKey: "oa-key"},
		}},
	}

	provider, _, ok := a.selectAudioTranscriptionProvider()
	if !ok {
		t.Fatalf("expected a provider for transcription")
	}
	if provider == nil || provider.name != LLMProviderOpenAI {
		t.Fatalf("expected openai provider, got %+v", provider)
	}
}

func TestSelectAudioTranscriptionProviderRequiresAPIKey(t *testing.T) {
	a := &Agent{
		providerPriority: []LLMProvider{LLMProviderOpenAI, LLMProviderOpenRouter},
		providers: map[LLMProvider]*providerRuntime{
			LLMProviderOpenAI:     {name: LLMProviderOpenAI, adapter: &adapterStub{name: "openai"}},
			LLMProviderOpenRouter: {name: LLMProviderOpenRouter, adapter: &adapterStub{name: "openrouter"}},
		},
		providerCapabilities: map[LLMProvider]map[port.LLMCapability]struct{}{
			LLMProviderOpenAI: {
				port.LLMCapabilityAudio: {},
			},
			LLMProviderOpenRouter: {
				port.LLMCapabilityAudio: {},
			},
		},
		cfg: Config{LLMProviders: map[LLMProvider]*LLMProviderConfig{
			LLMProviderOpenAI:     {APIKey: ""},
			LLMProviderOpenRouter: {APIKey: "or-key"},
		}},
	}

	provider, _, ok := a.selectAudioTranscriptionProvider()
	if !ok {
		t.Fatalf("expected fallback to openrouter transcription provider")
	}
	if provider == nil || provider.name != LLMProviderOpenRouter {
		t.Fatalf("expected openrouter provider, got %+v", provider)
	}
}
