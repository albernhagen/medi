package anthropic

import "encoding/json"

// messagesRequest is the Messages API request body. It has no tools field, so the model can call
// no tools.
type messagesRequest struct {
	Model        string       `json:"model"`
	MaxTokens    int          `json:"max_tokens"`
	System       string       `json:"system,omitempty"`
	Messages     []message    `json:"messages"`
	OutputConfig outputConfig `json:"output_config"`
}

// outputConfig sets how much the model thinks before it answers, and the form of the answer.
type outputConfig struct {
	Effort string        `json:"effort"`
	Format *outputFormat `json:"format,omitempty"`
}

// outputFormat makes the answer JSON that follows Schema: the API's structured outputs.
type outputFormat struct {
	Type   string          `json:"type"`
	Schema json.RawMessage `json:"schema"`
}

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// messagesResponse is the part of the Messages API answer the client reads.
type messagesResponse struct {
	Content    []contentBlock `json:"content"`
	StopReason string         `json:"stop_reason"`
	Usage      usage          `json:"usage"`
}

type contentBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type usage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
}
