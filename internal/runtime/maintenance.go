package runtime

import (
	"context"
	"errors"
	"time"
)

// WithPausedExecutions prevents new jobs and waits for existing executions,
// including notification delivery, before replacing their persistent state.
func (r *Runner) WithPausedExecutions(ctx context.Context, restore func() error) error {
	if !r.paused.CompareAndSwap(false, true) {
		return errors.New("configuration restore is already in progress")
	}
	defer r.paused.Store(false)
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for !r.maintenance.TryLock() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
	defer r.maintenance.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	return restore()
}
