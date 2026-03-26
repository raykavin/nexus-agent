package config

import (
	"testing"

	"github.com/raykavin/nexus/internal/port"
)

func TestGetLLMProvider(t *testing.T) {
	cfg := config{
		LLMProviders: map[string]llmProviderConfig{
			"OpenAI": {
				BaseURL:          "https://api.openai.com/v1",
				Model:            "gpt-4o-mini",
				SchemaTemplate:   "./schemas/openai_gpt4_schema.json",
				NativeToolCaller: true,
				Capabilities:     []string{"text", "image"},
			},
			"OpenRouter": {
				BaseURL:        "https://openrouter.ai/api/v1",
				Model:          "openai/gpt-4o-mini",
				SchemaTemplate: "./schemas/openrouter_schema.json",
				SiteURL:        "https://example.com",
				AppName:        "chatbot",
				Capabilities:   []string{"text"},
			},
		},
	}

	provider := cfg.GetLLMProvider("openai")
	if provider == nil {
		t.Fatalf("expected provider config, got nil")
	}
	if provider.GetName() != "openai" {
		t.Fatalf("expected normalized name openai, got %q", provider.GetName())
	}
	if provider.GetModel() != "gpt-4o-mini" {
		t.Fatalf("expected model gpt-4o-mini, got %q", provider.GetModel())
	}
	if provider.GetSchemaTemplatePath() != "./schemas/openai_gpt4_schema.json" {
		t.Fatalf("unexpected schema template path: %q", provider.GetSchemaTemplatePath())
	}
	if !provider.GetNativeToolCaller() {
		t.Fatal("expected native_tool_caller to be true")
	}
	caps := provider.GetCapabilities()
	if len(caps) != 2 || caps[0] != port.LLMCapabilityText || caps[1] != port.LLMCapabilityImage {
		t.Fatalf("unexpected capabilities: %#v", caps)
	}

	if cfg.GetLLMProvider("missing") != nil {
		t.Fatalf("expected nil for unknown provider")
	}

	openRouter := cfg.GetLLMProvider("openrouter")
	if openRouter == nil {
		t.Fatalf("expected openrouter provider config, got nil")
	}
	if openRouter.GetName() != "openrouter" {
		t.Fatalf("expected normalized name openrouter, got %q", openRouter.GetName())
	}
	if openRouter.GetSiteURL() != "https://example.com" {
		t.Fatalf("unexpected openrouter site_url: %q", openRouter.GetSiteURL())
	}
	if openRouter.GetAppName() != "chatbot" {
		t.Fatalf("unexpected openrouter app_name: %q", openRouter.GetAppName())
	}
}

func TestGetLLMRoutingDefaultEmbedder(t *testing.T) {
	cfg := config{
		LLMRouting: llmRoutingConfig{
			DefaultEmbedder: " Ollama ",
		},
	}

	if got := cfg.GetLLMRouting().GetDefaultEmbedder(); got != "ollama" {
		t.Fatalf("expected normalized default embedder, got %q", got)
	}
}

func TestGetTelemetryAndRuntimeEnv(t *testing.T) {
	cfg := config{
		Telemetry: telemetryConfig{
			Enabled:        true,
			ServiceName:    "svc",
			ServiceVersion: "1.2.3",
			Environment:    "staging",
			OTLPEndpoint:   "otel:4317",
			OTLPInsecure:   false,
			MetricsHost:    "127.0.0.1",
			MetricsPort:    9999,
			MetricsPath:    "/m",
		},
	}

	tel := cfg.GetTelemetry()
	if tel == nil {
		t.Fatal("expected telemetry config, got nil")
	}
	if !tel.IsEnabled() || tel.GetServiceName() != "svc" || tel.GetServiceVersion() != "1.2.3" {
		t.Fatalf("unexpected telemetry config: %+v", tel)
	}
	if tel.GetEnvironment() != "staging" || tel.GetOTLPEndpoint() != "otel:4317" {
		t.Fatalf("unexpected telemetry endpoint/env: env=%q endpoint=%q", tel.GetEnvironment(), tel.GetOTLPEndpoint())
	}
	if tel.IsOTLPInsecure() {
		t.Fatal("expected otlp insecure false")
	}
	if tel.GetMetricsHost() != "127.0.0.1" || tel.GetMetricsPort() != 9999 || tel.GetMetricsPath() != "/m" {
		t.Fatalf("unexpected metrics config: host=%q port=%d path=%q",
			tel.GetMetricsHost(), tel.GetMetricsPort(), tel.GetMetricsPath())
	}
}
