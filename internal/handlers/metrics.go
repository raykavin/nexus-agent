package handlers

import (
	"net/http"
	"runtime"

	"github.com/raykavin/nexus/internal/agent"

	"github.com/gin-gonic/gin"
)

// MetricsHandler returns runtime and agent metrics.
func MetricsHandler(agentInstance *agent.Agent) gin.HandlerFunc {
	return func(c *gin.Context) {
		if agentInstance == nil {
			c.JSON(http.StatusInternalServerError, map[string]any{
				"status": "error",
				"error":  "agent is not initialized",
			})
			return
		}

		snapshot := agentInstance.MetricsSnapshot()
		snapshot["active_goroutines"] = runtime.NumGoroutine()
		c.JSON(http.StatusOK, snapshot)
	}
}
