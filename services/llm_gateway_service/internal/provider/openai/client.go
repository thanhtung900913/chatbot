package openai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"llm_gateway_service/internal/provider"
)

type Client struct {
	baseURL    string
	apiKey     string
	httpClient *http.Client
}

func NewClient(baseURL, apiKey string, timeout time.Duration) *Client {
	return &Client{
		baseURL: baseURL,
		apiKey:  apiKey,
		httpClient: &http.Client{
			Timeout: timeout,
		},
	}
}

func (c *Client) DoChatCompletion(ctx context.Context, payload chatRequest) (*http.Response, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, provider.NewError(provider.CodeInvalidRequest, "failed to encode OpenAI request")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, provider.NewError(provider.CodeInternalError, "failed to build OpenAI request")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	if payload.Stream {
		req.Header.Set("Accept", "text/event-stream")
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, mapTransportError(ctx, err)
	}

	if resp.StatusCode >= 400 {
		defer resp.Body.Close()
		rawErr, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return nil, mapErrorResponse(resp.StatusCode, rawErr)
	}

	return resp, nil
}

func (c *Client) CloseIdleConnections() {
	c.httpClient.CloseIdleConnections()
}

func mapTransportError(ctx context.Context, err error) error {
	if errors.Is(ctx.Err(), context.Canceled) || errors.Is(err, context.Canceled) {
		return provider.NewProviderError(provider.CodeGenerationCancelled, provider.NameOpenAI, "generation cancelled", 499, false, err)
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
		return provider.NewProviderError(provider.CodeProviderTimeout, provider.NameOpenAI, "provider request timed out", http.StatusGatewayTimeout, true, err)
	}
	return provider.NewProviderError(provider.CodeProviderUnavailable, provider.NameOpenAI, "failed to reach provider", http.StatusServiceUnavailable, true, err)
}
