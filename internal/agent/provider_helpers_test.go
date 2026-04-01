package agent

import (
	"testing"

	"github.com/raykavin/nexus/internal/port"
	"github.com/tmc/langchaingo/llms"
)

func TestNormalizeProviderNameOpenRouter(t *testing.T) {
	provider, err := normalizeProviderName(" OpenRouter ")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if provider != LLMProviderOpenRouter {
		t.Fatalf("expected %q, got %q", LLMProviderOpenRouter, provider)
	}
}

func TestIndexProviderAdaptersRejectsDuplicateNames(t *testing.T) {
	_, err := indexProviderAdapters([]port.ChatModelProviderAdapter{
		&adapterStub{name: "openai"},
		&adapterStub{name: " openai "},
	})
	if err == nil {
		t.Fatal("expected duplicate adapter error")
	}
}

func TestNewToolCallerUsesProviderConfigForNativeModeAndAdapterCallOptions(t *testing.T) {
	providerCfg := &LLMProviderConfig{
		Model:            "openai/gpt-4o-mini",
		MaxTokens:        640,
		Temperature:      0.35,
		NativeToolCaller: true,
	}
	adapter := &adapterStub{
		name: "openrouter",
		callOptions: []llms.CallOption{
			llms.WithModel(providerCfg.Model),
			llms.WithMaxTokens(providerCfg.MaxTokens),
			llms.WithTemperature(providerCfg.Temperature),
		},
	}

	tc := newToolCaller(
		Config{MaxToolIter: 3},
		nil,
		LLMProviderOpenRouter,
		adapter,
		providerCfg,
		"", "",
	)
	if tc == nil {
		t.Fatal("expected tool caller")
	}
	if !tc.NativeMode() {
		t.Fatal("expected native mode to follow provider config")
	}

	resolved := resolveCallOptions(tc.CallOptions())
	if resolved.Model != providerCfg.Model {
		t.Fatalf("unexpected model: got %q want %q", resolved.Model, providerCfg.Model)
	}
	if resolved.MaxTokens != providerCfg.MaxTokens {
		t.Fatalf("unexpected max tokens: got %d want %d", resolved.MaxTokens, providerCfg.MaxTokens)
	}
	if resolved.Temperature != providerCfg.Temperature {
		t.Fatalf("unexpected temperature: got %v want %v", resolved.Temperature, providerCfg.Temperature)
	}
}

func TestNewToolCallerDisablesNativeModeWhenProviderConfigDisablesIt(t *testing.T) {
	providerCfg := &LLMProviderConfig{
		Model:            "openai/gpt-4o-mini",
		NativeToolCaller: false,
	}

	tc := newToolCaller(
		Config{MaxToolIter: 3},
		nil,
		LLMProviderOpenAI,
		&adapterStub{name: "openai"},
		providerCfg,
		"", "",
	)
	if tc == nil {
		t.Fatal("expected tool caller")
	}
	if tc.NativeMode() {
		t.Fatal("expected native mode to be disabled by provider config")
	}
}
