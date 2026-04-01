package agent

import (
	"encoding/base64"
	"strings"

	"github.com/raykavin/nexus/internal/models"
	"github.com/tmc/langchaingo/llms"
)

var (
	roleAliasUser      = llms.ChatMessageType("user")
	roleAliasAssistant = llms.ChatMessageType("assistant")
)

// ToLLMMessages converts internal messages to provider-aware LLM message content.
func ToLLMMessages(messages []models.Message, provider LLMProvider) []llms.MessageContent {
	return toLLMMessages(messages, provider)
}

func toLLMMessages(messages []models.Message, provider LLMProvider) []llms.MessageContent {
	out := make([]llms.MessageContent, 0, len(messages))
	for _, msg := range messages {
		role := toLLMRole(msg.Role)
		if role == llms.ChatMessageTypeTool &&
			strings.TrimSpace(msg.ToolCallID) == "" {
			// Some backends require tool role messages to carry tool_call_id.
			// Without it, fallback to a user role.
			role = roleAliasUser
		}

		parts := messagePartsForProvider(msg, role, provider)

		out = append(out, llms.MessageContent{
			Role:  role,
			Parts: parts,
		})
	}
	return out
}

func messagePartsForProvider(
	msg models.Message,
	role llms.ChatMessageType,
	provider LLMProvider,
) []llms.ContentPart {
	if isAssistantRole(role) &&
		strings.TrimSpace(msg.ToolCallID) != "" &&
		strings.TrimSpace(msg.Name) != "" {
		parts := make([]llms.ContentPart, 0, 2)
		if content := strings.TrimSpace(msg.Content); content != "" {
			parts = append(parts, llms.TextPart(content))
		}
		args := strings.TrimSpace(msg.ToolArguments)
		if args == "" {
			args = "{}"
		}
		parts = append(parts, llms.ToolCall{
			ID:   msg.ToolCallID,
			Type: "function",
			FunctionCall: &llms.FunctionCall{
				Name:      msg.Name,
				Arguments: args,
			},
		})
		return parts
	}

	if role == llms.ChatMessageTypeTool &&
		strings.TrimSpace(msg.ToolCallID) != "" {
		return []llms.ContentPart{
			llms.ToolCallResponse{
				ToolCallID: msg.ToolCallID,
				Name:       msg.Name,
				Content:    msg.Content,
			},
		}
	}

	parts := []llms.ContentPart{llms.TextPart(msg.Content)}
	if len(msg.Media) == 0 {
		return parts
	}

	switch {
	case role == llms.ChatMessageTypeSystem, isUserRole(role):
		return append(parts, mediaPartsForProvider(msg.Media, provider)...)
	default:
		return parts
	}
}

func mediaPartsForProvider(media []models.MessageMedia, provider LLMProvider) []llms.ContentPart {
	parts := make([]llms.ContentPart, 0, len(media))
	for _, item := range media {
		if strings.ToLower(strings.TrimSpace(item.Type)) != mediaTypeImage {
			continue
		}

		if provider.IsOllama() {
			if len(item.Data) == 0 {
				continue
			}
			parts = append(parts, llms.BinaryPart(item.MIMEType, item.Data))
			continue
		}

		url := strings.TrimSpace(item.URL)
		detail := strings.TrimSpace(item.Detail)
		if url == "" && len(item.Data) > 0 {
			url = "data:" + item.MIMEType + ";base64," + base64.StdEncoding.EncodeToString(item.Data)
		}
		if url == "" {
			continue
		}

		if detail != "" {
			parts = append(parts, llms.ImageURLWithDetailPart(url, detail))
			continue
		}
		parts = append(parts, llms.ImageURLPart(url))
	}
	return parts
}

// toLLMRole maps an internal role string to the corresponding LangChainGo chat message type.
func toLLMRole(role string) llms.ChatMessageType {
	switch role {
	case "system":
		return llms.ChatMessageTypeSystem
	case "user":
		return roleAliasUser
	case "assistant":
		return roleAliasAssistant
	case "tool":
		return llms.ChatMessageTypeTool
	default:
		return llms.ChatMessageTypeGeneric
	}
}

func isUserRole(role llms.ChatMessageType) bool {
	return role == roleAliasUser ||
		role == llms.ChatMessageTypeHuman ||
		role == llms.ChatMessageTypeGeneric
}

func isAssistantRole(role llms.ChatMessageType) bool {
	return role == roleAliasAssistant || role == llms.ChatMessageTypeAI
}
