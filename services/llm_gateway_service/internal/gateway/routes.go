package gateway

import (
	"log/slog"
	"net/http"

	"llm_gateway_service/internal/middleware"
)

func NewRouter(handler *Handler, internalAPIKey string, logger *slog.Logger) http.Handler {
	mux := http.NewServeMux()

	// Health endpoints (public inside cluster / for orchestrator probes).
	mux.HandleFunc("GET /health/live", handler.HealthLive)
	mux.HandleFunc("GET /health/ready", handler.HealthReady)

	// Internal API endpoints protected by optional internal service auth.
	internalMux := http.NewServeMux()
	internalMux.HandleFunc("POST /internal/v1/generations", handler.Generate)
	internalMux.HandleFunc("POST /internal/v1/generations/{generation_id}/cancel", handler.CancelGeneration)
	internalMux.HandleFunc("GET /internal/v1/models", handler.ListModels)
	internalMux.HandleFunc("GET /internal/v1/models/{model_id}", handler.GetModel)

	mux.Handle("/internal/v1/", middleware.InternalAuth(internalAPIKey)(internalMux))

	return middleware.RequestID(middleware.Logging(logger)(mux))
}
