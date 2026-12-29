package integration

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"llm_gateway_service/internal/gateway"
	"llm_gateway_service/internal/generation"
	"llm_gateway_service/internal/model"
	"llm_gateway_service/internal/multimodal"
	"llm_gateway_service/internal/provider"
	"llm_gateway_service/internal/provider/anthropic"
	"llm_gateway_service/internal/provider/gemini"
	"llm_gateway_service/internal/provider/openai"
	"llm_gateway_service/internal/resilience"
	"llm_gateway_service/internal/routing"
	"llm_gateway_service/internal/usage"
)

type recordingUsage struct {
	events []usage.Event
}

func (r *recordingUsage) Record(ev usage.Event) {
	r.events = append(r.events, ev)
}

type mockProvider struct {
	name     string
	generate func(ctx context.Context, req *generation.GenerateRequest) (*generation.GenerateResponse, error)
	stream   func(ctx context.Context, req *generation.GenerateRequest) (<-chan generation.StreamEvent, error)
}

func (m *mockProvider) Name() string { return m.name }
func (m *mockProvider) Generate(ctx context.Context, req *generation.GenerateRequest) (*generation.GenerateResponse, error) {
	return m.generate(ctx, req)
}
func (m *mockProvider) Stream(ctx context.Context, req *generation.GenerateRequest) (<-chan generation.StreamEvent, error) {
	return m.stream(ctx, req)
}

func newGatewayServer(t *testing.T, internalKey string, openAIProv, anthropicProv, geminiProv provider.Provider) (*httptest.Server, *recordingUsage) {
	t.Helper()

	providers := provider.NewRegistry()
	if openAIProv != nil {
		providers.Register(openAIProv)
	} else {
		providers.MarkDisabled(provider.NameOpenAI)
	}
	if anthropicProv != nil {
		providers.Register(anthropicProv)
	} else {
		providers.MarkDisabled(provider.NameAnthropic)
	}
	if geminiProv != nil {
		providers.Register(geminiProv)
	} else {
		providers.MarkDisabled(provider.NameGemini)
	}

	models := model.NewRegistry(
		"gpt-4o-mini",
		model.DefaultModels(openAIProv != nil, anthropicProv != nil, geminiProv != nil),
	)
	router := routing.NewRouter(models, providers, routing.DefaultFallbackPolicy())
	recUsage := &recordingUsage{}

	svc := gateway.NewService(models, providers, router, generation.NewTracker(), recUsage, gateway.ServiceConfig{
		RequestTimeout:                 5 * time.Second,
		MaxConcurrentGenerations:       16,
		Retry:                          resilience.RetryConfig{MaxAttempts: 1, BaseDelay: time.Millisecond, MaxDelay: 5 * time.Millisecond},
		CircuitBreakerFailureThreshold: 3,
		CircuitBreakerRecoveryTimeout:  time.Second,
	})
	handler := gateway.NewHandler(svc, 1<<20)
	srv := httptest.NewServer(gateway.NewRouter(handler, internalKey, nil))
	t.Cleanup(srv.Close)
	return srv, recUsage
}

