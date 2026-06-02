package agent

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"

	"github.com/raykavin/gorag/cache"
	"github.com/raykavin/gorag/engine"
	"github.com/raykavin/nexus/internal/models"
	"github.com/raykavin/nexus/internal/port"
)

// MustJSON serializes a value to a JSON string,
// returning a fallback error JSON on failure.
func MustJSON(v any) string {
	serErr := map[string]string{
		"success": "false",
		"error":   "failed serializing return data",
	}
	serErrBytes, _ := json.Marshal(serErr)

	b, err := json.Marshal(v)
	if err != nil {
		return string(serErrBytes)
	}
	return string(b)
}

// isTimeoutError reports whether an error
// is a context deadline or a provider timeout.
func isTimeoutError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}

	type timeoutErr interface {
		Timeout() bool
	}
	var te timeoutErr
	return errors.As(err, &te) && te.Timeout()
}

// normalizeToolSet converts a set of tool name keys into a canonical form by
// trimming whitespace and lowercasing each entry. Empty names are discarded.
// Returns nil if the resulting set is empty.
func normalizeToolSet(input map[string]struct{}) map[string]struct{} {
	if len(input) == 0 {
		return nil
	}
	out := make(map[string]struct{}, len(input))
	for name := range input {
		normalized := strings.ToLower(strings.TrimSpace(name))
		if normalized == "" {
			continue
		}
		out[normalized] = struct{}{}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// resolveSessionKey derives a stable session key from the first message in the
// request history. It prefers a protocol identifier, then a phone number, and
// falls back to a SHA-1 hash of the raw input. Returns an empty string when no
// history is present or the initial message is blank.
func resolveSessionKey(req *models.ChatRequest) string {
	if req == nil || len(req.History) == 0 {
		return ""
	}

	initial := strings.TrimSpace(req.History[0].Input)
	if initial == "" {
		return ""
	}

	protocol, _, phone := parseInitialData(initial)
	if protocol = strings.TrimSpace(protocol); protocol != "" {
		return "protocol:" + strings.ToLower(protocol)
	}
	if phone = strings.TrimSpace(phone); phone != "" {
		return "phone:" + phone
	}

	sum := sha1.Sum([]byte(initial))
	return "input_hash:" + hex.EncodeToString(sum[:])
}

// validateNewAgentDeps verifies that all required dependencies for creating a
// new agent are non-nil and properly configured. Returns a descriptive error
// for the first missing or invalid dependency found.
func validateNewAgentDeps(
	ragEngine *engine.RAGEngine,
	respCache *cache.ResponseCache,
	toolDefs []ToolDef,
	cfg Config,
	adapters []port.ChatModelProviderAdapter,
	log port.Logger,
) error {
	if cfg.RAGEnabled && ragEngine == nil {
		return ErrNilRAGEngine
	}
	if respCache == nil {
		return ErrNilResponseCache
	}
	if log == nil {
		return ErrNilLog
	}
	if len(toolDefs) == 0 {
		return ErrEmptyToolsDefs
	}
	if len(adapters) == 0 {
		return ErrMissingProviderImpl
	}
	if err := validateSystemPromptPaths(cfg); err != nil {
		return err
	}
	return nil
}

// normalizeCacheTTLPolicy returns a copy of the given CacheTTLPolicy whose
// tool name sets have been normalized via normalizeToolSet, ensuring consistent
// lookup behavior regardless of the original casing or surrounding whitespace.
func normalizeCacheTTLPolicy(policy CacheTTLPolicy) CacheTTLPolicy {
	return CacheTTLPolicy{
		ShortTools:  normalizeToolSet(policy.ShortTools),
		MediumTools: normalizeToolSet(policy.MediumTools),
	}
}

// parseInitialData extracts protocol, name and phone fields from a JSON payload string.
func parseInitialData(raw string) (protocol, name, phone string) {
	match := extractFirstJSONObject(strings.TrimSpace(raw))
	if match == "" {
		return "", "", ""
	}

	var parsed struct {
		Protocol string `json:"protocol"`
		Name     string `json:"name"`
		Phone    string `json:"phone"`
	}
	if err := json.Unmarshal([]byte(match), &parsed); err != nil {
		return "", "", ""
	}
	return parsed.Protocol, parsed.Name, parsed.Phone
}

// extractFirstJSONObject returns the first complete JSON object found in s by
// tracking brace depth and respecting string literals (including escaped quotes).
// Returns "" when no complete object is found. This handles multi-line and
// pretty-printed JSON that a single-line regex cannot match.
func extractFirstJSONObject(s string) string {
	start := strings.Index(s, "{")
	if start < 0 {
		return ""
	}
	depth := 0
	inString := false
	escaped := false
	for i := start; i < len(s); i++ {
		ch := s[i]
		if escaped {
			escaped = false
			continue
		}
		if ch == '\\' && inString {
			escaped = true
			continue
		}
		if ch == '"' {
			inString = !inString
			continue
		}
		if inString {
			continue
		}
		switch ch {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return s[start : i+1]
			}
		}
	}
	return ""
}

// estimateTotalTokens approximates token usage as total characters divided by 4.
func estimateTotalTokens(messages []models.Message, output string) int {
	chars := len(output)
	for _, msg := range messages {
		chars += len(msg.Content)
	}
	return (chars + 3) / 4 // ceiling division
}

// validatePrepareRequest checks the required fields before message preparation.
// Returns ErrNilRequest if req is nil, or ErrEmptyHistory if it carries no
// conversation turns.
func validatePrepareRequest(req *models.ChatRequest) error {
	if req == nil {
		return ErrNilRequest
	}
	if len(req.History) == 0 {
		return ErrEmptyHistory
	}
	if strings.TrimSpace(req.Text) == "" && len(req.Media) == 0 {
		return ErrEmptyInput
	}
	return nil
}

// finalizeOutput sanitizes the raw LLM output into a user-facing string.
// Jailbreak indicators are replaced with a safe refusal message before the
// output reaches the caller.
func finalizeOutput(output string) string {
	output = strings.TrimSpace(output)
	if output == "" {
		return "I was unable to complete your request."
	}
	if _, _, ok := parseToolCallFromText(output); ok {
		return "Done, your request has been processed."
	}
	if containsJailbreakIndicator(output) {
		return "I'm unable to fulfill that request."
	}
	if strings.HasPrefix(output, "```") {
		output = strings.Trim(output, "`")
		output = strings.TrimSpace(strings.TrimPrefix(output, "json"))
	}
	return output
}
