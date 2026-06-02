package telemetry

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/exporters/prometheus"
	otelmetric "go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
)

const (
	defaultMetricsHost = "0.0.0.0"
	defaultMetricsPort = 9464
	defaultMetricsPath = "/metrics"
	defaultOTLPPort    = "4317"
)

// Config defines telemetry behavior and endpoint addresses.
type Config struct {
	Enabled        bool
	// OTLPEnabled controls whether traces are exported to an OTLP collector.
	// Set to false to use a no-op trace provider (Prometheus metrics still work).
	OTLPEnabled    bool
	ServiceName    string
	ServiceVersion string
	Environment    string
	OTLPEndpoint   string
	OTLPInsecure   bool
	MetricsHost    string
	MetricsPort    int
	MetricsPath    string
}

// Runtime holds initialized telemetry providers and metric server.
type Runtime struct {
	serviceName    string
	metricsServer  *http.Server
	tracerProvider *sdktrace.TracerProvider
	meterProvider  *sdkmetric.MeterProvider
	httpMetrics    *HTTPMetrics
	startedAt      time.Time
}

// LoadConfigFromEnv resolves telemetry config from environment variables.
func LoadConfigFromEnv(defaultServiceName, defaultVersion, defaultEnv string) Config {
	cfg := Config{
		Enabled:        envBool("OTEL_ENABLED", true),
		ServiceName:    envString("OTEL_SERVICE_NAME", defaultServiceName),
		ServiceVersion: envString("SERVICE_VERSION", defaultVersion),
		Environment:    envString("APP_ENV", defaultEnv),
		OTLPEndpoint:   normalizeOTLPEndpoint(envString("OTEL_EXPORTER_OTLP_ENDPOINT", "localhost:"+defaultOTLPPort)),
		OTLPInsecure:   envBool("OTEL_EXPORTER_OTLP_INSECURE", true),
		MetricsHost:    envString("OTEL_METRICS_HOST", defaultMetricsHost),
		MetricsPort:    envInt("OTEL_METRICS_PORT", defaultMetricsPort),
		MetricsPath:    envString("OTEL_METRICS_PATH", defaultMetricsPath),
	}

	if strings.TrimSpace(cfg.MetricsHost) == "" {
		cfg.MetricsHost = defaultMetricsHost
	}
	if cfg.MetricsPort <= 0 {
		cfg.MetricsPort = defaultMetricsPort
	}
	if !strings.HasPrefix(cfg.MetricsPath, "/") {
		cfg.MetricsPath = "/" + strings.TrimSpace(cfg.MetricsPath)
	}
	if strings.TrimSpace(cfg.MetricsPath) == "/" {
		cfg.MetricsPath = defaultMetricsPath
	}

	return cfg
}

// Init configures OpenTelemetry providers and the Prometheus metrics endpoint.
func Init(ctx context.Context, cfg Config) (*Runtime, error) {
	if !cfg.Enabled {
		return nil, nil
	}

	res, err := resource.New(ctx,
		resource.WithAttributes(
			semconv.ServiceName(cfg.ServiceName),
			semconv.ServiceVersion(cfg.ServiceVersion),
			attribute.String("deployment.environment", cfg.Environment),
		),
	)
	if err != nil {
		return nil, fmt.Errorf("failed creating telemetry resource: %w", err)
	}

	tracerProvider, err := buildTracerProvider(ctx, cfg, res)
	if err != nil {
		return nil, err
	}
	otel.SetTracerProvider(tracerProvider)
	otel.SetTextMapPropagator(propagation.TraceContext{})

	promExporter, err := prometheus.New()
	if err != nil {
		return nil, fmt.Errorf("failed creating prometheus exporter: %w", err)
	}

	meterProvider := sdkmetric.NewMeterProvider(
		sdkmetric.WithResource(res),
		sdkmetric.WithReader(promExporter),
	)
	otel.SetMeterProvider(meterProvider)

	httpMetrics, err := NewHTTPMetrics(otel.Meter("ai-chatbot.http"))
	if err != nil {
		return nil, err
	}

	rt := &Runtime{
		serviceName:    cfg.ServiceName,
		tracerProvider: tracerProvider,
		meterProvider:  meterProvider,
		httpMetrics:    httpMetrics,
		startedAt:      time.Now(),
	}
	if err := rt.registerRuntimeMetrics(otel.Meter("ai-chatbot.runtime")); err != nil {
		return nil, err
	}

	mux := http.NewServeMux()
	mux.Handle(cfg.MetricsPath, promhttp.Handler())
	rt.metricsServer = &http.Server{
		Addr:    net.JoinHostPort(cfg.MetricsHost, strconv.Itoa(cfg.MetricsPort)),
		Handler: mux,
	}

	return rt, nil
}

// MetricsAddress returns the bind address for the metrics HTTP server.
func (r *Runtime) MetricsAddress() string {
	if r == nil || r.metricsServer == nil {
		return ""
	}
	return r.metricsServer.Addr
}

// ServiceName returns the configured telemetry service name.
func (r *Runtime) ServiceName() string {
	if r == nil {
		return ""
	}
	return r.serviceName
}

// StartMetricsServer starts the Prometheus metrics HTTP server.
func (r *Runtime) StartMetricsServer() error {
	if r == nil || r.metricsServer == nil {
		return nil
	}
	return r.metricsServer.ListenAndServe()
}

