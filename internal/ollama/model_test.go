package ollama

import "testing"

func TestParseChatBodySingleJSON(t *testing.T) {
	raw := []byte(`{"message":{"role":"assistant","content":"ok"},"prompt_eval_count":12,"eval_count":3}`)

	parsed, err := parseChatBody(raw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if parsed.Message == nil || parsed.Message.Content != "ok" {
		t.Fatalf("unexpected parsed content: %+v", parsed.Message)
	}
	if parsed.PromptEvalCount != 12 || parsed.EvalCount != 3 {
		t.Fatalf("unexpected token counts: %+v", parsed)
	}
}

func TestParseChatBodyNDJSON(t *testing.T) {
	raw := []byte(
		`{"message":{"role":"assistant","content":"{\"tool_call\":"},"done":false}` + "\n" +
			`{"message":{"role":"assistant","content":"{\"name\":\"x\"}}"},"done":true,"prompt_eval_count":9,"eval_count":4}` + "\n",
	)

	parsed, err := parseChatBody(raw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if parsed.Message == nil {
		t.Fatalf("expected message, got nil")
	}
	want := "{\"tool_call\":{\"name\":\"x\"}}"
	if parsed.Message.Content != want {
		t.Fatalf("unexpected NDJSON aggregation: got=%q want=%q", parsed.Message.Content, want)
	}
	if parsed.PromptEvalCount != 9 || parsed.EvalCount != 4 {
		t.Fatalf("unexpected token counts: %+v", parsed)
	}
}
