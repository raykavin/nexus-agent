package agent

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"github.com/raykavin/nexus/internal/models"
	"github.com/raykavin/nexus/internal/port"

	langtools "github.com/tmc/langchaingo/tools"
)

// HandleFn is the signature for a tool's business logic handler. It receives
// the invocation context and the raw input string, and returns a JSON-encoded
// output string or an error.
type HandleFn func(ctx context.Context, input string) (string, error)

// Definition bundles everything needed to register a tool with the agent:
// the langchain compatible Tool interface, its JSON schema for input
// validation, and a human-readable description.
type Definition struct {
	Tool             langtools.Tool
	Schema           models.JSONSchema
	Description      string
	RequiresApproval bool
}

// appTool is the internal implementation of a tool, holding its identity,
// input schema, and the handler function that executes its logic.
type appTool struct {
	name        string
	description string
	schema      models.JSONSchema
	handler     HandleFn
	log         port.Logger
}

// NewAppTool constructs a new appTool with the given name, description, JSON
// schema, and handler function. The returned instance satisfies the
// langtools.Tool interface via its Name, Description, and Call methods.
func NewAppTool(
	name string,
	description string,
	schema models.JSONSchema,
	handler HandleFn,
	log port.Logger,
) *appTool {
	return &appTool{
		name:        name,
		description: description,
		schema:      schema,
		handler:     handler,
		log:         log,
	}
}

// Name returns the tool's unique identifier used for routing and logging.
func (t *appTool) Name() string { return t.name }

// Description returns the human-readable description of what the tool does,
// used by the LLM to decide when to invoke it.
func (t *appTool) Description() string { return t.description }

// Call invokes the tool's handler with the provided input, measures its
// execution time, and ensures the output is always valid JSON. If the handler
// returns an error or produces non-JSON output, Call replaces the output with
// a structured error payload and logs the outcome before returning. It never
// propagates the handler error to the caller; failures are encoded in the
// returned JSON string instead.
func (t *appTool) Call(ctx context.Context, input string) (string, error) {
	start := time.Now()
	output, err := t.handler(ctx, input)
	success := err == nil

	if err != nil {
		success = false
		output = MustJSON(map[string]any{"success": false, "error": err.Error()})
	}
	if !json.Valid([]byte(output)) {
		success = false
		output = MustJSON(map[string]any{"success": false, "error": "invalid tool output"})
	}

	t.log.WithField("tool", t.Name()).
		WithField("duration_ms", time.Since(start).Milliseconds()).
		WithField("success", strconv.FormatBool(success)).
		Debug("Tool executed")

	return output, nil
}
