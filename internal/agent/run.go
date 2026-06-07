package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"strconv"
	"strings"
	"time"

	"github.com/raykavin/nexus/internal/models"
	"github.com/raykavin/nexus/internal/port"

	rmodels "github.com/raykavin/gorag/pkg/models"
)

// isRetryableError reports whether err is a transient provider error worth retrying
// (rate-limit, server overload, gateway timeout). Non-retryable errors (auth failures,
// bad requests) are returned immediately without consuming retry budget.
func isRetryableError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "rate limit") ||
		strings.Contains(msg, "429") ||
		strings.Contains(msg, "503") ||
		strings.Contains(msg, "502") ||
		strings.Contains(msg, "overloaded") ||
		strings.Contains(msg, "too many requests") ||
		strings.Contains(msg, "server error") ||
		strings.Contains(msg, "internal server error")
}

// retryWithBackoff calls fn up to 1+maxRetries times. On each retryable failure it
// waits baseDelay * 2^attempt before the next attempt. Non-retryable errors and
// context cancellation abort the loop immediately.
func retryWithBackoff(ctx context.Context, maxRetries int, baseDelay time.Duration, fn func() error) error {
	var lastErr error
	for attempt := 0; attempt <= maxRetries; attempt++ {
		lastErr = fn()
		if lastErr == nil || !isRetryableError(lastErr) {
			return lastErr
		}
		if attempt >= maxRetries {
			break
		}
		base := baseDelay * (1 << attempt)                        // 500ms, 1s, 2s, …
		jitter := time.Duration(rand.Int63n(int64(base >> 1)))    // 0 – 50 % of base
		timer := time.NewTimer(base + jitter)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return lastErr
}

// Cache

// checkCache probes the response cache for a previously computed answer.
// Returns the cached response and true on a hit, or (nil, false) on a miss.
func (a *Agent) checkCache(ctx context.Context, req *models.ChatRequest, start time.Time) (*models.ChatResponse, bool) {
	cached, ok := a.respCache.Get(buildRequestCacheKey(req), req.History[0].Input)
	if !ok {
		return nil, false
	}

	a.metrics.cacheHits.Add(1)
	a.recordOTELCacheHit(ctx)
	a.recordOTELAgentRequest(ctx, "cache", "success", time.Since(start), nil)

	latency := updateTotalLatency(a.metrics, start)
	return buildCachedChatResponse(cached, latency), true
}

// Inference

// runInference drives the full LLM inference pipeline for a single request.
//
// It selects an ordered list of capable providers, then attempts inference
// against each one in turn. Providers are skipped on timeout when fallback is
// enabled; any other error is returned immediately.
//
// On success it records metrics, pins the winning provider to the session,
// writes the result to cache, and returns the response.
//
// Errors:
//   - ErrNoProviderForCaps: no provider satisfies the required capabilities.
//   - ErrInitializingLLM:   all providers were exhausted.
func (a *Agent) runInference(
	ctx context.Context,
	req *models.ChatRequest,
	prep preparedInputs,
	ragUsed bool,
	start time.Time,
) (*models.ChatResponse, error) {
	llmCtx, cancel := context.WithTimeout(ctx, a.cfg.RequestTimeout)
	defer cancel()

	providers, err := a.resolveProviders(ctx, req, start)
	if err != nil {
		return nil, err
	}

	for idx, provider := range providers {
		var resp *rmodels.ChatResponse
		var inferErr error

		// P11: retry transient provider errors with exponential backoff.
		retryErr := retryWithBackoff(llmCtx, DefaultMaxRetries, DefaultRetryBaseDelay, func() error {
			var e error
			resp, e = a.attemptInference(llmCtx, ctx, provider, prep, ragUsed)
			return e
		})

		// P14: record provider health regardless of outcome.
		a.recordProviderHealth(provider.name, retryErr)

		inferErr = retryErr
		if inferErr != nil {
			if !a.shouldFallback(inferErr, llmCtx, idx, len(providers)) {
				a.recordOTELAgentRequest(ctx, "llm", "error", time.Since(start), provider)
				return nil, inferErr
			}
			a.logFallback(ctx, provider, providers[idx+1])
			continue
		}

		return a.commitInference(ctx, req, resp, provider, resolveSessionKey(req), start), nil
	}

	a.recordOTELAgentRequest(ctx, "llm", "error", time.Since(start), nil)
	return nil, fmt.Errorf("%w: all providers exhausted", ErrInitializingLLM)
}

// resolveProviders returns the ordered provider list for the request's session
// and required capabilities. Returns an error when no provider qualifies.
func (a *Agent) resolveProviders(ctx context.Context, req *models.ChatRequest, start time.Time) ([]*providerRuntime, error) {
	requiredCaps := requiredCapabilitiesFromRequest(req)
	providers := a.orderedProvidersForInference(resolveSessionKey(req), requiredCaps)

	if len(providers) == 0 {
		a.recordOTELAgentRequest(ctx, "llm", "error", time.Since(start), nil)
		return nil, fmt.Errorf("%w: %s",
			ErrNoProviderForCaps,
			strings.Join(capabilitySetToNames(requiredCaps), ","),
		)
	}

	if !a.isTimeoutFallbackEnabled() {
		return providers[:1], nil
	}
	return providers, nil
}

// commitInference records success metrics, pins the session provider,
// caches the result, and converts the internal response to ChatResponse.
func (a *Agent) commitInference(
	ctx context.Context,
	req *models.ChatRequest,
	resp *rmodels.ChatResponse,
	provider *providerRuntime,
	sessionKey string,
	start time.Time,
) *models.ChatResponse {
	latency := updateTotalLatency(a.metrics, start)
	a.recordOTELAgentRequest(ctx, "llm", "success", time.Duration(latency)*time.Millisecond, provider)
	a.pinSessionProvider(sessionKey, provider.name)
	a.respCache.Set(buildRequestCacheKey(req), req.History[0].Input, resp,
		a.cacheTTL.ShortTools, a.cacheTTL.MediumTools)
	return toChatResponse(resp, nil)
}

// attemptInference builds the message slice and calls the LLM for one provider.
// It records per-provider OTEL metrics regardless of success or failure.
func (a *Agent) attemptInference(
	llmCtx, otelCtx context.Context,
	provider *providerRuntime,
	prep preparedInputs,
	ragUsed bool,
) (*rmodels.ChatResponse, error) {
	start := time.Now()

	messages, err := a.buildMessages(provider, prep)
	if err != nil {
		a.recordOTELProviderRequest(otelCtx, provider, "error", time.Since(start))
		return nil, err
	}

	output, toolLogs, activeSessions, err := a.executeWithProvider(llmCtx, provider, messages)
	duration := time.Since(start)
	if err != nil {
		a.recordOTELProviderRequest(otelCtx, provider, "error", duration)
		return nil, err
	}

	a.recordOTELProviderRequest(otelCtx, provider, "success", duration)
	a.recordInferenceMetrics(otelCtx, provider, activeSessions, prep.sessionKey, toolLogs)

	return a.buildRAGResponse(messages, output, toolLogs, ragUsed, 0), nil
}

// recordInferenceMetrics emits tool-call counters, OTEL spans, and debug logs
// after a successful provider execution.
func (a *Agent) recordInferenceMetrics(
	ctx context.Context,
	provider *providerRuntime,
	activeSessions int64,
	sessionKey string,
	toolLogs []models.ToolCallLog,
) {
	a.metrics.toolCallsTotal.Add(int64(len(toolLogs)))
	a.recordOTELToolCalls(ctx, toolLogs)
	a.logIgnoredToolCalls(toolLogs)

	requestID := port.RequestIDFromContext(ctx)
	for _, entry := range toolLogs {
		a.log.
			WithField("audit", "tool_call").
			WithField("request_id", requestID).
			WithField("session_key", sessionKey).
			WithField("provider", provider.name).
			WithField("tool", entry.Name).
			WithField("success", strconv.FormatBool(entry.Success)).
			WithField("duration_ms", entry.Duration.Milliseconds()).
			Info("Tool invocation audit")
	}

	a.log.
		WithField("request_id", requestID).
		WithField("llm_provider", provider.name).
		WithField("llm_model", strings.TrimSpace(provider.modelName)).
		WithField("active_sessions", activeSessions).
		Debug("LLM inference executed")
}

// Provider execution

// executeWithProvider runs the tool-caller loop against a single provider.
// It manages the per-provider active-session counter and optionally applies
// the load-balancing timeout when fallback is enabled.
func (a *Agent) executeWithProvider(
	ctx context.Context,
	provider *providerRuntime,
	messages []models.Message,
) (output string, toolLogs []models.ToolCallLog, activeSessions int64, err error) {
	if provider == nil || provider.llm == nil || provider.toolCaller == nil {
		return "", nil, 0, fmt.Errorf("%w: no available provider", ErrInitializingLLM)
	}

	execCtx, cancel := a.providerContext(ctx)
	defer cancel()

	activeSessions = provider.activeSession.Add(1)
	defer provider.activeSession.Add(-1)

	toolLogs = make([]models.ToolCallLog, 0, 4)
	output, err = provider.toolCaller.Execute(execCtx, provider.llm, messages, &toolLogs)
	return
}

// providerContext returns a child context for a single provider execution.
// When load-balancing timeout is enabled it applies LLMRoutingLoadBalancingTimeout;
// otherwise it inherits the parent context unchanged.
func (a *Agent) providerContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if a.isTimeoutFallbackEnabled() {
		return context.WithTimeout(ctx, a.cfg.LLMRoutingLoadBalancingTimeout)
	}
	return ctx, func() {}
}

