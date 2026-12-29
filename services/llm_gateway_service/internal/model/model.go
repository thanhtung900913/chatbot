package model

// Model represents an allowed internal model configuration and its capabilities.
type Model struct {
	ModelID           string `json:"model_id"`
	Provider          string `json:"provider"`
	ProviderModelID   string `json:"provider_model_id"`
	DisplayName       string `json:"display_name"`
	Enabled           bool   `json:"enabled"`
	ContextWindow     int    `json:"context_window"`
	MaxOutputTokens   int    `json:"max_output_tokens"`
	SupportsStreaming bool   `json:"supports_streaming"`
	SupportsVision    bool   `json:"supports_vision"`
	SupportsTools     bool   `json:"supports_tools"`
	SupportsJSONMode  bool   `json:"supports_json_mode"`
}
