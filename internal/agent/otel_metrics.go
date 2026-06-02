package agent

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/raykavin/nexus/internal/models"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	otelmetric "go.opentelemetry.io/otel/metric"
)

type otelMetrics struct {
	agentRequestsTotal      otelmetric.Int64Counter
	agentRequestDurationMs  otelmetric.Float64Histogram
	agentCacheHitsTotal     otelmetric.Int64Counter
	agentRAGHitsTotal       otelmetric.Int64Counter
	agentToolCallsTotal     otelmetric.Int64Counter
	agentToolDurationMs     otelmetric.Float64Histogram
	providerRequestsTotal   otelmetric.Int64Counter
	providerRequestDuration otelmetric.Float64Histogram
	providerFallbackTotal   otelmetric.Int64Counter
	providerActiveSessions  otelmetric.Int64ObservableGauge
	agentAverageLatencyMs   otelmetric.Float64ObservableGauge
	agentUptimeSeconds      otelmetric.Float64ObservableGauge
}

func (a *Agent) initOTELMetrics() {
	meter := otel.Meter("ai-chatbot.agent")
	om := &otelMetrics{}

	var err error
	om.agentRequestsTotal, err = meter.Int64Counter(
		"agent_requests_total",
		otelmetric.WithDescription("Total number of processed agent requests"),
	)
	a.logOTELMetricInitError("agent_requests_total", err)

	om.agentRequestDurationMs, err = meter.Float64Histogram(
		"agent_request_duration_ms",
		otelmetric.WithDescription("Agent request duration in milliseconds"),
	)
	a.logOTELMetricInitError("agent_request_duration_ms", err)

	om.agentCacheHitsTotal, err = meter.Int64Counter(
		"agent_cache_hits_total",
		otelmetric.WithDescription("Total number of response cache hits"),
	)
	a.logOTELMetricInitError("agent_cache_hits_total", err)

	om.agentRAGHitsTotal, err = meter.Int64Counter(
		"agent_rag_hits_total",
		otelmetric.WithDescription("Total number of requests that used RAG"),
	)
	a.logOTELMetricInitError("agent_rag_hits_total", err)

	om.agentToolCallsTotal, err = meter.Int64Counter(
		"agent_tool_calls_total",
		otelmetric.WithDescription("Total number of executed tool calls"),
	)
	a.logOTELMetricInitError("agent_tool_calls_total", err)

	om.agentToolDurationMs, err = meter.Float64Histogram(
		"agent_tool_call_duration_ms",
		otelmetric.WithDescription("Tool call duration in milliseconds"),
	)
	a.logOTELMetricInitError("agent_tool_call_duration_ms", err)

	om.providerRequestsTotal, err = meter.Int64Counter(
		"llm_provider_requests_total",
		otelmetric.WithDescription("Total LLM provider attempts"),
	)
	a.logOTELMetricInitError("llm_provider_requests_total", err)

	om.providerRequestDuration, err = meter.Float64Histogram(
		"llm_provider_request_duration_ms",
		otelmetric.WithDescription("LLM provider attempt duration in milliseconds"),
	)
	a.logOTELMetricInitError("llm_provider_request_duration_ms", err)

	om.providerFallbackTotal, err = meter.Int64Counter(
		"llm_provider_fallback_total",
		otelmetric.WithDescription("Total number of provider fallbacks"),
	)
	a.logOTELMetricInitError("llm_provider_fallback_total", err)

	om.providerActiveSessions, err = meter.Int64ObservableGauge(
		"llm_provider_active_sessions",
		otelmetric.WithDescription("Current number of active sessions by LLM provider"),
	)
	a.logOTELMetricInitError("llm_provider_active_sessions", err)

	om.agentAverageLatencyMs, err = meter.Float64ObservableGauge(
		"agent_average_latency_ms",
		otelmetric.WithDescription("Average agent latency in milliseconds"),
	)
	a.logOTELMetricInitError("agent_average_latency_ms", err)

	om.agentUptimeSeconds, err = meter.Float64ObservableGauge(
		"agent_uptime_seconds",
		otelmetric.WithDescription("Agent uptime in seconds"),
	)
	a.logOTELMetricInitError("agent_uptime_seconds", err)

	observables := make([]otelmetric.Observable, 0, 3)
	if om.providerActiveSessions != nil {
		observables = append(observables, om.providerActiveSessions)
	}
	if om.agentAverageLatencyMs != nil {
		observables = append(observables, om.agentAverageLatencyMs)
	}
	if om.agentUptimeSeconds != nil {
		observables = append(observables, om.agentUptimeSeconds)
	}

	if len(observables) > 0 {
		if _, err := meter.RegisterCallback(
			func(_ context.Context, observer otelmetric.Observer) error {
				if om.providerActiveSessions != nil {
					for _, provider := range a.providerOrder() {
						if provider == nil {
							continue
						}
						observer.ObserveInt64(
							om.providerActiveSessions,
							provider.activeSession.Load(),
							otelmetric.WithAttributes(providerMetricAttributes(provider)...),
						)
					}
				}

				if om.agentAverageLatencyMs != nil {
					totalRequests := a.metrics.totalRequests.Load()
					avgLatency := 0.0
					if totalRequests > 0 {
						avgLatency = float64(a.metrics.totalLatencyMs.Load()) / float64(totalRequests)
					}
					observer.ObserveFloat64(om.agentAverageLatencyMs, avgLatency)
				}

				if om.agentUptimeSeconds != nil {
					observer.ObserveFloat64(om.agentUptimeSeconds, time.Since(a.startedAt).Seconds())
				}

				return nil
			},
			observables...,
		); err != nil {
			a.logOTELMetricInitError("agent_callback", err)
		}
	}

	a.otelMetrics = om
}

