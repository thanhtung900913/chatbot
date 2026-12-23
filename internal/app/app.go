package app

import (
	"time"

	"go-project/internal/infrastructure/database"
	"go-project/internal/modules/auth"
)

type App struct {
	AuthHandler *auth.Handler
}

func New(db *database.Postgres, tokenServices ...*auth.TokenService) *App {
	authRepo := auth.NewRepository(db.Pool)
	tokenService := auth.NewTokenService(
		"development-only-secret-change-me",
		15*time.Minute,
		168*time.Hour,
	)
	if len(tokenServices) > 0 && tokenServices[0] != nil {
		tokenService = tokenServices[0]
	}
	authService := auth.NewService(authRepo, tokenService)
	authHandler := auth.NewHandler(authService)

	return &App{
		AuthHandler: authHandler,
	}
}
