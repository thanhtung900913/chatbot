package gemini

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

func (c *Client) DoGenerateContent(ctx context.Context, modelID string, payload generateRequest, stream bool) (*http.Response, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, provider.NewError(provider.CodeInvalidRequest, "failed to encode Gemini request")
	}

	endpoint := fmt.Sprintf("%s/models/%s:generateContent", c.baseURL, modelID)
	if stream {
		endpoint = fmt.Sprintf("%s/models/%s:streamGenerateContent?alt=sse", c.baseURL, modelID)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, provider.NewError(provider.CodeInternalError, "failed to build Gemini request")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", c.apiKey)
	if stream {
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
		return provider.NewProviderError(provider.CodeGenerationCancelled, provider.NameGemini, "generation cancelled", 499, false, err)
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
		return provider.NewProviderError(provider.CodeProviderTimeout, provider.NameGemini, "provider request timed out", http.StatusGatewayTimeout, true, err)
	}
	return provider.NewProviderError(provider.CodeProviderUnavailable, provider.NameGemini, "failed to reach provider", http.StatusServiceUnavailable, true, err)
}
