package port

import "testing"

func TestLLMCapabilityHelpersAndValidation(t *testing.T) {
	tests := []struct {
		name         string
		capability   LLMCapability
		wantText     bool
		wantImage    bool
		wantAudio    bool
		wantEmbedder bool
		wantValid    bool
	}{
		{
			name:         "text",
			capability:   LLMCapabilityText,
			wantText:     true,
			wantValid:    true,
		},
		{
			name:         "image",
			capability:   LLMCapabilityImage,
			wantImage:    true,
			wantValid:    true,
		},
		{
			name:         "audio",
			capability:   LLMCapabilityAudio,
			wantAudio:    true,
			wantValid:    true,
		},
		{
			name:         "embedder",
			capability:   LLMCapabilityEmbedder,
			wantEmbedder: true,
			wantValid:    true,
		},
		{
			name:       "invalid",
			capability: LLMCapability("custom"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.capability.IsText(); got != tt.wantText {
				t.Fatalf("IsText() = %v, want %v", got, tt.wantText)
			}
			if got := tt.capability.IsImage(); got != tt.wantImage {
				t.Fatalf("IsImage() = %v, want %v", got, tt.wantImage)
			}
			if got := tt.capability.IsAudio(); got != tt.wantAudio {
				t.Fatalf("IsAudio() = %v, want %v", got, tt.wantAudio)
			}
			if got := tt.capability.IsEmbedder(); got != tt.wantEmbedder {
				t.Fatalf("IsEmbedder() = %v, want %v", got, tt.wantEmbedder)
			}
			if got := tt.capability.IsValid(); got != tt.wantValid {
				t.Fatalf("IsValid() = %v, want %v", got, tt.wantValid)
			}
		})
	}
}

func TestNormalizeLLMCapability(t *testing.T) {
	tests := []struct {
		name      string
		input     string
		want      LLMCapability
		wantFound bool
	}{
		{name: "text", input: "text", want: LLMCapabilityText, wantFound: true},
		{name: "text alias", input: " Texto ", want: LLMCapabilityText, wantFound: true},
		{name: "chat alias", input: "chat", want: LLMCapabilityText, wantFound: true},
		{name: "image", input: "image", want: LLMCapabilityImage, wantFound: true},
		{name: "image alias", input: "vision", want: LLMCapabilityImage, wantFound: true},
		{name: "audio", input: "audio", want: LLMCapabilityAudio, wantFound: true},
		{name: "audio alias", input: "speech", want: LLMCapabilityAudio, wantFound: true},
		{name: "embedder", input: "embedder", want: LLMCapabilityEmbedder, wantFound: true},
		{name: "embedder alias", input: "vectors", want: LLMCapabilityEmbedder, wantFound: true},
		{name: "invalid", input: "unknown", wantFound: false},
		{name: "blank", input: "   ", wantFound: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := NormalizeLLMCapability(tt.input)
			if ok != tt.wantFound {
				t.Fatalf("NormalizeLLMCapability(%q) found = %v, want %v", tt.input, ok, tt.wantFound)
			}
			if got != tt.want {
				t.Fatalf("NormalizeLLMCapability(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}
