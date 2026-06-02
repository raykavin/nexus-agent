package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	agentpkg "github.com/raykavin/nexus/internal/agent"
	"github.com/raykavin/nexus/internal/models"
	"github.com/raykavin/nexus/internal/port"
)

func TestProviderNames(t *testing.T) {
	providers := []agentpkg.LLMProvider{agentpkg.LLMProviderOpenAI, agentpkg.LLMProviderOllama}
	names := providerNames(providers)
	if len(names) != 2 {
		t.Fatalf("expected 2 provider names, got %d", len(names))
	}
	if names[0] != "openai" || names[1] != "ollama" {
		t.Fatalf("unexpected provider names: %v", names)
	}

	if got := providerNames(nil); got != nil {
		t.Fatalf("expected nil for empty provider slice, got %v", got)
	}
}

func TestCapabilityNames(t *testing.T) {
	in := []port.LLMCapability{port.LLMCapabilityText, port.LLMCapabilityAudio}
	out := capabilityNames(in)
	if len(out) != 2 || out[0] != "text" || out[1] != "audio" {
		t.Fatalf("unexpected copied capabilities: %v", out)
	}
}

func TestDefaultSchemaTemplateForProvider(t *testing.T) {
	adapters := registeredLLMAdapters()

	openAI := defaultSchemaTemplateForProvider("openai", adapters)
	if !strings.Contains(openAI, "/chat/completions") {
		t.Fatalf("expected openai template to contain chat completions payload, got: %s", openAI)
	}

	openRouter := defaultSchemaTemplateForProvider("openrouter", adapters)
	if !strings.Contains(openRouter, "/chat/completions") {
		t.Fatalf("expected openrouter template to contain chat completions payload, got: %s", openRouter)
	}

	ollama := defaultSchemaTemplateForProvider("ollama", adapters)
	if !strings.Contains(ollama, "\"options\"") {
		t.Fatalf("expected default template to include options, got: %s", ollama)
	}
}

func TestEnsureSystemPrompt(t *testing.T) {
	if err := ensureSystemPrompt(""); err == nil {
		t.Fatal("expected error for empty system prompt path")
	}

	tmp := t.TempDir()
	path := filepath.Join(tmp, "prompts", "system.txt")
	if err := ensureSystemPrompt(path); err != nil {
		t.Fatalf("ensure system prompt: %v", err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read created prompt: %v", err)
	}
	if got := strings.TrimSpace(string(raw)); got != "You are a helpful assistant." {
		t.Fatalf("unexpected default prompt content: %q", got)
	}

	custom := "custom prompt"
	if err := os.WriteFile(path, []byte(custom), 0o644); err != nil {
		t.Fatalf("write custom prompt: %v", err)
	}
	if err := ensureSystemPrompt(path); err != nil {
		t.Fatalf("ensure existing system prompt: %v", err)
	}
	raw, err = os.ReadFile(path)
	if err != nil {
		t.Fatalf("read prompt after second ensure: %v", err)
	}
	if string(raw) != custom {
		t.Fatalf("existing prompt should not be overwritten, got %q", string(raw))
	}
}

func TestEnsureSchemaTemplate(t *testing.T) {
	adapters := registeredLLMAdapters()
	openAI := findProviderAdapter(adapters, "openai")
	ollama := findProviderAdapter(adapters, "ollama")

	if err := ensureSchemaTemplate(openAI, ""); err == nil {
		t.Fatal("expected error for empty schema template path")
	}

	tmp := t.TempDir()
	path := filepath.Join(tmp, "schemas", "openai.json")
	if err := ensureSchemaTemplate(openAI, path); err != nil {
		t.Fatalf("ensure openai schema: %v", err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read created openai schema: %v", err)
	}
	if !strings.Contains(string(raw), "/chat/completions") {
		t.Fatalf("unexpected openai schema template: %s", string(raw))
	}

	pathDefault := filepath.Join(tmp, "schemas", "ollama.json")
	if err := ensureSchemaTemplate(ollama, pathDefault); err != nil {
		t.Fatalf("ensure default schema: %v", err)
	}
	raw, err = os.ReadFile(pathDefault)
	if err != nil {
		t.Fatalf("read created default schema: %v", err)
	}
	if !strings.Contains(string(raw), "\"options\"") {
		t.Fatalf("unexpected default schema template: %s", string(raw))
	}
}

func TestToMCPJSONSchema(t *testing.T) {
	schema := agentpkg.JSONSchema{
		Type: "object",
		Properties: map[string]models.SchemaField{
			"plan": {
				Type:        "string",
				Description: "Plan identifier",
				Enum:        []string{"A", "B"},
			},
		},
		Required: []string{"plan"},
	}

	out := toMCPJSONSchema(schema)
	if out.Type != "object" {
		t.Fatalf("unexpected schema type: %q", out.Type)
	}
	if len(out.Properties) != 1 {
		t.Fatalf("unexpected properties len: %d", len(out.Properties))
	}
	if out.Properties["plan"].Type != "string" {
		t.Fatalf("unexpected property type: %q", out.Properties["plan"].Type)
	}
	if len(out.Required) != 1 || out.Required[0] != "plan" {
		t.Fatalf("unexpected required fields: %v", out.Required)
	}
}

func TestToAgentToolDefs(t *testing.T) {
	defs := []agentpkg.Definition{
		{
			Tool: nil,
			Schema: agentpkg.JSONSchema{
				Type: "object",
			},
			Description: "desc",
		},
	}

	out := toAgentToolDefs(defs)
	if len(out) != 1 {
		t.Fatalf("unexpected tool def count: %d", len(out))
	}
	if out[0].Description != "desc" {
		t.Fatalf("unexpected description: %q", out[0].Description)
	}
	if out[0].Schema.Type != "object" {
		t.Fatalf("unexpected schema type: %q", out[0].Schema.Type)
	}
}
