package agent

import (
	"strings"
	"time"

	"github.com/raykavin/nexus/internal/models"
)

// validateRequest validades the chat request
func validateRequest(req *models.ChatRequest) error {
	if req == nil {
		return ErrNilRequest
	}
	if len(req.History) == 0 {
		return ErrEmptyHistory
	}
	if strings.TrimSpace(req.Text) == "" && len(req.Media) == 0 {
		return ErrEmptyInput
	}
	return nil
}

// updateTotalLatency updates the total latency in metrics
func updateTotalLatency(m *metrics, start time.Time) int64 {
	latency := time.Since(start).Milliseconds()
	m.totalLatencyMs.Add(latency)
	return latency
}
