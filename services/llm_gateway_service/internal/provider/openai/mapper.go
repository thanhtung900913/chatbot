package openai

import (
	"encoding/json"
	"fmt"
	"strings"

	"llm_gateway_service/internal/generation"
	"llm_gateway_service/internal/multimodal"
	"llm_gateway_service/internal/provider"
	"llm_gateway_service/internal/toolcall"
)

type chatRequest struct {
	Model          string          `json:"model"`
	Messages       []chatMessage   `json:"messages"`
	Tools          []chatTool      `json:"tools,omitempty"`
	Temperature    *float64        `json:"temperature,omitempty"`
	TopP           *float64        `json:"top_p,omitempty"`
	MaxTokens      *int            `json:"max_tokens,omitempty"`
	Stop           []string        `json:"stop,omitempty"`
	ResponseFormat *responseFormat `json:"response_format,omitempty"`
	Stream         bool            `json:"stream"`
	StreamOptions  *streamOptions  `json:"stream_options,omitempty"`
}

type streamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

type responseFormat struct {
	Type string `json:"type"`
}

type chatMessage struct {
	Role       string         `json:"role"`
	Content    any            `json:"content,omitempty"`
	ToolCalls  []chatToolCall `json:"tool_calls,omitempty"`
	ToolCallID string         `json:"tool_call_id,omitempty"`
}

type chatContentPart struct {
	Type     string    `json:"type"`
	Text     string    `json:"text,omitempty"`
	ImageURL *imageURL `json:"image_url,omitempty"`
}

type imageURL struct {
	URL string `json:"url"`
}

type chatTool struct {
	Type     string           `json:"type"`
	Function chatFunctionSpec `json:"function"`
}

type chatFunctionSpec struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
}

type chatToolCall struct {
	Index    *int             `json:"index,omitempty"`
	ID       string           `json:"id,omitempty"`
	Type     string           `json:"type,omitempty"`
	Function chatFunctionCall `json:"function"`
}

type chatFunctionCall struct {
	Name      string `json:"name,omitempty"`
	Arguments string `json:"arguments,omitempty"`
}

