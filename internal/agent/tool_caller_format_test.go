package agent

import (
	"testing"

	"github.com/raykavin/nexus/internal/port"
	"github.com/tmc/langchaingo/llms"
)

func TestFallbackCallOptionsAddsOllamaFormatSchema(t *testing.T) {
	tc := &ToolCaller{
		provider: LLMProviderOllama,
		callOpts: []llms.CallOption{
			llms.WithModel("qwen3:4b"),
			llms.WithTemperature(0.35),
		},
	}

	opts := tc.fallbackCallOptions()
	resolved := resolveCallOptions(opts)

	schemaRaw, ok := resolved.Metadata[port.StructuredOutputSchemaMetadataKey]
	if !ok {
		t.Fatalf("expected %q metadata key", port.StructuredOutputSchemaMetadataKey)
	}

	schema, ok := schemaRaw.(map[string]any)
	if !ok {
		t.Fatalf("expected format schema map, got %T", schemaRaw)
	}

	oneOf, ok := schema["oneOf"].([]any)
	if !ok || len(oneOf) != 2 {
		t.Fatalf("expected oneOf with two variants, got %#v", schema["oneOf"])
	}
}

func TestFallbackCallOptionsKeepsNonOllamaUnchanged(t *testing.T) {
	tc := &ToolCaller{
		provider: LLMProviderOpenAI,
		callOpts: []llms.CallOption{
			llms.WithModel("gpt-4o-mini"),
			llms.WithMetadata(map[string]any{"k": "v"}),
		},
	}

	opts := tc.fallbackCallOptions()
	resolved := resolveCallOptions(opts)

	if _, ok := resolved.Metadata[port.StructuredOutputSchemaMetadataKey]; ok {
		t.Fatalf("did not expect %q metadata for non-ollama provider", port.StructuredOutputSchemaMetadataKey)
	}
	if resolved.Metadata["k"] != "v" {
		t.Fatalf("expected metadata to be preserved, got %#v", resolved.Metadata)
	}
}
