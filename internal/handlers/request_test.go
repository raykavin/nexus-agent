package handlers

import (
	"testing"

	"github.com/raykavin/nexus/internal/models"
)

func TestValidateMediaPayloadAcceptsDocument(t *testing.T) {
	tests := []string{"document", "pdf", "file", "image", "audio"}
	for _, mediaType := range tests {
		t.Run(mediaType, func(t *testing.T) {
			err := validateMediaPayload([]models.MediaInput{
				{Type: mediaType, Data: "aGVsbG8="},
			})
			if err != nil {
				t.Fatalf("expected no error for media type %q, got %v", mediaType, err)
			}
		})
	}
}

func TestValidateMediaPayloadRejectsInvalidType(t *testing.T) {
	err := validateMediaPayload([]models.MediaInput{
		{Type: "video", Data: "aGVsbG8="},
	})
	if err == nil {
		t.Fatal("expected error for unsupported media type")
	}
	if got := err.Error(); got != "media[0].type must be image, audio, or document" {
		t.Fatalf("unexpected error message: %q", got)
	}
}

func TestValidateMediaPayloadRequiresSource(t *testing.T) {
	err := validateMediaPayload([]models.MediaInput{
		{Type: "document"},
	})
	if err == nil {
		t.Fatal("expected error when url/data is missing")
	}
	if got := err.Error(); got != "media[0] must include url or data" {
		t.Fatalf("unexpected error message: %q", got)
	}
}
