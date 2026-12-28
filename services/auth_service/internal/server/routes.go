package server

import (
	"net/http"

	"auth_service/internal/app"
	"auth_service/internal/modules/auth"
	"auth_service/internal/modules/user"
)

func NewRouter(application *app.App) http.Handler {
	mux := http.NewServeMux()

	auth.RegisterRoutes(mux, application.AuthHandler)
	user.RegisterRoutes(mux, application.UsersHandler, application.AuthMiddleware)

	return mux
}
