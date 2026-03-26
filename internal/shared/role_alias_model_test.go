package shared

import (
	"context"
	"testing"

	"github.com/tmc/langchaingo/llms"
)

type captureModel struct {
	lastMessages []llms.MessageContent
}

func (m *captureModel) GenerateContent(
	_ context.Context,
	messages []llms.MessageContent,
	_ ...llms.CallOption,
) (*llms.ContentResponse, error) {
	m.lastMessages = append([]llms.MessageContent(nil), messages...)
	return &llms.ContentResponse{
		Choices: []*llms.ContentChoice{{Content: "ok"}},
	}, nil
}

func (m *captureModel) Call(_ context.Context, _ string, _ ...llms.CallOption) (string, error) {
	return "ok", nil
}

func TestWrapRoleAliasModelNormalizesProviderRoles(t *testing.T) {
	base := &captureModel{}
	wrapped := WrapRoleAliasModel(base)

	msgs := []llms.MessageContent{
		{Role: llms.ChatMessageTypeSystem},
		{Role: llms.ChatMessageType("user")},
		{Role: llms.ChatMessageType("assistant")},
		{Role: llms.ChatMessageTypeTool},
	}
	_, err := wrapped.GenerateContent(context.Background(), msgs)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(base.lastMessages) != 4 {
		t.Fatalf("expected 4 messages, got %d", len(base.lastMessages))
	}
	if base.lastMessages[1].Role != llms.ChatMessageTypeHuman {
		t.Fatalf("expected user alias to normalize to human, got %q", base.lastMessages[1].Role)
	}
	if base.lastMessages[2].Role != llms.ChatMessageTypeAI {
		t.Fatalf("expected assistant alias to normalize to ai, got %q", base.lastMessages[2].Role)
	}
	if base.lastMessages[0].Role != llms.ChatMessageTypeSystem || base.lastMessages[3].Role != llms.ChatMessageTypeTool {
		t.Fatalf("unexpected role normalization for untouched roles: %+v", base.lastMessages)
	}
}
