package sqlite

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/reminder"
	"github.com/HouByte/flanker/internal/todo"
)

type testNotifier struct {
	mu    sync.Mutex
	count int
}

func (n *testNotifier) Notify() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.count++
}

func (n *testNotifier) value() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.count
}

func waitFor(t *testing.T, timeout time.Duration, condition func() bool, message string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal(message)
}

func TestM2ReminderSchedulerRestartResumesWithoutDuplicateFiring(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	dueAt := env.clock.Now().Add(-time.Minute)
	if _, err := env.todoService.Create(ctx, env.principal, todo.CreateInput{
		Title: "Scheduler restart reminder", RemindAt: &dueAt,
	}); err != nil {
		t.Fatalf("create reminder Todo: %v", err)
	}

	runScheduler := func(current *testEnv) (context.CancelFunc, <-chan error, *testNotifier) {
		notifier := &testNotifier{}
		scheduler := reminder.NewScheduler(
			reminder.NewScanner(current.reminders, current.clock, 10),
			notifier, 5*time.Millisecond, nil,
		)
		runCtx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- scheduler.Run(runCtx) }()
		return cancel, done, notifier
	}

	cancel, done, notifier := runScheduler(env)
	waitFor(t, time.Second, func() bool {
		return len(env.events(env.principal.WorkspaceID(), "reminder-due")) == 1 && notifier.value() >= 1
	}, "scheduler did not fire the due reminder")
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("first scheduler Run() error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("first scheduler did not stop")
	}

	reopened := env.reopen()
	notifier2 := &testNotifier{}
	scheduler2 := reminder.NewScheduler(
		reminder.NewScanner(reopened.reminders, reopened.clock, 10),
		notifier2, 5*time.Millisecond, nil,
	)
	if err := scheduler2.Startup(context.Background()); err != nil {
		t.Fatalf("restarted scheduler Startup() error = %v", err)
	}
	if notifier2.value() != 0 {
		t.Fatalf("restarted scheduler re-notified fired reminder %d times", notifier2.value())
	}
	loopCtx, cancel2 := context.WithCancel(context.Background())
	done2 := make(chan error, 1)
	go func() { done2 <- scheduler2.Loop(loopCtx) }()
	time.Sleep(20 * time.Millisecond)
	cancel2()
	select {
	case err := <-done2:
		if err != nil {
			t.Fatalf("second scheduler Loop() error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("second scheduler did not stop")
	}
	if got := len(reopened.events(reopened.principal.WorkspaceID(), "reminder-due")); got != 1 {
		t.Fatalf("reminder-due events after restart = %d, want 1", got)
	}
	if notifier2.value() != 0 {
		t.Fatalf("restarted scheduler loop re-notified fired reminder %d times", notifier2.value())
	}
}
