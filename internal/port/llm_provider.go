package port

// LLMProvider identifies a supported Large Language Model provider.
// It is part of the shared contract between configuration, bootstrap,
// adapters, and agent orchestration.
type LLMProvider string

const (
	LLMProviderOllama     LLMProvider = "ollama"
	LLMProviderOpenAI     LLMProvider = "openai"
	LLMProviderOpenRouter LLMProvider = "openrouter"
)

var allLLMProviders = [...]LLMProvider{
	LLMProviderOllama,
	LLMProviderOpenAI,
	LLMProviderOpenRouter,
}

// AllLLMProviders returns a copy of all supported LLM providers.
func AllLLMProviders() []LLMProvider {
	out := make([]LLMProvider, len(allLLMProviders))
	copy(out, allLLMProviders[:])
	return out
}

func (p LLMProvider) IsOllama() bool     { return p == LLMProviderOllama }
func (p LLMProvider) IsOpenAI() bool     { return p == LLMProviderOpenAI }
func (p LLMProvider) IsOpenRouter() bool { return p == LLMProviderOpenRouter }

// IsValid reports whether the provider is one of the supported values.
func (p LLMProvider) IsValid() bool {
	return p.IsOllama() || p.IsOpenAI() || p.IsOpenRouter()
}
