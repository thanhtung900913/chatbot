package generation

// Normalized streaming event types emitted by LLM Gateway.
const (
	EventGenerationStarted   = "generation.started"
	EventContentDelta        = "content.delta"
	EventToolCallStarted     = "tool_call.started"
	EventToolCallDelta       = "tool_call.delta"
	EventToolCallCompleted   = "tool_call.completed"
	EventGenerationCompleted = "generation.completed"
	EventGenerationFailed    = "generation.failed"
)

// StreamEvent is a single normalized SSE event.
type StreamEvent struct {
	Type string `json:"-"`
	Data any    `json:"data"`
}

type StartedEventData struct {
	GenerationID string `json:"generation_id"`
	Model        string `json:"model"`
	Provider     string `json:"provider,omitempty"`
}

type ContentDeltaEventData struct {
	Text string `json:"text"`
}

type ToolCallStartedEventData struct {
	Index int    `json:"index"`
	ID    string `json:"id"`
	Name  string `json:"name"`
}

type ToolCallDeltaEventData struct {
	Index     int    `json:"index"`
	ID        string `json:"id,omitempty"`
	Arguments string `json:"arguments"`
}

type ToolCallCompletedEventData struct {
	Index     int    `json:"index"`
	ID        string `json:"id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type CompletedEventData struct {
	FinishReason      string `json:"finish_reason"`
	Usage             *Usage `json:"usage,omitempty"`
	ProviderRequestID string `json:"provider_request_id,omitempty"`
	DurationMs        int64  `json:"duration_ms,omitempty"`
}

type FailedEventData struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e StreamEvent) IsOutputEvent() bool {
	switch e.Type {
	case EventContentDelta, EventToolCallStarted, EventToolCallDelta, EventToolCallCompleted:
		return true
	default:
		return false
	}
}
