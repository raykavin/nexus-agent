package agent

import (
	"context"
	"strings"

	"github.com/raykavin/nexus/internal/models"
	"github.com/raykavin/nexus/internal/port"
)

func (a *Agent) transcribeAudio(ctx context.Context, media models.MessageMedia) (string, error) {
	if len(media.Data) == 0 {
		return "", errEmptyMediaPayload
	}

	runtime, providerCfg, ok := a.selectAudioTranscriptionProvider()
	if !ok || runtime == nil || runtime.adapter == nil {
		return "", errAudioTranscriptionUnavailable
	}

	transcriber, ok := runtime.adapter.(port.AudioTranscriptionProviderAdapter)
	if !ok {
		return "", errAudioTranscriptionUnavailable
	}

	return transcriber.TranscribeAudio(ctx, providerCfg, media)
}

func (a *Agent) selectAudioTranscriptionProvider() (*providerRuntime, port.LLMProviderConfig, bool) {
	required := map[port.LLMCapability]struct{}{port.LLMCapabilityAudio: {}}

	for _, runtime := range a.providerOrder() {
		if runtime == nil || runtime.adapter == nil {
			continue
		}

		provider := runtime.name
		if !a.providerSupportsCapabilities(provider, required) {
			continue
		}
		if _, ok := runtime.adapter.(port.AudioTranscriptionProviderAdapter); !ok {
			continue
		}

		providerCfg := a.cfg.ProviderConfig(provider)
		if providerCfg == nil {
			continue
		}
		if strings.TrimSpace(providerCfg.GetAPIKey()) == "" {
			continue
		}

		return runtime, providerCfg, true
	}

	return nil, nil, false
}
