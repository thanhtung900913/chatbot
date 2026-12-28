package conversation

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

func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	userID, ok := middleware.UserIDFromContext(r.Context())
	if !ok {
		response.Error(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	var input CreateConversationRequest
	if r.ContentLength != 0 {
		if !request.DecodeStrictJSON(w, r, &input) {
			response.Error(w, http.StatusBadRequest, "invalid request body")
			return
		}
	}

	result, err := h.service.Create(r.Context(), userID, input)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	response.Success(w, http.StatusCreated, "conversation created", result)
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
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

	result, err := h.service.List(r.Context(), userID, params)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	response.Success(w, http.StatusOK, "conversations retrieved", result)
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

	response.Success(w, http.StatusOK, "conversation retrieved", result)
}

func (h *Handler) Rename(w http.ResponseWriter, r *http.Request) {
	userID, ok := middleware.UserIDFromContext(r.Context())
	if !ok {
		response.Error(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	var input RenameConversationRequest
	if !request.DecodeStrictJSON(w, r, &input) {
		response.Error(w, http.StatusBadRequest, "invalid request body")
		return
	}

	id := r.PathValue("id")
	result, err := h.service.Rename(r.Context(), userID, id, input)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	response.Success(w, http.StatusOK, "conversation updated", result)
}

func (h *Handler) Archive(w http.ResponseWriter, r *http.Request) {
	userID, ok := middleware.UserIDFromContext(r.Context())
	if !ok {
		response.Error(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	id := r.PathValue("id")
	result, err := h.service.Archive(r.Context(), userID, id)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	response.Success(w, http.StatusOK, "conversation archived", result)
}

func (h *Handler) Unarchive(w http.ResponseWriter, r *http.Request) {
	userID, ok := middleware.UserIDFromContext(r.Context())
	if !ok {
		response.Error(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	id := r.PathValue("id")
	result, err := h.service.Unarchive(r.Context(), userID, id)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	response.Success(w, http.StatusOK, "conversation unarchived", result)
}

func (h *Handler) SetPinned(w http.ResponseWriter, r *http.Request) {
	userID, ok := middleware.UserIDFromContext(r.Context())
	if !ok {
		response.Error(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	var input PinConversationRequest
	if !request.DecodeStrictJSON(w, r, &input) {
		response.Error(w, http.StatusBadRequest, "invalid request body")
		return
	}

	id := r.PathValue("id")
	result, err := h.service.SetPinned(r.Context(), userID, id, input)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	message := "conversation unpinned"
	if result.Conversation.IsPinned {
		message = "conversation pinned"
	}
	response.Success(w, http.StatusOK, message, result)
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

	response.Success(w, http.StatusOK, "conversation deleted", nil)
}

func parseListParams(r *http.Request) (ListConversationsParams, error) {
	q := r.URL.Query()

	params := ListConversationsParams{
		Page:     DefaultPage,
		PageSize: DefaultPageSize,
	}

	if raw := q.Get("page"); raw != "" {
		page, err := strconv.Atoi(raw)
		if err != nil || page < 1 {
			return params, ErrInvalidPagination
		}
		params.Page = page
	}

	if raw := q.Get("page_size"); raw != "" {
		pageSize, err := strconv.Atoi(raw)
		if err != nil || pageSize < 1 || pageSize > MaxPageSize {
			return params, ErrInvalidPagination
		}
		params.PageSize = pageSize
	}

	if raw := q.Get("archived"); raw != "" {
		archived, err := strconv.ParseBool(raw)
		if err != nil {
			return params, ErrInvalidArchivedFilter
		}
		params.Archived = archived
	}

	return params, nil
}

func writeServiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrInvalidTitle),
		errors.Is(err, ErrTitleTooLong),
		errors.Is(err, ErrMissingPinState),
		errors.Is(err, ErrInvalidPagination),
		errors.Is(err, ErrInvalidArchivedFilter):
		response.Error(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrNotFound):
		response.Error(w, http.StatusNotFound, err.Error())
	case errors.Is(err, ErrCannotPinArchived):
		response.Error(w, http.StatusConflict, err.Error())
	default:
		response.Error(w, http.StatusInternalServerError, "internal server error")
	}
}
