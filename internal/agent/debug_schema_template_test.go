package agent

import (
	"bytes"
	"encoding/json"
	"testing"
	"text/template"
)

func TestRenderProviderRequestSchemaReplacesMessages(t *testing.T) {
	templateText := `{
  "provider": "{{ .Provider }}",
  "messages": [{"role":"user","text":"TEMPLATE"}]
}`
	messages := []map[string]any{
		{"role": "system", "text": "hello"},
		{"role": "user", "text": "oi"},
	}
	data := map[string]any{
		"Provider": "ollama",
		"Messages": messages,
	}

	raw, err := renderProviderRequestSchema(templateText, data)
	if err != nil {
		t.Fatalf("unexpected render error: %v", err)
	}

	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("unexpected json error: %v", err)
	}
	if parsed["provider"] != "ollama" {
		t.Fatalf("expected provider=ollama, got %v", parsed["provider"])
	}

	gotMessages, ok := parsed["messages"].([]any)
	if !ok {
		t.Fatalf("expected messages array, got %T", parsed["messages"])
	}
	if len(gotMessages) != 2 {
		t.Fatalf("expected 2 messages, got %d", len(gotMessages))
	}
	first, ok := gotMessages[0].(map[string]any)
	if !ok {
		t.Fatalf("expected first message object, got %T", gotMessages[0])
	}
	if first["role"] != "system" || first["text"] != "hello" {
		t.Fatalf("unexpected first message: %+v", first)
	}
}

func TestRenderProviderRequestSchemaParsesArbitraryTemplateData(t *testing.T) {
	templateText := `{
  "stream": {{ .Stream }},
  "max_tokens": {{ .Options.MaxTokens }},
  "json_mode": {{ .Options.JSON }},
  "stage": "{{ .Stage }}"
}`
	data := map[string]any{
		"Stage":  "fallback_json_step",
		"Stream": false,
		"Options": map[string]any{
			"MaxTokens":  768,
			"JSON":       true,
			"ToolChoice": nil,
		},
		"Messages": []map[string]any{},
	}

	raw, err := renderProviderRequestSchema(templateText, data)
	if err != nil {
		t.Fatalf("unexpected render error: %v", err)
	}

	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("unexpected json error: %v", err)
	}
	if parsed["stream"] != false {
		t.Fatalf("expected stream=false, got %v", parsed["stream"])
	}
	if parsed["max_tokens"] != float64(768) {
		t.Fatalf("expected max_tokens=768, got %v", parsed["max_tokens"])
	}
	if parsed["json_mode"] != true {
		t.Fatalf("expected json_mode=true, got %v", parsed["json_mode"])
	}
	if parsed["stage"] != "fallback_json_step" {
		t.Fatalf("unexpected stage: %v", parsed["stage"])
	}
}

func renderProviderRequestSchema(schemaTemplate string, data map[string]any) ([]byte, error) {
	tmpl, err := template.New("provider_request_schema").
		Option("missingkey=zero").
		Funcs(template.FuncMap{
			"toJson": func(v any) string {
				raw, marshalErr := json.Marshal(v)
				if marshalErr != nil {
					return "null"
				}
				return string(raw)
			},
		}).
		Parse(schemaTemplate)
	if err != nil {
		return nil, err
	}

	var rendered bytes.Buffer
	if err := tmpl.Execute(&rendered, data); err != nil {
		return nil, err
	}

	var parsed any
	if err := json.Unmarshal(rendered.Bytes(), &parsed); err != nil {
		return nil, err
	}

	if object, ok := parsed.(map[string]any); ok {
		if _, hasMessages := object["messages"]; hasMessages {
			object["messages"] = data["Messages"]
		}
		return json.MarshalIndent(object, "", "  ")
	}

	return json.MarshalIndent(parsed, "", "  ")
}
