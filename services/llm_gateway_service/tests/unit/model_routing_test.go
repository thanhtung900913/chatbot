package unit

import (
	"context"
	"testing"

	"llm_gateway_service/internal/generation"
	"llm_gateway_service/internal/model"
	"llm_gateway_service/internal/provider"
	"llm_gateway_service/internal/routing"
)

type stubProvider struct {
	name string
}

func (s *stubProvider) Name() string { return s.name }
func (s *stubProvider) Generate(_ context.Context, _ *generation.GenerateRequest) (*generation.GenerateResponse, error) {
	return nil, nil
}
func (s *stubProvider) Stream(_ context.Context, _ *generation.GenerateRequest) (<-chan generation.StreamEvent, error) {
	return nil, nil
}

func TestModelRegistryAndRouting(t *testing.T) {
	models := model.NewRegistry("gpt-4o-mini", []model.Model{
		{
			ModelID:           "gpt-4o-mini",
			Provider:          provider.NameOpenAI,
			ProviderModelID:   "gpt-4o-mini",
			Enabled:           true,
			SupportsStreaming: true,
			SupportsVision:    true,
			SupportsTools:     true,
			SupportsJSONMode:  true,
		},
		{
			ModelID:           "claude-3-5-haiku",
			Provider:          provider.NameAnthropic,
			ProviderModelID:   "claude-3-5-haiku-latest",
			Enabled:           true,
			SupportsStreaming: true,
			SupportsVision:    true,
			SupportsTools:     true,
			SupportsJSONMode:  false,
		},
		{
			ModelID:           "gemini-2.0-flash",
			Provider:          provider.NameGemini,
			ProviderModelID:   "gemini-2.0-flash",
			Enabled:           false,
			SupportsStreaming: true,
			SupportsVision:    true,
			SupportsTools:     true,
			SupportsJSONMode:  true,
		},
	})

	providers := provider.NewRegistry()
	providers.Register(&stubProvider{name: provider.NameOpenAI})
	providers.Register(&stubProvider{name: provider.NameAnthropic})
	providers.MarkDisabled(provider.NameGemini)

	router := routing.NewRouter(models, providers, routing.DefaultFallbackPolicy())

	t.Run("default model resolves with compatible fallback", func(t *testing.T) {
		targets, err := router.Resolve("", model.RequiredCapabilities{Streaming: true})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(targets) != 2 {
			t.Fatalf("expected 2 targets (openai + anthropic, skipping disabled gemini), got %d", len(targets))
		}
		if targets[0].Model.ModelID != "gpt-4o-mini" || targets[1].Model.ModelID != "claude-3-5-haiku" {
			t.Fatalf("unexpected target order: %+v", targets)
		}
	})

	t.Run("fallback skips model lacking required capability", func(t *testing.T) {
		targets, err := router.Resolve("gpt-4o-mini", model.RequiredCapabilities{JSONMode: true})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(targets) != 1 || targets[0].Model.ModelID != "gpt-4o-mini" {
			t.Fatalf("expected only gpt-4o-mini for json_mode, got %+v", targets)
		}
	})

	t.Run("model not found error", func(t *testing.T) {
		_, err := router.Resolve("nonexistent", model.RequiredCapabilities{})
		if provider.CodeOf(err) != provider.CodeModelNotFound {
			t.Fatalf("got code %q, want %q", provider.CodeOf(err), provider.CodeModelNotFound)
		}
	})

	t.Run("model disabled error", func(t *testing.T) {
		_, err := router.Resolve("gemini-2.0-flash", model.RequiredCapabilities{})
		if provider.CodeOf(err) != provider.CodeModelDisabled {
			t.Fatalf("got code %q, want %q", provider.CodeOf(err), provider.CodeModelDisabled)
		}
	})

	t.Run("unsupported capability error", func(t *testing.T) {
		_, err := router.Resolve("claude-3-5-haiku", model.RequiredCapabilities{JSONMode: true})
		if provider.CodeOf(err) != provider.CodeUnsupportedCap {
			t.Fatalf("got code %q, want %q", provider.CodeOf(err), provider.CodeUnsupportedCap)
		}
	})

	t.Run("list filter by provider and enabled", func(t *testing.T) {
		enabled := true
		got := models.List(model.ListFilter{Provider: "anthropic", Enabled: &enabled})
		if len(got) != 1 || got[0].ModelID != "claude-3-5-haiku" {
			t.Fatalf("unexpected filtered models: %+v", got)
		}
	})
}
