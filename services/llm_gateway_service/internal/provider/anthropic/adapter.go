package anthropic

import (
	"context"
	"encoding/json"
	"io"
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
	return provider.NameAnthropic
}

func (a *Adapter) Generate(ctx context.Context, req *generation.GenerateRequest) (*generation.GenerateResponse, error) {
	payload := mapRequest(req, false)
	resp, err := a.client.DoMessages(ctx, payload)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, mapTransportError(ctx, err)
	}

	var parsed messagesResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, provider.NewProviderError(provider.CodeProviderError, provider.NameAnthropic, "invalid Anthropic response body", resp.StatusCode, false, err)
	}

	return mapResponse(req, &parsed, resp.Header.Get("request-id")), nil
}

func (a *Adapter) Stream(ctx context.Context, req *generation.GenerateRequest) (<-chan generation.StreamEvent, error) {
	payload := mapRequest(req, true)
	resp, err := a.client.DoMessages(ctx, payload)
	if err != nil {
		return nil, err
	}

	events := make(chan generation.StreamEvent, 16)
	requestID := resp.Header.Get("request-id")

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
		var usage generation.Usage
		hasUsage := false

		send := func(ev generation.StreamEvent) bool {
			select {
			case <-ctx.Done():
				return false
			case events <- ev:
				return true
			}
		}

		readErr := provider.ReadSSE(resp.Body, func(msg provider.SSEMessage) error {
			switch msg.Event {
			case "message_start":
				var ev struct {
					Message struct {
						ID    string          `json:"id"`
						Usage *anthropicUsage `json:"usage"`
					} `json:"message"`
				}
				if err := json.Unmarshal([]byte(msg.Data), &ev); err != nil {
					return err
				}
				if requestID == "" && ev.Message.ID != "" {
					requestID = ev.Message.ID
				}
				if ev.Message.Usage != nil {
					usage.InputTokens = ev.Message.Usage.InputTokens
					hasUsage = true
				}

			case "content_block_start":
				var ev struct {
					Index        int `json:"index"`
					ContentBlock struct {
						Type string `json:"type"`
						ID   string `json:"id"`
						Name string `json:"name"`
					} `json:"content_block"`
				}
				if err := json.Unmarshal([]byte(msg.Data), &ev); err != nil {
					return err
				}
				if ev.ContentBlock.Type == "tool_use" {
					tools[ev.Index] = &toolAcc{id: ev.ContentBlock.ID, name: ev.ContentBlock.Name}
					if !send(generation.StreamEvent{
						Type: generation.EventToolCallStarted,
						Data: generation.ToolCallStartedEventData{
							Index: ev.Index,
							ID:    ev.ContentBlock.ID,
							Name:  ev.ContentBlock.Name,
						},
					}) {
						return context.Canceled
					}
				}

			case "content_block_delta":
				var ev struct {
					Index int `json:"index"`
					Delta struct {
						Type        string `json:"type"`
						Text        string `json:"text"`
						PartialJSON string `json:"partial_json"`
					} `json:"delta"`
				}
				if err := json.Unmarshal([]byte(msg.Data), &ev); err != nil {
					return err
				}
				if ev.Delta.Type == "text_delta" && ev.Delta.Text != "" {
					if !send(generation.StreamEvent{
						Type: generation.EventContentDelta,
						Data: generation.ContentDeltaEventData{Text: ev.Delta.Text},
					}) {
						return context.Canceled
					}
				} else if ev.Delta.Type == "input_json_delta" && ev.Delta.PartialJSON != "" {
					if acc, ok := tools[ev.Index]; ok {
						acc.args.WriteString(ev.Delta.PartialJSON)
						if !send(generation.StreamEvent{
							Type: generation.EventToolCallDelta,
							Data: generation.ToolCallDeltaEventData{
								Index:     ev.Index,
								ID:        acc.id,
								Arguments: ev.Delta.PartialJSON,
							},
						}) {
							return context.Canceled
						}
					}
				}

			case "content_block_stop":
				var ev struct {
					Index int `json:"index"`
				}
				if err := json.Unmarshal([]byte(msg.Data), &ev); err != nil {
					return err
				}
				if acc, ok := tools[ev.Index]; ok {
					delete(tools, ev.Index)
					if !send(generation.StreamEvent{
						Type: generation.EventToolCallCompleted,
						Data: generation.ToolCallCompletedEventData{
							Index:     ev.Index,
							ID:        acc.id,
							Name:      acc.name,
							Arguments: acc.args.String(),
						},
					}) {
						return context.Canceled
					}
				}

			case "message_delta":
				var ev struct {
					Delta struct {
						StopReason string `json:"stop_reason"`
					} `json:"delta"`
					Usage *anthropicUsage `json:"usage"`
				}
				if err := json.Unmarshal([]byte(msg.Data), &ev); err != nil {
					return err
				}
				if ev.Delta.StopReason != "" {
					finishReason = normalizeStopReason(ev.Delta.StopReason)
				}
				if ev.Usage != nil {
					usage.OutputTokens = ev.Usage.OutputTokens
					hasUsage = true
				}

			case "error":
				var env errorEnvelope
				_ = json.Unmarshal([]byte(msg.Data), &env)
				msgText := env.Error.Message
				if msgText == "" {
					msgText = "Anthropic stream error"
				}
				return provider.NewProviderError(provider.CodeProviderError, provider.NameAnthropic, msgText, 502, false, nil)

			case "message_stop":
				return io.EOF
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

		var usagePtr *generation.Usage
		if hasUsage {
			usage.NormalizeTotal()
			usagePtr = &usage
		}
		send(generation.StreamEvent{
			Type: generation.EventGenerationCompleted,
			Data: generation.CompletedEventData{
				FinishReason:      finishReason,
				Usage:             usagePtr,
				ProviderRequestID: requestID,
			},
		})
	}()

	return events, nil
}
