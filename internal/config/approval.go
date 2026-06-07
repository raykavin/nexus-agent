package config

import (
	"time"

	"github.com/raykavin/nexus/internal/port"
)

type approvalConfig struct {
	Enabled bool          `mapstructure:"enabled"`
	Timeout time.Duration `mapstructure:"timeout"`
}

var _ port.ApprovalConfigProvider = approvalConfig{}

// IsEnabled implements [port.ApprovalConfigProvider].
func (a approvalConfig) IsEnabled() bool { return a.Enabled }

// GetTimeout implements [port.ApprovalConfigProvider].
func (a approvalConfig) GetTimeout() time.Duration {
	if a.Timeout > 0 {
		return a.Timeout
	}
	return 5 * time.Minute
}
