package handlers

import (
	"context"

	"github.com/raykavin/nexus/internal/agent"
	"github.com/raykavin/nexus/internal/port"
	"github.com/raykavin/nexus/internal/streaming"

	"github.com/gin-gonic/gin"
)

const (
	sseContentType = "text/event-stream"
	sseNoCache     = "no-cache"
	sseKeepAlive   = "keep-alive"
)

// StreamHandler streams model output as SSE and supports tool calls during generation.
func StreamHandler(
	srvCfg port.ServerConfigProvider,
	streamer *streaming.Streamer,
	agentInstance *agent.Agent,
	log port.Logger,
) gin.HandlerFunc {
	return func(c *gin.Context) {
		err := validateStreamDependencies(streamer, agentInstance)
		if err != nil {
			log.WithError(err).Error("stream dependency validation failed")
			writeErrorMessage(c, 500, "streaming service unavailable")
			return
		}

		req, err := bindAndValidateRequest(c)
		if err != nil {
			writeErrorMessage(c, 400, err.Error())
			return
		}

		ctx, cancel := context.WithTimeout(
			port.WithRequestID(c.Request.Context(), c.GetString("request_id")),
			srvCfg.GetRequestTimeout(),
		)
		defer cancel()

		messages, _, err := agentInstance.PrepareMessages(ctx, req)
		if err != nil {
			log.WithError(err).WithField("request_id", c.GetString("request_id")).Error("stream message preparation failed")
			writeErrorMessage(c, 500, "an error occurred processing your request")
			return
		}

		setSSEHeaders(c)
		_ = streamer.StreamResponse(
			ctx,
			c.Writer,
			messages,
			agentInstance.ToolCaller(),
		)
	}
}
