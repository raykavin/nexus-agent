package config

import (
	"time"

	"github.com/raykavin/nexus/internal/port"
)

type mcpConfig struct {
	Addr           string        `mapstructure:"addr"`
	Enabled        bool          `mapstructure:"enabled"`
	RequestTimeout time.Duration `mapstructure:"request_timeout"`
	Token          string        `mapstructure:"token"`
}

var _ port.MCPConfigProvider = mcpConfig{}

// GetServerAddr implements [port.MCPConfigProvider].
func (m mcpConfig) GetServerAddr() string { return m.Addr }

// IsServerEnabled implements [port.MCPConfigProvider].
func (m mcpConfig) IsServerEnabled() bool { return m.Enabled }

// GetRequestTimeout implements [port.MCPConfigProvider].
func (m mcpConfig) GetRequestTimeout() time.Duration { return m.RequestTimeout }

// GetToken implements [port.MCPConfigProvider].
func (m mcpConfig) GetToken() string { return m.Token }
