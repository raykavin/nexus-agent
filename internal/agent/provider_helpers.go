package agent

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/raykavin/nexus/internal/port"
)

// loadSystemPrompt reads and returns the contents of the system prompt file at
// the given path. Returns an error if the file cannot be read.
func loadSystemPrompt(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("error reading system prompt: %w", err)
	}
	return string(data), nil
}

func loadSchemaTemplate(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("error reading schema template: %w", err)
	}
	return strings.TrimSpace(string(data)), nil
}

func validateSystemPromptPaths(cfg Config) error {
	priority, err := normalizeProviderPriority(cfg.LLMRoutingPriority)
	if err != nil {
		return err
	}
	for _, provider := range priority {
		path := systemPromptPathForProvider(cfg, provider)
		if strings.TrimSpace(path) == "" {
			return fmt.Errorf("%w: %s", ErrMissingSystemPrompt, provider)
		}
	}
	return nil
}

func systemPromptPathForProvider(cfg Config, provider LLMProvider) string {
	providerCfg := cfg.ProviderConfig(provider)
	if providerCfg == nil {
		return ""
	}
	return providerCfg.SystemPromptPath
}

func schemaTemplatePathForProvider(cfg Config, provider LLMProvider) string {
	providerCfg := cfg.ProviderConfig(provider)
	if providerCfg == nil {
		return ""
	}
	return providerCfg.SchemaTemplatePath
}

