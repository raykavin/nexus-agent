package handlers

import (
	"context"
	"net/http"

	"github.com/raykavin/nexus/internal/agent"
	"github.com/raykavin/nexus/internal/port"

	"github.com/gin-gonic/gin"
)

// ChatHandler handles chat requests and delegates execution to the agent.
func ChatHandler(srvCfg port.ServerConfigProvider, agent *agent.Agent, log port.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		if agent == nil {
			writeInternalError(c, "agent is not initialized")
			return
		}

		req, err := bindAndValidateRequest(c)
		if err != nil {
			writeBadRequest(c, err.Error())
			return
		}

		ctx, cancel := context.WithTimeout(
			port.WithRequestID(c.Request.Context(), c.GetString("request_id")),
			srvCfg.GetRequestTimeout(),
		)
		defer cancel()

		resp, runErr := agent.Run(ctx, req)
		if runErr != nil {
			log.WithError(runErr).WithField("request_id", c.GetString("request_id")).Error("chat inference failed")
			writeInternalError(c, "an error occurred processing your request")
			return
		}

		setResponseHeaders(c, resp)
		c.JSON(http.StatusOK, resp)
	}
}
