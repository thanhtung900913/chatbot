package generation

import (
	"llm_gateway_service/internal/multimodal"
	"llm_gateway_service/internal/toolcall"
)

const (
	RoleSystem    = "system"
	RoleDeveloper = "developer"
	RoleUser      = "user"
	RoleAssistant = "assistant"
	RoleTool      = "tool"

	ResponseFormatText = "text"
	ResponseFormatJSON = "json_object"
)

type Message struct {
	Role       string                   `json:"role"`
	Content    []multimodal.ContentPart `json:"content"`
	ToolCalls  []toolcall.Call          `json:"tool_calls,omitempty"`
	ToolResult *toolcall.Result         `json:"tool_result,omitempty"`
}

type Parameters struct {
	Temperature     *float64        `json:"temperature,omitempty"`
	TopP            *float64        `json:"top_p,omitempty"`
	MaxOutputTokens *int            `json:"max_output_tokens,omitempty"`
	StopSequences   []string        `json:"stop_sequences,omitempty"`
	ResponseFormat  *ResponseFormat `json:"response_format,omitempty"`
}

type ResponseFormat struct {
	Type string `json:"type"` // "text" or "json_object"
}

type GenerateRequest struct {
	GenerationID       string                `json:"generation_id"`
	Model              string                `json:"model"`
	ProviderModelID    string                `json:"-"` // resolved by routing
	Provider           string                `json:"-"` // resolved by routing
	SystemInstructions string                `json:"system_instructions,omitempty"`
	Messages           []Message             `json:"messages"`
	Tools              []toolcall.Definition `json:"tools,omitempty"`
	Parameters         Parameters            `json:"parameters,omitempty"`
	Stream             bool                  `json:"stream"`
}

func (r *GenerateRequest) HasVisionInput() bool {
	for _, m := range r.Messages {
		for _, p := range m.Content {
			if p.Type == multimodal.TypeImageURL || p.Type == multimodal.TypeImageData {
				return true
			}
		}
	}
	return false
}

func (r *GenerateRequest) HasTools() bool {
	return len(r.Tools) > 0
}

func (r *GenerateRequest) WantsJSONMode() bool {
	return r.Parameters.ResponseFormat != nil && r.Parameters.ResponseFormat.Type == ResponseFormatJSON
}

func (r *GenerateRequest) WantsStreaming() bool {
	return r.Stream
}
