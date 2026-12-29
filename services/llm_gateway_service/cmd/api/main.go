package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"llm_gateway_service/internal/config"
	"llm_gateway_service/internal/gateway"
	"llm_gateway_service/internal/generation"
	"llm_gateway_service/internal/model"
	"llm_gateway_service/internal/provider"
	"llm_gateway_service/internal/provider/anthropic"
	"llm_gateway_service/internal/provider/gemini"
	"llm_gateway_service/internal/provider/openai"
	"llm_gateway_service/internal/resilience"
	"llm_gateway_service/internal/routing"
	"llm_gateway_service/internal/usage"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	if err := run(logger); err != nil {
		logger.Error("llm_gateway_service failed", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	providerRegistry := provider.NewRegistry()
	var closers []func()

	if cfg.OpenAI.Enabled {
		client := openai.NewClient(cfg.OpenAI.BaseURL, cfg.OpenAI.APIKey, cfg.OpenAI.Timeout)
		providerRegistry.Register(openai.NewAdapter(client))
		closers = append(closers, client.CloseIdleConnections)
	} else {
		providerRegistry.MarkDisabled(provider.NameOpenAI)
	}

	if cfg.Anthropic.Enabled {
		client := anthropic.NewClient(cfg.Anthropic.BaseURL, cfg.Anthropic.APIKey, cfg.Anthropic.APIVersion, cfg.Anthropic.Timeout)
		providerRegistry.Register(anthropic.NewAdapter(client))
		closers = append(closers, client.CloseIdleConnections)
	} else {
		providerRegistry.MarkDisabled(provider.NameAnthropic)
	}

	if cfg.Gemini.Enabled {
		client := gemini.NewClient(cfg.Gemini.BaseURL, cfg.Gemini.APIKey, cfg.Gemini.Timeout)
		providerRegistry.Register(gemini.NewAdapter(client))
		closers = append(closers, client.CloseIdleConnections)
	} else {
		providerRegistry.MarkDisabled(provider.NameGemini)
	}

	defer func() {
		for _, closeFn := range closers {
			closeFn()
		}
	}()

	modelRegistry := model.NewRegistry(
		cfg.DefaultModel,
		model.DefaultModels(cfg.OpenAI.Enabled, cfg.Anthropic.Enabled, cfg.Gemini.Enabled),
	)

	router := routing.NewRouter(modelRegistry, providerRegistry, routing.DefaultFallbackPolicy())
	tracker := generation.NewTracker()
	usageRecorder := usage.NewLogRecorder(logger)

	gatewayService := gateway.NewService(
		modelRegistry,
		providerRegistry,
		router,
		tracker,
		usageRecorder,
		gateway.ServiceConfig{
			RequestTimeout:           cfg.RequestTimeout,
			MaxConcurrentGenerations: cfg.MaxConcurrentGenerations,
			Retry: resilience.RetryConfig{
				MaxAttempts: cfg.MaxRetryAttempts,
				BaseDelay:   cfg.RetryBaseDelay,
				MaxDelay:    cfg.RetryMaxDelay,
			},
			CircuitBreakerFailureThreshold: cfg.CircuitBreakerFailureThreshold,
			CircuitBreakerRecoveryTimeout:  cfg.CircuitBreakerRecoveryTimeout,
		},
	)

	handler := gateway.NewHandler(gatewayService, cfg.MaxRequestBodyBytes)
	httpServer := &http.Server{
		Addr:              ":" + cfg.AppPort,
		Handler:           gateway.NewRouter(handler, cfg.InternalAPIKey, logger),
		ReadHeaderTimeout: 5 * time.Second,
	}

	serverErr := make(chan error, 1)
	go func() {
		logger.Info("llm_gateway_service listening", "port", cfg.AppPort, "default_model", cfg.DefaultModel)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()

	select {
	case <-ctx.Done():
		logger.Info("shutdown signal received")
	case err := <-serverErr:
		return fmt.Errorf("HTTP server: %w", err)
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("HTTP server shutdown: %w", err)
	}

	logger.Info("llm_gateway_service stopped")
	return nil
}
