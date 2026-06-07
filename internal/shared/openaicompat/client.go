package openaicompat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/raykavin/nexus/internal/models"
	"github.com/raykavin/nexus/internal/port"
	"github.com/tmc/langchaingo/llms"
	"github.com/tmc/langchaingo/llms/openai"
)

const (
	defaultAudioTranscriptionModel = "whisper-1"
	maxTranscriptionResponseBytes  = 1 << 20 // 1 MB
	defaultHTTPTimeout             = 60 * time.Second
)

// DefaultOpenAICompatSchemaTemplate is the shared request-schema template for
// all OpenAI-compatible backends (openai, openrouter).
const DefaultOpenAICompatSchemaTemplate = `{
  "generated_at": "{{ .GeneratedAt }}",
  "provider": "{{ .Provider }}",
  "model": "{{ .Model }}",
  "stage": "{{ .Stage }}",
  "stream": {{ .Stream }},
  "request": {
    "endpoint": "/chat/completions",
    "model": "{{ .Options.Model }}",
    "temperature": {{ .Options.Temperature }},
    "max_tokens": {{ .Options.MaxTokens }}
  },
  "messages": []
}
`

var audioExtensions = map[string]string{
	"audio/mpeg":  ".mp3",
	"audio/wav":   ".wav",
	"audio/x-wav": ".wav",
	"audio/ogg":   ".ogg",
	"audio/mp4":   ".m4a",
	"audio/webm":  ".webm",
	"audio/flac":  ".flac",
}

var defaultHTTPClient = &http.Client{Timeout: defaultHTTPTimeout}

// NewLLM builds an OpenAI-compatible chat model with optional custom headers.
func NewLLM(
	providerName string,
	cfg port.LLMProviderConfig,
	defaultBaseURL string,
	headers map[string]string,
) (llms.Model, error) {
	options := make([]openai.Option, 0, 4)
	if model := strings.TrimSpace(cfg.GetModel()); model != "" {
		options = append(options, openai.WithModel(model))
	}
	if baseURL := resolveBaseURL(cfg.GetBaseURL(), defaultBaseURL); baseURL != "" {
		options = append(options, openai.WithBaseURL(baseURL))
	}
	if apiKey := strings.TrimSpace(cfg.GetAPIKey()); apiKey != "" {
		options = append(options, openai.WithToken(apiKey))
	}
	if client := NewHTTPClient(headers); client != nil {
		options = append(options, openai.WithHTTPClient(client))
	}

	llm, err := openai.New(options...)
	if err != nil {
		return nil, fmt.Errorf("provider %s: %w", providerName, err)
	}
	return llm, nil
}

// CallOptions returns provider defaults for OpenAI-compatible backends.
func CallOptions(cfg port.LLMProviderConfig) []llms.CallOption {
	opts := make([]llms.CallOption, 0, 3)
	if model := strings.TrimSpace(cfg.GetModel()); model != "" {
		opts = append(opts, llms.WithModel(model))
	}
	if maxTokens := cfg.GetMaxTokens(); maxTokens > 0 {
		opts = append(opts, llms.WithMaxTokens(maxTokens))
	}
	opts = append(opts, llms.WithTemperature(cfg.GetTemperature()))
	return opts
}

