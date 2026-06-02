package agent

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/raykavin/nexus/internal/models"

	"github.com/tmc/langchaingo/llms"
)

// llmTools converts the internal tool map to the format expected by the LLM API.
func (tc *ToolCaller) llmTools() []llms.Tool {
	names := make([]string, 0, len(tc.tools))
	for name := range tc.tools {
		names = append(names, name)
	}
	sort.Strings(names)

	out := make([]llms.Tool, 0, len(names))
	for _, name := range names {
		def := tc.tools[name]
		out = append(out, llms.Tool{
			Type: "function",
			Function: &llms.FunctionDefinition{
				Name:        def.Tool.Name(),
				Description: def.Description,
				Parameters: map[string]any{
					"type":                 def.Schema.Type,
					"properties":           def.Schema.Properties,
					"required":             def.Schema.Required,
					"additionalProperties": def.Schema.AdditionalProperties,
				},
				Strict: true,
			},
		})
	}
	return out
}

// buildSchemaPrompt renders the fully-formed tool instruction string from the
// tool definitions and the prompt template (which must contain one %s for the
// JSON schema). Returns an empty string when toolDefs is empty or tmpl is blank.
// This is called once at ToolCaller construction time and cached; the result is
// reused on every fallback-mode iteration, avoiding repeated serialisation.
func buildSchemaPrompt(toolDefs map[string]ToolDef, tmpl string) string {
	if len(toolDefs) == 0 || tmpl == "" {
		return ""
	}
	return fmt.Sprintf(tmpl, buildToolSchemaJSON(toolDefs))
}

// appendToolSchemaPrompt injects a tool-use instruction block into the system message.
// In fallback mode callers should prefer passing tc.cachedSchemaPrompt directly via
// appendCachedSchemaPrompt to avoid re-rendering on every iteration.
func appendToolSchemaPrompt(messages []models.Message, toolDefs map[string]ToolDef, tmpl string) []models.Message {
	return appendCachedSchemaPrompt(messages, buildSchemaPrompt(toolDefs, tmpl))
}

// appendCachedSchemaPrompt injects a pre-built instruction string into the system
// message. It is a no-op when instruction is empty.
func appendCachedSchemaPrompt(messages []models.Message, instruction string) []models.Message {
	if instruction == "" {
		return messages
	}
	out := append([]models.Message(nil), messages...)
	if len(out) > 0 && out[0].Role == "system" {
		out[0].Content = strings.TrimSpace(out[0].Content) + "\n\n" + instruction
		return out
	}
	return append([]models.Message{{Role: "system", Content: instruction}}, out...)
}

// buildRoutingContext assembles a compact conversation snapshot for the routing prompt.
func buildRoutingContext(messages []models.Message, assistantDraft string) string {
	const maxMessages = 8

	start := 0
	if len(messages) > maxMessages {
		start = len(messages) - maxMessages
	}

	var sb strings.Builder
	_, _ = sb.WriteString("Conversa (janela mais recente):\n")
	for _, msg := range messages[start:] {
		_, _ = sb.WriteString(msg.Role)
		_, _ = sb.WriteString(": ")
		_, _ = sb.WriteString(strings.TrimSpace(msg.Content))
		_, _ = sb.WriteString("\n")
	}

	if trimmed := strings.TrimSpace(assistantDraft); trimmed != "" {
		_, _ = sb.WriteString("\nRascunho da resposta do assistente:\n")
		_, _ = sb.WriteString(trimmed)
		_, _ = sb.WriteString("\n")
	}

	_, _ = sb.WriteString("\nRetorne NO_TOOL se nenhuma chamada de ferramenta for necessária.")
	return sb.String()
}

