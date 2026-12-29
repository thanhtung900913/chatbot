package unit

import (
	"context"
	"errors"
	"testing"
	"time"

	"llm_gateway_service/internal/provider"
	"llm_gateway_service/internal/resilience"
)

func TestRetryBehavior(t *testing.T) {
	cfg := resilience.RetryConfig{
		MaxAttempts: 2,
		BaseDelay:   time.Millisecond,
		MaxDelay:    5 * time.Millisecond,
	}

	t.Run("retries transient error and succeeds", func(t *testing.T) {
		attempts := 0
		err := resilience.Do(context.Background(), cfg, provider.IsRetryable, func(_ int) error {
			attempts++
			if attempts < 3 {
				return provider.FromHTTPStatus(provider.NameOpenAI, 429, "rate limited")
			}
			return nil
		})
		if err != nil || attempts != 3 {
			t.Fatalf("got err=%v attempts=%d, want nil and 3", err, attempts)
		}
	})

	t.Run("does not retry non-retryable error", func(t *testing.T) {
		attempts := 0
		err := resilience.Do(context.Background(), cfg, provider.IsRetryable, func(_ int) error {
			attempts++
			return provider.FromHTTPStatus(provider.NameOpenAI, 400, "bad request")
		})
		if attempts != 1 || provider.CodeOf(err) != provider.CodeInvalidRequest {
			t.Fatalf("got err=%v attempts=%d, want INVALID_REQUEST and 1", err, attempts)
		}
	})

	t.Run("stops on context cancellation", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		attempts := 0
		err := resilience.Do(ctx, resilience.RetryConfig{
			MaxAttempts: 5,
			BaseDelay:   500 * time.Millisecond,
			MaxDelay:    time.Second,
		}, provider.IsRetryable, func(_ int) error {
			attempts++
			cancel()
			return provider.FromHTTPStatus(provider.NameOpenAI, 503, "down")
		})
		if !errors.Is(err, context.Canceled) || attempts != 1 {
			t.Fatalf("got err=%v attempts=%d, want context.Canceled and 1", err, attempts)
		}
	})
}

func TestCircuitBreakerTransitions(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	cb := resilience.NewCircuitBreaker(2, 30*time.Second)
	cb.SetClock(func() time.Time { return now })

	if cb.State() != resilience.StateClosed || !cb.Allow() {
		t.Fatalf("expected closed breaker to allow requests")
	}

	cb.RecordFailure()
	if cb.State() != resilience.StateClosed {
		t.Fatalf("expected closed after 1 failure")
	}

	cb.RecordFailure()
	if cb.State() != resilience.StateOpen || cb.Allow() {
		t.Fatalf("expected open breaker to reject requests")
	}

	// Advance past recovery timeout -> half-open.
	now = now.Add(31 * time.Second)
	if cb.State() != resilience.StateHalfOpen || !cb.Allow() {
		t.Fatalf("expected half-open breaker to allow probe")
	}

	cb.RecordSuccess()
	if cb.State() != resilience.StateClosed || cb.Failures() != 0 {
		t.Fatalf("expected closed breaker after successful probe")
	}
}
