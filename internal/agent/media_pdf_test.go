package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/raykavin/nexus/internal/models"
)

func TestNormalizeMediaInput_PDFAsDocument(t *testing.T) {
	item := models.MediaInput{
		Type: "document",
		Data: "data:application/pdf;base64,JVBERi0xLjQKJUVPRgo=",
	}

	normalized, err := normalizeMediaInput(context.Background(), item)
	if err != nil {
		t.Fatalf("normalizeMediaInput() error = %v", err)
	}
	if normalized.Type != mediaTypeDocument {
		t.Fatalf("expected media type %q, got %q", mediaTypeDocument, normalized.Type)
	}
	if normalized.MIMEType != "application/pdf" {
		t.Fatalf("expected application/pdf, got %q", normalized.MIMEType)
	}
}

func TestNormalizeMediaInput_PDFMisclassifiedAsImage(t *testing.T) {
	item := models.MediaInput{
		Type: "image",
		Data: "data:application/pdf;base64,JVBERi0xLjQKJUVPRgo=",
	}

	normalized, err := normalizeMediaInput(context.Background(), item)
	if err != nil {
		t.Fatalf("normalizeMediaInput() error = %v", err)
	}
	if normalized.Type != mediaTypeDocument {
		t.Fatalf("expected misclassified pdf to be normalized as %q, got %q", mediaTypeDocument, normalized.Type)
	}
}

func TestPrepareUserInput_PDFExtractionFailureAddsNote(t *testing.T) {
	a := &Agent{}
	req := &models.ChatRequest{
		Text: "segue comprovante",
		Media: []models.MediaInput{
			{
				Type: "document",
				Data: "data:application/pdf;base64,JVBERi0xLjQKJUVPRgo=",
			},
		},
	}

	userInput, userMedia, err := a.prepareUserInput(context.Background(), req)
	if err != nil {
		t.Fatalf("prepareUserInput() error = %v", err)
	}
	if len(userMedia) != 0 {
		t.Fatalf("expected no image media to be forwarded, got %d", len(userMedia))
	}
	if !strings.Contains(userInput, "PDF extraction notes:") {
		t.Fatalf("expected PDF extraction note in merged input, got: %q", userInput)
	}
}
