package runtime

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestRestoreWaitsForExecutionsAndResumes(t *testing.T) {
	runner := &Runner{}
	runner.maintenance.RLock()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	started := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- runner.WithPausedExecutions(ctx, func() error { close(started); return errors.New("restore failed") })
	}()
	deadline := time.Now().Add(time.Second)
	for !runner.paused.Load() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if !runner.paused.Load() {
		t.Fatal("runner did not pause")
	}
	if _, err := runner.TryRun(ctx, "test"); !errors.Is(err, ErrMonitorRunning) {
		t.Fatalf("execution during restore: %v", err)
	}
	select {
	case <-started:
		t.Fatal("restore did not wait for execution")
	default:
	}
	runner.maintenance.RUnlock()
	if err := <-done; err == nil || err.Error() != "restore failed" {
		t.Fatalf("restore error=%v", err)
	}
	if runner.paused.Load() || !runner.maintenance.TryRLock() {
		t.Fatal("runner remained paused")
	}
	runner.maintenance.RUnlock()
}

func TestRestoreCancellationResumesExecutions(t *testing.T) {
	runner := &Runner{}
	runner.maintenance.RLock()
	defer runner.maintenance.RUnlock()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := runner.WithPausedExecutions(ctx, func() error { t.Fatal("restore called after cancellation"); return nil }); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if runner.paused.Load() {
		t.Fatal("runner remained paused after cancellation")
	}
}
