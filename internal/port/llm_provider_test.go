package port

import "testing"

func TestAllLLMProviders(t *testing.T) {
	providers := AllLLMProviders()
	if len(providers) != 3 {
		t.Fatalf("AllLLMProviders() len = %d, want 3", len(providers))
	}
	if providers[0] != LLMProviderOllama || providers[1] != LLMProviderOpenAI || providers[2] != LLMProviderOpenRouter {
		t.Fatalf("unexpected providers order: %+v", providers)
	}

	providers[0] = "custom"
	again := AllLLMProviders()
	if again[0] != LLMProviderOllama {
		t.Fatalf("AllLLMProviders() returned shared backing slice: %+v", again)
	}
}

func TestLLMProviderIsValid(t *testing.T) {
	if !LLMProviderOllama.IsValid() || !LLMProviderOpenAI.IsValid() || !LLMProviderOpenRouter.IsValid() {
		t.Fatal("expected built-in providers to be valid")
	}
	if LLMProvider("custom").IsValid() {
		t.Fatal("expected custom provider to be invalid")
	}
}
