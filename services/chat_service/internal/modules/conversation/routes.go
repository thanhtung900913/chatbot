package conversation

import (
	"net/http"

	"chat-service/internal/middleware"
)

func RegisterRoutes(
	mux *http.ServeMux,
	handler *Handler,
	authMiddleware *middleware.AuthMiddleware,
) {
	mux.Handle(
		"POST /conversations",
		authMiddleware.RequireAuth(http.HandlerFunc(handler.Create)),
	)
	mux.Handle(
		"GET /conversations",
		authMiddleware.RequireAuth(http.HandlerFunc(handler.List)),
	)
	mux.Handle(
		"GET /conversations/{id}",
		authMiddleware.RequireAuth(http.HandlerFunc(handler.GetByID)),
	)
	mux.Handle(
		"PATCH /conversations/{id}",
		authMiddleware.RequireAuth(http.HandlerFunc(handler.Rename)),
	)
	mux.Handle(
		"POST /conversations/{id}/archive",
		authMiddleware.RequireAuth(http.HandlerFunc(handler.Archive)),
	)
	mux.Handle(
		"POST /conversations/{id}/unarchive",
		authMiddleware.RequireAuth(http.HandlerFunc(handler.Unarchive)),
	)
	mux.Handle(
		"PUT /conversations/{id}/pin",
		authMiddleware.RequireAuth(http.HandlerFunc(handler.SetPinned)),
	)
	mux.Handle(
		"DELETE /conversations/{id}",
		authMiddleware.RequireAuth(http.HandlerFunc(handler.Delete)),
	)
}
