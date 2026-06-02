package agent

import (
	"sync/atomic"

	"github.com/raykavin/nexus/internal/models"
	"github.com/raykavin/nexus/internal/port"
	"github.com/tmc/langchaingo/llms"
)

// CacheTTLPolicy configures cache TTL behavior based on tool names.
// ShortTools map to 30s, MediumTools map to 2m, otherwise default TTL.
type CacheTTLPolicy struct {
	ShortTools  map[string]struct{} // tools that receive a short (30s) cache TTL
	MediumTools map[string]struct{} // tools that receive a medium (2m) cache TTL
}

// metrics tracks runtime counters for the agent.
type metrics struct {
	totalRequests  atomic.Int64 // total number of requests processed
	cacheHits      atomic.Int64 // requests served from cache
	ragHits        atomic.Int64 // requests that produced a RAG context match
	toolCallsTotal atomic.Int64 // cumulative tool invocations across all requests
	totalLatencyMs atomic.Int64 // cumulative request latency in milliseconds
}

// providerRuntime holds the runtime state for a single LLM provider instance,
// including its configuration, prompts, and active session count.
type providerRuntime struct {
	name                     LLMProvider                   // identifies the provider (e.g. OpenAI, Gemini)
	adapter                  port.ChatModelProviderAdapter // abstracts provider-specific behavior
	modelName                string                        // model identifier sent to the provider API
	systemPrompt             string                        // base system prompt injected into every request
	toolPrompt               string                        // prompt describing available tools to the model
	toolRouterPrompt         string                        // prompt used to route requests to the correct tool
	documentIdentifierPrompt string                        // prompt used to identify and extract document context
	schemaTmpl               string                        // template for generating structured output schemas
	llm                      llms.Model                    // underlying LLM client
	toolCaller               *ToolCaller                   // executes tool calls returned by the model
	activeSession            atomic.Int64                  // number of sessions currently using this provider
}

// preparedInputs holds the normalized request content ready for prompt assembly.
type preparedInputs struct {
	initialData string                // static context injected at the start of the prompt
	history     []models.HistoryItem  // prior conversation turns for multi-turn sessions
	userInput   string                // raw user message text
	userMedia   []models.MessageMedia // media attachments included in the user message
	ragContext  string                // retrieved document snippets from the RAG pipeline
	userPrompt  string                // fully assembled user-facing prompt string
	sessionKey  string                // cache key for history compression (P2)
	channel     string                // originating channel (e.g. "telegram", "whatsapp", "web")
}
