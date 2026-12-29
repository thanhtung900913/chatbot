package gemini

import (
	"encoding/json"
	"strings"

	"llm_gateway_service/internal/generation"
	"llm_gateway_service/internal/multimodal"
	"llm_gateway_service/internal/provider"
	"llm_gateway_service/internal/toolcall"
)

type generateRequest struct {
	SystemInstruction *geminiContent    `json:"systemInstruction,omitempty"`
	Contents          []geminiContent   `json:"contents"`
	Tools             []geminiTool      `json:"tools,omitempty"`
	GenerationConfig  *generationConfig `json:"generationConfig,omitempty"`
}

type geminiContent struct {
	Role  string       `json:"role,omitempty"`
	Parts []geminiPart `json:"parts"`
}

type geminiPart struct {
	Text             string                  `json:"text,omitempty"`
	InlineData       *geminiInlineData       `json:"inlineData,omitempty"`
	FileData         *geminiFileData         `json:"fileData,omitempty"`
	FunctionCall     *geminiFunctionCall     `json:"functionCall,omitempty"`
	FunctionResponse *geminiFunctionResponse `json:"functionResponse,omitempty"`
}

type geminiInlineData struct {
	MimeType string `json:"mimeType"`
	Data     string `json:"data"`
}

type geminiFileData struct {
	MimeType string `json:"mimeType,omitempty"`
	FileURI  string `json:"fileUri"`
}

type geminiFunctionCall struct {
	Name string          `json:"name"`
	Args json.RawMessage `json:"args,omitempty"`
}

type geminiFunctionResponse struct {
	Name     string          `json:"name"`
	Response json.RawMessage `json:"response"`
}

type geminiTool struct {
	FunctionDeclarations []geminiFuncDecl `json:"functionDeclarations"`
}

type geminiFuncDecl struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
}

type generationConfig struct {
	Temperature      *float64 `json:"temperature,omitempty"`
	TopP             *float64 `json:"topP,omitempty"`
	MaxOutputTokens  *int     `json:"maxOutputTokens,omitempty"`
	StopSequences    []string `json:"stopSequences,omitempty"`
	ResponseMimeType string   `json:"responseMimeType,omitempty"`
}

type generateResponse struct {
	Candidates []struct {
		Content      geminiContent `json:"content"`
		FinishReason string        `json:"finishReason"`
	} `json:"candidates"`
	UsageMetadata *usageMetadata `json:"usageMetadata"`
}

type usageMetadata struct {
	PromptTokenCount     int `json:"promptTokenCount"`
	CandidatesTokenCount int `json:"candidatesTokenCount"`
	TotalTokenCount      int `json:"totalTokenCount"`
}

type errorEnvelope struct {
	Error struct {
		Message string `json:"message"`
	} `json:"error"`
}

func mapRequest(req *generation.GenerateRequest) generateRequest {
	var sysParts []geminiPart
	if strings.TrimSpace(req.SystemInstructions) != "" {
		sysParts = append(sysParts, geminiPart{Text: req.SystemInstructions})
	}

	contents := make([]geminiContent, 0, len(req.Messages))
	for _, m := range req.Messages {
		if m.Role == generation.RoleSystem || m.Role == generation.RoleDeveloper {
			for _, p := range m.Content {
				if p.Type == multimodal.TypeText && p.Text != "" {
					sysParts = append(sysParts, geminiPart{Text: p.Text})
				}
			}
			continue
		}

		if m.Role == generation.RoleTool && m.ToolResult != nil {
			respJSON := json.RawMessage(m.ToolResult.Content)
			if !json.Valid(respJSON) {
				b, _ := json.Marshal(map[string]string{"result": m.ToolResult.Content})
				respJSON = b
			}
			contents = append(contents, geminiContent{
				Role: "user",
				Parts: []geminiPart{{
					FunctionResponse: &geminiFunctionResponse{
						Name:     m.ToolResult.Name,
						Response: respJSON,
					},
				}},
			})
			continue
		}

		parts := mapParts(m.Content)
		for _, tc := range m.ToolCalls {
			args := json.RawMessage(tc.Arguments)
			if len(args) == 0 {
				args = json.RawMessage(`{}`)
			}
			parts = append(parts, geminiPart{
				FunctionCall: &geminiFunctionCall{
					Name: tc.Name,
					Args: args,
				},
			})
		}

		role := "user"
		if m.Role == generation.RoleAssistant {
			role = "model"
		}
		contents = append(contents, geminiContent{Role: role, Parts: parts})
	}

	out := generateRequest{
		Contents: contents,
	}
	if len(sysParts) > 0 {
		out.SystemInstruction = &geminiContent{Parts: sysParts}
	}

	cfg := &generationConfig{
		Temperature:     req.Parameters.Temperature,
		TopP:            req.Parameters.TopP,
		MaxOutputTokens: req.Parameters.MaxOutputTokens,
		StopSequences:   req.Parameters.StopSequences,
	}
	if req.Parameters.ResponseFormat != nil && req.Parameters.ResponseFormat.Type == generation.ResponseFormatJSON {
		cfg.ResponseMimeType = "application/json"
	}
	if cfg.Temperature != nil || cfg.TopP != nil || cfg.MaxOutputTokens != nil || len(cfg.StopSequences) > 0 || cfg.ResponseMimeType != "" {
		out.GenerationConfig = cfg
	}

	if len(req.Tools) > 0 {
		decls := make([]geminiFuncDecl, 0, len(req.Tools))
		for _, t := range req.Tools {
			decls = append(decls, geminiFuncDecl{
				Name:        t.Name,
				Description: t.Description,
				Parameters:  t.Parameters,
			})
		}
		out.Tools = []geminiTool{{FunctionDeclarations: decls}}
	}

	return out
}

