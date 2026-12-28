package server

import (
	"net/http"

	"go-project/internal/app"
	"go-project/internal/modules/auth"
	"go-project/internal/modules/user"
)

func NewRouter(application *app.App) http.Handler {
	mux := http.NewServeMux()

	auth.RegisterRoutes(mux, application.AuthHandler)
	user.RegisterRoutes(mux, application.UsersHandler, application.AuthMiddleware)

	return mux
}