func TestOpenAIAnthropicGeminiAdaptersOverHTTP(t *testing.T) {
	// Mock OpenAI server (non-stream + stream).
	openAISrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-openai" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var body struct {
			Stream bool `json:"stream"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("x-request-id", "oai-req-1")
		if body.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w, "data: {\"id\":\"cmpl-1\",\"choices\":[{\"delta\":{\"content\":\"Go \"}}]}\n\n")
			_, _ = fmt.Fprint(w, "data: {\"id\":\"cmpl-1\",\"choices\":[{\"delta\":{\"content\":\"rocks!\"},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":2,\"total_tokens\":12}}\n\n")
			_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"id":"cmpl-1","choices":[{"message":{"role":"assistant","content":"Hello from OpenAI"},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":4,"total_tokens":9}}`)
	}))
	defer openAISrv.Close()

	// Mock Anthropic server (non-stream).
	anthropicSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "sk-anthropic" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("request-id", "ant-req-1")
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"id":"msg_1","content":[{"type":"text","text":"Hello from Claude"}],"stop_reason":"end_turn","usage":{"input_tokens":6,"output_tokens":3}}`)
	}))
	defer anthropicSrv.Close()

	// Mock Gemini server (non-stream).
	geminiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-goog-api-key") != "sk-gemini" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"candidates":[{"content":{"role":"model","parts":[{"text":"Hello from Gemini"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":7,"candidatesTokenCount":3,"totalTokenCount":10}}`)
	}))
	defer geminiSrv.Close()

	srv, _ := newGatewayServer(
		t,
		"internal-secret",
		openai.NewAdapter(openai.NewClient(openAISrv.URL, "sk-openai", 5*time.Second)),
		anthropic.NewAdapter(anthropic.NewClient(anthropicSrv.URL, "sk-anthropic", "2023-06-01", 5*time.Second)),
		gemini.NewAdapter(gemini.NewClient(geminiSrv.URL, "sk-gemini", 5*time.Second)),
	)

	// Verify internal auth rejects missing key.
	resp, err := http.Get(srv.URL + "/internal/v1/models")
	if err != nil {
		t.Fatalf("get models failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("missing internal key got %d, want 401", resp.StatusCode)
	}

	// Non-streaming across all 3 providers via single unified endpoint.
	for _, tc := range []struct {
		model    string
		provider string
		wantText string
	}{
		{"gpt-4o-mini", "openai", "Hello from OpenAI"},
		{"claude-3-5-haiku", "anthropic", "Hello from Claude"},
		{"gemini-2.0-flash", "gemini", "Hello from Gemini"},
	} {
		t.Run("non-stream "+tc.provider, func(t *testing.T) {
			reqBody := fmt.Sprintf(`{"generation_id":"gen_%s","model":"%s","messages":[{"role":"user","content":[{"type":"text","text":"hi"}]}],"stream":false}`, tc.provider, tc.model)
			req, _ := http.NewRequest(http.MethodPost, srv.URL+"/internal/v1/generations", bytes.NewBufferString(reqBody))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-Internal-API-Key", "internal-secret")

			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("request failed: %v", err)
			}
			defer res.Body.Close()
			if res.StatusCode != http.StatusOK {
				t.Fatalf("got status %d, want 200", res.StatusCode)
			}
			var genResp generation.GenerateResponse
			if err := json.NewDecoder(res.Body).Decode(&genResp); err != nil {
				t.Fatalf("decode failed: %v", err)
			}
			if genResp.Provider != tc.provider || len(genResp.Content) != 1 || genResp.Content[0].Text != tc.wantText {
				t.Fatalf("unexpected response: %+v", genResp)
			}
			if genResp.Usage == nil || genResp.Usage.TotalTokens == 0 {
				t.Fatalf("expected usage metadata, got %+v", genResp.Usage)
			}
		})
	}

	// Streaming SSE against OpenAI adapter.
	t.Run("stream openai SSE", func(t *testing.T) {
		reqBody := `{"generation_id":"gen_stream_1","model":"gpt-4o-mini","messages":[{"role":"user","content":[{"type":"text","text":"hi"}]}],"stream":true}`
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/internal/v1/generations", bytes.NewBufferString(reqBody))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer internal-secret")

		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("stream request failed: %v", err)
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK || !strings.Contains(res.Header.Get("Content-Type"), "text/event-stream") {
			t.Fatalf("unexpected stream status=%d content-type=%q", res.StatusCode, res.Header.Get("Content-Type"))
		}

		var eventTypes []string
		scanner := bufio.NewScanner(res.Body)
		for scanner.Scan() {
			line := scanner.Text()
			if after, ok := strings.CutPrefix(line, "event: "); ok {
				eventTypes = append(eventTypes, after)
			}
		}
		want := "generation.started,content.delta,content.delta,generation.completed"
		if got := strings.Join(eventTypes, ","); got != want {
			t.Fatalf("got events %q, want %q", got, want)
		}
	})

	// Health endpoints.
	for _, path := range []string{"/health/live", "/health/ready"} {
		res, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatalf("health %s failed: %v", path, err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("health %s got %d, want 200", path, res.StatusCode)
		}
	}
}

