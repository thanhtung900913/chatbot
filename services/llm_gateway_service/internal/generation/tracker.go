package generation

import (
	"context"
	"sync"
)

// Tracker maps active generation IDs to their cancel functions on this instance.
// For multi-instance deployments, client request cancellation over the active HTTP
// stream remains the primary cancellation path (see SRS section 14).
type Tracker struct {
	mu     sync.Mutex
	active map[string]context.CancelFunc
}

func NewTracker() *Tracker {
	return &Tracker{
		active: make(map[string]context.CancelFunc),
	}
}

// Register attaches a cancellable child context to generationID.
// The returned cleanup function must be deferred by the caller.
func (t *Tracker) Register(parent context.Context, generationID string) (context.Context, func()) {
	ctx, cancel := context.WithCancel(parent)
	if generationID == "" {
		return ctx, cancel
	}

	t.mu.Lock()
	t.active[generationID] = cancel
	t.mu.Unlock()

	cleanup := func() {
		cancel()
		t.mu.Lock()
		delete(t.active, generationID)
		t.mu.Unlock()
	}
	return ctx, cleanup
}

// Cancel cancels an active generation running on this instance.
// Returns true if a matching active generation was found and signalled.
func (t *Tracker) Cancel(generationID string) bool {
	if generationID == "" {
		return false
	}

	t.mu.Lock()
	cancel, ok := t.active[generationID]
	t.mu.Unlock()
	if !ok {
		return false
	}

	cancel()
	return true
}
