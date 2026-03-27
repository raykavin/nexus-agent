package streaming

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	agentpkg "github.com/raykavin/nexus/internal/agent"
	"github.com/raykavin/nexus/internal/models"
	"github.com/tmc/langchaingo/llms"
)

type fakeLLM struct {
	response *llms.ContentResponse
	err      error
	tokens   []string
}

func (f *fakeLLM) GenerateContent(
	ctx context.Context,
	_ []llms.MessageContent,
	options ...llms.CallOption,
) (*llms.ContentResponse, error) {
	if f.err != nil {
		return nil, f.err
	}

	resolved := llms.CallOptions{}
	for _, opt := range options {
		if opt != nil {
			opt(&resolved)
		}
	}
	if resolved.StreamingFunc != nil {
		for _, tok := range f.tokens {
			_ = resolved.StreamingFunc(ctx, []byte(tok))
		}
	}
	if f.response != nil {
		return f.response, nil
	}
	return &llms.ContentResponse{Choices: []*llms.ContentChoice{{Content: "ok"}}}, nil
}

func (f *fakeLLM) Call(_ context.Context, _ string, _ ...llms.CallOption) (string, error) {
	return "ok", nil
}

type fakeTool struct {
	name        string
	description string
	output      string
	err         error
}

func (t fakeTool) Name() string { return t.name }
func (t fakeTool) Description() string {
	if t.description == "" {
		return "fake tool"
	}
	return t.description
}
func (t fakeTool) Call(_ context.Context, _ string) (string, error) {
	if t.err != nil {
		return "", t.err
	}
	if t.output != "" {
		return t.output, nil
	}
	return `{"ok":true}`, nil
}

type noFlushWriter struct {
	headers http.Header
	status  int
	body    strings.Builder
}

func (w *noFlushWriter) Header() http.Header {
	if w.headers == nil {
		w.headers = make(http.Header)
	}
	return w.headers
}
func (w *noFlushWriter) Write(p []byte) (int, error) { return w.body.Write(p) }
func (w *noFlushWriter) WriteHeader(statusCode int)  { w.status = statusCode }

func newToolCaller(t *testing.T) *agentpkg.ToolCaller {
	t.Helper()
	defs := []agentpkg.ToolDef{
		{
			Tool: fakeTool{name: "echo", output: `{"result":"done"}`},
			Schema: agentpkg.JSONSchema{
				Type:                 "object",
				Properties:           map[string]models.SchemaField{},
				Required:             []string{},
				AdditionalProperties: true,
			},
			Description: "echo tool",
		},
	}
	return agentpkg.NewToolCaller(defs, agentpkg.LLMProviderOpenAI, false, 2)
}

func TestNewStreamer(t *testing.T) {
	s := NewStreamer(&fakeLLM{})
	if s == nil {
		t.Fatal("expected streamer instance")
	}
}

func TestValidate(t *testing.T) {
	var nilStreamer *Streamer
	if _, err := nilStreamer.validate(httptest.NewRecorder(), newToolCaller(t)); !errors.Is(err, ErrNilLLM) {
		t.Fatalf("expected ErrNilLLM for nil streamer, got %v", err)
	}

	s := NewStreamer(nil)
	if _, err := s.validate(httptest.NewRecorder(), newToolCaller(t)); !errors.Is(err, ErrNilLLM) {
		t.Fatalf("expected ErrNilLLM for nil llm, got %v", err)
	}

	s = NewStreamer(&fakeLLM{})
	if _, err := s.validate(httptest.NewRecorder(), nil); !errors.Is(err, ErrNilToolCaller) {
		t.Fatalf("expected ErrNilToolCaller, got %v", err)
	}

	if _, err := s.validate(&noFlushWriter{}, newToolCaller(t)); !errors.Is(err, ErrWriterWithoutFlusher) {
		t.Fatalf("expected ErrWriterWithoutFlusher, got %v", err)
	}
}

func TestGenerateStepHandlesEmptyResponse(t *testing.T) {
	s := NewStreamer(&fakeLLM{response: &llms.ContentResponse{Choices: nil}})
	tc := newToolCaller(t)
	w := httptest.NewRecorder()

	_, _, err := s.generateStep(context.Background(), w, w, []models.Message{{Role: "user", Content: "hi"}}, tc)
	if !errors.Is(err, ErrEmptyModelResponse) {
		t.Fatalf("expected ErrEmptyModelResponse, got %v", err)
	}
}

func TestGenerateStepUsesStreamedFallbackText(t *testing.T) {
	s := NewStreamer(&fakeLLM{
		tokens:   []string{"hello", " world"},
		response: &llms.ContentResponse{Choices: []*llms.ContentChoice{{Content: ""}}},
	})
	tc := newToolCaller(t)
	w := httptest.NewRecorder()

	resp, text, err := s.generateStep(context.Background(), w, w, []models.Message{{Role: "user", Content: "hi"}}, tc)
	if err != nil {
		t.Fatalf("generate step: %v", err)
	}
	if resp == nil || len(resp.Choices) != 1 {
		t.Fatalf("unexpected response: %+v", resp)
	}
	if text != "hello world" {
		t.Fatalf("expected streamed fallback text, got %q", text)
	}
	if got := w.Body.String(); !strings.Contains(got, "\"token\":\"hello\"") {
		t.Fatalf("expected streamed sse token in output, got %q", got)
	}
}