func TestFallbackBeforeOutputAndNoFallbackAfterOutput(t *testing.T) {
	t.Run("fallback succeeds when primary fails before stream starts", func(t *testing.T) {
		primary := &mockProvider{
			name: provider.NameOpenAI,
			generate: func(_ context.Context, _ *generation.GenerateRequest) (*generation.GenerateResponse, error) {
				return nil, provider.FromHTTPStatus(provider.NameOpenAI, http.StatusServiceUnavailable, "down")
			},
			stream: func(_ context.Context, _ *generation.GenerateRequest) (<-chan generation.StreamEvent, error) {
				return nil, provider.FromHTTPStatus(provider.NameOpenAI, http.StatusServiceUnavailable, "down")
			},
		}
		fallback := &mockProvider{
			name: provider.NameAnthropic,
			generate: func(_ context.Context, req *generation.GenerateRequest) (*generation.GenerateResponse, error) {
				return &generation.GenerateResponse{
					GenerationID: req.GenerationID,
					Model:        req.Model,
					Provider:     provider.NameAnthropic,
					Content:      []multimodal.ContentPart{multimodal.TextPart("from fallback")},
					FinishReason: "stop",
				}, nil
			},
			stream: func(_ context.Context, _ *generation.GenerateRequest) (<-chan generation.StreamEvent, error) {
				return nil, nil
			},
		}

		srv, _ := newGatewayServer(t, "", primary, fallback, nil)
		body := `{"generation_id":"gen_fb","model":"gpt-4o-mini","messages":[{"role":"user","content":[{"type":"text","text":"hi"}]}],"stream":false}`
		res, err := http.Post(srv.URL+"/internal/v1/generations", "application/json", bytes.NewBufferString(body))
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("got status %d, want 200", res.StatusCode)
		}
		var genResp generation.GenerateResponse
		_ = json.NewDecoder(res.Body).Decode(&genResp)
		if genResp.Provider != provider.NameAnthropic || genResp.Content[0].Text != "from fallback" {
			t.Fatalf("expected fallback response, got %+v", genResp)
		}
	})

	t.Run("does not fallback after first token emitted", func(t *testing.T) {
		fallbackCalled := false
		primary := &mockProvider{
			name: provider.NameOpenAI,
			stream: func(_ context.Context, _ *generation.GenerateRequest) (<-chan generation.StreamEvent, error) {
				ch := make(chan generation.StreamEvent, 2)
				ch <- generation.StreamEvent{Type: generation.EventContentDelta, Data: generation.ContentDeltaEventData{Text: "partial "}}
				ch <- generation.StreamEvent{Type: generation.EventGenerationFailed, Data: generation.FailedEventData{Code: provider.CodeProviderError, Message: "stream reset"}}
				close(ch)
				return ch, nil
			},
		}
		fallback := &mockProvider{
			name: provider.NameAnthropic,
			stream: func(_ context.Context, _ *generation.GenerateRequest) (<-chan generation.StreamEvent, error) {
				fallbackCalled = true
				ch := make(chan generation.StreamEvent)
				close(ch)
				return ch, nil
			},
		}

		srv, _ := newGatewayServer(t, "", primary, fallback, nil)
		body := `{"generation_id":"gen_nofb","model":"gpt-4o-mini","messages":[{"role":"user","content":[{"type":"text","text":"hi"}]}],"stream":true}`
		res, err := http.Post(srv.URL+"/internal/v1/generations", "application/json", bytes.NewBufferString(body))
		if err != nil {
			t.Fatalf("request failed: %v", err)
		}
		defer res.Body.Close()

		var events []string
		scanner := bufio.NewScanner(res.Body)
		for scanner.Scan() {
			if after, ok := strings.CutPrefix(scanner.Text(), "event: "); ok {
				events = append(events, after)
			}
		}
		if fallbackCalled {
			t.Fatalf("fallback must not be called after output chunk was emitted")
		}
		want := "generation.started,content.delta,generation.failed"
		if got := strings.Join(events, ","); got != want {
			t.Fatalf("got events %q, want %q", got, want)
		}
	})
}

func TestCancelActiveGenerationEndpoint(t *testing.T) {
	started := make(chan struct{})
	primary := &mockProvider{
		name: provider.NameOpenAI,
		stream: func(ctx context.Context, _ *generation.GenerateRequest) (<-chan generation.StreamEvent, error) {
			close(started)
			ch := make(chan generation.StreamEvent)
			go func() {
				defer close(ch)
				<-ctx.Done()
			}()
			return ch, nil
		},
	}

	srv, _ := newGatewayServer(t, "", primary, nil, nil)

	streamDone := make(chan []string, 1)
	go func() {
		body := `{"generation_id":"gen_cancel_1","model":"gpt-4o-mini","messages":[{"role":"user","content":[{"type":"text","text":"hi"}]}],"stream":true}`
		res, err := http.Post(srv.URL+"/internal/v1/generations", "application/json", bytes.NewBufferString(body))
		if err != nil {
			streamDone <- nil
			return
		}
		defer res.Body.Close()
		var events []string
		scanner := bufio.NewScanner(res.Body)
		for scanner.Scan() {
			if after, ok := strings.CutPrefix(scanner.Text(), "event: "); ok {
				events = append(events, after)
			}
		}
		streamDone <- events
	}()

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("stream did not start in time")
	}

	cancelRes, err := http.Post(srv.URL+"/internal/v1/generations/gen_cancel_1/cancel", "application/json", nil)
	if err != nil {
		t.Fatalf("cancel request failed: %v", err)
	}
	defer cancelRes.Body.Close()
	if cancelRes.StatusCode != http.StatusOK {
		t.Fatalf("cancel got %d, want 200", cancelRes.StatusCode)
	}

	select {
	case events := <-streamDone:
		if len(events) == 0 || events[len(events)-1] != generation.EventGenerationFailed {
			t.Fatalf("expected generation.failed after cancel, got %v", events)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancelled stream did not terminate in time")
	}
}
