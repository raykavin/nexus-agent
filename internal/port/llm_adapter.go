package port

import (
	"context"

	"github.com/raykavin/nexus/internal/models"
	"github.com/tmc/langchaingo/embeddings"
	"github.com/tmc/langchaingo/llms"
)

// StructuredOutputSchemaMetadataKey is the metadata key used to pass a
// structured-output schema through generic llms.CallOption metadata.
const StructuredOutputSchemaMetadataKey = "ollama:format_schema"

// LLMProviderDescriber exposes provider identity and declared capabilities.
type LLMProviderDescriber interface {
	// Name returns the normalized provider identifier, such as openai or ollama.
	Name() string
	// GetCapabilities returns the declared capability set for the configured model.
	GetCapabilities(cfg LLMProviderConfig) []LLMCapability
}

// ChatModelProviderAdapter defines provider-specific communication for chat/completion models.
type ChatModelProviderAdapter interface {
	LLMProviderDescriber
	// NewLLM constructs a chat/completions client for the provider.
	NewLLM(cfg LLMProviderConfig) (llms.Model, error)
	// CallOptions returns default call options derived from the provider config.
	CallOptions(cfg LLMProviderConfig) []llms.CallOption
	// DefaultSchemaTemplate returns the default request schema template for the provider.
	DefaultSchemaTemplate() string
}

// AudioTranscriptionProviderAdapter defines provider-specific audio transcription behavior.
type AudioTranscriptionProviderAdapter interface {
	Name() string
	TranscribeAudio(ctx context.Context, cfg LLMProviderConfig, media models.MessageMedia) (string, error)
}

// EmbeddingProviderAdapter defines provider-specific embedding construction.
type EmbeddingProviderAdapter interface {
	Name() string
	NewEmbedder(cfg LLMProviderConfig) (embeddings.Embedder, error)
}
