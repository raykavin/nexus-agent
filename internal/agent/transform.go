package agent

import (
	"github.com/raykavin/nexus/internal/models"

	rmodels "github.com/raykavin/gorag/pkg/models"
)

// buildCachedChatResponse marks the cached response as a cache hit, applies
// the measured latency, and converts it into the application-level
// models.ChatResponse, including any tool call logs.
func buildCachedChatResponse(cached *rmodels.ChatResponse, latency int64) *models.ChatResponse {
	cached.CacheHit = true
	cached.Latency = latency
	return toChatResponse(cached, toModelToolCallLogs(cached.ToolCalls))
}

// toChatResponse converts a RAG-layer ChatResponse and its already-mapped tool
// call logs into the application-level models.ChatResponse, copying all
// relevant fields across package boundaries.
func toChatResponse(resp *rmodels.ChatResponse, toolCalls []models.ToolCallLog) *models.ChatResponse {
	return &models.ChatResponse{
		Output:     resp.Output,
		ToolCalls:  toolCalls,
		RAGUsed:    resp.RAGUsed,
		CacheHit:   resp.CacheHit,
		Latency:    resp.Latency,
		TokensUsed: resp.TokensUsed,
		Error:      resp.Error,
	}
}

// toModelToolCallLogs converts a slice of RAG-layer ToolCallLog entries into
// the equivalent application-level models.ToolCallLog slice, preserving all
// fields. Returns an empty (non-nil) slice when logs is empty.
func toModelToolCallLogs(logs []rmodels.ToolCallLog) []models.ToolCallLog {
	out := make([]models.ToolCallLog, 0, len(logs))
	for _, log := range logs {
		out = append(out, models.ToolCallLog{
			Name:     log.Name,
			Input:    log.Input,
			Output:   log.Output,
			Duration: log.Duration,
			Success:  log.Success,
		})
	}
	return out
}

// toRAGToolCallLogs is the inverse of toModelToolCallLogs: it converts
// application-level models.ToolCallLog entries back into the RAG-layer
// rmodels.ToolCallLog slice, preserving all fields. Returns an empty
// (non-nil) slice when logs is empty.
func toRAGToolCallLogs(logs []models.ToolCallLog) []rmodels.ToolCallLog {
	out := make([]rmodels.ToolCallLog, 0, len(logs))
	for _, log := range logs {
		out = append(out, rmodels.ToolCallLog{
			Name:     log.Name,
			Input:    log.Input,
			Output:   log.Output,
			Duration: log.Duration,
			Success:  log.Success,
		})
	}
	return out
}
