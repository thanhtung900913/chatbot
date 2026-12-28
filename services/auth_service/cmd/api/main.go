package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"auth_service/internal/app"
	"auth_service/internal/config"
	"auth_service/internal/infrastructure/cache"
	"auth_service/internal/infrastructure/database"
	"auth_service/internal/platform/google"
	"auth_service/internal/server"
	"auth_service/pkg/jwt"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	// Load configuration.
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	// Initialize application context.
	ctx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)
	defer stop()

	// Connect to database.
	db, err := database.NewPostgres(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("connect database: %w", err)
	}
	defer db.Close()

	// Connect to Redis.
	redisClient, err := cache.NewRedis(ctx, cfg.RedisURL)
	if err != nil {
		return fmt.Errorf("connect redis: %w", err)
	}
	defer func() { _ = redisClient.Close() }()

	// Initialize application dependencies.
	tokenService, err := jwt.NewTokenService(
		cfg.JWTSecret,
		cfg.JWTIssuer,
		cfg.AccessTokenTTL,
		cfg.RefreshTokenTTL,
	)
	if err != nil {
		return fmt.Errorf("init token service: %w", err)
	}

	tokenBlacklist := cache.NewTokenBlacklist(redisClient.Client)

	googleVerifier, err := google.NewVerifier(ctx, cfg.GoogleClientID)
	if err != nil {
		return fmt.Errorf("init google verifier: %w", err)
	}

	application, err := app.New(db, tokenService, tokenBlacklist, googleVerifier)
	if err != nil {
		return fmt.Errorf("init app: %w", err)
	}

	// Initialize HTTP server and routes.
	httpServer := server.New(application, cfg.AppPort)

	// Start HTTP server.
	serverErr := make(chan error, 1)

	go func() {
		log.Printf("HTTP server listening on :%s", cfg.AppPort)

		if err := httpServer.ListenAndServe(); err != nil &&
			!errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()

	// Wait for shutdown signal or server error.
	select {
	case <-ctx.Done():
		log.Println("Shutdown signal received")

	case err := <-serverErr:
		return fmt.Errorf("HTTP server: %w", err)
	}

	// Graceful shutdown.
	shutdownCtx, cancel := context.WithTimeout(
		context.Background(),
		10*time.Second,
	)
	defer cancel()

	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("HTTP server shutdown: %w", err)
	}

	log.Println("HTTP server stopped")

	return nil
}