// normalizeProviderPriority sanitizes and deduplicates the ordered list of LLM
// provider names. Unknown provider names produce an error. An empty or
// all-blank input defaults to a single-entry list containing the Ollama
// provider.
func normalizeProviderPriority(priority []string) ([]LLMProvider, error) {
	if len(priority) == 0 {
		return []LLMProvider{LLMProviderOllama}, nil
	}

	out := make([]LLMProvider, 0, len(priority))
	seen := make(map[LLMProvider]struct{}, len(priority))
	for _, raw := range priority {
		name, err := normalizeProviderName(raw)
		if err != nil {
			return nil, err
		}
		if name == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	if len(out) == 0 {
		return []LLMProvider{LLMProviderOllama}, nil
	}
	return out, nil
}

// normalizeProviderName lowercases and trims a raw provider string, then
// validates it against the set of supported provider identifiers. Returns an
// error wrapping ErrUnsupportedProvider for unrecognized values.
func normalizeProviderName(raw string) (LLMProvider, error) {
	name := strings.ToLower(strings.TrimSpace(raw))
	llmProvider := LLMProvider(name)
	if llmProvider.IsValid() {
		return llmProvider, nil
	}

	return "", fmt.Errorf("%w: %s", ErrUnsupportedProvider, raw)
}

// normalizeRoutingMode lowercases and trims the raw routing mode string,
// returning the port.LLMRoutingMode or an error wrapping
// ErrInvalidRoutingMode for unknown values.
// An empty input defaults to both.
func normalizeRoutingMode(raw string) (port.LLMRoutingMode, error) {
	mode := strings.ToLower(strings.TrimSpace(raw))
	if mode == "" {
		return port.LLMRoutingModeBoth, nil
	}

	routingMode := port.LLMRoutingMode(mode)
	if routingMode.IsValid() {
		return routingMode, nil
	}

	return "", fmt.Errorf("%w: %s", ErrInvalidRoutingMode, raw)
}

func indexProviderAdapters(
	adapters []port.ChatModelProviderAdapter,
) (map[LLMProvider]port.ChatModelProviderAdapter, error) {
	indexed := make(map[LLMProvider]port.ChatModelProviderAdapter, len(adapters))
	for _, adapter := range adapters {
		if adapter == nil {
			continue
		}

		name, err := normalizeProviderName(adapter.Name())
		if err != nil {
			return nil, err
		}
		if _, exists := indexed[name]; exists {
			return nil, fmt.Errorf("duplicate provider adapter: %s", name)
		}
		indexed[name] = adapter
	}
	return indexed, nil
}

// buildProviderRuntimes constructs a providerRuntime for each entry in the
// priority list, initializing the underlying LLM client and tool caller
// according to the supplied configuration. Duplicate provider names are
// silently skipped. Returns an error if any provider fails to initialize.
func buildProviderRuntimes(
	cfg Config,
	toolDefs []ToolDef,
	priority []LLMProvider,
	adapters []port.ChatModelProviderAdapter,
) (map[LLMProvider]*providerRuntime, error) {
	adapterIndex, err := indexProviderAdapters(adapters)
	if err != nil {
		return nil, err
	}

	providers := make(map[LLMProvider]*providerRuntime, len(priority))
	for _, providerName := range priority {
		if _, exists := providers[providerName]; exists {
			continue
		}

		adapter, ok := adapterIndex[providerName]
		if !ok {
			return nil, fmt.Errorf("%w: %s", ErrMissingProviderImpl, providerName)
		}

		promptPath := systemPromptPathForProvider(cfg, providerName)
		if strings.TrimSpace(promptPath) == "" {
			return nil, fmt.Errorf("%w: %s", ErrMissingSystemPrompt, providerName)
		}
		systemPrompt, err := loadSystemPrompt(promptPath)
		if err != nil {
			return nil, errors.Join(ErrReadingSystemPrompt, err)
		}

		schemaTemplate := ""
		if schemaPath := strings.TrimSpace(schemaTemplatePathForProvider(cfg, providerName)); schemaPath != "" {
			loadedSchemaTemplate, loadErr := loadSchemaTemplate(schemaPath)
			if loadErr != nil {
				return nil, errors.Join(ErrReadingSchema, loadErr)
			}
			schemaTemplate = loadedSchemaTemplate
		}

		providerCfg := cfg.ProviderConfig(providerName)
		if providerCfg == nil {
			return nil, fmt.Errorf("%w: %s", ErrMissingProviderCfg, providerName)
		}

		if err := validateProviderAPIKey(providerName, providerCfg); err != nil {
			return nil, err
		}

		toolPrompt, toolRouterPrompt, documentIdentifierPrompt, err := loadProviderPrompts(providerCfg)
		if err != nil {
			return nil, err
		}

		model, err := adapter.NewLLM(providerCfg)
		if err != nil {
			return nil, errors.Join(ErrInitializingLLM, err)
		}
		modelName := strings.TrimSpace(providerCfg.GetModel())

		providers[providerName] = &providerRuntime{
			name:                     providerName,
			adapter:                  adapter,
			modelName:                modelName,
			systemPrompt:             strings.TrimSpace(systemPrompt),
			toolPrompt:               toolPrompt,
			toolRouterPrompt:         toolRouterPrompt,
			documentIdentifierPrompt: documentIdentifierPrompt,
			schemaTmpl:               schemaTemplate,
			llm:                      model,
			toolCaller:               newToolCaller(cfg, toolDefs, providerName, adapter, providerCfg, toolPrompt, toolRouterPrompt),
		}
	}
	return providers, nil
}

// validateProviderAPIKey returns an error when a cloud provider (OpenAI,
// OpenRouter) is configured without an API key. Ollama is local and skipped.
func validateProviderAPIKey(provider LLMProvider, cfg *LLMProviderConfig) error {
	switch provider {
	case LLMProviderOpenAI, LLMProviderOpenRouter:
		if strings.TrimSpace(cfg.GetAPIKey()) == "" {
			return fmt.Errorf("provider %s requires an API key but none was configured", provider)
		}
	}
	return nil
}

// firstAvailableProvider returns the first non-nil providerRuntime found by
// walking the priority slice in order. If none of the priority entries resolve,
// it falls back to any non-nil runtime in the map. Returns nil when the map
// contains no usable runtime.
func firstAvailableProvider(
	priority []LLMProvider,
	providers map[LLMProvider]*providerRuntime,
) *providerRuntime {
	for _, providerName := range priority {
		if runtime, ok := providers[providerName]; ok && runtime != nil {
			return runtime
		}
	}
	for _, runtime := range providers {
		if runtime != nil {
			return runtime
		}
	}
	return nil
}

// loadProviderPrompts reads the optional tool, tool-router, and document-identifier
// prompt files from the provider config. Returns empty strings when paths are not configured.
func loadProviderPrompts(providerCfg *LLMProviderConfig) (toolPrompt, toolRouterPrompt, documentIdentifierPrompt string, err error) {
	if path := strings.TrimSpace(providerCfg.GetToolPromptPath()); path != "" {
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return "", "", "", fmt.Errorf("error reading tool prompt: %w", readErr)
		}
		toolPrompt = strings.TrimSpace(string(data))
	}
	if path := strings.TrimSpace(providerCfg.GetToolRouterPromptPath()); path != "" {
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return "", "", "", fmt.Errorf("error reading tool router prompt: %w", readErr)
		}
		toolRouterPrompt = strings.TrimSpace(string(data))
	}
	if path := strings.TrimSpace(providerCfg.GetDocumentIdentifierPromptPath()); path != "" {
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return "", "", "", fmt.Errorf("error reading document identifier prompt: %w", readErr)
		}
		documentIdentifierPrompt = strings.TrimSpace(string(data))
	}
	return toolPrompt, toolRouterPrompt, documentIdentifierPrompt, nil
}

// newToolCaller creates a ToolCaller instance configured for the specific provider.
func newToolCaller(
	cfg Config,
	toolDefs []ToolDef,
	backend LLMProvider,
	adapter port.ChatModelProviderAdapter,
	providerCfg port.LLMProviderConfig,
	toolPrompt, toolRouterPrompt string,
) *ToolCaller {
	nativeMode := providerCfg != nil && providerCfg.GetNativeToolCaller()
	tc := NewToolCaller(toolDefs, backend, nativeMode, cfg.MaxToolIter)
	tc.SetToolPrompt(toolPrompt)
	tc.SetToolRouterPrompt(toolRouterPrompt)
	if adapter != nil {
		tc.SetCallOptions(adapter.CallOptions(providerCfg)...)
	}

	if !cfg.ApprovalEnabled {
		// Feature is disabled: remove the approval gate so tools marked
		// requires_approval=true execute without waiting for human confirmation.
		tc.SetApprovalStore(nil)
	}
	// When enabled, NewToolCaller already defaults to DefaultApprovalStore().
	// ConfigureDefaultApprovalStore() must be called before buildAgent so that
	// the singleton already carries the configured timeout.

	return tc
}
