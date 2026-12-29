package provider

import (
	"context"

	"llm_gateway_service/internal/generation"
)

const (
	NameOpenAI    = "openai"
	NameAnthropic = "anthropic"
	NameGemini    = "gemini"
)

type HealthStatus string

const (
	HealthAvailable   HealthStatus = "available"
	HealthDegraded    HealthStatus = "degraded"
	HealthUnavailable HealthStatus = "unavailable"
	HealthDisabled    HealthStatus = "disabled"
)

// Provider is the core adapter interface implemented by every LLM provider.
type Provider interface {
	Name() string
	Generate(ctx context.Context, req *generation.GenerateRequest) (*generation.GenerateResponse, error)
	Stream(ctx context.Context, req *generation.GenerateRequest) (<-chan generation.StreamEvent, error)
}
