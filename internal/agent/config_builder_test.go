package agent

import "testing"

func TestAllLLMProvidersReturnsCopy(t *testing.T) {
	providers := AllLLMProviders()
	if len(providers) != 3 {
		t.Fatalf("expected 3 providers, got %d", len(providers))
	}
	if providers[0] != LLMProviderOllama ||
		providers[1] != LLMProviderOpenAI ||
		providers[2] != LLMProviderOpenRouter {
		t.Fatalf("unexpected provider order: %#v", providers)
	}

	providers[0] = "changed"
	again := AllLLMProviders()
	if again[0] != LLMProviderOllama {
		t.Fatalf("expected copy semantics, got %q", again[0])
	}
}

func TestConfigBuilderAddLLMProvider(t *testing.T) {
	builder := NewConfigBuilder().WithBaseConfig(Config{MaxToolIter: 4})

	providerCfg := &LLMProviderConfig{
		Model:            "gpt-4o-mini",
		BaseURL:          "https://api.openai.com/v1",
		SystemPromptPath: "./prompts/gpt_4o_mini_system.txt",
	}
	cfg := builder.AddLLMProvider(LLMProviderOpenAI, providerCfg).Build()

	if cfg.MaxToolIter != 4 {
		t.Fatalf("unexpected max_tool_iter: %d", cfg.MaxToolIter)
	}
	if len(cfg.LLMProviders) != 1 {
		t.Fatalf("expected 1 provider config, got %d", len(cfg.LLMProviders))
	}
	if got := cfg.ProviderConfig(LLMProviderOpenAI); got == nil {
		t.Fatalf("expected openai provider config")
	} else if got.Model != providerCfg.Model {
		t.Fatalf("unexpected provider model: got %q want %q", got.Model, providerCfg.Model)
	}

	providerCfg.Model = "changed"
	if got := cfg.ProviderConfig(LLMProviderOpenAI); got.Model != "gpt-4o-mini" {
		t.Fatalf("expected cloned provider config, got %q", got.Model)
	}
}
