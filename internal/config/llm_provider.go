package config

import (
	"strings"
	"time"

	"github.com/raykavin/nexus/internal/port"
)

type llmRoutingConfig struct {
	// Example:
	// priority:
	//   - openai
	//   - openrouter
	//   - ollama
	DefaultEmbedder string                        `mapstructure:"default_embedder"`
	Priority        []string                      `mapstructure:"priority"`
	PinningSession  bool                          `mapstructure:"pinning_session"`
	LoadBalancing   llmRoutingLoadBalancingConfig `mapstructure:"load_balancing"`
}

type llmRoutingLoadBalancingConfig struct {
	Enabled  bool          `mapstructure:"enabled"`
	Mode     string        `mapstructure:"mode"`
	Timeout  time.Duration `mapstructure:"timeout"`
	Sessions int           `mapstructure:"sessions"`
}

var _ port.LLMRoutingConfigProvider = llmRoutingConfig{}
var _ port.LLMRoutingLoadBalancingConfigProvider = llmRoutingLoadBalancingConfig{}

// IsPinningSession implements [port.LLMRoutingConfigProvider].
func (l llmRoutingConfig) IsPinningSession() bool { return l.PinningSession }

// GetDefaultEmbedder implements [port.LLMRoutingConfigProvider].
func (l llmRoutingConfig) GetDefaultEmbedder() string { return normalize(l.DefaultEmbedder) }

// GetLoadBalancing implements [port.LLMRoutingConfigProvider].
func (l llmRoutingConfig) GetLoadBalancing() port.LLMRoutingLoadBalancingConfigProvider {
	return l.LoadBalancing
}

// IsEnabled implements [port.LLMRoutingLoadBalancingConfigProvider].
func (l llmRoutingLoadBalancingConfig) IsEnabled() bool { return l.Enabled }

// GetMode implements [port.LLMRoutingLoadBalancingConfigProvider].
func (l llmRoutingLoadBalancingConfig) GetMode() string { return l.Mode }

// GetTimeout implements [port.LLMRoutingLoadBalancingConfigProvider].
func (l llmRoutingLoadBalancingConfig) GetTimeout() time.Duration { return l.Timeout }

// GetSessions implements [port.LLMRoutingLoadBalancingConfigProvider].
func (l llmRoutingLoadBalancingConfig) GetSessions() int { return l.Sessions }

// GetPriority implements [port.LLMRoutingConfigProvider].
func (l llmRoutingConfig) GetPriority() []string {
	if len(l.Priority) == 0 {
		return nil
	}

	ordered := make([]string, 0, len(l.Priority))
	seen := make(map[string]struct{}, len(l.Priority))
	for _, provider := range l.Priority {
		if n := normalize(provider); n != "" {
			ordered, seen = appendUnique(ordered, seen, n)
		}
	}

	return ordered
}

func normalize(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}
func appendUnique(
	slice []string,
	seen map[string]struct{},
	value string,
) ([]string, map[string]struct{}) {
	if _, ok := seen[value]; !ok {
		seen[value] = struct{}{}
		slice = append(slice, value)
	}
	return slice, seen
}
