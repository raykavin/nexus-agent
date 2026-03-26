package models

// AgentContext holds the state and metadata for a single agent execution cycle.
type AgentContext struct {
	SessionID    string    `json:"session_id,omitempty"`
	Protocol     string    `json:"protocol,omitempty"`
	ClientName   string    `json:"client_name,omitempty"`
	ClientPhone  string    `json:"client_phone,omitempty"`
	Messages     []Message `json:"messages,omitempty"`
	RAGContext   string    `json:"rag_context,omitempty"`
	SystemPrompt string    `json:"system_prompt,omitempty"`
}

// MessageMedia stores normalized media data prepared for the LLM call.
type MessageMedia struct {
	Type     string `json:"type,omitempty"`
	MIMEType string `json:"mime_type,omitempty"`
	URL      string `json:"url,omitempty"`
	Data     []byte `json:"data,omitempty"`
	Detail   string `json:"detail,omitempty"`
	Name     string `json:"name,omitempty"`
}

// Message represents a single entry in the conversation flow.
type Message struct {
	Role          string         `json:"role,omitempty"` // "system" | "user" | "assistant" | "tool"
	Content       string         `json:"content,omitempty"`
	Media         []MessageMedia `json:"media,omitempty"`
	Name          string         `json:"name,omitempty"`           // tool/function name when applicable
	ToolCallID    string         `json:"tool_call_id,omitempty"`   // tool call identifier used by native tool-calling backends
	ToolArguments string         `json:"tool_arguments,omitempty"` // raw JSON arguments used when role is "assistant" and this is a tool call
}
