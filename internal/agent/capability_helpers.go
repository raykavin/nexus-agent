package agent

import (
	"sort"
	"strings"

	"github.com/raykavin/nexus/internal/models"
	"github.com/raykavin/nexus/internal/port"
)

func normalizeProviderCapabilities(
	raw map[string][]port.LLMCapability,
	priority []LLMProvider,
) map[LLMProvider]map[port.LLMCapability]struct{} {
	out := make(map[LLMProvider]map[port.LLMCapability]struct{}, len(priority))

	normalizedRaw := make(map[LLMProvider][]port.LLMCapability, len(raw))
	for providerName, capabilities := range raw {
		provider, err := normalizeProviderName(providerName)
		if err != nil {
			continue
		}
		normalizedRaw[provider] = append([]port.LLMCapability(nil), capabilities...)
	}

	for _, provider := range priority {
		capSet := capabilitySetFromNames(normalizedRaw[provider])
		if len(capSet) == 0 {
			capSet = defaultCapabilitiesForProvider(provider)
		}
		out[provider] = capSet
	}

	return out
}

func capabilitySetFromNames(names []port.LLMCapability) map[port.LLMCapability]struct{} {
	if len(names) == 0 {
		return nil
	}

	set := make(map[port.LLMCapability]struct{}, len(names))
	for _, capability := range names {
		if !capability.IsValid() {
			continue
		}
		set[capability] = struct{}{}
	}
	if len(set) == 0 {
		return nil
	}
	return set
}

func defaultCapabilitiesForProvider(provider LLMProvider) map[port.LLMCapability]struct{} {
	return map[port.LLMCapability]struct{}{
		port.LLMCapabilityText: {},
	}
}

func requiredCapabilitiesFromRequest(req *models.ChatRequest) map[port.LLMCapability]struct{} {
	required := map[port.LLMCapability]struct{}{
		port.LLMCapabilityText: {},
	}
	if req == nil || len(req.Media) == 0 {
		return required
	}

	for _, media := range req.Media {
		switch strings.ToLower(strings.TrimSpace(media.Type)) {
		case mediaTypeImage:
			required[port.LLMCapabilityImage] = struct{}{}
		case mediaTypeAudio:
			required[port.LLMCapabilityAudio] = struct{}{}
		}
	}
	return required
}

func capabilitySetToNames(set map[port.LLMCapability]struct{}) []string {
	if len(set) == 0 {
		return nil
	}

	names := make([]string, 0, len(set))
	for capability := range set {
		names = append(names, string(capability))
	}
	sort.Strings(names)
	return names
}
