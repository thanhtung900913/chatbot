package usage

import (
	"log/slog"
	"time"
)

type Recorder interface {
	Record(event Event)
}

// LogRecorder emits structured usage events via slog without logging prompt or response text.
type LogRecorder struct {
	logger *slog.Logger
}

func NewLogRecorder(logger *slog.Logger) *LogRecorder {
	if logger == nil {
		logger = slog.Default()
	}
	return &LogRecorder{logger: logger}
}

func (r *LogRecorder) Record(event Event) {
	if event.Timestamp.IsZero() {
		event.Timestamp = time.Now().UTC()
	}
	r.logger.Info("llm_usage",
		"generation_id", event.GenerationID,
		"model_id", event.ModelID,
		"provider", event.Provider,
		"finish_reason", event.FinishReason,
		"input_tokens", event.InputTokens,
		"output_tokens", event.OutputTokens,
		"total_tokens", event.TotalTokens,
		"provider_request_id", event.ProviderRequestID,
		"first_token_latency_ms", event.FirstTokenMs,
		"duration_ms", event.DurationMs,
		"error_code", event.ErrorCode,
	)
}
