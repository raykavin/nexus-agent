package main

import (
	"testing"

	rmodels "github.com/raykavin/gorag/pkg/models"
)

func TestSplitKnowledgeChunksByRole(t *testing.T) {
	chunks := []rmodels.KnowledgeChunk{
		{ID: "S1", Content: "system chunk 1", Role: "system"},
		{ID: "U1", Content: "user chunk default role"},
		{ID: "U2", Content: "user chunk explicit role", Role: "user"},
		{ID: "S2", Content: "system chunk 2", Role: "SYSTEM"},
		{ID: "X1", Content: "user chunk invalid role", Role: "invalid"},
		{ID: "S3", Content: "   ", Role: "system"},
	}

	systemPrompt, userChunks := splitKnowledgeChunksByRole(chunks)

	if systemPrompt != "system chunk 1\n\n---\n\nsystem chunk 2" {
		t.Fatalf("unexpected system prompt: %q", systemPrompt)
	}
	if len(userChunks) != 3 {
		t.Fatalf("expected 3 user chunks, got %d", len(userChunks))
	}
	if userChunks[0].ID != "U1" || userChunks[1].ID != "U2" || userChunks[2].ID != "X1" {
		t.Fatalf("unexpected user chunk order: %+v", userChunks)
	}
}
