package computer

import (
	"context"
	"time"
)

// Paces a drag while remaining immediately cancellable; never use a blocking
// sleep while an injected button is held.
func waitInput(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