func TestExecuteToolCallsHelpers(t *testing.T) {
	tc := newToolCaller(t)
	working := []models.Message{{Role: "user", Content: "start"}}
	logs := []models.ToolCallLog{}
	w := httptest.NewRecorder()

	used, err := executeToolCalls(context.Background(), tc, nil, "", &working, &logs, w, w)
	if err != nil || used {
		t.Fatalf("expected nil choice to be ignored, used=%v err=%v", used, err)
	}

	used, err = executeJSONToolCall(context.Background(), tc, "plain text", &working, &logs, w, w)
	if err != nil || used {
		t.Fatalf("expected plain text not to trigger tool call, used=%v err=%v", used, err)
	}

	toolCallText := `{"tool_call":{"name":"echo","arguments":{"id":1}}}`
	used, err = executeJSONToolCall(context.Background(), tc, toolCallText, &working, &logs, w, w)
	if err != nil {
		t.Fatalf("execute json tool call: %v", err)
	}
	if !used {
		t.Fatal("expected json tool call to be used")
	}
	if len(logs) == 0 {
		t.Fatal("expected tool logs to be appended")
	}
	if len(working) < 3 {
		t.Fatalf("expected assistant+tool messages appended, got %d", len(working))
	}
}

func TestExecuteNativeToolCalls(t *testing.T) {
	tc := newToolCaller(t)
	working := []models.Message{{Role: "user", Content: "start"}}
	logs := []models.ToolCallLog{}

	choice := &llms.ContentChoice{
		ToolCalls: []llms.ToolCall{
			{
				ID: "",
				FunctionCall: &llms.FunctionCall{
					Name:      "echo",
					Arguments: `{"id":1}`,
				},
			},
		},
	}

	w := httptest.NewRecorder()
	used, err := executeNativeToolCalls(context.Background(), tc, choice, &working, &logs, w, w)
	if err != nil {
		t.Fatalf("execute native tool calls: %v", err)
	}
	if !used {
		t.Fatal("expected native tool calls to be used")
	}
	if len(logs) != 1 {
		t.Fatalf("expected one tool log, got %d", len(logs))
	}
	if len(working) < 3 {
		t.Fatalf("expected assistant+tool messages appended, got %d", len(working))
	}
	if working[1].ToolCallID != "tool_call_1" {
		t.Fatalf("expected autogenerated tool call id, got %q", working[1].ToolCallID)
	}
}

func TestWriteSSEHelpers(t *testing.T) {
	w := httptest.NewRecorder()

	if err := writeProgressSSE(w, w, map[string]any{"done": true, "token": "x"}); err != nil {
		t.Fatalf("write progress sse: %v", err)
	}
	if !strings.HasPrefix(w.Body.String(), "data: ") {
		t.Fatalf("unexpected sse payload: %q", w.Body.String())
	}

	w = httptest.NewRecorder()
	if err := writeFinalSSE(w, w, time.Now().Add(-50*time.Millisecond), []models.ToolCallLog{{Name: "echo"}}); err != nil {
		t.Fatalf("write final sse: %v", err)
	}
	if !strings.Contains(w.Body.String(), `"done":true`) {
		t.Fatalf("expected done=true in final payload: %q", w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"tool_calls"`) {
		t.Fatalf("expected tool_calls in final payload: %q", w.Body.String())
	}

	w = httptest.NewRecorder()
	if err := writeErrorSSE(w, w, errors.New("boom"), nil, time.Now()); err != nil {
		t.Fatalf("write error sse: %v", err)
	}
	if !strings.Contains(w.Body.String(), `"error":"boom"`) {
		t.Fatalf("expected error field in payload: %q", w.Body.String())
	}

	payload := map[string]any{}
	payload["invalid"] = func() {}
	if err := writeProgressSSE(httptest.NewRecorder(), httptest.NewRecorder(), payload); err == nil {
		t.Fatal("expected marshal error for non-serializable payload")
	}
}

func TestStreamResponseValidationErrors(t *testing.T) {
	tc := newToolCaller(t)
	ctx := context.Background()
	messages := []models.Message{{Role: "user", Content: "hi"}}

	s := NewStreamer(nil)
	if err := s.StreamResponse(ctx, httptest.NewRecorder(), messages, tc); !errors.Is(err, ErrNilLLM) {
		t.Fatalf("expected ErrNilLLM, got %v", err)
	}

	s = NewStreamer(&fakeLLM{})
	if err := s.StreamResponse(ctx, httptest.NewRecorder(), messages, nil); !errors.Is(err, ErrNilToolCaller) {
		t.Fatalf("expected ErrNilToolCaller, got %v", err)
	}
}

func TestWriteSSEProducesValidJSON(t *testing.T) {
	w := httptest.NewRecorder()
	if err := writeProgressSSE(w, w, map[string]any{"key": "value"}); err != nil {
		t.Fatalf("write progress sse: %v", err)
	}

	line := strings.TrimSpace(strings.TrimPrefix(w.Body.String(), "data: "))
	line = strings.TrimSuffix(line, "\n")
	line = strings.TrimSpace(line)
	line = strings.TrimSuffix(line, "\n")

	var parsed map[string]any
	if err := json.Unmarshal([]byte(line), &parsed); err != nil {
		t.Fatalf("expected valid json payload, got %q (%v)", line, err)
	}
	if parsed["key"] != "value" {
		t.Fatalf("unexpected parsed payload: %+v", parsed)
	}
}

func TestNoFlushWriterImplementsResponseWriter(t *testing.T) {
	var _ http.ResponseWriter = (*noFlushWriter)(nil)
	w := &noFlushWriter{}
	_, _ = io.WriteString(w, "x")
	if got := w.body.String(); got != "x" {
		t.Fatalf("unexpected body: %q", got)
	}
}
