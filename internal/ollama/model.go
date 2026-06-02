package ollama

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/raykavin/nexus/internal/port"
	"github.com/raykavin/nexus/internal/shared"
	"github.com/tmc/langchaingo/llms"
)

const defaultOllamaHTTPTimeout = 120 * time.Second

var ollamaHTTPClient = &http.Client{Timeout: defaultOllamaHTTPTimeout}

// Types

type structuredOutputModel struct {
	base          llms.Model
	defaultModel  string
	ollamaBaseURL string
	httpClient    *http.Client
}

type chatRequest struct {
	Model    string      `json:"model"`
	Messages []chatMsg   `json:"messages"`
	Stream   bool        `json:"stream"`
	Format   any         `json:"format,omitempty"`
	Options  chatOptions `json:"options,omitempty"`
}

type chatMsg struct {
	Role    string   `json:"role"`
	Content string   `json:"content"`
	Images  [][]byte `json:"images,omitempty"`
}

type chatResponse struct {
	Message *struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	} `json:"message,omitempty"`
	Done            bool   `json:"done,omitempty"`
	PromptEvalCount int    `json:"prompt_eval_count,omitempty"`
	EvalCount       int    `json:"eval_count,omitempty"`
	Error           string `json:"error,omitempty"`
}

type chatOptions struct {
	Stop             []string `json:"stop,omitempty"`
	NumPredict       int      `json:"num_predict,omitempty"`
	Temperature      float32  `json:"temperature"`
	TopK             int      `json:"top_k,omitempty"`
	TopP             float32  `json:"top_p,omitempty"`
	Seed             int      `json:"seed,omitempty"`
	RepeatPenalty    float32  `json:"repeat_penalty,omitempty"`
	FrequencyPenalty float32  `json:"frequency_penalty,omitempty"`
	PresencePenalty  float32  `json:"presence_penalty,omitempty"`
}

// Constructor

func newStructuredOutputModel(base llms.Model, defaultModel, baseURL string) llms.Model {
	if base == nil {
		return nil
	}
	return &structuredOutputModel{
		base:          base,
		defaultModel:  strings.TrimSpace(defaultModel),
		ollamaBaseURL: strings.TrimSpace(baseURL),
	}
}

func resolveCallOptions(options []llms.CallOption) llms.CallOptions {
	resolved := llms.CallOptions{}
	for _, apply := range options {
		if apply != nil {
			apply(&resolved)
		}
	}
	return resolved
}

// GenerateContent

func (m *structuredOutputModel) GenerateContent(
	ctx context.Context,
	messages []llms.MessageContent,
	options ...llms.CallOption,
) (*llms.ContentResponse, error) {
	resolved := resolveCallOptions(options)
	schema, ok := formatSchemaFromMetadata(resolved.Metadata)
	if !ok {
		return m.base.GenerateContent(ctx, messages, options...)
	}
	return m.generateWithFormat(ctx, shared.NormalizeProviderRoles(messages), resolved, schema)
}

func (m *structuredOutputModel) Call(
	ctx context.Context,
	prompt string,
	options ...llms.CallOption,
) (string, error) {
	return m.base.Call(ctx, prompt, options...)
}

func formatSchemaFromMetadata(metadata map[string]any) (map[string]any, bool) {
	if len(metadata) == 0 {
		return nil, false
	}
	value, ok := metadata[port.StructuredOutputSchemaMetadataKey]
	if !ok {
		return nil, false
	}
	schema, ok := value.(map[string]any)
	if !ok || len(schema) == 0 {
		return nil, false
	}
	return schema, true
}

