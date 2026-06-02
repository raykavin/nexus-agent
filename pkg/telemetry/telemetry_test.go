package telemetry

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	noopmetric "go.opentelemetry.io/otel/metric/noop"
)

func TestLoadConfigFromEnvDefaultsAndNormalization(t *testing.T) {
	t.Setenv("OTEL_ENABLED", "")
	t.Setenv("OTEL_SERVICE_NAME", "")
	t.Setenv("SERVICE_VERSION", "")
	t.Setenv("APP_ENV", "")
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")
	t.Setenv("OTEL_EXPORTER_OTLP_INSECURE", "")
	t.Setenv("OTEL_METRICS_HOST", "")
	t.Setenv("OTEL_METRICS_PORT", "")
	t.Setenv("OTEL_METRICS_PATH", "")

	cfg := LoadConfigFromEnv("svc", "1.2.3", "prod")
	if !cfg.Enabled {
		t.Fatal("expected telemetry enabled by default")
	}
	if cfg.ServiceName != "svc" || cfg.ServiceVersion != "1.2.3" || cfg.Environment != "prod" {
		t.Fatalf("unexpected service metadata: %+v", cfg)
	}
	if cfg.OTLPEndpoint != "localhost:4317" {
		t.Fatalf("unexpected default otlp endpoint: %q", cfg.OTLPEndpoint)
	}
	if cfg.MetricsHost != defaultMetricsHost || cfg.MetricsPort != defaultMetricsPort || cfg.MetricsPath != defaultMetricsPath {
		t.Fatalf("unexpected default metrics settings: %+v", cfg)
	}

	t.Setenv("OTEL_ENABLED", "false")
	t.Setenv("OTEL_EXPORTER_OTLP_INSECURE", "false")
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "otel-collector")
	t.Setenv("OTEL_METRICS_HOST", "127.0.0.1")
	t.Setenv("OTEL_METRICS_PORT", "9100")
	t.Setenv("OTEL_METRICS_PATH", "custom")

	cfg = LoadConfigFromEnv("svc", "1.2.3", "prod")
	if cfg.Enabled {
		t.Fatal("expected telemetry disabled from env")
	}
	if cfg.OTLPInsecure {
		t.Fatal("expected secure otlp transport from env")
	}
	if cfg.OTLPEndpoint != "otel-collector:4317" {
		t.Fatalf("unexpected normalized otlp endpoint: %q", cfg.OTLPEndpoint)
	}
	if cfg.MetricsHost != "127.0.0.1" || cfg.MetricsPort != 9100 || cfg.MetricsPath != "/custom" {
		t.Fatalf("unexpected normalized metrics config: %+v", cfg)
	}

	t.Setenv("OTEL_METRICS_PATH", "/")
	cfg = LoadConfigFromEnv("svc", "1.2.3", "prod")
	if cfg.MetricsPath != defaultMetricsPath {
		t.Fatalf("expected default metrics path when root is provided, got %q", cfg.MetricsPath)
	}
}

