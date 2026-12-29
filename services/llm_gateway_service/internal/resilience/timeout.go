package resilience

import (
	"context"
	"time"
)

// WithTimeout returns a child context bounded by timeout if timeout > 0.
func WithTimeout(parent context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if timeout <= 0 {
		return context.WithCancel(parent)
	}
	return context.WithTimeout(parent, timeout)
}
