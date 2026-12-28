package app

import (
	"errors"

	"chat-service/internal/infrastructure/cache"
	"chat-service/internal/infrastructure/database"
	"chat-service/internal/middleware"
	"chat-service/internal/modules/conversation"
	"chat-service/internal/modules/message"
)

type App struct {
	AuthMiddleware      *middleware.AuthMiddleware
	ConversationHandler *conversation.Handler
	MessageHandler      *message.Handler
}

func New(
	db *database.Postgres,
	tokenBlacklist *cache.TokenBlacklist,
) (*App, error) {
	if db == nil {
		return nil, errors.New("database is required")
	}
	if tokenBlacklist == nil {
		return nil, errors.New("token blacklist is required")
	}

	authMiddleware := middleware.NewAuthMiddleware(tokenBlacklist)

	conversationRepo := conversation.NewRepository(db.Pool)
	conversationService := conversation.NewService(conversationRepo)
	conversationHandler := conversation.NewHandler(conversationService)

	messageRepo := message.NewRepository(db.Pool)
	messageService := message.NewService(messageRepo)
	messageHandler := message.NewHandler(messageService)

	return &App{
		AuthMiddleware:      authMiddleware,
		ConversationHandler: conversationHandler,
		MessageHandler:      messageHandler,
	}, nil
}
