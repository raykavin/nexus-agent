package config

import (
	"time"

	"github.com/raykavin/nexus/internal/port"
)

type serverConfig struct {
	Port           uint16        `mapstructure:"port"`
	IdleTimeout    time.Duration `mapstructure:"idle_timeout"`
	ReadTimeout    time.Duration `mapstructure:"read_timeout"`
	WriteTimeout   time.Duration `mapstructure:"write_timeout"`
	RequestTimeout time.Duration `mapstructure:"request_timeout"`
	AllowedOrigins []string      `mapstructure:"allowed_origins"`
	MaxBodyBytes   int64         `mapstructure:"max_body_bytes"`
}

var _ port.ServerConfigProvider = serverConfig{}

// GetPort implements [port.ServerConfigProvider].
func (s serverConfig) GetPort() uint16 { return s.Port }

// GetIdleTimeout implements [port.ServerConfigProvider].
func (s serverConfig) GetIdleTimeout() time.Duration { return s.IdleTimeout }

// GetReadTimeout implements [port.ServerConfigProvider].
func (s serverConfig) GetReadTimeout() time.Duration { return s.ReadTimeout }

// GetRequestTimeout implements [port.ServerConfigProvider].
func (s serverConfig) GetRequestTimeout() time.Duration { return s.RequestTimeout }

// GetWriteTimeout implements [port.ServerConfigProvider].
func (s serverConfig) GetWriteTimeout() time.Duration { return s.WriteTimeout }

// GetAllowedOrigins implements [port.ServerConfigProvider].
func (s serverConfig) GetAllowedOrigins() []string { return s.AllowedOrigins }

// GetMaxBodyBytes implements [port.ServerConfigProvider].
func (s serverConfig) GetMaxBodyBytes() int64 { return s.MaxBodyBytes }
