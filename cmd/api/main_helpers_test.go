package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/raykavin/nexus/internal/port"
)

type captureLogger struct {
	fields  map[string]any
	warned  bool
	infoCnt int
}

var _ port.Logger = (*captureLogger)(nil)

func newCaptureLogger() *captureLogger {
	return &captureLogger{fields: map[string]any{}}
}

func (l *captureLogger) WithField(key string, value any) port.Logger {
	l.fields[key] = value
	return l
}
func (l *captureLogger) WithFields(fields map[string]any) port.Logger {
	for k, v := range fields {
		l.fields[k] = v
	}
	return l
}
func (l *captureLogger) WithError(err error) port.Logger {
	l.fields["error"] = err
	return l
}
func (l *captureLogger) Print(args ...any)                 {}
func (l *captureLogger) Debug(args ...any)                 {}
func (l *captureLogger) Info(args ...any)                  { l.infoCnt++ }
func (l *captureLogger) Warn(args ...any)                  { l.warned = true }
func (l *captureLogger) Error(args ...any)                 {}
func (l *captureLogger) Fatal(args ...any)                 {}
func (l *captureLogger) Panic(args ...any)                 {}
func (l *captureLogger) Printf(format string, args ...any) {}
func (l *captureLogger) Debugf(format string, args ...any) {}
func (l *captureLogger) Infof(format string, args ...any)  {}
func (l *captureLogger) Warnf(format string, args ...any)  {}
func (l *captureLogger) Errorf(format string, args ...any) {}
func (l *captureLogger) Fatalf(format string, args ...any) {}
func (l *captureLogger) Panicf(format string, args ...any) {}

type serverConfigStub struct {
	port           uint16
	readTimeout    time.Duration
	writeTimeout   time.Duration
	idleTimeout    time.Duration
	requestTimeout time.Duration
}

var _ port.ServerConfigProvider = (*serverConfigStub)(nil)

func (s serverConfigStub) GetPort() uint16                  { return s.port }
func (s serverConfigStub) GetReadTimeout() time.Duration    { return s.readTimeout }
func (s serverConfigStub) GetWriteTimeout() time.Duration   { return s.writeTimeout }
func (s serverConfigStub) GetIdleTimeout() time.Duration    { return s.idleTimeout }
func (s serverConfigStub) GetRequestTimeout() time.Duration { return s.requestTimeout }
func (s serverConfigStub) GetAllowedOrigins() []string      { return nil }
func (s serverConfigStub) GetMaxBodyBytes() int64           { return 0 }

func TestBuildHTTPServerAppliesConfig(t *testing.T) {
	srvCfg := serverConfigStub{
		port:           3001,
		readTimeout:    10 * time.Second,
		writeTimeout:   20 * time.Second,
		idleTimeout:    30 * time.Second,
		requestTimeout: 40 * time.Second,
	}
	h := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})

	srv := buildHTTPServer(srvCfg, h)
	if srv.Addr != ":3001" {
		t.Fatalf("unexpected addr: %q", srv.Addr)
	}
	if srv.ReadTimeout != 10*time.Second || srv.WriteTimeout != 20*time.Second || srv.IdleTimeout != 30*time.Second {
		t.Fatalf("unexpected server timeouts: %+v", srv)
	}
	if fmt.Sprintf("%p", srv.Handler) != fmt.Sprintf("%p", h) {
		t.Fatal("expected server handler to be the provided handler")
	}
}

func TestLogServerTimeoutWarnings(t *testing.T) {
	logger := newCaptureLogger()
	cfg := serverConfigStub{writeTimeout: 10 * time.Second, requestTimeout: 20 * time.Second}

	logServerTimeoutWarnings(cfg, logger)
	if !logger.warned {
		t.Fatal("expected warning when request timeout is greater than write timeout")
	}
	if logger.fields["write_timeout"] != cfg.writeTimeout.String() {
		t.Fatalf("unexpected write_timeout field: %v", logger.fields["write_timeout"])
	}
	if logger.fields["request_timeout"] != cfg.requestTimeout.String() {
		t.Fatalf("unexpected request_timeout field: %v", logger.fields["request_timeout"])
	}

	logger = newCaptureLogger()
	cfg = serverConfigStub{writeTimeout: 30 * time.Second, requestTimeout: 20 * time.Second}
	logServerTimeoutWarnings(cfg, logger)
	if logger.warned {
		t.Fatal("did not expect warning when write timeout >= request timeout")
	}
}

