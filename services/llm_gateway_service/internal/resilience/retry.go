package resilience

import (
	"context"
	"math"
	"math/rand/v2"
	"time"
)

type RetryConfig struct {
	MaxAttempts int
	BaseDelay   time.Duration
	MaxDelay    time.Duration
}

// Do executes fn up to 1 + cfg.MaxAttempts times with exponential backoff and jitter.
// It stops immediately if ctx is cancelled or if isRetryable(err) returns false.
func Do(
	ctx context.Context,
	cfg RetryConfig,
	isRetryable func(error) bool,
	fn func(attempt int) error,
) error {
	var lastErr error
	maxAttempts := cfg.MaxAttempts
	if maxAttempts < 0 {
		maxAttempts = 0
	}

	for attempt := 0; attempt <= maxAttempts; attempt++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}

		err := fn(attempt)
		if err == nil {
			return nil
		}
		lastErr = err

		if attempt == maxAttempts || !isRetryable(err) {
			return err
		}

		delay := backoffWithJitter(cfg.BaseDelay, cfg.MaxDelay, attempt)
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}

	return lastErr
}

func backoffWithJitter(base, maxDelay time.Duration, attempt int) time.Duration {
	if base <= 0 {
		base = 100 * time.Millisecond
	}
	if maxDelay <= 0 || maxDelay < base {
		maxDelay = 2 * time.Second
	}

	exp := float64(base) * math.Pow(2, float64(attempt))
	if exp > float64(maxDelay) {
		exp = float64(maxDelay)
	}
	// Equal jitter in [0.5 * exp, exp].
	half := exp / 2
	jittered := half + rand.Float64()*half
	return time.Duration(jittered)
}
