package agent

import (
	"errors"
	"testing"

	ragengine "github.com/raykavin/gorag/engine"
)

func TestResolveSystemPromptAppendsRoleSystemContext(t *testing.T) {
	eng := ragengine.NewRAGEngine(nil, nil, nil, ragengine.Config{
		SystemPrompt: "fixed role-system context",
	})
	a := &Agent{
		ragEngine:  eng,
		ragQuerier: newRAGQuerierAdapter(eng),
	}

	got, err := a.resolveSystemPrompt(&providerRuntime{systemPrompt: "base-system"}, "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	want := "base-system\n\nfixed role-system context"
	if got != want {
		t.Fatalf("resolveSystemPrompt() = %q, want %q", got, want)
	}
}

func TestResolveSystemPromptReturnsMissingWhenEmpty(t *testing.T) {
	a := &Agent{}

	_, err := a.resolveSystemPrompt(&providerRuntime{}, "")
	if !errors.Is(err, ErrMissingSystemPrompt) {
		t.Fatalf("expected ErrMissingSystemPrompt, got %v", err)
	}
}
