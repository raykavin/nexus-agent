package shared

import (
	"context"

	"github.com/tmc/langchaingo/llms"
)

var (
	roleAliasUser      = llms.ChatMessageType("user")
	roleAliasAssistant = llms.ChatMessageType("assistant")
)

type roleAliasModel struct {
	base llms.Model
}

// WrapRoleAliasModel normalizes role aliases used internally by the
// application into the chat message roles expected by langchaingo providers.
func WrapRoleAliasModel(base llms.Model) llms.Model {
	if base == nil {
		return nil
	}
	return &roleAliasModel{base: base}
}

func (m *roleAliasModel) GenerateContent(
	ctx context.Context,
	messages []llms.MessageContent,
	options ...llms.CallOption,
) (*llms.ContentResponse, error) {
	return m.base.GenerateContent(ctx, NormalizeProviderRoles(messages), options...)
}

func (m *roleAliasModel) Call(
	ctx context.Context,
	prompt string,
	options ...llms.CallOption,
) (string, error) {
	return m.base.Call(ctx, prompt, options...)
}

// NormalizeProviderRoles rewrites alias roles into the constants expected by
// langchaingo providers.
func NormalizeProviderRoles(messages []llms.MessageContent) []llms.MessageContent {
	if len(messages) == 0 {
		return nil
	}

	out := make([]llms.MessageContent, len(messages))
	for i, msg := range messages {
		out[i].Role = NormalizeProviderRole(msg.Role)
		out[i].Parts = append([]llms.ContentPart(nil), msg.Parts...)
	}
	return out
}

// NormalizeProviderRole rewrites a single alias role into its canonical
// langchaingo equivalent.
func NormalizeProviderRole(role llms.ChatMessageType) llms.ChatMessageType {
	switch role {
	case roleAliasUser:
		return llms.ChatMessageTypeHuman
	case roleAliasAssistant:
		return llms.ChatMessageTypeAI
	default:
		return role
	}
}
