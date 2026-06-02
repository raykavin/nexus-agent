package models

import "time"

// HistoryItem represents a single turn in a conversation history.
type HistoryItem struct {
	Input  string `json:"input"`
	Output string `json:"output"`
}

// MediaInput represents a media attachment sent in the current user request.
// Supported types are "image", "audio", and "document" (PDF).
// The attachment can be provided by URL or base64 payload.
type MediaInput struct {
	Type     string `json:"type"`
	URL      string `json:"url,omitempty"`
	Data     string `json:"data,omitempty"`
	MIMEType string `json:"mime_type,omitempty"`
	Detail   string `json:"detail,omitempty"`
	Name     string `json:"name,omitempty"`
}

// ChatRequest represents the incoming payload for a chat interaction.
type ChatRequest struct {
	History    []HistoryItem `json:"history"`
	Text       string        `json:"text"`
	Media      []MediaInput  `json:"media,omitempty"`
	TTS        bool          `json:"tts"`
	UserPrompt string        `json:"user_prompt"`
	Channel    string        `json:"channel,omitempty"`
}

// ChatResponse represents the outgoing payload for a chat interaction.
type ChatResponse struct {
	Output     string        `json:"output"`
	ToolCalls  []ToolCallLog `json:"tool_calls"`
	RAGUsed    bool          `json:"rag_used"`
	CacheHit   bool          `json:"cache_hit"`
	Latency    int64         `json:"latency_ms"`
	TokensUsed int           `json:"tokens_used"`
	Error      *string       `json:"error,omitempty"`
}

// ToolCallLog records the execution details of a specific tool invocation.
type ToolCallLog struct {
	Name     string        `json:"name"`
	Input    string        `json:"input"`
	Output   string        `json:"output"`
	Duration time.Duration `json:"duration_ms"`
	Success  bool          `json:"success"`
}