func mapParts(parts []multimodal.ContentPart) []geminiPart {
	out := make([]geminiPart, 0, len(parts))
	for _, p := range parts {
		switch p.Type {
		case multimodal.TypeText:
			out = append(out, geminiPart{Text: p.Text})
		case multimodal.TypeImageData:
			mime := p.MimeType
			if mime == "" {
				mime = "image/png"
			}
			out = append(out, geminiPart{
				InlineData: &geminiInlineData{MimeType: mime, Data: p.Data},
			})
		case multimodal.TypeImageURL:
			out = append(out, geminiPart{
				FileData: &geminiFileData{MimeType: p.MimeType, FileURI: p.URL},
			})
		case multimodal.TypeFileReference:
			if p.Text != "" {
				out = append(out, geminiPart{Text: p.Text})
			} else if p.FileID != "" {
				out = append(out, geminiPart{FileData: &geminiFileData{MimeType: p.MimeType, FileURI: p.FileID}})
			}
		}
	}
	return out
}

func mapResponse(req *generation.GenerateRequest, resp *generateResponse) *generation.GenerateResponse {
	res := &generation.GenerateResponse{
		GenerationID: req.GenerationID,
		Model:        req.Model,
		Provider:     provider.NameGemini,
		Content:      []multimodal.ContentPart{},
	}

	if len(resp.Candidates) > 0 {
		cand := resp.Candidates[0]
		res.FinishReason = normalizeFinishReason(cand.FinishReason)
		for _, p := range cand.Content.Parts {
			if p.Text != "" {
				res.Content = append(res.Content, multimodal.TextPart(p.Text))
			}
			if p.FunctionCall != nil {
				res.ToolCalls = append(res.ToolCalls, toolcall.Call{
					ID:        p.FunctionCall.Name,
					Name:      p.FunctionCall.Name,
					Arguments: string(p.FunctionCall.Args),
				})
			}
		}
	}

	if resp.UsageMetadata != nil {
		u := &generation.Usage{
			InputTokens:  resp.UsageMetadata.PromptTokenCount,
			OutputTokens: resp.UsageMetadata.CandidatesTokenCount,
			TotalTokens:  resp.UsageMetadata.TotalTokenCount,
		}
		u.NormalizeTotal()
		res.Usage = u
	}

	return res
}

func normalizeFinishReason(reason string) string {
	switch reason {
	case "STOP":
		return "stop"
	case "MAX_TOKENS":
		return "length"
	case "SAFETY", "RECITATION":
		return "content_filter"
	default:
		return strings.ToLower(reason)
	}
}

func mapErrorResponse(statusCode int, raw []byte) *provider.Error {
	var env errorEnvelope
	msg := ""
	if err := json.Unmarshal(raw, &env); err == nil && env.Error.Message != "" {
		msg = env.Error.Message
	}
	return provider.FromHTTPStatus(provider.NameGemini, statusCode, msg)
}
