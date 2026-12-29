package gateway

import (
	"llm_gateway_service/internal/model"
	"llm_gateway_service/internal/provider"
)

type ErrorBody struct {
	Error ErrorDetail `json:"error"`
}

type ErrorDetail struct {
	Code     string `json:"code"`
	Message  string `json:"message"`
	Provider string `json:"provider,omitempty"`
}

type ModelsListResponse struct {
	Models       []model.Model `json:"models"`
	DefaultModel string        `json:"default_model"`
}

type CancelGenerationResponse struct {
	GenerationID string `json:"generation_id"`
	Cancelled    bool   `json:"cancelled"`
}

type HealthResponse struct {
	Status    string                  `json:"status"`
	Providers []provider.ProviderInfo `json:"providers,omitempty"`
}
