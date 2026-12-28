package app

import (
	"errors"

	"auth_service/internal/infrastructure/cache"
	"auth_service/internal/infrastructure/database"
	"auth_service/internal/middleware"
	"auth_service/internal/modules/auth"
	"auth_service/internal/modules/user"
	"auth_service/internal/platform/google"
	"auth_service/pkg/jwt"
)

type App struct {
	AuthMiddleware *middleware.AuthMiddleware
	AuthHandler    *auth.Handler
	UsersHandler   *user.Handler
}

func New(
	db *database.Postgres,
	tokenService *jwt.TokenService,
	tokenBlacklist *cache.TokenBlacklist,
	googleVerifier *google.Verifier,
) (*App, error) {
	if db == nil {
		return nil, errors.New("database is required")
	}
	if tokenService == nil {
		return nil, errors.New("token service is required")
	}
	if tokenBlacklist == nil {
		return nil, errors.New("token blacklist is required")
	}
	if googleVerifier == nil {
		return nil, errors.New("google verifier is required")
	}

	authMiddleware := middleware.NewAuthMiddleware(tokenService, tokenBlacklist)

	authRepo := auth.NewRepository(db.Pool)
	authService := auth.NewService(authRepo, tokenService, tokenBlacklist, googleVerifier)
	authHandler := auth.NewHandler(authService)

	usersRepo := user.NewRepository(db.Pool)
	usersService := user.NewService(usersRepo)
	usersHandler := user.NewHandler(usersService)

	return &App{
		AuthMiddleware: authMiddleware,
		AuthHandler:    authHandler,
		UsersHandler:   usersHandler,
	}, nil
}
