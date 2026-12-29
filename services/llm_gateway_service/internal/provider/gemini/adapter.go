package gemini

import (
	"context"
	"encoding/json"
	"fmt"
	"io"

	"llm_gateway_service/internal/generation"
	"llm_gateway_service/internal/provider"
)

type Adapter struct {
	client *Client
}

func NewAdapter(client *Client) *Adapter {
	return &Adapter{client: client}
}

func (a *Adapter) Name() string {
	return provider.NameGemini
}

func (a *Adapter) Generate(ctx context.Context, req *generation.GenerateRequest) (*generation.GenerateResponse, error) {
	payload := mapRequest(req)
	resp, err := a.client.DoGenerateContent(ctx, req.ProviderModelID, payload, false)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, mapTransportError(ctx, err)
	}

	var parsed generateResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, provider.NewProviderError(provider.CodeProviderError, provider.NameGemini, "invalid Gemini response body", resp.StatusCode, false, err)
	}

	return mapResponse(req, &parsed), nil
}

func (a *Adapter) Stream(ctx context.Context, req *generation.GenerateRequest) (<-chan generation.StreamEvent, error) {
	payload := mapRequest(req)
	resp, err := a.client.DoGenerateContent(ctx, req.ProviderModelID, payload, true)
	if err != nil {
		return nil, err
	}

	events := make(chan generation.StreamEvent, 16)

	go func() {
		defer close(events)
		defer resp.Body.Close()

		finishReason := "stop"
		var usage *generation.Usage
		toolIndex := 0

		send := func(ev generation.StreamEvent) bool {
			select {
			case <-ctx.Done():
				return false
			case events <- ev:
				return true
			}
		}

		readErr := provider.ReadSSE(resp.Body, func(msg provider.SSEMessage) error {
			if msg.Data == "" || msg.Data == "[DONE]" {
				return nil
			}

			var chunk generateResponse
			if err := json.Unmarshal([]byte(msg.Data), &chunk); err != nil {
				return provider.NewProviderError(provider.CodeProviderError, provider.NameGemini, "invalid Gemini stream chunk", resp.StatusCode, false, err)
			}

			if chunk.UsageMetadata != nil {
				u := &generation.Usage{
					InputTokens:  chunk.UsageMetadata.PromptTokenCount,
					OutputTokens: chunk.UsageMetadata.CandidatesTokenCount,
					TotalTokens:  chunk.UsageMetadata.TotalTokenCount,
				}
				u.NormalizeTotal()
				usage = u
			}

			if len(chunk.Candidates) > 0 {
				cand := chunk.Candidates[0]
				if cand.FinishReason != "" {
					finishReason = normalizeFinishReason(cand.FinishReason)
				}
				for _, p := range cand.Content.Parts {
					if p.Text != "" {
						if !send(generation.StreamEvent{
							Type: generation.EventContentDelta,
							Data: generation.ContentDeltaEventData{Text: p.Text},
						}) {
							return context.Canceled
						}
					}
					if p.FunctionCall != nil {
						id := fmt.Sprintf("call_%d", toolIndex)
						args := string(p.FunctionCall.Args)
						if !send(generation.StreamEvent{
							Type: generation.EventToolCallStarted,
							Data: generation.ToolCallStartedEventData{
								Index: toolIndex,
								ID:    id,
								Name:  p.FunctionCall.Name,
							},
						}) {
							return context.Canceled
						}
						if !send(generation.StreamEvent{
							Type: generation.EventToolCallCompleted,
							Data: generation.ToolCallCompletedEventData{
								Index:     toolIndex,
								ID:        id,
								Name:      p.FunctionCall.Name,
								Arguments: args,
							},
						}) {
							return context.Canceled
						}
						toolIndex++
					}
				}
			}
			return nil
		})

		if readErr != nil && readErr != io.EOF {
			pe := mapTransportError(ctx, readErr)
			if existing, ok := provider.AsError(readErr); ok {
				pe = existing
			}
			send(generation.StreamEvent{
				Type: generation.EventGenerationFailed,
				Data: generation.FailedEventData{
					Code:    provider.CodeOf(pe),
					Message: pe.Error(),
				},
			})
			return
		}

		send(generation.StreamEvent{
			Type: generation.EventGenerationCompleted,
			Data: generation.CompletedEventData{
				FinishReason: finishReason,
				Usage:        usage,
			},
		})
	}()

	return events, nil
}
