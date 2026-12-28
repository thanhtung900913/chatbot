package server

import (
    "net/http"
    "time"

    "auth_service/internal/app"
)

func New(application *app.App, port string) *http.Server {
    return &http.Server{
        Addr:              ":" + port,
        Handler:           NewRouter(application),
        ReadHeaderTimeout: 5 * time.Second,
    }
}