type chatResponse struct {
	ID      string `json:"id"`
	Choices []struct {
		Message struct {
			Role      string         `json:"role"`
			Content   string         `json:"content"`
			ToolCalls []chatToolCall `json:"tool_calls"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage *chatUsage `json:"usage"`
}

type chatStreamChunk struct {
	ID      string `json:"id"`
	Choices []struct {
		Delta struct {
			Content   string         `json:"content"`
			ToolCalls []chatToolCall `json:"tool_calls"`
		} `json:"delta"`
		FinishReason *string `json:"finish_reason"`
	} `json:"choices"`
	Usage *chatUsage `json:"usage"`
}

type chatUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

type errorEnvelope struct {
	Error struct {
		Message string `json:"message"`
	} `json:"error"`
}

func mapRequest(req *generation.GenerateRequest, stream bool) chatRequest {
	msgs := make([]chatMessage, 0, len(req.Messages)+1)
	if strings.TrimSpace(req.SystemInstructions) != "" {
		msgs = append(msgs, chatMessage{
			Role:    generation.RoleSystem,
			Content: req.SystemInstructions,
		})
	}

	for _, m := range req.Messages {
		if m.Role == generation.RoleTool && m.ToolResult != nil {
			msgs = append(msgs, chatMessage{
				Role:       generation.RoleTool,
				ToolCallID: m.ToolResult.ToolCallID,
				Content:    m.ToolResult.Content,
			})
			continue
		}

		cm := chatMessage{Role: m.Role}
		if len(m.ToolCalls) > 0 {
			cm.ToolCalls = make([]chatToolCall, 0, len(m.ToolCalls))
			for _, tc := range m.ToolCalls {
				cm.ToolCalls = append(cm.ToolCalls, chatToolCall{
					ID:   tc.ID,
					Type: "function",
					Function: chatFunctionCall{
						Name:      tc.Name,
						Arguments: tc.Arguments,
					},
				})
			}
		}

		parts := mapContentParts(m.Content)
		if len(parts) == 1 && parts[0].Type == "text" {
			cm.Content = parts[0].Text
		} else if len(parts) > 0 {
			cm.Content = parts
		}
		msgs = append(msgs, cm)
	}

	out := chatRequest{
		Model:       req.ProviderModelID,
		Messages:    msgs,
		Temperature: req.Parameters.Temperature,
		TopP:        req.Parameters.TopP,
		MaxTokens:   req.Parameters.MaxOutputTokens,
		Stop:        req.Parameters.StopSequences,
		Stream:      stream,
	}

	if stream {
		out.StreamOptions = &streamOptions{IncludeUsage: true}
	}

	if req.Parameters.ResponseFormat != nil && req.Parameters.ResponseFormat.Type == generation.ResponseFormatJSON {
		out.ResponseFormat = &responseFormat{Type: "json_object"}
	}

	if len(req.Tools) > 0 {
		out.Tools = make([]chatTool, 0, len(req.Tools))
		for _, t := range req.Tools {
			out.Tools = append(out.Tools, chatTool{
				Type: "function",
				Function: chatFunctionSpec{
					Name:        t.Name,
					Description: t.Description,
					Parameters:  t.Parameters,
				},
			})
		}
	}

	return out
}

func mapContentParts(parts []multimodal.ContentPart) []chatContentPart {
	out := make([]chatContentPart, 0, len(parts))
	for _, p := range parts {
		switch p.Type {
		case multimodal.TypeText:
			out = append(out, chatContentPart{Type: "text", Text: p.Text})
		case multimodal.TypeImageURL:
			out = append(out, chatContentPart{
				Type:     "image_url",
				ImageURL: &imageURL{URL: p.URL},
			})
		case multimodal.TypeImageData:
			mime := p.MimeType
			if mime == "" {
				mime = "image/png"
			}
			out = append(out, chatContentPart{
				Type:     "image_url",
				ImageURL: &imageURL{URL: fmt.Sprintf("data:%s;base64,%s", mime, p.Data)},
			})
		case multimodal.TypeFileReference:
			if p.Text != "" {
				out = append(out, chatContentPart{Type: "text", Text: p.Text})
			} else if p.FileID != "" {
				out = append(out, chatContentPart{Type: "text", Text: "[file:" + p.FileID + "]"})
			}
		}
	}
	return out
}

func mapResponse(req *generation.GenerateRequest, resp *chatResponse, providerRequestID string) *generation.GenerateResponse {
	res := &generation.GenerateResponse{
		GenerationID:      req.GenerationID,
		Model:             req.Model,
		Provider:          provider.NameOpenAI,
		Content:           []multimodal.ContentPart{},
		ProviderRequestID: providerRequestID,
	}
	if res.ProviderRequestID == "" {
		res.ProviderRequestID = resp.ID
	}

	if len(resp.Choices) > 0 {
		choice := resp.Choices[0]
		if choice.Message.Content != "" {
			res.Content = append(res.Content, multimodal.TextPart(choice.Message.Content))
		}
		for _, tc := range choice.Message.ToolCalls {
			res.ToolCalls = append(res.ToolCalls, toolcall.Call{
				ID:        tc.ID,
				Name:      tc.Function.Name,
				Arguments: tc.Function.Arguments,
			})
		}
		res.FinishReason = choice.FinishReason
	}

	if resp.Usage != nil {
		u := &generation.Usage{
			InputTokens:  resp.Usage.PromptTokens,
			OutputTokens: resp.Usage.CompletionTokens,
			TotalTokens:  resp.Usage.TotalTokens,
		}
		u.NormalizeTotal()
		res.Usage = u
	}

	return res
}

func mapErrorResponse(statusCode int, raw []byte) *provider.Error {
	var env errorEnvelope
	msg := ""
	if err := json.Unmarshal(raw, &env); err == nil && env.Error.Message != "" {
		msg = env.Error.Message
	}
	return provider.FromHTTPStatus(provider.NameOpenAI, statusCode, msg)
}
