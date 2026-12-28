package user

import (
	"net/http"

	"auth_service/internal/middleware"
)

func RegisterRoutes(
	mux *http.ServeMux,
	handler *Handler,
	authMiddleware *middleware.AuthMiddleware,
) {
	mux.Handle(
		"GET /api/v1/users/me",
		authMiddleware.RequireAuth(http.HandlerFunc(handler.Me)),
	)
	mux.Handle(
		"PATCH /api/v1/users/profile",
		authMiddleware.RequireAuth(http.HandlerFunc(handler.UpdateProfile)),
	)
}
