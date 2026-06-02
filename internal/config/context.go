package config

import "github.com/raykavin/nexus/internal/port"

type contextConfig struct {
	MaxContextTokens int `mapstructure:"max_context_tokens"`
	MaxHistoryTurns  int `mapstructure:"max_history_turns"`
	MaxToolIter      int `mapstructure:"max_tool_iter"`
}

var _ port.ContextConfigProvider = contextConfig{}

// GetMaxContextTokens implements [port.ContextConfigProvider].
func (c contextConfig) GetMaxContextTokens() int { return c.MaxContextTokens }

// GetMaxHistoryTurns implements [port.ContextConfigProvider].
func (c contextConfig) GetMaxHistoryTurns() int { return c.MaxHistoryTurns }

// GetMaxToolIter implements [port.ContextConfigProvider].
func (c contextConfig) GetMaxToolIter() int { return c.MaxToolIter }
