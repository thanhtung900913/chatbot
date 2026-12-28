package message

import (
	"errors"
	"net/http"
	"strconv"

	"chat-service/internal/middleware"
	"chat-service/internal/platform/request"
	"chat-service/internal/platform/response"
)

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{
		service: service,
	}
}

func (h *Handler) ListByConversation(w http.ResponseWriter, r *http.Request) {
	userID, ok := middleware.UserIDFromContext(r.Context())
	if !ok {
		response.Error(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	params, err := parseListParams(r)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	conversationID := r.PathValue("id")
	result, err := h.service.ListByConversation(r.Context(), userID, conversationID, params)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	response.Success(w, http.StatusOK, "messages retrieved", result)
}

func (h *Handler) GetByID(w http.ResponseWriter, r *http.Request) {
	userID, ok := middleware.UserIDFromContext(r.Context())
	if !ok {
		response.Error(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	id := r.PathValue("id")
	result, err := h.service.GetByID(r.Context(), userID, id)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	response.Success(w, http.StatusOK, "message retrieved", result)
}

func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	userID, ok := middleware.UserIDFromContext(r.Context())
	if !ok {
		response.Error(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	id := r.PathValue("id")
	if err := h.service.Delete(r.Context(), userID, id); err != nil {
		writeServiceError(w, err)
		return
	}

	response.Success(w, http.StatusOK, "message deleted", nil)
}

func (h *Handler) SetFeedback(w http.ResponseWriter, r *http.Request) {
	userID, ok := middleware.UserIDFromContext(r.Context())
	if !ok {
		response.Error(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	var input FeedbackRequest
	if !request.DecodeStrictJSON(w, r, &input) {
		response.Error(w, http.StatusBadRequest, "invalid request body")
		return
	}

	id := r.PathValue("id")
	result, err := h.service.SetFeedback(r.Context(), userID, id, input)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	response.Success(w, http.StatusOK, "feedback saved", result)
}

func (h *Handler) ClearFeedback(w http.ResponseWriter, r *http.Request) {
	userID, ok := middleware.UserIDFromContext(r.Context())
	if !ok {
		response.Error(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	id := r.PathValue("id")
	result, err := h.service.ClearFeedback(r.Context(), userID, id)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	response.Success(w, http.StatusOK, "feedback deleted", result)
}

func parseListParams(r *http.Request) (ListMessagesParams, error) {
	q := r.URL.Query()
	params := ListMessagesParams{
		Limit: DefaultLimit,
	}

	if raw := q.Get("limit"); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > MaxLimit {
			return params, ErrInvalidLimit
		}
		params.Limit = limit
	}

	if raw := q.Get("cursor"); raw != "" {
		cursor, err := DecodeCursor(raw)
		if err != nil {
			return params, err
		}
		params.Cursor = cursor
	}

	return params, nil
}

func writeServiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrInvalidLimit),
		errors.Is(err, ErrInvalidCursor),
		errors.Is(err, ErrInvalidFeedback):
		response.Error(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrNotFound),
		errors.Is(err, ErrConversationNotFound):
		response.Error(w, http.StatusNotFound, err.Error())
	default:
		response.Error(w, http.StatusInternalServerError, "internal server error")
	}
}
