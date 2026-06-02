package agent

import (
	"strings"
	"testing"

	"github.com/raykavin/nexus/internal/models"
)

func TestBuildPromptOmitsEmptyInitialDataMessage(t *testing.T) {
	cm := NewContextManager(4, 3000)
	msgs := cm.BuildPrompt(
		"sys",
		"",
		`{}`,
		nil,
		"oi",
		nil,
		"",
	)

	if len(msgs) != 2 {
		t.Fatalf("expected 2 messages (system + user), got %d", len(msgs))
	}
	if msgs[0].Role != "system" {
		t.Fatalf("expected first message to be system, got %q", msgs[0].Role)
	}
	if msgs[1].Role != "user" || msgs[1].Content != "oi" {
		t.Fatalf("unexpected user message: %+v", msgs[1])
	}
}

func TestBuildPromptKeepsNonEmptyInitialDataMessage(t *testing.T) {
	cm := NewContextManager(4, 3000)
	msgs := cm.BuildPrompt(
		"sys",
		"",
		`{"protocol":"P-1"}`,
		[]models.Message{{Role: "assistant", Content: "prev"}},
		"oi",
		nil,
		"",
	)

	if len(msgs) != 4 {
		t.Fatalf("expected 4 messages, got %d", len(msgs))
	}
	if msgs[1].Role != "user" || msgs[1].Content != `{"protocol":"P-1"}` {
		t.Fatalf("unexpected initial data message: %+v", msgs[1])
	}
}

func TestBuildPromptInjectsRAGContextIntoUserMessage(t *testing.T) {
	cm := NewContextManager(4, 3000)
	ragContext := "chunk A\n---\nchunk B"

	msgs := cm.BuildPrompt(
		"sys {{rag_context}}",
		ragContext,
		`{}`,
		nil,
		"qual a resposta?",
		nil,
		"",
	)

	if len(msgs) != 2 {
		t.Fatalf("expected 2 messages, got %d", len(msgs))
	}

	if strings.Contains(msgs[0].Content, "chunk A") || strings.Contains(msgs[0].Content, "chunk B") {
		t.Fatalf("expected system message without dynamic rag context, got %q", msgs[0].Content)
	}

	if msgs[1].Role != "user" {
		t.Fatalf("expected user role, got %q", msgs[1].Role)
	}
	if !strings.Contains(msgs[1].Content, "<<<RETRIEVED_CONTEXT_START>>>") ||
		!strings.Contains(msgs[1].Content, "chunk A") ||
		!strings.Contains(msgs[1].Content, "<<<RETRIEVED_CONTEXT_END>>>") ||
		!strings.Contains(msgs[1].Content, "qual a resposta?") {
		t.Fatalf("unexpected user message content: %+v", msgs[1])
	}
}
