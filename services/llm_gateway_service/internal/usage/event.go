package usage

import "time"

// Event records generation metadata and token consumption without prompt/response bodies.
type Event struct {
	GenerationID      string    `json:"generation_id"`
	ModelID           string    `json:"model_id"`
	Provider          string    `json:"provider"`
	FinishReason      string    `json:"finish_reason,omitempty"`
	InputTokens       int       `json:"input_tokens"`
	OutputTokens      int       `json:"output_tokens"`
	TotalTokens       int       `json:"total_tokens"`
	ProviderRequestID string    `json:"provider_request_id,omitempty"`
	FirstTokenMs      int64     `json:"first_token_latency_ms,omitempty"`
	DurationMs        int64     `json:"duration_ms"`
	ErrorCode         string    `json:"error_code,omitempty"`
	Timestamp         time.Time `json:"timestamp"`
}
