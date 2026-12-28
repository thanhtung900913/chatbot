package auth

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"auth_service/internal/middleware"
	"auth_service/internal/platform/response"
)

const maxAuthBodyBytes = 1 << 20 // 1 MiB

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{
		service: service,
	}
}

func (h *Handler) Register(w http.ResponseWriter, r *http.Request) {
	var input RegisterRequest

	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid request body")
		return
	}

	result, err := h.service.Register(r.Context(), input)
	if err != nil {
		switch {
		case errors.Is(err, ErrEmailExists):
			response.Error(w, http.StatusConflict, err.Error())
		case errors.Is(err, ErrInvalidEmail),
			errors.Is(err, ErrWeakPassword):
			response.Error(w, http.StatusBadRequest, err.Error())
		default:
			response.Error(w, http.StatusInternalServerError, "internal server error")
		}
		return
	}

	response.Success(w, http.StatusCreated, "registered successfully", result)
}

func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	var input LoginRequest

	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid request body")
		return
	}

	result, err := h.service.Login(r.Context(), input)
	if err != nil {
		switch {
		case errors.Is(err, ErrInvalidCredentials):
			response.Error(w, http.StatusUnauthorized, err.Error())
		case errors.Is(err, ErrInactiveUser):
			response.Error(w, http.StatusForbidden, err.Error())
		default:
			response.Error(w, http.StatusInternalServerError, "internal server error")
		}
		return
	}

	response.Success(w, http.StatusOK, "login successful", result)
}

func (h *Handler) Refresh(w http.ResponseWriter, r *http.Request) {
	var input RefreshTokenRequest
	if !decodeStrictJSON(w, r, &input) {
		response.Error(w, http.StatusBadRequest, "invalid request body")
		return
	}

	result, err := h.service.Refresh(r.Context(), input)
	if err != nil {
		switch {
		case errors.Is(err, ErrMissingRefreshToken):
			response.Error(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, ErrInvalidRefreshToken):
			response.Error(w, http.StatusUnauthorized, err.Error())
		case errors.Is(err, ErrInactiveUser):
			response.Error(w, http.StatusForbidden, err.Error())
		default:
			response.Error(w, http.StatusInternalServerError, "internal server error")
		}
		return
	}

	response.Success(w, http.StatusOK, "token refreshed", result)
}

func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	var input LogoutRequest
	if !decodeStrictJSON(w, r, &input) {
		response.Error(w, http.StatusBadRequest, "invalid request body")
		return
	}

	accessToken, _ := middleware.ExtractBearerToken(r.Header.Get("Authorization"))

	if err := h.service.Logout(r.Context(), input, accessToken); err != nil {
		switch {
		case errors.Is(err, ErrMissingRefreshToken):
			response.Error(w, http.StatusBadRequest, err.Error())
		default:
			response.Error(w, http.StatusInternalServerError, "internal server error")
		}
		return
	}

	response.Success(w, http.StatusOK, "logged out", nil)
}

func (h *Handler) GoogleLogin(w http.ResponseWriter, r *http.Request) {
	var input GoogleLoginRequest
	if !decodeStrictJSON(w, r, &input) {
		response.Error(w, http.StatusBadRequest, "invalid request body")
		return
	}

	result, err := h.service.GoogleLogin(r.Context(), input)
	if err != nil {
		switch {
		case errors.Is(err, ErrMissingGoogleToken):
			response.Error(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, ErrInvalidGoogleToken):
			response.Error(w, http.StatusUnauthorized, err.Error())
		case errors.Is(err, ErrGoogleEmailNotVerified),
			errors.Is(err, ErrInactiveUser):
			response.Error(w, http.StatusForbidden, err.Error())
		case errors.Is(err, ErrGoogleIdentityConflict),
			errors.Is(err, ErrEmailExists):
			response.Error(w, http.StatusConflict, err.Error())
		default:
			response.Error(w, http.StatusInternalServerError, "internal server error")
		}
		return
	}

	response.Success(w, http.StatusOK, "login successful", result)
}

func decodeStrictJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxAuthBodyBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(dst); err != nil {
		return false
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return false
	}
	return true
}
