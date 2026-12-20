
package app

import (
	"go-project/internal/infrastructure/database"
	"go-project/internal/modules/auth"
	"go-project/internal/modules/user"
)

type App struct {
	AuthHandler *auth.Handler
}

func New(db *database.Postgres) *App {
	userRepo := user.NewPostgresRepository(db.Pool)
	userService := user.NewService(userRepo)

	authService := auth.NewService(userService)
	authHandler := auth.NewHandler(authService)

	return &App{
		AuthHandler: authHandler,
	}
}
