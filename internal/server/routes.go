package server

import (
    "net/http"

    "go-project/internal/app"
    "go-project/internal/modules/auth"
)

func NewRouter(application *app.App) http.Handler {
    mux := http.NewServeMux()

    auth.RegisterRoutes(mux, application.AuthHandler)

    return mux
}
