package openai

import (
	"context"
	"encoding/json"
	"io"
	"sort"
	"strings"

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
	return provider.NameOpenAI
}

func (a *Adapter) Generate(ctx context.Context, req *generation.GenerateRequest) (*generation.GenerateResponse, error) {
	payload := mapRequest(req, false)
	resp, err := a.client.DoChatCompletion(ctx, payload)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, mapTransportError(ctx, err)
	}

	var parsed chatResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, provider.NewProviderError(provider.CodeProviderError, provider.NameOpenAI, "invalid OpenAI response body", resp.StatusCode, false, err)
	}

	return mapResponse(req, &parsed, resp.Header.Get("x-request-id")), nil
}

func (a *Adapter) Stream(ctx context.Context, req *generation.GenerateRequest) (<-chan generation.StreamEvent, error) {
	payload := mapRequest(req, true)
	resp, err := a.client.DoChatCompletion(ctx, payload)
	if err != nil {
		return nil, err
	}

	events := make(chan generation.StreamEvent, 16)
	requestID := resp.Header.Get("x-request-id")

	go func() {
		defer close(events)
		defer resp.Body.Close()

		type toolAcc struct {
			id   string
			name string
			args strings.Builder
		}
		tools := make(map[int]*toolAcc)
		finishReason := "stop"
		var usage *generation.Usage

		send := func(ev generation.StreamEvent) bool {
			select {
			case <-ctx.Done():
				return false
			case events <- ev:
				return true
			}
		}

		readErr := provider.ReadSSE(resp.Body, func(msg provider.SSEMessage) error {
			if msg.Data == "[DONE]" {
				return io.EOF
			}

			var chunk chatStreamChunk
			if err := json.Unmarshal([]byte(msg.Data), &chunk); err != nil {
				return provider.NewProviderError(provider.CodeProviderError, provider.NameOpenAI, "invalid OpenAI stream chunk", resp.StatusCode, false, err)
			}
			if requestID == "" && chunk.ID != "" {
				requestID = chunk.ID
			}
			if chunk.Usage != nil {
				u := &generation.Usage{
					InputTokens:  chunk.Usage.PromptTokens,
					OutputTokens: chunk.Usage.CompletionTokens,
					TotalTokens:  chunk.Usage.TotalTokens,
				}
				u.NormalizeTotal()
				usage = u
			}

			for _, ch := range chunk.Choices {
				if ch.Delta.Content != "" {
					if !send(generation.StreamEvent{
						Type: generation.EventContentDelta,
						Data: generation.ContentDeltaEventData{Text: ch.Delta.Content},
					}) {
						return context.Canceled
					}
				}
				for _, tc := range ch.Delta.ToolCalls {
					idx := 0
					if tc.Index != nil {
						idx = *tc.Index
					}
					acc, exists := tools[idx]
					if !exists {
						acc = &toolAcc{id: tc.ID, name: tc.Function.Name}
						tools[idx] = acc
						if !send(generation.StreamEvent{
							Type: generation.EventToolCallStarted,
							Data: generation.ToolCallStartedEventData{Index: idx, ID: acc.id, Name: acc.name},
						}) {
							return context.Canceled
						}
					}
					if tc.ID != "" {
						acc.id = tc.ID
					}
					if tc.Function.Name != "" {
						acc.name = tc.Function.Name
					}
					if tc.Function.Arguments != "" {
						acc.args.WriteString(tc.Function.Arguments)
						if !send(generation.StreamEvent{
							Type: generation.EventToolCallDelta,
							Data: generation.ToolCallDeltaEventData{Index: idx, ID: acc.id, Arguments: tc.Function.Arguments},
						}) {
							return context.Canceled
						}
					}
				}
				if ch.FinishReason != nil && *ch.FinishReason != "" {
					finishReason = *ch.FinishReason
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

		// Emit completed tool call events in deterministic index order.
		if len(tools) > 0 {
			indices := make([]int, 0, len(tools))
			for idx := range tools {
				indices = append(indices, idx)
			}
			sort.Ints(indices)
			for _, idx := range indices {
				acc := tools[idx]
				if !send(generation.StreamEvent{
					Type: generation.EventToolCallCompleted,
					Data: generation.ToolCallCompletedEventData{
						Index:     idx,
						ID:        acc.id,
						Name:      acc.name,
						Arguments: acc.args.String(),
					},
				}) {
					return
				}
			}
		}

		send(generation.StreamEvent{
			Type: generation.EventGenerationCompleted,
			Data: generation.CompletedEventData{
				FinishReason:      finishReason,
				Usage:             usage,
				ProviderRequestID: requestID,
			},
		})
	}()

	return events, nil
}