// TranscribeAudio sends an audio transcription request to an OpenAI-compatible API.
func TranscribeAudio(
	ctx context.Context,
	providerName string,
	cfg port.LLMProviderConfig,
	media models.MessageMedia,
	defaultBaseURL string,
	headers map[string]string,
) (string, error) {
	if len(media.Data) == 0 {
		return "", errors.New("media payload is empty")
	}

	apiKey := strings.TrimSpace(cfg.GetAPIKey())
	if apiKey == "" {
		return "", errors.New("missing API key")
	}

	body, contentType, err := buildTranscriptionPayload(media)
	if err != nil {
		return "", err
	}

	endpoint, err := url.JoinPath(resolveBaseURL(cfg.GetBaseURL(), defaultBaseURL), "/audio/transcriptions")
	if err != nil {
		return "", fmt.Errorf("failed joining transcription path: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, body)
	if err != nil {
		return "", fmt.Errorf("failed creating transcription request: %w", err)
	}

	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Accept", "application/json")
	for key, value := range headers {
		if strings.TrimSpace(value) != "" {
			req.Header.Set(key, value)
		}
	}

	resp, err := defaultHTTPClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("transcription request failed: %w", err)
	}
	defer resp.Body.Close()

	rawBody, err := io.ReadAll(io.LimitReader(resp.Body, maxTranscriptionResponseBytes))
	if err != nil {
		return "", fmt.Errorf("failed reading transcription response: %w", err)
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return "", fmt.Errorf(
			"transcription request failed with provider %s and status %d: %s",
			providerName,
			resp.StatusCode,
			parseAPIError(rawBody),
		)
	}

	var parsed struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(rawBody, &parsed); err != nil {
		return "", fmt.Errorf("failed decoding transcription response: %w", err)
	}
	if text := strings.TrimSpace(parsed.Text); text != "" {
		return text, nil
	}
	return "", errors.New("empty transcription response")
}

// NewHTTPClient creates an http.Client that injects the given headers into every request.
func NewHTTPClient(headers map[string]string) *http.Client {
	if len(headers) == 0 {
		return nil
	}
	return &http.Client{
		Timeout: defaultHTTPTimeout,
		Transport: &headersRoundTripper{
			base:    http.DefaultTransport,
			headers: headers,
		},
	}
}

func resolveBaseURL(raw, fallback string) string {
	if baseURL := strings.TrimSpace(raw); baseURL != "" {
		return baseURL
	}
	return strings.TrimSpace(fallback)
}

func buildTranscriptionPayload(media models.MessageMedia) (*bytes.Buffer, string, error) {
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)

	filePart, err := writer.CreateFormFile("file", resolveAudioFilename(media))
	if err != nil {
		return nil, "", fmt.Errorf("failed building transcription payload: %w", err)
	}
	if _, err := filePart.Write(media.Data); err != nil {
		return nil, "", fmt.Errorf("failed writing audio payload: %w", err)
	}
	if err := writer.WriteField("model", defaultAudioTranscriptionModel); err != nil {
		return nil, "", fmt.Errorf("failed writing transcription model field: %w", err)
	}
	if err := writer.WriteField("response_format", "json"); err != nil {
		return nil, "", fmt.Errorf("failed writing transcription response format: %w", err)
	}
	if err := writer.Close(); err != nil {
		return nil, "", fmt.Errorf("failed finalizing transcription payload: %w", err)
	}

	return body, writer.FormDataContentType(), nil
}

func resolveAudioFilename(media models.MessageMedia) string {
	if name := strings.TrimSpace(media.Name); name != "" {
		return name
	}
	ext, ok := audioExtensions[strings.ToLower(strings.TrimSpace(media.MIMEType))]
	if !ok {
		ext = ".bin"
	}
	return "audio_input" + ext
}

func parseAPIError(body []byte) string {
	var parsed struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return strings.TrimSpace(string(body))
	}
	if msg := strings.TrimSpace(parsed.Error.Message); msg != "" {
		return msg
	}
	return strings.TrimSpace(string(body))
}

type headersRoundTripper struct {
	base    http.RoundTripper
	headers map[string]string
}

func (rt *headersRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	if req == nil {
		return nil, errors.New("nil request")
	}

	base := rt.base
	if base == nil {
		base = http.DefaultTransport
	}
	if len(rt.headers) == 0 {
		return base.RoundTrip(req)
	}

	cloned := req.Clone(req.Context())
	cloned.Header = req.Header.Clone()
	for key, value := range rt.headers {
		if strings.TrimSpace(value) != "" {
			cloned.Header.Set(key, value)
		}
	}
	return base.RoundTrip(cloned)
}
