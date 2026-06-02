package agent

import "github.com/raykavin/nexus/internal/port"

type LLMProvider = port.LLMProvider

const (
	LLMProviderOllama     = port.LLMProviderOllama
	LLMProviderOpenAI     = port.LLMProviderOpenAI
	LLMProviderOpenRouter = port.LLMProviderOpenRouter
)

func AllLLMProviders() []LLMProvider {
	return port.AllLLMProviders()
}