// Fallback

// shouldFallback returns true when a timeout error occurred, the parent context
// is still valid, fallback is enabled, and there is at least one more provider.
func (a *Agent) shouldFallback(err error, ctx context.Context, idx, total int) bool {
	return a.isTimeoutFallbackEnabled() &&
		isTimeoutError(err) &&
		ctx.Err() == nil &&
		idx < total-1
}

// logFallback records an OTEL fallback span and emits a warning log.
func (a *Agent) logFallback(ctx context.Context, current, next *providerRuntime) {
	a.recordOTELProviderFallback(ctx, current, next, "timeout")
	a.log.
		WithField("llm_provider", current.name).
		WithField("llm_model", strings.TrimSpace(current.modelName)).
		WithField("fallback_provider", next.name).
		Warn("LLM provider timed out, falling back to next provider")
}

// Response assembly

// buildRAGResponse assembles the internal ChatResponse from LLM outputs.
func (a *Agent) buildRAGResponse(
	messages []models.Message,
	output string,
	toolLogs []models.ToolCallLog,
	ragUsed bool,
	latency int64,
) *rmodels.ChatResponse {
	return &rmodels.ChatResponse{
		Output:     finalizeOutput(output),
		ToolCalls:  toRAGToolCallLogs(toolLogs),
		RAGUsed:    ragUsed,
		CacheHit:   false,
		Latency:    latency,
		TokensUsed: estimateTotalTokens(messages, output),
	}
}

// Tool call diagnostics

// logIgnoredToolCalls emits a debug log for every failed tool call that
// reports missing required arguments, helping diagnose prompt or schema issues.
func (a *Agent) logIgnoredToolCalls(toolLogs []models.ToolCallLog) {
	for _, entry := range toolLogs {
		if entry.Success {
			continue
		}
		if missing := extractMissingArgs(entry.Output); missing != "" {
			a.log.
				WithField("tool", entry.Name).
				WithField("missing_fields", missing).
				Debug("Tool call ignored due to missing required fields")
		}
	}
}

// extractMissingArgs parses a JSON tool output and extracts the list of
// missing fields from an error message prefixed with "campos obrigatórios ausentes:".
// Returns an empty string if the output does not match this pattern.
func extractMissingArgs(output string) string {
	var payload map[string]any
	if err := json.Unmarshal([]byte(output), &payload); err != nil {
		return ""
	}

	raw, ok := payload["error"].(string)
	if !ok {
		return ""
	}

	const prefix = "campos obrigatórios ausentes:"
	if !strings.HasPrefix(strings.ToLower(raw), prefix) {
		return ""
	}

	return strings.TrimSpace(raw[len(prefix):])
}
