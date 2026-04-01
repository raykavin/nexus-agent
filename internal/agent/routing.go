package agent

import (
	"sort"
	"strings"

	"github.com/raykavin/nexus/internal/port"
)

// Routing

func (a *Agent) providerOrder() []*providerRuntime {
	ordered := make([]*providerRuntime, 0, len(a.providerPriority))
	for _, name := range a.providerPriority {
		if rt, ok := a.providers[name]; ok && rt != nil {
			ordered = append(ordered, rt)
		}
	}
	return ordered
}

func (a *Agent) defaultProvider() *providerRuntime {
	if ordered := a.providerOrder(); len(ordered) > 0 {
		return ordered[0]
	}
	return nil
}

func (a *Agent) isSessionRoutingEnabled() bool {
	return a.cfg.LLMRoutingEnabled &&
		a.cfg.LLMRoutingLoadBalancingSessions > 0 &&
		(a.routingMode.IsBoth() || a.routingMode.IsSessions())
}

func (a *Agent) isPinningSessionEnabled() bool {
	return a.cfg.LLMRoutingPinningSession
}

func (a *Agent) isTimeoutFallbackEnabled() bool {
	return a.cfg.LLMRoutingEnabled &&
		a.cfg.LLMRoutingLoadBalancingTimeout > 0 &&
		(a.routingMode.IsBoth() || a.routingMode.IsTimeout())
}

func (a *Agent) providerSupportsCapabilities(
	provider LLMProvider,
	required map[port.LLMCapability]struct{},
) bool {
	if len(required) == 0 {
		return true
	}
	caps, ok := a.providerCapabilities[provider]
	if !ok || len(caps) == 0 {
		return false
	}
	for cap := range required {
		if _, exists := caps[cap]; !exists {
			return false
		}
	}
	return true
}

// filteredProviderNames returns the provider priority list pre-filtered by
// required capabilities. Results are cached after the first call for a given
// capability set since capabilities are fixed at startup.
func (a *Agent) filteredProviderNames(required map[port.LLMCapability]struct{}) []LLMProvider {
	if len(required) == 0 {
		return a.providerPriority
	}

	key := capabilitySetKey(required)
	if cached, ok := a.capabilityCache.Load(key); ok {
		return cached.([]LLMProvider)
	}

	filtered := make([]LLMProvider, 0, len(a.providerPriority))
	for _, name := range a.providerPriority {
		if a.providerSupportsCapabilities(name, required) {
			filtered = append(filtered, name)
		}
	}

	a.capabilityCache.Store(key, filtered)
	return filtered
}

// orderedProvidersForInference returns providers sorted by load and filtered
// by capability, with the pinned session provider promoted to first if present.
// Providers whose circuit breaker is currently open are excluded.
func (a *Agent) orderedProvidersForInference(
	sessionKey string,
	required map[port.LLMCapability]struct{},
) []*providerRuntime {
	// P3: use cached capability filter , O(1) after first call.
	filteredNames := a.filteredProviderNames(required)

	ordered := make([]*providerRuntime, 0, len(filteredNames))
	for _, name := range filteredNames {
		rt, ok := a.providers[name]
		if !ok || rt == nil {
			continue
		}
		// Skip providers whose circuit breaker is open.
		if raw, exists := a.providerHealth.Load(name); exists {
			if raw.(*ProviderHealthStatus).isOpen() {
				continue
			}
		}
		ordered = append(ordered, rt)
	}

	if len(ordered) == 0 {
		return nil
	}

	// Sort by session load when session routing is active.
	if a.isSessionRoutingEnabled() {
		limit := int64(a.cfg.LLMRoutingLoadBalancingSessions)
		sort.SliceStable(ordered, func(i, j int) bool {
			si, sj := ordered[i].activeSession.Load(), ordered[j].activeSession.Load()
			iOver, jOver := si >= limit, sj >= limit
			if iOver != jOver {
				return !iOver
			}
			return si < sj
		})
	}

	// Promote pinned session provider to first position.
	if pinnedName, ok := a.pinnedProviderName(sessionKey); ok && ordered[0].name != pinnedName {
		for i, rt := range ordered[1:] {
			if rt.name == pinnedName {
				ordered[0], ordered[i+1] = ordered[i+1], ordered[0]
				break
			}
		}
	}

	return ordered
}

func (a *Agent) pinnedProviderName(sessionKey string) (LLMProvider, bool) {
	if !a.isPinningSessionEnabled() || strings.TrimSpace(sessionKey) == "" {
		return "", false
	}

	provider, ok := a.sessionProviders.load(sessionKey)
	if !ok {
		return "", false
	}

	if !provider.IsValid() {
		a.sessionProviders.delete(sessionKey)
		return "", false
	}

	if _, exists := a.providers[provider]; !exists {
		a.sessionProviders.delete(sessionKey)
		return "", false
	}

	return provider, true
}

func (a *Agent) pinSessionProvider(sessionKey string, provider LLMProvider) {
	if !a.isPinningSessionEnabled() {
		return
	}
	if sessionKey = strings.TrimSpace(sessionKey); sessionKey == "" || !provider.IsValid() {
		return
	}
	if _, ok := a.providers[provider]; ok {
		a.sessionProviders.store(sessionKey, provider)
	}
}
