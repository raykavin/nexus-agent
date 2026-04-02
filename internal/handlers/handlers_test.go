package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/raykavin/nexus/internal/agent"
	"github.com/raykavin/nexus/internal/models"
	"github.com/raykavin/nexus/internal/streaming"
)

func newJSONContext(body string) (*gin.Context, *httptest.ResponseRecorder) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/chat", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	return c, w
}

func TestBindAndValidateRequestSuccess(t *testing.T) {
	gin.SetMode(gin.TestMode)
	payload := `{"history":[{"input":"hello","output":"hi"}],"text":"question","media":[{"type":"document","data":"aGVsbG8="}]}`
	c, _ := newJSONContext(payload)

	req, err := bindAndValidateRequest(c)
	if err != nil {
		t.Fatalf("unexpected validation error: %v", err)
	}
	if req.Text != "question" {
		t.Fatalf("unexpected text: %q", req.Text)
	}
	if len(req.Media) != 1 || req.Media[0].Type != "document" {
		t.Fatalf("unexpected media payload: %+v", req.Media)
	}
}

func TestBindAndValidateRequestErrors(t *testing.T) {
	gin.SetMode(gin.TestMode)

	tests := []struct {
		name    string
		body    string
		errText string
	}{
		{name: "invalid_json", body: `{"history":`, errText: errInvalidPayload},
		{name: "empty_input", body: `{"history":[{"input":"x","output":"y"}],"text":""}`, errText: errEmptyInput},
		{name: "empty_history", body: `{"history":[],"text":"hello"}`, errText: errEmptyHistory},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := newJSONContext(tt.body)
			_, err := bindAndValidateRequest(c)
			if err == nil {
				t.Fatal("expected validation error")
			}
			if err.Error() != tt.errText {
				t.Fatalf("unexpected error: got %q want %q", err.Error(), tt.errText)
			}
		})
	}
}

func TestValidateStreamDependencies(t *testing.T) {
	if err := validateStreamDependencies(nil, nil); err == nil || err.Error() != "streamer is not initialized" {
		t.Fatalf("unexpected nil streamer error: %v", err)
	}

	streamer := streaming.NewStreamer(nil)
	if err := validateStreamDependencies(streamer, nil); err == nil || err.Error() != "agent is not initialized" {
		t.Fatalf("unexpected nil agent error: %v", err)
	}

	if err := validateStreamDependencies(streamer, &agent.Agent{}); err != nil {
		t.Fatalf("expected dependencies to be valid, got %v", err)
	}
}

func TestResponseHelpers(t *testing.T) {
	gin.SetMode(gin.TestMode)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	writeBadRequest(c, "bad request")
	if w.Code != http.StatusBadRequest {
		t.Fatalf("unexpected status for bad request: %d", w.Code)
	}
	var badResp models.ChatResponse
	if err := json.Unmarshal(w.Body.Bytes(), &badResp); err != nil {
		t.Fatalf("decode bad response: %v", err)
	}
	if badResp.Error == nil || *badResp.Error != "bad request" {
		t.Fatalf("unexpected bad response payload: %+v", badResp)
	}

	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	writeInternalError(c, "internal")
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("unexpected status for internal error: %d", w.Code)
	}
	if got := w.Header().Get(headerCacheHit); got != "false" {
		t.Fatalf("unexpected %s header: %q", headerCacheHit, got)
	}
	if got := w.Header().Get(headerRAGUsed); got != "false" {
		t.Fatalf("unexpected %s header: %q", headerRAGUsed, got)
	}
	if got := w.Header().Get(headerLatency); got != "0" {
		t.Fatalf("unexpected %s header: %q", headerLatency, got)
	}

	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	writeErrorMessage(c, http.StatusTeapot, "teapot")
	if w.Code != http.StatusTeapot {
		t.Fatalf("unexpected status for writeErrorMessage: %d", w.Code)
	}

	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	setResponseHeaders(c, &models.ChatResponse{CacheHit: true, RAGUsed: true, Latency: 123})
	if w.Header().Get(headerCacheHit) != "true" || w.Header().Get(headerRAGUsed) != "true" || w.Header().Get(headerLatency) != "123" {
		t.Fatalf("unexpected response headers: %+v", w.Header())
	}

	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	setSSEHeaders(c)
	if w.Header().Get("Content-Type") != sseContentType {
		t.Fatalf("unexpected content-type: %q", w.Header().Get("Content-Type"))
	}
	if w.Header().Get("Cache-Control") != sseNoCache {
		t.Fatalf("unexpected cache-control: %q", w.Header().Get("Cache-Control"))
	}
	if w.Header().Get("Connection") != sseKeepAlive {
		t.Fatalf("unexpected connection: %q", w.Header().Get("Connection"))
	}
	if w.Header().Get("X-Accel-Buffering") != "no" {
		t.Fatalf("unexpected X-Accel-Buffering: %q", w.Header().Get("X-Accel-Buffering"))
	}
}

func TestPrimitiveResponseHelpers(t *testing.T) {
	if got := boolHeader(true); got != "true" {
		t.Fatalf("unexpected true bool header: %q", got)
	}
	if got := boolHeader(false); got != "false" {
		t.Fatalf("unexpected false bool header: %q", got)
	}
	if got := int64Header(42); got != "42" {
		t.Fatalf("unexpected int64 header: %q", got)
	}
	if p := strPtr("x"); p == nil || *p != "x" {
		t.Fatalf("unexpected pointer helper value: %v", p)
	}
}

func TestIsSupportedMediaType(t *testing.T) {
	valid := []string{"image", "audio", "document", "pdf", "file"}
	for _, mt := range valid {
		if !isSupportedMediaType(mt) {
			t.Fatalf("expected media type %q to be supported", mt)
		}
	}
	if isSupportedMediaType("video") {
		t.Fatal("expected video to be unsupported")
	}
}