// Shutdown gracefully closes telemetry providers and the metrics server.
func (r *Runtime) Shutdown(ctx context.Context) error {
	if r == nil {
		return nil
	}

	var shutdownErr error
	if r.metricsServer != nil {
		if err := r.metricsServer.Shutdown(ctx); err != nil && err != http.ErrServerClosed {
			shutdownErr = fmt.Errorf("metrics server shutdown failed: %w", err)
		}
	}
	if r.tracerProvider != nil {
		if err := r.tracerProvider.Shutdown(ctx); err != nil {
			if shutdownErr != nil {
				shutdownErr = fmt.Errorf("%v; tracer provider shutdown failed: %w", shutdownErr, err)
			} else {
				shutdownErr = fmt.Errorf("tracer provider shutdown failed: %w", err)
			}
		}
	}
	if r.meterProvider != nil {
		if err := r.meterProvider.Shutdown(ctx); err != nil {
			if shutdownErr != nil {
				shutdownErr = fmt.Errorf("%v; meter provider shutdown failed: %w", shutdownErr, err)
			} else {
				shutdownErr = fmt.Errorf("meter provider shutdown failed: %w", err)
			}
		}
	}

	return shutdownErr
}

func (r *Runtime) registerRuntimeMetrics(meter otelmetric.Meter) error {
	if r == nil {
		return nil
	}

	uptime, err := meter.Float64ObservableGauge(
		"app_uptime_seconds",
		otelmetric.WithDescription("Application uptime in seconds"),
	)
	if err != nil {
		return fmt.Errorf("failed creating app_uptime_seconds: %w", err)
	}

	goroutines, err := meter.Int64ObservableGauge(
		"process_goroutines",
		otelmetric.WithDescription("Number of active goroutines"),
	)
	if err != nil {
		return fmt.Errorf("failed creating process_goroutines: %w", err)
	}

	heapBytes, err := meter.Int64ObservableGauge(
		"process_memory_heap_bytes",
		otelmetric.WithDescription("Heap allocation in bytes"),
	)
	if err != nil {
		return fmt.Errorf("failed creating process_memory_heap_bytes: %w", err)
	}

	_, err = meter.RegisterCallback(func(_ context.Context, observer otelmetric.Observer) error {
		var mem runtime.MemStats
		runtime.ReadMemStats(&mem)

		observer.ObserveFloat64(uptime, time.Since(r.startedAt).Seconds())
		observer.ObserveInt64(goroutines, int64(runtime.NumGoroutine()))
		observer.ObserveInt64(heapBytes, int64(mem.HeapAlloc))
		return nil
	}, uptime, goroutines, heapBytes)
	if err != nil {
		return fmt.Errorf("failed registering runtime metrics callback: %w", err)
	}

	return nil
}

// buildTracerProvider creates a TracerProvider with an OTLP exporter when
// cfg.OTLPEnabled is true, or a no-op provider when it is false.
// Using a no-op provider avoids repeated "connection refused" log noise when
// no OpenTelemetry collector is running, while Prometheus metrics still work.
func buildTracerProvider(ctx context.Context, cfg Config, res *resource.Resource) (*sdktrace.TracerProvider, error) {
	if !cfg.OTLPEnabled {
		return sdktrace.NewTracerProvider(sdktrace.WithResource(res)), nil
	}

	options := []otlptracegrpc.Option{}
	if endpoint := normalizeOTLPEndpoint(cfg.OTLPEndpoint); endpoint != "" {
		options = append(options, otlptracegrpc.WithEndpoint(endpoint))
	}
	if cfg.OTLPInsecure {
		options = append(options, otlptracegrpc.WithInsecure())
	}

	exporter, err := otlptracegrpc.New(ctx, options...)
	if err != nil {
		return nil, fmt.Errorf("failed creating otlp trace exporter: %w", err)
	}
	return sdktrace.NewTracerProvider(
		sdktrace.WithResource(res),
		sdktrace.WithBatcher(exporter),
	), nil
}

func normalizeOTLPEndpoint(raw string) string {
	endpoint := strings.TrimSpace(raw)
	if endpoint == "" {
		return ""
	}

	if strings.Contains(endpoint, "://") {
		if parsed, err := url.Parse(endpoint); err == nil {
			if strings.TrimSpace(parsed.Host) != "" {
				endpoint = strings.TrimSpace(parsed.Host)
			} else if strings.TrimSpace(parsed.Path) != "" {
				endpoint = strings.TrimSpace(parsed.Path)
			}
		}
	}

	if _, _, err := net.SplitHostPort(endpoint); err == nil {
		return endpoint
	}

	if strings.HasPrefix(endpoint, "[") && strings.Contains(endpoint, "]:") {
		return endpoint
	}

	if strings.Count(endpoint, ":") > 1 && !strings.HasPrefix(endpoint, "[") {
		return "[" + endpoint + "]:" + defaultOTLPPort
	}

	return endpoint + ":" + defaultOTLPPort
}

func envString(key, def string) string {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return def
	}
	return value
}

func envBool(key string, def bool) bool {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return def
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return def
	}
	return parsed
}

func envInt(key string, def int) int {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return def
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return def
	}
	return parsed
}
