package message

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
		"GET /conversations/{id}/messages",
		authMiddleware.RequireAuth(http.HandlerFunc(handler.ListByConversation)),
	)
	mux.Handle(
		"GET /messages/{id}",
		authMiddleware.RequireAuth(http.HandlerFunc(handler.GetByID)),
	)
	mux.Handle(
		"DELETE /messages/{id}",
		authMiddleware.RequireAuth(http.HandlerFunc(handler.Delete)),
	)
	mux.Handle(
		"PUT /messages/{id}/feedback",
		authMiddleware.RequireAuth(http.HandlerFunc(handler.SetFeedback)),
	)
	mux.Handle(
		"DELETE /messages/{id}/feedback",
		authMiddleware.RequireAuth(http.HandlerFunc(handler.ClearFeedback)),
	)
}
