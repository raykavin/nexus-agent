package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/raykavin/nexus/internal/port"
	"github.com/raykavin/nexus/pkg/telemetry"
)

// Telemetry setup

type telemetryHandle struct {
	runtime      *telemetry.Runtime
	shutdownFunc func()
}

func initTelemetry(ctx context.Context, cfg port.ConfigProvider, log port.Logger) (*telemetryHandle, error) {
	telCfg := telemetryFromConfig(cfg.GetTelemetry(), cfg.GetEnv())
	runtime, err := telemetry.Init(ctx, telCfg)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize telemetry: %w", err)
	}
	if runtime == nil {
		return nil, nil
	}

	shutdown := func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := runtime.Shutdown(shutdownCtx); err != nil {
			log.WithError(err).Error("Failed to shutdown telemetry")
		}
	}

	return &telemetryHandle{runtime: runtime, shutdownFunc: shutdown}, nil
}

func telemetryFromConfig(tel port.TelemetryConfigProvider, fallbackEnv string) telemetry.Config {
	cfg := telemetry.Config{
		Enabled:        true,
		ServiceName:    appName,
		ServiceVersion: appVersion,
		Environment:    strings.TrimSpace(fallbackEnv),
		OTLPEndpoint:   "localhost:4317",
		OTLPInsecure:   true,
		MetricsHost:    "0.0.0.0",
		MetricsPort:    9464,
		MetricsPath:    "/metrics",
	}
	if tel == nil {
		return cfg
	}

	cfg.Enabled = tel.IsEnabled()
	cfg.OTLPEnabled = tel.IsOTLPEnabled()
	if v := strings.TrimSpace(tel.GetServiceName()); v != "" {
		cfg.ServiceName = v
	}
	if v := strings.TrimSpace(tel.GetServiceVersion()); v != "" {
		cfg.ServiceVersion = v
	}
	if v := strings.TrimSpace(tel.GetEnvironment()); v != "" {
		cfg.Environment = v
	}
	if v := strings.TrimSpace(tel.GetOTLPEndpoint()); v != "" {
		cfg.OTLPEndpoint = v
	}
	cfg.OTLPInsecure = tel.IsOTLPInsecure()
	if v := strings.TrimSpace(tel.GetMetricsHost()); v != "" {
		cfg.MetricsHost = v
	}
	if v := tel.GetMetricsPort(); v > 0 {
		cfg.MetricsPort = v
	}
	if v := strings.TrimSpace(tel.GetMetricsPath()); v != "" {
		cfg.MetricsPath = v
	}

	return cfg
}

func startMetricsServer(tel *telemetry.Runtime, log port.Logger) <-chan error {
	ch := make(chan error, 1)
	if tel == nil {
		return ch
	}
	go func() {
		log.WithField("addr", tel.MetricsAddress()).Info("Starting telemetry metrics server")
		if err := tel.StartMetricsServer(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			ch <- err
		}
	}()
	return ch
}
