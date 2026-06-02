package agent

import (
	"strings"
	"testing"
	"time"

	rmodels "github.com/raykavin/gorag/pkg/models"
	"github.com/raykavin/nexus/internal/models"
	"github.com/raykavin/nexus/internal/port"
	"github.com/tmc/langchaingo/llms"
)

func TestValidateRequest(t *testing.T) {
	tests := []struct {
		name string
		req  *models.ChatRequest
		want error
	}{
		{name: "nil request", req: nil, want: ErrNilRequest},
		{name: "empty history", req: &models.ChatRequest{Text: "oi"}, want: ErrEmptyHistory},
		{name: "empty input", req: &models.ChatRequest{History: []models.HistoryItem{{Input: "x"}}, Text: "   "}, want: ErrEmptyInput},
		{name: "media only", req: &models.ChatRequest{History: []models.HistoryItem{{Input: "x"}}, Media: []models.MediaInput{{Type: "image", URL: "https://example.com/i.png"}}}, want: nil},
		{name: "valid", req: &models.ChatRequest{History: []models.HistoryItem{{Input: "x"}}, Text: "ok"}, want: nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateRequest(tt.req)
			if err != tt.want {
				t.Fatalf("validateRequest() error = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestUpdateTotalLatency(t *testing.T) {
	m := &metrics{}
	start := time.Now().Add(-5 * time.Millisecond)

	latency := updateTotalLatency(m, start)
	if latency <= 0 {
		t.Fatalf("latency must be > 0, got %d", latency)
	}

	if got := m.totalLatencyMs.Load(); got != latency {
		t.Fatalf("totalLatencyMs = %d, want %d", got, latency)
	}
}

func TestFinalizeOutput(t *testing.T) {
	if got := finalizeOutput("   "); got != "I was unable to complete your request." {
		t.Fatalf("unexpected fallback output: %q", got)
	}

	toolCall := `{"tool_call":{"name":"get_client","arguments":{"cpf_cnpj":"1"}}}`
	if got := finalizeOutput(toolCall); got != "Done, your request has been processed." {
		t.Fatalf("tool-call output was not normalized: %q", got)
	}

	fenced := "```json\n{\"a\":1}\n```"
	if got := finalizeOutput(fenced); got != "{\"a\":1}" {
		t.Fatalf("fenced output not stripped, got: %q", got)
	}
}

func TestParseInitialData(t *testing.T) {
	raw := `prefix {"protocol":"P1","name":"Ana","phone":"559999"} suffix`
	protocol, name, phone := parseInitialData(raw)
	if protocol != "P1" || name != "Ana" || phone != "559999" {
		t.Fatalf("unexpected parsed values: protocol=%q name=%q phone=%q", protocol, name, phone)
	}

	p2, n2, ph2 := parseInitialData("not-json")
	if p2 != "" || n2 != "" || ph2 != "" {
		t.Fatalf("expected empty values for invalid payload, got %q %q %q", p2, n2, ph2)
	}

	// Multi-line (pretty-printed) JSON must be parsed correctly.
	multiLine := "{\n  \"protocol\": \"P2\",\n  \"name\": \"Bruno\",\n  \"phone\": \"551199999\"\n}"
	p3, n3, ph3 := parseInitialData(multiLine)
	if p3 != "P2" || n3 != "Bruno" || ph3 != "551199999" {
		t.Fatalf("multi-line JSON: protocol=%q name=%q phone=%q", p3, n3, ph3)
	}

	// Escaped quote inside a string value must not confuse depth tracking.
	escaped := `{"protocol":"P\"3","name":"Clara","phone":"5500"}`
	p4, n4, ph4 := parseInitialData(escaped)
	if p4 != `P"3` || n4 != "Clara" || ph4 != "5500" {
		t.Fatalf("escaped-quote JSON: protocol=%q name=%q phone=%q", p4, n4, ph4)
	}
}

func TestRenderSystemPromptWithNow(t *testing.T) {
	systemPrompt := "Cliente: {{client_name}} | Protocolo: {{protocol}} | Data: {{current_date}}"
	initialData := `{"protocol":"P-001","name":"Ana","phone":"5594999999999"}`
	now := time.Date(2026, time.February, 25, 11, 30, 0, 0, time.UTC)

	got := buildSystemPrompt(systemPrompt, initialData, "", now)

	if strings.Contains(got, "{{client_name}}") ||
		strings.Contains(got, "{{protocol}}") ||
		strings.Contains(got, "{{current_date}}") {
		t.Fatalf("expected placeholders to be replaced, got: %q", got)
	}
	if !strings.Contains(got, "Ana") || !strings.Contains(got, "P-001") {
		t.Fatalf("expected session values in prompt, got: %q", got)
	}
	if !strings.Contains(got, "2026-02-25") {
		t.Fatalf("expected formatted date in prompt, got: %q", got)
	}
}

func TestEstimateTotalTokens(t *testing.T) {
	messages := []models.Message{{Content: "abcd"}, {Content: "abcdef"}}
	got := estimateTotalTokens(messages, "1234")
	if got != 4 { // (4 + 6 + 4) / 4 = 14/4 => ceil = 4
		t.Fatalf("estimateTotalTokens() = %d, want 4", got)
	}
}

func TestToolLogMappings(t *testing.T) {
	logs := []models.ToolCallLog{{Name: "a", Input: "{}", Output: "{\"ok\":true}", Success: true}}
	ragLogs := toRAGToolCallLogs(logs)
	if len(ragLogs) != 1 || ragLogs[0].Name != "a" {
		t.Fatalf("unexpected rag log mapping: %+v", ragLogs)
	}

	modelLogs := toModelToolCallLogs(ragLogs)
	if len(modelLogs) != 1 || modelLogs[0].Output != "{\"ok\":true}" {
		t.Fatalf("unexpected model log mapping: %+v", modelLogs)
	}
}

func TestBuildCachedChatResponse(t *testing.T) {
	cached := &rmodels.ChatResponse{
		Output:    "ok",
		ToolCalls: []rmodels.ToolCallLog{{Name: "get_client", Success: true}},
		RAGUsed:   true,
		CacheHit:  false,
		Latency:   0,
	}

	resp := buildCachedChatResponse(cached, 12)
	if !resp.CacheHit || resp.Latency != 12 {
		t.Fatalf("expected cache metadata to be updated, got cacheHit=%v latency=%d", resp.CacheHit, resp.Latency)
	}
	if len(resp.ToolCalls) != 1 || resp.ToolCalls[0].Name != "get_client" {
		t.Fatalf("expected mapped tool logs, got %+v", resp.ToolCalls)
	}
}

func TestToLLMMessagesNativeToolParts(t *testing.T) {
	msgs := []models.Message{
		{
			Role:          "assistant",
			Name:          "get_client",
			ToolCallID:    "call_1",
			ToolArguments: `{"cpf_cnpj":"1"}`,
		},
		{
			Role:       "tool",
			Name:       "get_client",
			Content:    `{"success":true}`,
			ToolCallID: "call_1",
		},
	}

	out := toLLMMessages(msgs, LLMProviderOpenAI)
	if len(out) != 2 {
		t.Fatalf("expected 2 messages, got %d", len(out))
	}
	if out[0].Role != llms.ChatMessageType("assistant") {
		t.Fatalf("expected first role assistant, got %s", out[0].Role)
	}
	if len(out[0].Parts) != 1 {
		t.Fatalf("expected first message to have 1 part, got %d", len(out[0].Parts))
	}
	if _, ok := out[0].Parts[0].(llms.ToolCall); !ok {
		t.Fatalf("expected first part to be ToolCall, got %T", out[0].Parts[0])
	}

	if out[1].Role != llms.ChatMessageTypeTool {
		t.Fatalf("expected second role tool, got %s", out[1].Role)
	}
	if len(out[1].Parts) != 1 {
		t.Fatalf("expected second message to have 1 part, got %d", len(out[1].Parts))
	}
	if _, ok := out[1].Parts[0].(llms.ToolCallResponse); !ok {
		t.Fatalf("expected second part to be ToolCallResponse, got %T", out[1].Parts[0])
	}
}

func TestToLLMMessagesImagePartByProvider(t *testing.T) {
	msgs := []models.Message{
		{
			Role:    "user",
			Content: "describe this image",
			Media: []models.MessageMedia{
				{
					Type:     "image",
					MIMEType: "image/png",
					URL:      "https://example.com/img.png",
					Data:     []byte{0x89, 0x50},
				},
			},
		},
	}

	openAIOut := toLLMMessages(msgs, LLMProviderOpenAI)
	if len(openAIOut) != 1 || len(openAIOut[0].Parts) != 2 {
		t.Fatalf("expected openai message with text+image parts, got %+v", openAIOut)
	}
	if _, ok := openAIOut[0].Parts[1].(llms.ImageURLContent); !ok {
		t.Fatalf("expected image url part for openai, got %T", openAIOut[0].Parts[1])
	}

	ollamaOut := toLLMMessages(msgs, LLMProviderOllama)
	if len(ollamaOut) != 1 || len(ollamaOut[0].Parts) != 2 {
		t.Fatalf("expected ollama message with text+binary parts, got %+v", ollamaOut)
	}
	if _, ok := ollamaOut[0].Parts[1].(llms.BinaryContent); !ok {
		t.Fatalf("expected binary part for ollama, got %T", ollamaOut[0].Parts[1])
	}
}

func TestBuildRequestCacheKeyWithMedia(t *testing.T) {
	reqA := &models.ChatRequest{
		Text: "analyze this",
		Media: []models.MediaInput{
			{Type: "image", Data: "aGVsbG8=", MIMEType: "image/png"},
		},
	}
	reqB := &models.ChatRequest{
		Text: "analyze this",
		Media: []models.MediaInput{
			{Type: "image", Data: "d29ybGQ=", MIMEType: "image/png"},
		},
	}

	keyA := buildRequestCacheKey(reqA)
	keyB := buildRequestCacheKey(reqB)
	if keyA == keyB {
		t.Fatalf("expected different cache keys for different media payloads")
	}
}

func TestNormalizeRoutingMode(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		want    port.LLMRoutingMode
		wantErr bool
	}{
		{name: "empty defaults to both", in: "", want: port.LLMRoutingModeBoth},
		{name: "both", in: "both", want: port.LLMRoutingModeBoth},
		{name: "timeout", in: "timeout", want: port.LLMRoutingModeTimeout},
		{name: "sessions", in: "sessions", want: port.LLMRoutingModeSessions},
		{name: "invalid", in: "invalid", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := normalizeRoutingMode(tt.in)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error for input %q", tt.in)
				}
				return
			}
			if err != nil {
				t.Fatalf("normalizeRoutingMode() error = %v", err)
			}
			if got != tt.want {
				t.Fatalf("normalizeRoutingMode() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestOrderedProvidersForInferenceSessionsMode(t *testing.T) {
	ollamaRuntime := &providerRuntime{name: LLMProviderOllama}
	openAIRuntime := &providerRuntime{name: LLMProviderOpenAI}
	ollamaRuntime.activeSession.Add(2)
	openAIRuntime.activeSession.Add(1)

	a := &Agent{
		cfg: Config{
			LLMRoutingEnabled:               true,
			LLMRoutingLoadBalancingSessions: 2,
		},
		providers: map[LLMProvider]*providerRuntime{
			LLMProviderOllama: ollamaRuntime,
			LLMProviderOpenAI: openAIRuntime,
		},
		providerPriority: []LLMProvider{LLMProviderOllama, LLMProviderOpenAI},
		routingMode:      port.LLMRoutingModeSessions,
	}

	ordered := a.orderedProvidersForInference("", nil)
	if len(ordered) != 2 {
		t.Fatalf("expected 2 providers, got %d", len(ordered))
	}
	if ordered[0].name != LLMProviderOpenAI {
		t.Fatalf("expected openai first due session overflow, got %s", ordered[0].name)
	}
}

func TestOrderedProvidersForInferenceAllOverLimitKeepsPriority(t *testing.T) {
	ollamaRuntime := &providerRuntime{name: LLMProviderOllama}
	openAIRuntime := &providerRuntime{name: LLMProviderOpenAI}
	ollamaRuntime.activeSession.Add(2)
	openAIRuntime.activeSession.Add(2)

	a := &Agent{
		cfg: Config{
			LLMRoutingEnabled:               true,
			LLMRoutingMode:                  string(port.LLMRoutingModeBoth),
			LLMRoutingLoadBalancingSessions: 2,
		},
		providerPriority: []LLMProvider{LLMProviderOllama, LLMProviderOpenAI},
		providers: map[LLMProvider]*providerRuntime{
			LLMProviderOllama: ollamaRuntime,
			LLMProviderOpenAI: openAIRuntime,
		},
	}

	ordered := a.orderedProvidersForInference("", nil)
	if len(ordered) != 2 {
		t.Fatalf("expected 2 providers, got %d", len(ordered))
	}
	if ordered[0].name != LLMProviderOllama || ordered[1].name != LLMProviderOpenAI {
		t.Fatalf("expected original priority order, got %s -> %s", ordered[0].name, ordered[1].name)
	}
}

func TestOrderedProvidersForInferencePinningSessionPrioritizesPinned(t *testing.T) {
	ollamaRuntime := &providerRuntime{name: LLMProviderOllama}
	openAIRuntime := &providerRuntime{name: LLMProviderOpenAI}
	ollamaRuntime.activeSession.Add(2)
	openAIRuntime.activeSession.Add(1)

	a := &Agent{
		cfg: Config{
			LLMRoutingPinningSession:        true,
			LLMRoutingEnabled:               true,
			LLMRoutingMode:                  string(port.LLMRoutingModeSessions),
			LLMRoutingLoadBalancingSessions: 2,
		},
		providerPriority: []LLMProvider{LLMProviderOllama, LLMProviderOpenAI},
		providers: map[LLMProvider]*providerRuntime{
			LLMProviderOllama: ollamaRuntime,
			LLMProviderOpenAI: openAIRuntime,
		},
		sessionProviders: newBoundedSessionCache(0, 0),
	}
	a.sessionProviders.store("protocol:123", LLMProviderOllama)

	ordered := a.orderedProvidersForInference("protocol:123", nil)
	if len(ordered) != 2 {
		t.Fatalf("expected 2 providers, got %d", len(ordered))
	}
	if ordered[0].name != LLMProviderOllama {
		t.Fatalf("expected pinned provider first, got %s", ordered[0].name)
	}
}

func TestOrderedProvidersForInferenceFiltersByCapabilities(t *testing.T) {
	ollamaRuntime := &providerRuntime{name: LLMProviderOllama}
	openAIRuntime := &providerRuntime{name: LLMProviderOpenAI}

	a := &Agent{
		providerPriority: []LLMProvider{LLMProviderOllama, LLMProviderOpenAI},
		providers: map[LLMProvider]*providerRuntime{
			LLMProviderOllama: ollamaRuntime,
			LLMProviderOpenAI: openAIRuntime,
		},
		providerCapabilities: map[LLMProvider]map[port.LLMCapability]struct{}{
			LLMProviderOllama: {
				port.LLMCapabilityText: {},
			},
			LLMProviderOpenAI: {
				port.LLMCapabilityText:  {},
				port.LLMCapabilityImage: {},
			},
		},
	}

	required := map[port.LLMCapability]struct{}{
		port.LLMCapabilityText:  {},
		port.LLMCapabilityImage: {},
	}
	ordered := a.orderedProvidersForInference("", required)
	if len(ordered) != 1 {
		t.Fatalf("expected only one provider for image capability, got %d", len(ordered))
	}
	if ordered[0].name != LLMProviderOpenAI {
		t.Fatalf("expected openai for image capability, got %s", ordered[0].name)
	}
}

func TestNormalizeProviderCapabilities(t *testing.T) {
	raw := map[string][]port.LLMCapability{
		"openai": {port.LLMCapabilityText, port.LLMCapabilityAudio, port.LLMCapabilityImage},
		"ollama": {port.LLMCapabilityText},
	}

	normalized := normalizeProviderCapabilities(
		raw,
		[]LLMProvider{LLMProviderOpenAI, LLMProviderOllama},
	)

	openAICaps, ok := normalized[LLMProviderOpenAI]
	if !ok {
		t.Fatalf("expected openai capabilities")
	}
	if _, ok := openAICaps[port.LLMCapabilityText]; !ok {
		t.Fatalf("expected text capability for openai")
	}
	if _, ok := openAICaps[port.LLMCapabilityAudio]; !ok {
		t.Fatalf("expected audio capability for openai")
	}
	if _, ok := openAICaps[port.LLMCapabilityImage]; !ok {
		t.Fatalf("expected image capability for openai")
	}
}

func TestRequiredCapabilitiesFromRequest(t *testing.T) {
	req := &models.ChatRequest{
		Text: "analyze",
		Media: []models.MediaInput{
			{Type: "image", URL: "https://example.com/img.png"},
			{Type: "audio", Data: "aGVsbG8="},
		},
	}
	caps := requiredCapabilitiesFromRequest(req)
	if _, ok := caps[port.LLMCapabilityText]; !ok {
		t.Fatalf("expected text capability")
	}
	if _, ok := caps[port.LLMCapabilityImage]; !ok {
		t.Fatalf("expected image capability")
	}
	if _, ok := caps[port.LLMCapabilityAudio]; !ok {
		t.Fatalf("expected audio capability")
	}
}

func TestResolveSessionKey(t *testing.T) {
	key := resolveSessionKey(&models.ChatRequest{
		History: []models.HistoryItem{{Input: `{"protocol":"ABC-123","phone":"5511999999999"}`}},
		Text:    "hello",
	})
	if key != "protocol:abc-123" {
		t.Fatalf("unexpected session key: %s", key)
	}

	fallback := resolveSessionKey(&models.ChatRequest{
		History: []models.HistoryItem{{Input: "raw-initial-data"}},
		Text:    "hello",
	})
	if fallback == "" {
		t.Fatalf("expected fallback session key, got empty")
	}
	if fallback == "raw-initial-data" {
		t.Fatalf("expected hashed fallback session key, got raw input")
	}
}

const testDocumentIdentifierPrompt = "document_identifier: classifique o documento anexado."

func TestApplyDocumentIdentifier_NoMedia(t *testing.T) {
	got := applyDocumentIdentifier("cliente sem anexo", []models.MessageMedia{
		{Type: "audio", MIMEType: "audio/mpeg"},
	}, testDocumentIdentifierPrompt)
	if got != "cliente sem anexo" {
		t.Fatalf("unexpected mutation without identifiable media: %q", got)
	}
}

func TestApplyDocumentIdentifier_WithImage(t *testing.T) {
	got := applyDocumentIdentifier("paguei agora", []models.MessageMedia{
		{Type: "image", MIMEType: "image/png"},
	}, testDocumentIdentifierPrompt)
	if !strings.Contains(got, "paguei agora") {
		t.Fatalf("expected original user text in output, got: %q", got)
	}
	if !strings.Contains(got, testDocumentIdentifierPrompt) {
		t.Fatalf("expected document identifier prompt to be appended, got: %q", got)
	}
}

func TestApplyDocumentIdentifier_ImageOnly(t *testing.T) {
	got := applyDocumentIdentifier("", []models.MessageMedia{
		{Type: "image", MIMEType: "image/jpeg"},
	}, testDocumentIdentifierPrompt)
	if strings.TrimSpace(got) == "" {
		t.Fatalf("expected prompt when message has only image")
	}
	if !strings.Contains(got, testDocumentIdentifierPrompt) {
		t.Fatalf("expected document identifier prompt in output, got: %q", got)
	}
}

func TestApplyDocumentIdentifier_WithDocumentPDF(t *testing.T) {
	got := applyDocumentIdentifier("segue anexo", []models.MessageMedia{
		{Type: "document", MIMEType: "application/pdf"},
	}, testDocumentIdentifierPrompt)
	if !strings.Contains(got, testDocumentIdentifierPrompt) {
		t.Fatalf("expected document identifier prompt for PDF attachments, got: %q", got)
	}
}

func TestApplyDocumentIdentifier_EmptyPrompt(t *testing.T) {
	got := applyDocumentIdentifier("paguei agora", []models.MessageMedia{
		{Type: "image", MIMEType: "image/png"},
	}, "")
	if got != "paguei agora" {
		t.Fatalf("expected no change when prompt is empty, got: %q", got)
	}
}
