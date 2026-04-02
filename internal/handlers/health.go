package handlers

import (
	"net/http"
	"time"

	"github.com/raykavin/nexus/internal/agent"
	"github.com/raykavin/nexus/internal/port"

	"github.com/gin-gonic/gin"
)

const (
	healthStatusOK       = "ok"
	healthStatusError    = "error"
	healthStatusDegraded = "degraded"
)

type healthErrorPayload struct {
	Status string `json:"status"`
	Error  string `json:"error"`
}

type livePayload struct {
	Status string `json:"status"`
}

type readyPayload struct {
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

// HealthHandler returns runtime health and configuration metadata.
func HealthHandler(cfg port.ConfigProvider, agentInstance *agent.Agent) gin.HandlerFunc {
	start := time.Now()
	return func(c *gin.Context) {
		if agentInstance == nil || cfg == nil {
			c.JSON(http.StatusInternalServerError, healthErrorPayload{
				Status: healthStatusError,
				Error:  "health dependencies are not initialized",
			})
			return
		}

		c.JSON(http.StatusOK, buildHealthPayload(cfg, agentInstance, start))
	}
}

// LiveHandler responds to liveness probes. Returns 200 as long as the process
// is running. It does not evaluate provider health.
func LiveHandler() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.JSON(http.StatusOK, livePayload{Status: healthStatusOK})
	}
}

// ReadyHandler responds to readiness probes. Returns 503 when all configured
// LLM providers have been tried and every one of them has a 100% error rate,
// indicating the agent cannot serve requests. Returns 200 otherwise.
func ReadyHandler(agentInstance *agent.Agent) gin.HandlerFunc {
	return func(c *gin.Context) {
		if agentInstance == nil {
			c.JSON(http.StatusInternalServerError, readyPayload{
				Status: healthStatusError,
				Reason: "agent is not initialized",
			})
			return
		}

		if agentInstance.AllProvidersUnhealthy() {
			c.JSON(http.StatusServiceUnavailable, readyPayload{
				Status: healthStatusDegraded,
				Reason: "all LLM providers are failing",
			})
			return
		}

		c.JSON(http.StatusOK, readyPayload{Status: healthStatusOK})
	}
}
