package main

import (
	"testing"

	"github.com/raykavin/nexus/internal/port"
)

type telemetryConfigStub struct {
	enabled        bool
	serviceName    string
	serviceVersion string
	environment    string
	otlpEndpoint   string
	otlpInsecure   bool
	metricsHost    string
	metricsPort    int
	metricsPath    string
}

// IsOTLPEnabled implements [port.TelemetryConfigProvider].
func (t telemetryConfigStub) IsOTLPEnabled() bool {
	panic("unimplemented")
}

// IsOTLPEnabled implements [port.TelemetryConfigProvider].

var _ port.TelemetryConfigProvider = (*telemetryConfigStub)(nil)

func (t telemetryConfigStub) IsEnabled() bool        { return t.enabled }
func (t telemetryConfigStub) GetServiceName() string { return t.serviceName }
func (t telemetryConfigStub) GetServiceVersion() string {
	return t.serviceVersion
}
func (t telemetryConfigStub) GetEnvironment() string { return t.environment }
func (t telemetryConfigStub) GetOTLPEndpoint() string {
	return t.otlpEndpoint
}
func (t telemetryConfigStub) IsOTLPInsecure() bool { return t.otlpInsecure }
func (t telemetryConfigStub) GetMetricsHost() string {
	return t.metricsHost
}
func (t telemetryConfigStub) GetMetricsPort() int { return t.metricsPort }
func (t telemetryConfigStub) GetMetricsPath() string {
	return t.metricsPath
}

func TestTelemetryFromConfigDefaults(t *testing.T) {
	cfg := telemetryFromConfig(nil, "qa")
	if !cfg.Enabled {
		t.Fatal("expected telemetry enabled by default")
	}
	if cfg.ServiceName != appName || cfg.ServiceVersion != appVersion {
		t.Fatalf("unexpected service metadata: %+v", cfg)
	}
	if cfg.Environment != "qa" {
		t.Fatalf("unexpected environment: %q", cfg.Environment)
	}
	if cfg.OTLPEndpoint != "localhost:4317" {
		t.Fatalf("unexpected default otlp endpoint: %q", cfg.OTLPEndpoint)
	}
	if cfg.MetricsPath != "/metrics" {
		t.Fatalf("unexpected default metrics path: %q", cfg.MetricsPath)
	}
}

func TestTelemetryFromConfigOverrides(t *testing.T) {
	provider := telemetryConfigStub{
		enabled:        false,
		serviceName:    "svc",
		serviceVersion: "2.0.0",
		environment:    "prod",
		otlpEndpoint:   "otel:4317",
		otlpInsecure:   false,
		metricsHost:    "127.0.0.1",
		metricsPort:    9200,
		metricsPath:    "/custom-metrics",
	}

	cfg := telemetryFromConfig(provider, "dev")
	if cfg.Enabled {
		t.Fatal("expected telemetry disabled")
	}
	if cfg.ServiceName != "svc" || cfg.ServiceVersion != "2.0.0" {
		t.Fatalf("unexpected service metadata: %+v", cfg)
	}
	if cfg.Environment != "prod" {
		t.Fatalf("unexpected environment: %q", cfg.Environment)
	}
	if cfg.OTLPEndpoint != "otel:4317" || cfg.OTLPInsecure {
		t.Fatalf("unexpected otlp settings: %+v", cfg)
	}
	if cfg.MetricsHost != "127.0.0.1" || cfg.MetricsPort != 9200 || cfg.MetricsPath != "/custom-metrics" {
		t.Fatalf("unexpected metrics settings: %+v", cfg)
	}
}

func TestStartMetricsServerNilRuntime(t *testing.T) {
	ch := startMetricsServer(nil, newCaptureLogger())
	select {
	case err := <-ch:
		t.Fatalf("did not expect error for nil telemetry runtime: %v", err)
	default:
	}
}
