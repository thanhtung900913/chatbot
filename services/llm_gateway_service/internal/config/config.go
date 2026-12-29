package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

type ProviderConfig struct {
	Enabled    bool
	APIKey     string
	BaseURL    string
	APIVersion string
	Timeout    time.Duration
}

type Config struct {
	AppEnv  string
	AppPort string

	InternalAPIKey string

	DefaultModel             string
	MaxConcurrentGenerations int
	MaxRequestBodyBytes      int64
	RequestTimeout           time.Duration

	MaxRetryAttempts int
	RetryBaseDelay   time.Duration
	RetryMaxDelay    time.Duration

	CircuitBreakerFailureThreshold int
	CircuitBreakerRecoveryTimeout  time.Duration

	OpenAI    ProviderConfig
	Anthropic ProviderConfig
	Gemini    ProviderConfig
}

func Load() (*Config, error) {
	_ = godotenv.Load()

	requestTimeout, err := parseDurationEnv("REQUEST_TIMEOUT", 60*time.Second)
	if err != nil {
		return nil, err
	}
	retryBaseDelay, err := parseDurationEnv("RETRY_BASE_DELAY", 200*time.Millisecond)
	if err != nil {
		return nil, err
	}
	retryMaxDelay, err := parseDurationEnv("RETRY_MAX_DELAY", 2*time.Second)
	if err != nil {
		return nil, err
	}
	cbRecoveryTimeout, err := parseDurationEnv("CIRCUIT_BREAKER_RECOVERY_TIMEOUT", 30*time.Second)
	if err != nil {
		return nil, err
	}

	maxConcurrent, err := parseIntEnv("MAX_CONCURRENT_GENERATIONS", 64)
	if err != nil || maxConcurrent <= 0 {
		return nil, fmt.Errorf("invalid MAX_CONCURRENT_GENERATIONS")
	}
	maxBodyBytes, err := parseInt64Env("MAX_REQUEST_BODY_BYTES", 10<<20)
	if err != nil || maxBodyBytes <= 0 {
		return nil, fmt.Errorf("invalid MAX_REQUEST_BODY_BYTES")
	}
	maxRetries, err := parseIntEnv("MAX_RETRY_ATTEMPTS", 2)
	if err != nil || maxRetries < 0 {
		return nil, fmt.Errorf("invalid MAX_RETRY_ATTEMPTS")
	}
	cbThreshold, err := parseIntEnv("CIRCUIT_BREAKER_FAILURE_THRESHOLD", 5)
	if err != nil || cbThreshold <= 0 {
		return nil, fmt.Errorf("invalid CIRCUIT_BREAKER_FAILURE_THRESHOLD")
	}

	openAI, err := loadProviderConfig("OPENAI", "https://api.openai.com/v1", "", requestTimeout)
	if err != nil {
		return nil, err
	}
	anthropic, err := loadProviderConfig("ANTHROPIC", "https://api.anthropic.com/v1", "2023-06-01", requestTimeout)
	if err != nil {
		return nil, err
	}
	gemini, err := loadProviderConfig("GEMINI", "https://generativelanguage.googleapis.com/v1beta", "", requestTimeout)
	if err != nil {
		return nil, err
	}

	return &Config{
		AppEnv:                         getEnv("APP_ENV", "development"),
		AppPort:                        getEnv("APP_PORT", "8082"),
		InternalAPIKey:                 os.Getenv("INTERNAL_API_KEY"),
		DefaultModel:                   getEnv("DEFAULT_MODEL", "gpt-4o-mini"),
		MaxConcurrentGenerations:       maxConcurrent,
		MaxRequestBodyBytes:            maxBodyBytes,
		RequestTimeout:                 requestTimeout,
		MaxRetryAttempts:               maxRetries,
		RetryBaseDelay:                 retryBaseDelay,
		RetryMaxDelay:                  retryMaxDelay,
		CircuitBreakerFailureThreshold: cbThreshold,
		CircuitBreakerRecoveryTimeout:  cbRecoveryTimeout,
		OpenAI:                         openAI,
		Anthropic:                      anthropic,
		Gemini:                         gemini,
	}, nil
}

func loadProviderConfig(prefix, defaultBaseURL, defaultVersion string, defaultTimeout time.Duration) (ProviderConfig, error) {
	enabled, err := parseBoolEnv(prefix+"_ENABLED", false)
	if err != nil {
		return ProviderConfig{}, err
	}
	timeout, err := parseDurationEnv(prefix+"_TIMEOUT", defaultTimeout)
	if err != nil {
		return ProviderConfig{}, err
	}
	if timeout <= 0 {
		return ProviderConfig{}, fmt.Errorf("%s_TIMEOUT must be greater than zero", prefix)
	}

	apiKey := strings.TrimSpace(os.Getenv(prefix + "_API_KEY"))
	if enabled && apiKey == "" {
		return ProviderConfig{}, fmt.Errorf("%s_API_KEY is required when %s_ENABLED=true", prefix, prefix)
	}

	apiVersion := ""
	if defaultVersion != "" {
		apiVersion = getEnv(prefix+"_VERSION", defaultVersion)
	}

	return ProviderConfig{
		Enabled:    enabled,
		APIKey:     apiKey,
		BaseURL:    strings.TrimRight(getEnv(prefix+"_BASE_URL", defaultBaseURL), "/"),
		APIVersion: apiVersion,
		Timeout:    timeout,
	}, nil
}

func getEnv(key, fallback string) string {
	if value, exists := os.LookupEnv(key); exists && strings.TrimSpace(value) != "" {
		return strings.TrimSpace(value)
	}
	return fallback
}

func parseDurationEnv(key string, fallback time.Duration) (time.Duration, error) {
	raw, exists := os.LookupEnv(key)
	if !exists || strings.TrimSpace(raw) == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(strings.TrimSpace(raw))
	if err != nil {
		return 0, fmt.Errorf("invalid %s: %w", key, err)
	}
	return d, nil
}

func parseIntEnv(key string, fallback int) (int, error) {
	raw, exists := os.LookupEnv(key)
	if !exists || strings.TrimSpace(raw) == "" {
		return fallback, nil
	}
	v, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return 0, fmt.Errorf("invalid %s: %w", key, err)
	}
	return v, nil
}

func parseInt64Env(key string, fallback int64) (int64, error) {
	raw, exists := os.LookupEnv(key)
	if !exists || strings.TrimSpace(raw) == "" {
		return fallback, nil
	}
	v, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid %s: %w", key, err)
	}
	return v, nil
}

func parseBoolEnv(key string, fallback bool) (bool, error) {
	raw, exists := os.LookupEnv(key)
	if !exists || strings.TrimSpace(raw) == "" {
		return fallback, nil
	}
	v, err := strconv.ParseBool(strings.TrimSpace(raw))
	if err != nil {
		return false, fmt.Errorf("invalid %s: %w", key, err)
	}
	return v, nil
}
