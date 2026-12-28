package server

import (
	"net/http"

	"chat-service/internal/app"
	"chat-service/internal/modules/conversation"
	"chat-service/internal/modules/message"
)

func NewRouter(application *app.App) http.Handler {
	mux := http.NewServeMux()

	conversation.RegisterRoutes(mux, application.ConversationHandler, application.AuthMiddleware)
	message.RegisterRoutes(mux, application.MessageHandler, application.AuthMiddleware)

	return mux
}
