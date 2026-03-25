package port

import "strings"

// LLMCapability represents a capability supported by an LLM provider/runtime.
// It defines which input/output modalities or roles a provider can handle.
type LLMCapability string

const (
	// LLMCapabilityText represents standard text generation and chat support.
	LLMCapabilityText LLMCapability = "text"

	// LLMCapabilityImage represents image understanding or vision support.
	LLMCapabilityImage LLMCapability = "image"

	// LLMCapabilityAudio represents audio transcription or speech-related support.
	LLMCapabilityAudio LLMCapability = "audio"

	// LLMCapabilityEmbedder represents embedding/vector generation support.
	LLMCapabilityEmbedder LLMCapability = "embedder"
)

// IsText returns true if the capability is text.
func (c LLMCapability) IsText() bool { return c == LLMCapabilityText }

// IsImage returns true if the capability is image.
func (c LLMCapability) IsImage() bool { return c == LLMCapabilityImage }

// IsAudio returns true if the capability is audio.
func (c LLMCapability) IsAudio() bool { return c == LLMCapabilityAudio }

// IsEmbedder returns true if the capability is embedder.
func (c LLMCapability) IsEmbedder() bool { return c == LLMCapabilityEmbedder }

// IsValid reports whether the capability is one of the supported values.
func (c LLMCapability) IsValid() bool {
	return c.IsText() || c.IsImage() || c.IsAudio() || c.IsEmbedder()
}

// NormalizeLLMCapability normalizes aliases into canonical capability values.
func NormalizeLLMCapability(raw string) (LLMCapability, bool) {
	switch name := strings.ToLower(strings.TrimSpace(raw)); name {
	case "text", "texto", "chat":
		return LLMCapabilityText, true
	case "image", "images", "imagem", "imagens", "img", "photo", "vision":
		return LLMCapabilityImage, true
	case "audio", "voice", "speech", "transcription", "transcribe", "stt":
		return LLMCapabilityAudio, true
	case "embedder", "embedding", "embeddings", "vector", "vectors":
		return LLMCapabilityEmbedder, true
	default:
		return "", false
	}
}
