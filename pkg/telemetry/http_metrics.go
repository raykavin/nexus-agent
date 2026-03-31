package telemetry

import (
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go.opentelemetry.io/contrib/instrumentation/github.com/gin-gonic/gin/otelgin"
	"go.opentelemetry.io/otel/attribute"
	otelmetric "go.opentelemetry.io/otel/metric"
)

// HTTPMetrics stores OTel instruments used by HTTP middleware.
type HTTPMetrics struct {
	requestsTotal     otelmetric.Int64Counter
	requestDurationMs otelmetric.Float64Histogram
	responseSizeBytes otelmetric.Int64Histogram
	requestSizeBytes  otelmetric.Int64Histogram
}

// NewHTTPMetrics builds metric instruments for HTTP server traffic.
func NewHTTPMetrics(meter otelmetric.Meter) (*HTTPMetrics, error) {
	requestsTotal, err := meter.Int64Counter(
		"http_server_requests_total",
		otelmetric.WithDescription("Total number of HTTP requests"),
	)
	if err != nil {
		return nil, err
	}

	requestDurationMs, err := meter.Float64Histogram(
		"http_server_request_duration_ms",
		otelmetric.WithDescription("HTTP request duration in milliseconds"),
	)
	if err != nil {
		return nil, err
	}

	responseSizeBytes, err := meter.Int64Histogram(
		"http_server_response_size_bytes",
		otelmetric.WithDescription("HTTP response body size in bytes"),
	)
	if err != nil {
		return nil, err
	}

	requestSizeBytes, err := meter.Int64Histogram(
		"http_server_request_size_bytes",
		otelmetric.WithDescription("HTTP request body size in bytes"),
	)
	if err != nil {
		return nil, err
	}

	return &HTTPMetrics{
		requestsTotal:     requestsTotal,
		requestDurationMs: requestDurationMs,
		responseSizeBytes: responseSizeBytes,
		requestSizeBytes:  requestSizeBytes,
	}, nil
}

// TracingMiddleware returns Gin middleware that creates request traces.
func (r *Runtime) TracingMiddleware() gin.HandlerFunc {
	if r == nil {
		return func(c *gin.Context) { c.Next() }
	}
	service := strings.TrimSpace(r.serviceName)
	if service == "" {
		service = "ai-chatbot"
	}
	return otelgin.Middleware(service)
}

// HTTPMetricsMiddleware records HTTP request metrics for every route.
func (r *Runtime) HTTPMetricsMiddleware() gin.HandlerFunc {
	if r == nil || r.httpMetrics == nil {
		return func(c *gin.Context) { c.Next() }
	}

	return func(c *gin.Context) {
		start := time.Now()
		requestSize := c.Request.ContentLength
		if requestSize < 0 {
			requestSize = 0
		}

		c.Next()

		route := c.FullPath()
		if strings.TrimSpace(route) == "" {
			route = c.Request.URL.Path
		}
		statusCode := c.Writer.Status()
		attrs := []attribute.KeyValue{
			attribute.String("http.route", route),
			attribute.String("http.method", c.Request.Method),
			attribute.Int("http.status_code", statusCode),
		}

		r.httpMetrics.requestsTotal.Add(c.Request.Context(), 1, otelmetric.WithAttributes(attrs...))
		r.httpMetrics.requestDurationMs.Record(
			c.Request.Context(),
			float64(time.Since(start).Milliseconds()),
			otelmetric.WithAttributes(attrs...),
		)
		r.httpMetrics.requestSizeBytes.Record(
			c.Request.Context(),
			requestSize,
			otelmetric.WithAttributes(attrs...),
		)
		r.httpMetrics.responseSizeBytes.Record(
			c.Request.Context(),
			int64(c.Writer.Size()),
			otelmetric.WithAttributes(attrs...),
		)
	}
}