func (a *Agent) logOTELMetricInitError(metricName string, err error) {
	if err == nil {
		return
	}
	a.log.WithField("metric", metricName).WithError(err).Warn("failed to initialize OpenTelemetry metric")
}

func (a *Agent) recordOTELAgentRequest(
	ctx context.Context,
	source string,
	status string,
	latency time.Duration,
	provider *providerRuntime,
) {
	if a == nil || a.otelMetrics == nil {
		return
	}

	attrs := []attribute.KeyValue{
		attribute.String("source", normalizeMetricLabel(source, "unknown")),
		attribute.String("status", normalizeMetricLabel(status, "unknown")),
	}
	if provider != nil {
		attrs = append(attrs, providerMetricAttributes(provider)...)
	}

	if a.otelMetrics.agentRequestsTotal != nil {
		a.otelMetrics.agentRequestsTotal.Add(ctx, 1, otelmetric.WithAttributes(attrs...))
	}
	if a.otelMetrics.agentRequestDurationMs != nil {
		a.otelMetrics.agentRequestDurationMs.Record(
			ctx,
			float64(maxDuration(latency).Milliseconds()),
			otelmetric.WithAttributes(attrs...),
		)
	}
}

func (a *Agent) recordOTELCacheHit(ctx context.Context) {
	if a == nil || a.otelMetrics == nil || a.otelMetrics.agentCacheHitsTotal == nil {
		return
	}
	a.otelMetrics.agentCacheHitsTotal.Add(ctx, 1)
}

func (a *Agent) recordOTELRAGHit(ctx context.Context) {
	if a == nil || a.otelMetrics == nil || a.otelMetrics.agentRAGHitsTotal == nil {
		return
	}
	a.otelMetrics.agentRAGHitsTotal.Add(ctx, 1)
}

func (a *Agent) recordOTELProviderRequest(
	ctx context.Context,
	provider *providerRuntime,
	status string,
	latency time.Duration,
) {
	if a == nil || a.otelMetrics == nil || provider == nil {
		return
	}

	attrs := append(
		providerMetricAttributes(provider),
		attribute.String("status", normalizeMetricLabel(status, "unknown")),
	)

	if a.otelMetrics.providerRequestsTotal != nil {
		a.otelMetrics.providerRequestsTotal.Add(ctx, 1, otelmetric.WithAttributes(attrs...))
	}
	if a.otelMetrics.providerRequestDuration != nil {
		a.otelMetrics.providerRequestDuration.Record(
			ctx,
			float64(maxDuration(latency).Milliseconds()),
			otelmetric.WithAttributes(attrs...),
		)
	}
}

func (a *Agent) recordOTELProviderFallback(
	ctx context.Context,
	current *providerRuntime,
	next *providerRuntime,
	reason string,
) {
	if a == nil || a.otelMetrics == nil || a.otelMetrics.providerFallbackTotal == nil {
		return
	}

	fromProvider := "unknown"
	toProvider := "unknown"

	if current != nil {
		fromProvider = normalizeMetricLabel(string(current.name), "unknown")
	}
	if next != nil {
		toProvider = normalizeMetricLabel(string(next.name), "unknown")
	}

	a.otelMetrics.providerFallbackTotal.Add(ctx, 1, otelmetric.WithAttributes(
		attribute.String("from_provider", fromProvider),
		attribute.String("to_provider", toProvider),
		attribute.String("reason", normalizeMetricLabel(reason, "unknown")),
	))
}

func (a *Agent) recordOTELToolCalls(ctx context.Context, toolLogs []models.ToolCallLog) {
	if a == nil || a.otelMetrics == nil || len(toolLogs) == 0 {
		return
	}

	for _, call := range toolLogs {
		attrs := []attribute.KeyValue{
			attribute.String("tool_name", normalizeMetricLabel(call.Name, "unknown")),
			attribute.String("success", strconv.FormatBool(call.Success)),
		}

		if a.otelMetrics.agentToolCallsTotal != nil {
			a.otelMetrics.agentToolCallsTotal.Add(ctx, 1, otelmetric.WithAttributes(attrs...))
		}
		if a.otelMetrics.agentToolDurationMs != nil {
			a.otelMetrics.agentToolDurationMs.Record(
				ctx,
				float64(maxDuration(call.Duration).Milliseconds()),
				otelmetric.WithAttributes(attrs...),
			)
		}
	}
}

func providerMetricAttributes(provider *providerRuntime) []attribute.KeyValue {
	if provider == nil {
		return []attribute.KeyValue{
			attribute.String("llm_provider", "unknown"),
			attribute.String("llm_model", "unknown"),
		}
	}

	model := strings.TrimSpace(provider.modelName)
	if model == "" {
		model = "unknown"
	}

	return []attribute.KeyValue{
		attribute.String("llm_provider", normalizeMetricLabel(string(provider.name), "unknown")),
		attribute.String("llm_model", normalizeMetricLabel(model, "unknown")),
	}
}

func normalizeMetricLabel(value string, def string) string {
	trimmed := strings.TrimSpace(strings.ToLower(value))
	if trimmed == "" {
		return def
	}
	return trimmed
}

func maxDuration(v time.Duration) time.Duration {
	if v < 0 {
		return 0
	}
	return v
}
