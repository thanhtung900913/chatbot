package config

import (
    "fmt"
    "os"
    "time"

    "github.com/joho/godotenv"
)

type Config struct {
    AppEnv  string
    AppPort string

    DatabaseURL string

    JWTSecret     string
    JWTIssuer     string
    AccessTokenTTL time.Duration
    RefreshTokenTTL time.Duration

    GoogleClientID string
}

func Load() (*Config, error) {
    // Load .env for local development.
    // In production, environment variables are injected externally.
    _ = godotenv.Load()

    port := getEnv("APP_PORT", "8080")

    accessTTL, err := time.ParseDuration(
        getEnv("ACCESS_TOKEN_TTL", "15m"),
    )
    if err != nil {
        return nil, fmt.Errorf("invalid ACCESS_TOKEN_TTL: %w", err)
    }

    refreshTTL, err := time.ParseDuration(
        getEnv("REFRESH_TOKEN_TTL", "168h"),
    )
    if err != nil {
        return nil, fmt.Errorf("invalid REFRESH_TOKEN_TTL: %w", err)
    }

    cfg := &Config{
        AppEnv:          getEnv("APP_ENV", "development"),
        AppPort:         port,
        DatabaseURL:     os.Getenv("DATABASE_URL"),
        JWTSecret:       os.Getenv("JWT_SECRET"),
        JWTIssuer:       getEnv("JWT_ISSUER", "backend"),
        AccessTokenTTL:  accessTTL,
        RefreshTokenTTL: refreshTTL,
        GoogleClientID:  os.Getenv("GOOGLE_CLIENT_ID"),
    }

    if cfg.DatabaseURL == "" {
        return nil, fmt.Errorf("DATABASE_URL is required")
    }

    if len(cfg.JWTSecret) < 32 {
        return nil, fmt.Errorf("JWT_SECRET must be at least 32 characters")
    }

    return cfg, nil
}

func getEnv(key, fallback string) string {
    if value, exists := os.LookupEnv(key); exists {
        return value
    }

    return fallback
}
