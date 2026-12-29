package anthropic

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
	version    string
	httpClient *http.Client
}

func NewClient(baseURL, apiKey, version string, timeout time.Duration) *Client {
	if version == "" {
		version = "2023-06-01"
	}
	return &Client{
		baseURL: baseURL,
		apiKey:  apiKey,
		version: version,
		httpClient: &http.Client{
			Timeout: timeout,
		},
	}
}

func (c *Client) DoMessages(ctx context.Context, payload messagesRequest) (*http.Response, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, provider.NewError(provider.CodeInvalidRequest, "failed to encode Anthropic request")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/messages", bytes.NewReader(body))
	if err != nil {
		return nil, provider.NewError(provider.CodeInternalError, "failed to build Anthropic request")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", c.apiKey)
	req.Header.Set("anthropic-version", c.version)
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
		return provider.NewProviderError(provider.CodeGenerationCancelled, provider.NameAnthropic, "generation cancelled", 499, false, err)
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
		return provider.NewProviderError(provider.CodeProviderTimeout, provider.NameAnthropic, "provider request timed out", http.StatusGatewayTimeout, true, err)
	}
	return provider.NewProviderError(provider.CodeProviderUnavailable, provider.NameAnthropic, "failed to reach provider", http.StatusServiceUnavailable, true, err)
}