func (m *structuredOutputModel) generateWithFormat(
	ctx context.Context,
	messages []llms.MessageContent,
	opts llms.CallOptions,
	formatSchema map[string]any,
) (*llms.ContentResponse, error) {
	model := strings.TrimSpace(opts.Model)
	if model == "" {
		model = m.defaultModel
	}
	if model == "" {
		return nil, errors.New("ollama model is not configured")
	}

	chatMessages := make([]chatMsg, 0, len(messages))
	for _, message := range messages {
		converted, err := toChatMessage(message)
		if err != nil {
			return nil, err
		}
		chatMessages = append(chatMessages, converted)
	}

	request := chatRequest{
		Model:    model,
		Messages: chatMessages,
		Stream:   false,
		Format:   formatSchema,
		Options: chatOptions{
			Stop:             opts.StopWords,
			NumPredict:       opts.MaxTokens,
			Temperature:      float32(opts.Temperature),
			TopK:             opts.TopK,
			TopP:             float32(opts.TopP),
			Seed:             opts.Seed,
			RepeatPenalty:    float32(opts.RepetitionPenalty),
			FrequencyPenalty: float32(opts.FrequencyPenalty),
			PresencePenalty:  float32(opts.PresencePenalty),
		},
	}

	baseURL := strings.TrimSpace(m.ollamaBaseURL)
	if baseURL == "" {
		baseURL = defaultBaseURL()
	}
	endpoint, err := url.Parse(baseURL)
	if err != nil {
		return nil, fmt.Errorf("invalid ollama base URL: %w", err)
	}

	payload, err := json.Marshal(request)
	if err != nil {
		return nil, fmt.Errorf("failed to encode ollama request: %w", err)
	}

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		endpoint.JoinPath("/api/chat").String(),
		bytes.NewReader(payload),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create ollama request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	client := m.httpClient
	if client == nil {
		client = ollamaHTTPClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to call ollama: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read ollama response: %w", err)
	}
	if resp.StatusCode >= http.StatusBadRequest {
		var status struct {
			Error string `json:"error"`
		}
		if err := json.Unmarshal(body, &status); err == nil && strings.TrimSpace(status.Error) != "" {
			return nil, fmt.Errorf("ollama returned status %d: %s", resp.StatusCode, status.Error)
		}
		return nil, fmt.Errorf("ollama returned status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	parsed, err := parseChatBody(body)
	if err != nil {
		return nil, fmt.Errorf("failed to parse ollama response: %w", err)
	}
	if msg := strings.TrimSpace(parsed.Error); msg != "" {
		return nil, errors.New(msg)
	}

	content := ""
	if parsed.Message != nil {
		content = parsed.Message.Content
	}
	return &llms.ContentResponse{
		Choices: []*llms.ContentChoice{
			{
				Content: content,
				GenerationInfo: map[string]any{
					"CompletionTokens": parsed.EvalCount,
					"PromptTokens":     parsed.PromptEvalCount,
					"TotalTokens":      parsed.EvalCount + parsed.PromptEvalCount,
				},
			},
		},
	}, nil
}

// Response parsing

func parseChatBody(body []byte) (chatResponse, error) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return chatResponse{}, errors.New("empty ollama response")
	}

	var parsed chatResponse
	if err := json.Unmarshal(trimmed, &parsed); err == nil {
		return parsed, nil
	}

	lines := bytes.Split(trimmed, []byte{'\n'})
	if len(lines) <= 1 {
		return chatResponse{}, fmt.Errorf("invalid JSON response: %s", string(trimmed))
	}

	aggregated := chatResponse{}
	parsedAny := false
	for _, line := range lines {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}

		var chunk chatResponse
		if err := json.Unmarshal(line, &chunk); err != nil {
			return chatResponse{}, err
		}
		parsedAny = true

		if msg := strings.TrimSpace(chunk.Error); msg != "" {
			aggregated.Error = msg
		}
		if chunk.Message != nil {
			if aggregated.Message == nil {
				aggregated.Message = &struct {
					Role    string `json:"role"`
					Content string `json:"content"`
				}{}
			}
			if role := strings.TrimSpace(chunk.Message.Role); role != "" {
				aggregated.Message.Role = role
			}
			aggregated.Message.Content += chunk.Message.Content
		}
		if chunk.PromptEvalCount > 0 {
			aggregated.PromptEvalCount = chunk.PromptEvalCount
		}
		if chunk.EvalCount > 0 {
			aggregated.EvalCount = chunk.EvalCount
		}
		aggregated.Done = aggregated.Done || chunk.Done
	}

	if !parsedAny {
		return chatResponse{}, errors.New("empty NDJSON ollama response")
	}
	return aggregated, nil
}

// Message conversion

func toChatMessage(message llms.MessageContent) (chatMsg, error) {
	out := chatMsg{Role: roleFromChatMessageType(message.Role)}

	textParts := make([]string, 0, 1)
	for _, part := range message.Parts {
		switch value := part.(type) {
		case llms.TextContent:
			if value.Text != "" {
				textParts = append(textParts, value.Text)
			}
		case llms.BinaryContent:
			out.Images = append(out.Images, value.Data)
		default:
			return chatMsg{}, fmt.Errorf("unsupported message part for ollama: %T", part)
		}
	}

	out.Content = strings.Join(textParts, "\n")
	return out, nil
}

func roleFromChatMessageType(role llms.ChatMessageType) string {
	switch role {
	case llms.ChatMessageTypeSystem:
		return "system"
	case llms.ChatMessageTypeAI, llms.ChatMessageType("assistant"):
		return "assistant"
	default:
		return "user"
	}
}

func defaultBaseURL() string {
	raw := strings.TrimSpace(os.Getenv("OLLAMA_HOST"))
	if raw == "" {
		return "http://127.0.0.1:11434"
	}
	if strings.Contains(raw, "://") {
		return raw
	}
	return "http://" + raw
}
