package generation

import (
	"time"

	"llm_gateway_service/internal/multimodal"
	"llm_gateway_service/internal/toolcall"
)

// GenerateResponse is the normalized result of a non-streaming generation.
type GenerateResponse struct {
	GenerationID      string                   `json:"generation_id"`
	Model             string                   `json:"model"`
	Provider          string                   `json:"provider"`
	Content           []multimodal.ContentPart `json:"content"`
	ToolCalls         []toolcall.Call          `json:"tool_calls,omitempty"`
	FinishReason      string                   `json:"finish_reason"`
	Usage             *Usage                   `json:"usage,omitempty"`
	ProviderRequestID string                   `json:"provider_request_id,omitempty"`
	DurationMs        int64                    `json:"duration_ms"`
}

func (r *GenerateResponse) SetTiming(d time.Duration) {
	r.DurationMs = d.Milliseconds()
}