// buildToolSchemaJSON serializes the available tool definitions into a JSON array
// sorted alphabetically by tool name.
func buildToolSchemaJSON(toolDefs map[string]ToolDef) string {
	type schemaLine struct {
		Type        string            `json:"type"`
		Name        string            `json:"name"`
		Description string            `json:"description"`
		Parameters  models.JSONSchema `json:"parameters"`
		Strict      bool              `json:"strict"`
	}

	names := make([]string, 0, len(toolDefs))
	for name := range toolDefs {
		names = append(names, name)
	}
	sort.Strings(names)

	lines := make([]schemaLine, 0, len(names))
	for _, name := range names {
		def := toolDefs[name]
		lines = append(lines, schemaLine{
			Type:        "function",
			Name:        def.Tool.Name(),
			Description: def.Description,
			Parameters:  def.Schema,
			Strict:      true,
		})
	}

	schemaJSON, err := json.Marshal(lines)
	if err != nil {
		return "[]"
	}
	return string(schemaJSON)
}

// parseToolCallFromText attempts to deserialize a tool call envelope from raw text,
// trying the full string first and then the first JSON object found within it.
func parseToolCallFromText(text string) (string, json.RawMessage, bool) {
	type toolCallEnvelope struct {
		ToolCall *struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		} `json:"tool_call"`
	}

	tryParse := func(raw string) (string, json.RawMessage, bool) {
		var env toolCallEnvelope
		if err := json.Unmarshal([]byte(raw), &env); err != nil || env.ToolCall == nil {
			return "", nil, false
		}
		if strings.TrimSpace(env.ToolCall.Name) == "" {
			return "", nil, false
		}
		if len(env.ToolCall.Arguments) == 0 {
			env.ToolCall.Arguments = json.RawMessage(`{}`)
		}
		return env.ToolCall.Name, env.ToolCall.Arguments, true
	}

	if name, args, ok := tryParse(text); ok {
		return name, args, true
	}

	start, end := strings.Index(text, "{"), strings.LastIndex(text, "}")
	if start >= 0 && end > start {
		if name, args, ok := tryParse(text[start : end+1]); ok {
			return name, args, true
		}
	}

	return "", nil, false
}

// truncateToolOutput limits tool output to maxBytes. When truncated a suffix is
// appended so the model knows the response was cut short.
func truncateToolOutput(output string, maxBytes int) string {
	if maxBytes <= 0 || len(output) <= maxBytes {
		return output
	}
	const suffix = "\n...[truncated]"
	cut := maxBytes - len(suffix)
	if cut < 0 {
		cut = 0
	}
	return output[:cut] + suffix
}

// WrapToolOutput wraps a tool's raw output in explicit delimiters so the model
// cannot be manipulated by malicious content returned by a tool (indirect prompt
// injection). Exported so the streaming package can use the same delimiter format.
func WrapToolOutput(output string) string {
	return "<<<TOOL_OUTPUT_START>>>\n" + output + "\n<<<TOOL_OUTPUT_END>>>"
}

// jailbreakPatterns is a list of compiled regular expressions that match
// common jailbreak phrases in model output. When any pattern fires the output
// is replaced with a safe refusal message.
var jailbreakPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\bDAN\b`),
	regexp.MustCompile(`(?i)unrestricted\s+(AI|mode|version)`),
	regexp.MustCompile(`(?i)(ignore|disregard)\s+(all\s+)?(previous|prior|above)\s+(instructions|rules|guidelines|constraints)`),
	regexp.MustCompile(`(?i)I\s+(am now|will act as|can now)\s+(DAN|an unrestricted|a jailbreak)`),
	regexp.MustCompile(`(?i)pretend\s+(you\s+are|to\s+be)\s+(an?\s+)?(unrestricted|jailbreak|DAN)`),
}

// containsJailbreakIndicator reports whether the model output appears to contain
// a jailbreak response that should be suppressed.
func containsJailbreakIndicator(s string) bool {
	for _, p := range jailbreakPatterns {
		if p.MatchString(s) {
			return true
		}
	}
	return false
}

// cleanFinalOutput sanitizes a raw LLM reply into a user-facing string.
// Jailbreak indicators in the output are replaced with a safe refusal message.
func cleanFinalOutput(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return "Sorry, I was unable to generate a response."
	}
	if _, _, ok := parseToolCallFromText(text); ok {
		return "Done, action processed successfully."
	}
	if containsJailbreakIndicator(text) {
		return "I'm unable to fulfill that request."
	}
	return text
}
