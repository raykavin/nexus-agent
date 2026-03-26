package config

import "github.com/raykavin/nexus/internal/port"

type telemetryConfig struct {
	Enabled        bool   `mapstructure:"enabled"`
	OTLPEnabled    bool   `mapstructure:"otlp_enabled"`
	ServiceName    string `mapstructure:"service_name"`
	ServiceVersion string `mapstructure:"service_version"`
	Environment    string `mapstructure:"environment"`
	OTLPEndpoint   string `mapstructure:"otlp_endpoint"`
	OTLPInsecure   bool   `mapstructure:"otlp_insecure"`
	MetricsHost    string `mapstructure:"metrics_host"`
	MetricsPort    int    `mapstructure:"metrics_port"`
	MetricsPath    string `mapstructure:"metrics_path"`
}

var _ port.TelemetryConfigProvider = telemetryConfig{}

// IsEnabled implements [port.TelemetryConfigProvider].
func (t telemetryConfig) IsEnabled() bool { return t.Enabled }

// IsOTLPEnabled implements [port.TelemetryConfigProvider].
func (t telemetryConfig) IsOTLPEnabled() bool { return t.OTLPEnabled }

// GetServiceName implements [port.TelemetryConfigProvider].
func (t telemetryConfig) GetServiceName() string { return t.ServiceName }

// GetServiceVersion implements [port.TelemetryConfigProvider].
func (t telemetryConfig) GetServiceVersion() string { return t.ServiceVersion }

// GetEnvironment implements [port.TelemetryConfigProvider].
func (t telemetryConfig) GetEnvironment() string { return t.Environment }

// GetOTLPEndpoint implements [port.TelemetryConfigProvider].
func (t telemetryConfig) GetOTLPEndpoint() string { return t.OTLPEndpoint }

// IsOTLPInsecure implements [port.TelemetryConfigProvider].
func (t telemetryConfig) IsOTLPInsecure() bool { return t.OTLPInsecure }

// GetMetricsHost implements [port.TelemetryConfigProvider].
func (t telemetryConfig) GetMetricsHost() string { return t.MetricsHost }

// GetMetricsPort implements [port.TelemetryConfigProvider].
func (t telemetryConfig) GetMetricsPort() int { return t.MetricsPort }

// GetMetricsPath implements [port.TelemetryConfigProvider].
func (t telemetryConfig) GetMetricsPath() string { return t.MetricsPath }