func TestIsClosedError(t *testing.T) {
	if !isClosedError(fmt.Errorf("connection CLOSED by peer")) {
		t.Fatal("expected closed error to be detected")
	}
	if isClosedError(fmt.Errorf("timeout")) {
		t.Fatal("did not expect non-closed error to match")
	}
}

func TestCorsMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(corsMiddleware())
	r.GET("/ok", func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodOptions, "/ok", nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusNoContent {
		t.Fatalf("unexpected options status: %d", w.Code)
	}
	if w.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("unexpected allow-origin: %q", w.Header().Get("Access-Control-Allow-Origin"))
	}
}

func TestRequestIDMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(requestIDMiddleware())
	r.GET("/ok", func(c *gin.Context) {
		if id := c.GetString("request_id"); id == "" {
			t.Fatal("request id should be available in context")
		}
		c.Status(http.StatusNoContent)
	})

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ok", nil))
	if w.Code != http.StatusNoContent {
		t.Fatalf("unexpected status: %d", w.Code)
	}
	if w.Header().Get("X-Request-ID") == "" {
		t.Fatal("expected X-Request-ID header")
	}
}

func TestLoggingMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)
	logger := newCaptureLogger()
	r := gin.New()
	r.Use(loggingMiddleware(logger))
	r.GET("/ok", func(c *gin.Context) {
		c.Status(http.StatusAccepted)
	})

	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/ok", nil))
	if logger.infoCnt != 1 {
		t.Fatalf("expected one info log entry, got %d", logger.infoCnt)
	}
	if logger.fields["method"] != http.MethodGet {
		t.Fatalf("unexpected method field: %v", logger.fields["method"])
	}
	if logger.fields["path"] != "/ok" {
		t.Fatalf("unexpected path field: %v", logger.fields["path"])
	}
	if logger.fields["status"] != http.StatusAccepted {
		t.Fatalf("unexpected status field: %v", logger.fields["status"])
	}
}

func TestListenOSInterruptReturnsCancelableContext(t *testing.T) {
	ctx, cancel := listenOSInterrupt()
	if ctx == nil {
		t.Fatal("expected context")
	}
	cancel()
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("context should be canceled")
	}
}

func TestLoggingMiddlewareKeepsContext(t *testing.T) {
	gin.SetMode(gin.TestMode)
	logger := newCaptureLogger()
	r := gin.New()
	r.Use(requestIDMiddleware(), loggingMiddleware(logger))
	r.GET("/ctx", func(c *gin.Context) {
		if c.GetString("request_id") == "" {
			t.Fatal("request id should be present")
		}
		c.Status(http.StatusOK)
	})

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ctx", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("unexpected status: %d", w.Code)
	}
}

func TestCorsMiddlewareAllowsRequestFlow(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(corsMiddleware())
	r.GET("/flow", func(c *gin.Context) {
		c.String(http.StatusOK, "ok")
	})

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/flow", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("unexpected status: %d", w.Code)
	}
}

func TestBuildHTTPServerHandlerExecution(t *testing.T) {
	hit := false
	h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hit = true
		w.WriteHeader(http.StatusNoContent)
	})
	srv := buildHTTPServer(serverConfigStub{port: 3002}, h)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	w := httptest.NewRecorder()
	srv.Handler.ServeHTTP(w, req)

	if !hit {
		t.Fatal("expected handler to be invoked")
	}
	if w.Code != http.StatusNoContent {
		t.Fatalf("unexpected status: %d", w.Code)
	}
}

func TestRequestIDMiddlewareAddsUniqueHeader(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(requestIDMiddleware())
	r.GET("/id", func(c *gin.Context) { c.Status(http.StatusOK) })

	w1 := httptest.NewRecorder()
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w1, httptest.NewRequest(http.MethodGet, "/id", nil))
	r.ServeHTTP(w2, httptest.NewRequest(http.MethodGet, "/id", nil))

	id1 := w1.Header().Get("X-Request-ID")
	id2 := w2.Header().Get("X-Request-ID")
	if id1 == "" || id2 == "" {
		t.Fatal("expected request ids")
	}
	if id1 == id2 {
		t.Fatal("expected different request ids per request")
	}
}

func TestSetupLogger(t *testing.T) {
	l, err := setupLogger("debug")
	if err != nil {
		t.Fatalf("setup logger failed: %v", err)
	}
	if l == nil {
		t.Fatal("expected logger instance")
	}

	ctx := context.Background()
	_ = ctx
}
