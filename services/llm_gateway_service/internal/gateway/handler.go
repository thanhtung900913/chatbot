package gateway

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"

	"llm_gateway_service/internal/generation"
	"llm_gateway_service/internal/model"
	"llm_gateway_service/internal/provider"
)

type Handler struct {
	service      *Service
	maxBodyBytes int64
}

func NewHandler(service *Service, maxBodyBytes int64) *Handler {
	if maxBodyBytes <= 0 {
		maxBodyBytes = 10 << 20
	}
	return &Handler{
		service:      service,
		maxBodyBytes: maxBodyBytes,
	}
}

func (h *Handler) Generate(w http.ResponseWriter, r *http.Request) {
	var req generation.GenerateRequest
	r.Body = http.MaxBytesReader(w, r.Body, h.maxBodyBytes)

	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(&req); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, provider.NewError(provider.CodeContentTooLarge, "request body exceeds maximum allowed size"))
			return
		}
		writeError(w, provider.NewError(provider.CodeInvalidRequest, "invalid request body"))
		return
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		writeError(w, provider.NewError(provider.CodeInvalidRequest, "invalid request body"))
		return
	}

	if req.Stream {
		h.handleStream(w, r, &req)
		return
	}

	resp, err := h.service.Generate(r.Context(), &req)
	if err != nil {
		writeError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) handleStream(w http.ResponseWriter, r *http.Request, req *generation.GenerateRequest) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, provider.NewError(provider.CodeInternalError, "streaming is not supported by response writer"))
		return
	}

	events, err := h.service.Stream(r.Context(), req)
	if err != nil {
		writeError(w, err)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	for ev := range events {
		payload, err := json.Marshal(ev.Data)
		if err != nil {
			continue
		}
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, payload); err != nil {
			return
		}
		flusher.Flush()
	}
}

func (h *Handler) CancelGeneration(w http.ResponseWriter, r *http.Request) {
	generationID := r.PathValue("generation_id")
	if generationID == "" {
		writeError(w, provider.NewError(provider.CodeInvalidRequest, "generation_id is required"))
		return
	}

	cancelled := h.service.CancelGeneration(generationID)
	if !cancelled {
		writeJSON(w, http.StatusNotFound, CancelGenerationResponse{
			GenerationID: generationID,
			Cancelled:    false,
		})
		return
	}

	writeJSON(w, http.StatusOK, CancelGenerationResponse{
		GenerationID: generationID,
		Cancelled:    true,
	})
}

func (h *Handler) ListModels(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	filter := model.ListFilter{
		Provider:   q.Get("provider"),
		Capability: q.Get("capability"),
	}
	if raw := q.Get("enabled"); raw != "" {
		enabled, err := strconv.ParseBool(raw)
		if err != nil {
			writeError(w, provider.NewError(provider.CodeInvalidRequest, "invalid enabled query parameter"))
			return
		}
		filter.Enabled = &enabled
	}

	writeJSON(w, http.StatusOK, h.service.ListModels(filter))
}

func (h *Handler) GetModel(w http.ResponseWriter, r *http.Request) {
	modelID := r.PathValue("model_id")
	m, err := h.service.GetModel(modelID)
	if err != nil {
		writeError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, m)
}

func (h *Handler) HealthLive(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, HealthResponse{Status: "live"})
}

func (h *Handler) HealthReady(w http.ResponseWriter, _ *http.Request) {
	resp := h.service.Ready()
	status := http.StatusOK
	if resp.Status != "ready" {
		status = http.StatusServiceUnavailable
	}
	writeJSON(w, status, resp)
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func writeError(w http.ResponseWriter, err error) {
	pe, ok := provider.AsError(err)
	if !ok {
		pe = provider.NewError(provider.CodeInternalError, "internal server error")
	}
	status := provider.HTTPStatusForCode(pe.Code)
	writeJSON(w, status, ErrorBody{
		Error: ErrorDetail{
			Code:     pe.Code,
			Message:  pe.Message,
			Provider: pe.Provider,
		},
	})
}
