package anthropic

import (
	"encoding/json"
	"strings"

	"llm_gateway_service/internal/generation"
	"llm_gateway_service/internal/multimodal"
	"llm_gateway_service/internal/provider"
	"llm_gateway_service/internal/toolcall"
)

const defaultMaxTokens = 4096

type messagesRequest struct {
	Model         string          `json:"model"`
	System        string          `json:"system,omitempty"`
	Messages      []anthropicMsg  `json:"messages"`
	Tools         []anthropicTool `json:"tools,omitempty"`
	MaxTokens     int             `json:"max_tokens"`
	Temperature   *float64        `json:"temperature,omitempty"`
	TopP          *float64        `json:"top_p,omitempty"`
	StopSequences []string        `json:"stop_sequences,omitempty"`
	Stream        bool            `json:"stream"`
}

type anthropicMsg struct {
	Role    string           `json:"role"`
	Content []anthropicBlock `json:"content"`
}

type anthropicBlock struct {
	Type      string           `json:"type"`
	Text      string           `json:"text,omitempty"`
	Source    *anthropicSource `json:"source,omitempty"`
	ID        string           `json:"id,omitempty"`
	Name      string           `json:"name,omitempty"`
	Input     json.RawMessage  `json:"input,omitempty"`
	ToolUseID string           `json:"tool_use_id,omitempty"`
	Content   string           `json:"content,omitempty"`
	IsError   bool             `json:"is_error,omitempty"`
}

type anthropicSource struct {
	Type      string `json:"type"`
	MediaType string `json:"media_type,omitempty"`
	Data      string `json:"data,omitempty"`
	URL       string `json:"url,omitempty"`
}

type anthropicTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"input_schema,omitempty"`
}

type messagesResponse struct {
	ID         string           `json:"id"`
	Content    []anthropicBlock `json:"content"`
	StopReason string           `json:"stop_reason"`
	Usage      *anthropicUsage  `json:"usage"`
}

type anthropicUsage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
}

type errorEnvelope struct {
	Error struct {
		Message string `json:"message"`
	} `json:"error"`
}

func mapRequest(req *generation.GenerateRequest, stream bool) messagesRequest {
	var sysParts []string
	if strings.TrimSpace(req.SystemInstructions) != "" {
		sysParts = append(sysParts, req.SystemInstructions)
	}

	msgs := make([]anthropicMsg, 0, len(req.Messages))
	for _, m := range req.Messages {
		if m.Role == generation.RoleSystem || m.Role == generation.RoleDeveloper {
			for _, p := range m.Content {
				if p.Type == multimodal.TypeText && p.Text != "" {
					sysParts = append(sysParts, p.Text)
				}
			}
			continue
		}

		if m.Role == generation.RoleTool && m.ToolResult != nil {
			msgs = append(msgs, anthropicMsg{
				Role: generation.RoleUser,
				Content: []anthropicBlock{{
					Type:      "tool_result",
					ToolUseID: m.ToolResult.ToolCallID,
					Content:   m.ToolResult.Content,
					IsError:   m.ToolResult.IsError,
				}},
			})
			continue
		}

		blocks := mapContentBlocks(m.Content)
		for _, tc := range m.ToolCalls {
			rawInput := json.RawMessage(tc.Arguments)
			if len(rawInput) == 0 {
				rawInput = json.RawMessage(`{}`)
			}
			blocks = append(blocks, anthropicBlock{
				Type:  "tool_use",
				ID:    tc.ID,
				Name:  tc.Name,
				Input: rawInput,
			})
		}

		role := m.Role
		if role != generation.RoleAssistant {
			role = generation.RoleUser
		}
		msgs = append(msgs, anthropicMsg{Role: role, Content: blocks})
	}

	maxTokens := defaultMaxTokens
	if req.Parameters.MaxOutputTokens != nil && *req.Parameters.MaxOutputTokens > 0 {
		maxTokens = *req.Parameters.MaxOutputTokens
	}

	out := messagesRequest{
		Model:         req.ProviderModelID,
		System:        strings.Join(sysParts, "\n\n"),
		Messages:      msgs,
		MaxTokens:     maxTokens,
		Temperature:   req.Parameters.Temperature,
		TopP:          req.Parameters.TopP,
		StopSequences: req.Parameters.StopSequences,
		Stream:        stream,
	}

	if len(req.Tools) > 0 {
		out.Tools = make([]anthropicTool, 0, len(req.Tools))
		for _, t := range req.Tools {
			schema := t.Parameters
			if len(schema) == 0 {
				schema = json.RawMessage(`{"type":"object"}`)
			}
			out.Tools = append(out.Tools, anthropicTool{
				Name:        t.Name,
				Description: t.Description,
				InputSchema: schema,
			})
		}
	}

	return out
}

func mapContentBlocks(parts []multimodal.ContentPart) []anthropicBlock {
	blocks := make([]anthropicBlock, 0, len(parts))
	for _, p := range parts {
		switch p.Type {
		case multimodal.TypeText:
			blocks = append(blocks, anthropicBlock{Type: "text", Text: p.Text})
		case multimodal.TypeImageData:
			mime := p.MimeType
			if mime == "" {
				mime = "image/png"
			}
			blocks = append(blocks, anthropicBlock{
				Type: "image",
				Source: &anthropicSource{
					Type:      "base64",
					MediaType: mime,
					Data:      p.Data,
				},
			})
		case multimodal.TypeImageURL:
			blocks = append(blocks, anthropicBlock{
				Type: "image",
				Source: &anthropicSource{
					Type: "url",
					URL:  p.URL,
				},
			})
		case multimodal.TypeFileReference:
			if p.Text != "" {
				blocks = append(blocks, anthropicBlock{Type: "text", Text: p.Text})
			} else if p.FileID != "" {
				blocks = append(blocks, anthropicBlock{Type: "text", Text: "[file:" + p.FileID + "]"})
			}
		}
	}
	return blocks
}

func mapResponse(req *generation.GenerateRequest, resp *messagesResponse, providerRequestID string) *generation.GenerateResponse {
	res := &generation.GenerateResponse{
		GenerationID:      req.GenerationID,
		Model:             req.Model,
		Provider:          provider.NameAnthropic,
		Content:           []multimodal.ContentPart{},
		FinishReason:      normalizeStopReason(resp.StopReason),
		ProviderRequestID: providerRequestID,
	}
	if res.ProviderRequestID == "" {
		res.ProviderRequestID = resp.ID
	}

	for _, b := range resp.Content {
		switch b.Type {
		case "text":
			if b.Text != "" {
				res.Content = append(res.Content, multimodal.TextPart(b.Text))
			}
		case "tool_use":
			res.ToolCalls = append(res.ToolCalls, toolcall.Call{
				ID:        b.ID,
				Name:      b.Name,
				Arguments: string(b.Input),
			})
		}
	}

	if resp.Usage != nil {
		u := &generation.Usage{
			InputTokens:  resp.Usage.InputTokens,
			OutputTokens: resp.Usage.OutputTokens,
		}
		u.NormalizeTotal()
		res.Usage = u
	}

	return res
}

func normalizeStopReason(reason string) string {
	switch reason {
	case "end_turn", "stop_sequence":
		return "stop"
	case "max_tokens":
		return "length"
	case "tool_use":
		return "tool_calls"
	default:
		return reason
	}
}

func mapErrorResponse(statusCode int, raw []byte) *provider.Error {
	var env errorEnvelope
	msg := ""
	if err := json.Unmarshal(raw, &env); err == nil && env.Error.Message != "" {
		msg = env.Error.Message
	}
	return provider.FromHTTPStatus(provider.NameAnthropic, statusCode, msg)
}
