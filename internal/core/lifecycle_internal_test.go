package core

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/config"
	"github.com/HouByte/flanker/internal/eventstream"
)

type noopSink struct{}

func (noopSink) Publish(context.Context, []eventstream.Batch) error { return nil }

func TestShutdownDuringSlowStartTimesOutAndEventuallyCloses(t *testing.T) {
	ctx := context.Background()
	local, err := Open(ctx, config.Config{DataDir: filepath.Join(t.TempDir(), "slow-start")}, Options{
		OutboxPollInterval: time.Hour,
		ReminderInterval:   time.Hour,
	})
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}

	hookStarted := make(chan struct{})
	hookRelease := make(chan struct{})
	local.startupHook = func(context.Context) error {
		close(hookStarted)
		<-hookRelease
		return nil
	}

	startResult := make(chan error, 1)
	go func() {
		startResult <- local.Start(ctx, noopSink{})
	}()
	select {
	case <-hookStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("Start() did not enter the slow startup hook")
	}

	shortCtx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	err = local.Shutdown(shortCtx)
	cancel()
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Shutdown(during slow start) error = %v, want deadline exceeded", err)
	}

	close(hookRelease)
	select {
	case err := <-startResult:
		if err == nil {
			t.Fatal("Start() succeeded after shutdown was requested")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Start() did not return after startup hook was released")
	}

	finalCtx, cancelFinal := context.WithTimeout(context.Background(), 2*time.Second)
	err = local.Shutdown(finalCtx)
	cancelFinal()
	if err != nil {
		t.Fatalf("final Shutdown() error = %v", err)
	}
	local.lifecycleMu.Lock()
	state := local.state
	local.lifecycleMu.Unlock()
	if state != lifecycleStopped {
		t.Fatalf("lifecycle state = %v, want stopped", state)
	}
}