func TestNormalizeOTLPEndpoint(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "empty", in: "", want: ""},
		{name: "host only", in: "172.17.0.1", want: "172.17.0.1:4317"},
		{name: "host and port", in: "otel:55680", want: "otel:55680"},
		{name: "http url", in: "http://otel:4317", want: "otel:4317"},
		{name: "https host only", in: "https://otel", want: "otel:4317"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := normalizeOTLPEndpoint(tt.in); got != tt.want {
				t.Fatalf("normalizeOTLPEndpoint(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestEnvHelpersFallback(t *testing.T) {
	t.Setenv("ENV_STRING_KEY", "")
	if got := envString("ENV_STRING_KEY", "def"); got != "def" {
		t.Fatalf("unexpected envString default: %q", got)
	}
	t.Setenv("ENV_STRING_KEY", "value")
	if got := envString("ENV_STRING_KEY", "def"); got != "value" {
		t.Fatalf("unexpected envString value: %q", got)
	}

	t.Setenv("ENV_BOOL_KEY", "invalid")
	if got := envBool("ENV_BOOL_KEY", true); !got {
		t.Fatalf("expected bool default on invalid value")
	}
	t.Setenv("ENV_BOOL_KEY", "false")
	if got := envBool("ENV_BOOL_KEY", true); got {
		t.Fatalf("unexpected parsed bool value")
	}

	t.Setenv("ENV_INT_KEY", "invalid")
	if got := envInt("ENV_INT_KEY", 42); got != 42 {
		t.Fatalf("expected int default on invalid value, got %d", got)
	}
	t.Setenv("ENV_INT_KEY", "123")
	if got := envInt("ENV_INT_KEY", 42); got != 123 {
		t.Fatalf("unexpected parsed int value: %d", got)
	}
}

func TestInitDisabledReturnsNilRuntime(t *testing.T) {
	rt, err := Init(context.Background(), Config{Enabled: false})
	if err != nil {
		t.Fatalf("init disabled should not return error: %v", err)
	}
	if rt != nil {
		t.Fatal("expected nil runtime when telemetry is disabled")
	}
}

func TestRuntimeMethodsOnNil(t *testing.T) {
	var rt *Runtime
	if got := rt.MetricsAddress(); got != "" {
		t.Fatalf("expected empty metrics address, got %q", got)
	}
	if got := rt.ServiceName(); got != "" {
		t.Fatalf("expected empty service name, got %q", got)
	}
	if err := rt.StartMetricsServer(); err != nil {
		t.Fatalf("nil runtime start should not error: %v", err)
	}
	if err := rt.Shutdown(context.Background()); err != nil {
		t.Fatalf("nil runtime shutdown should not error: %v", err)
	}
}

func TestRuntimeMethodsWithValues(t *testing.T) {
	rt := &Runtime{
		serviceName:   "svc-test",
		metricsServer: &http.Server{Addr: "127.0.0.1:9999"},
	}
	if got := rt.ServiceName(); got != "svc-test" {
		t.Fatalf("unexpected service name: %q", got)
	}
	if got := rt.MetricsAddress(); got != "127.0.0.1:9999" {
		t.Fatalf("unexpected metrics address: %q", got)
	}
}

func TestStartMetricsServerAndShutdown(t *testing.T) {
	rt := &Runtime{
		metricsServer: &http.Server{Addr: "127.0.0.1:0", Handler: http.NewServeMux()},
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- rt.StartMetricsServer()
	}()

	time.Sleep(100 * time.Millisecond)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := rt.Shutdown(ctx); err != nil {
		t.Fatalf("shutdown metrics server: %v", err)
	}

	select {
	case err := <-errCh:
		if err != nil && err != http.ErrServerClosed {
			t.Fatalf("unexpected server error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting metrics server to stop")
	}
}

func TestNewHTTPMetricsAndMiddleware(t *testing.T) {
	meter := noopmetric.NewMeterProvider().Meter("test")
	hm, err := NewHTTPMetrics(meter)
	if err != nil {
		t.Fatalf("new http metrics: %v", err)
	}
	if hm == nil {
		t.Fatal("expected metrics struct")
	}

	gin.SetMode(gin.TestMode)
	rt := &Runtime{serviceName: "", httpMetrics: hm}
	router := gin.New()
	router.Use(rt.TracingMiddleware())
	router.Use(rt.HTTPMetricsMiddleware())
	router.POST("/ping", func(c *gin.Context) {
		_, _ = io.ReadAll(c.Request.Body)
		c.String(http.StatusCreated, "ok")
	})

	req := httptest.NewRequest(http.MethodPost, "/ping", strings.NewReader("payload"))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusCreated {
		t.Fatalf("unexpected status code: %d", w.Code)
	}
}

func TestNilMiddlewaresPassThrough(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()

	var rt *Runtime
	router.Use(rt.TracingMiddleware())
	router.Use(rt.HTTPMetricsMiddleware())
	router.GET("/ok", func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/ok", nil)
	router.ServeHTTP(w, req)

	if w.Code != http.StatusNoContent {
		t.Fatalf("unexpected status code: %d", w.Code)
	}
}
