package app

import (
	"go-project/internal/infrastructure/database"
	"go-project/internal/modules/auth"
)

type App struct {
	AuthHandler *auth.Handler
}

func New(db *database.Postgres) *App {
	authRepo := auth.NewRepository(db.Pool)
	authService := auth.NewService(authRepo)
	authHandler := auth.NewHandler(authService)

	return &App{
		AuthHandler: authHandler,
	}
}
