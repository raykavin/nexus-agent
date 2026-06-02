package handlers

import (
	"github.com/raykavin/nexus/internal/agent"
	"github.com/raykavin/nexus/internal/streaming"
)

func validateStreamDependencies(streamer *streaming.Streamer, agent *agent.Agent) error {
	if streamer == nil {
		return newRequestError("streamer is not initialized")
	}
	if agent == nil {
		return newRequestError("agent is not initialized")
	}
	return nil
}
