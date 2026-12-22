package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/reminder"
	"github.com/HouByte/flanker/internal/todo"
)

func TestReminderScanOnceRebuildAndRestart(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	base := platform.NormalizeTime(env.clock.Now())
	dueAt := base.Add(-time.Millisecond)
	futureAt := base.Add(time.Hour)

	dueTodo, err := env.todoService.Create(ctx, env.principal, todo.CreateInput{
		Title:    "Due reminder",
		RemindAt: &dueAt,
	})
	if err != nil {
		t.Fatalf("Create(due) error = %v", err)
	}
	futureTodo, err := env.todoService.Create(ctx, env.principal, todo.CreateInput{
		Title:    "Future reminder",
		RemindAt: &futureAt,
	})
	if err != nil {
		t.Fatalf("Create(future) error = %v", err)
	}

	if err := env.db.WriteTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM todo_reminders`)
		return err
	}); err != nil {
		t.Fatalf("clear reminder projection: %v", err)
	}
	rebuilt, err := env.scanner.Rebuild(ctx)
	if err != nil {
		t.Fatalf("Rebuild() error = %v", err)
	}
	if rebuilt.Pending != 2 || rebuilt.Canceled != 0 {
		t.Fatalf("initial rebuild = %+v, want pending=2 canceled=0", rebuilt)
	}

	env.db.Close()
	reopened := openTestEnv(t, env.path)
	if reopened.principal.Workspace.ID != env.principal.Workspace.ID {
		t.Fatal("workspace changed after reopen")
	}
	fired, err := reopened.scanner.ScanDue(ctx)
	if err != nil {
		t.Fatalf("ScanDue() after reopen error = %v", err)
	}
	if len(fired) != 1 || fired[0].TodoID != dueTodo.ID || fired[0].Status != reminder.StatusFired {
		t.Fatalf("fired reminders = %+v", fired)
	}
	if fired[0].FiredAt == nil || !fired[0].FiredAt.Equal(base) || fired[0].OutboxEventID == nil {
		t.Fatalf("fired occurrence = %+v", fired[0])
	}

	events := reopened.events(reopened.principal.WorkspaceID(), outbox.TopicReminderDue)
	if len(events) != 1 {
		t.Fatalf("reminder-due events = %d, want 1", len(events))
	}
	var payload outbox.ReminderDuePayload
	if err := json.Unmarshal(events[0].Payload, &payload); err != nil {
		t.Fatalf("decode reminder-due payload: %v", err)
	}
	if payload.ReminderID != fired[0].ID.String() || payload.TodoID != dueTodo.ID.String() ||
		payload.RemindAtMs != platform.UnixMillis(dueAt) || payload.FiredAtMs != platform.UnixMillis(base) ||
		payload.TodoRevision != 1 {
		t.Fatalf("reminder-due payload = %+v", payload)
	}

	var status string
	var firedAtMs int64
	var storedOutbox string
	if err := reopened.db.Reader().QueryRowContext(
		ctx,
		`SELECT status, fired_at_ms, outbox_event_id FROM todo_reminders WHERE id = ?`,
		fired[0].ID.String(),
	).Scan(&status, &firedAtMs, &storedOutbox); err != nil {
		t.Fatalf("read fired reminder: %v", err)
	}
	if status != string(reminder.StatusFired) || firedAtMs != platform.UnixMillis(base) || storedOutbox != fired[0].OutboxEventID.String() {
		t.Fatalf("stored reminder status=%q firedAt=%d outbox=%q", status, firedAtMs, storedOutbox)
	}

	again, err := reopened.scanner.ScanDue(ctx)
	if err != nil || len(again) != 0 {
		t.Fatalf("second ScanDue() = %+v, err = %v, want no fires", again, err)
	}
	rebuilt, err = reopened.scanner.Rebuild(ctx)
	if err != nil {
		t.Fatalf("Rebuild() after scan error = %v", err)
	}
	if rebuilt.Pending != 1 || rebuilt.Canceled != 0 {
		t.Fatalf("rebuild after scan = %+v, want only future pending", rebuilt)
	}
	if len(reopened.events(reopened.principal.WorkspaceID(), outbox.TopicReminderDue)) != 1 {
		t.Fatal("rebuild re-emitted a fired reminder-due event")
	}

	reopened2 := reopened.reopen()
	if fired, err := reopened2.scanner.ScanDue(ctx); err != nil || len(fired) != 0 {
		t.Fatalf("ScanDue() after second reopen = %+v, err = %v", fired, err)
	}
	if reopened2.clock.Now().Before(futureAt) {
		reopened2.clock.Set(futureAt.Add(time.Hour))
	}
	firedFuture, err := reopened2.scanner.ScanDue(ctx)
	if err != nil {
		t.Fatalf("ScanDue(future) error = %v", err)
	}
	if len(firedFuture) != 1 || firedFuture[0].TodoID != futureTodo.ID {
		t.Fatalf("future reminder fires = %+v", firedFuture)
	}
	if len(reopened2.events(reopened2.principal.WorkspaceID(), outbox.TopicReminderDue)) != 2 {
		t.Fatal("future reminder did not add exactly one reminder-due event")
	}
	if final, err := reopened2.scanner.Rebuild(ctx); err != nil || final.Pending != 0 {
		t.Fatalf("final rebuild = %+v, err = %v", final, err)
	}
	if len(reopened2.events(reopened2.principal.WorkspaceID(), outbox.TopicReminderDue)) != 2 {
		t.Fatal("final rebuild re-emitted reminder-due events")
	}
}

func TestReminderSyncCancelsAndRearmsWithTodoLifecycle(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	base := platform.NormalizeTime(env.clock.Now())
	firstAt := base.Add(time.Hour)
	secondAt := base.Add(2 * time.Hour)

	created, err := env.todoService.Create(ctx, env.principal, todo.CreateInput{
		Title:    "Reschedulable",
		RemindAt: &firstAt,
	})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if _, err := env.todoService.Update(ctx, env.principal, created.ID, 1, todo.UpdateInput{
		RemindAt: todo.Some(&secondAt),
	}); err != nil {
		t.Fatalf("Update(remind_at) error = %v", err)
	}
	assertReminderStatus(t, env, created.ID, firstAt, reminder.StatusCanceled)
	assertReminderStatus(t, env, created.ID, secondAt, reminder.StatusPending)

	if _, err := env.todoService.Complete(ctx, env.principal, created.ID, 2); err != nil {
		t.Fatalf("Complete() error = %v", err)
	}
	assertReminderStatus(t, env, created.ID, secondAt, reminder.StatusCanceled)

	env.clock.Set(secondAt.Add(time.Hour))
	fired, err := env.scanner.ScanDue(ctx)
	if err != nil || len(fired) != 0 {
		t.Fatalf("closed Todo reminder fired: %+v, err = %v", fired, err)
	}
	if len(env.events(env.principal.WorkspaceID(), outbox.TopicReminderDue)) != 0 {
		t.Fatal("closed Todo emitted reminder-due event")
	}

	if _, err := env.todoService.Reopen(ctx, env.principal, created.ID, 3); err != nil {
		t.Fatalf("Reopen() error = %v", err)
	}
	assertReminderStatus(t, env, created.ID, secondAt, reminder.StatusPending)
	rebuilt, err := env.scanner.Rebuild(ctx)
	if err != nil || rebuilt.Pending != 1 {
		t.Fatalf("Rebuild() after reopen = %+v, err = %v", rebuilt, err)
	}
	fired, err = env.scanner.ScanDue(ctx)
	if err != nil || len(fired) != 1 || fired[0].TodoID != created.ID {
		t.Fatalf("reopened Todo reminder fires = %+v, err = %v", fired, err)
	}

	deletedTodo, err := env.todoService.Create(ctx, env.principal, todo.CreateInput{
		Title:    "Delete before reminder",
		RemindAt: &secondAt,
	})
	if err != nil {
		t.Fatalf("Create(deleted) error = %v", err)
	}
	if err := env.todoService.Delete(ctx, env.principal, deletedTodo.ID, 1); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	assertReminderStatus(t, env, deletedTodo.ID, secondAt, reminder.StatusCanceled)
	if fired, err := env.scanner.ScanDue(ctx); err != nil || len(fired) != 0 {
		t.Fatalf("deleted Todo reminder fired: %+v, err = %v", fired, err)
	}

	cleared, err := env.todoService.Create(ctx, env.principal, todo.CreateInput{
		Title:    "Clear reminder",
		RemindAt: &secondAt,
	})
	if err != nil {
		t.Fatalf("Create(cleared) error = %v", err)
	}
	if _, err := env.todoService.Update(ctx, env.principal, cleared.ID, 1, todo.UpdateInput{
		RemindAt: todo.Some[*time.Time](nil),
	}); err != nil {
		t.Fatalf("Update(clear reminder) error = %v", err)
	}
	assertReminderStatus(t, env, cleared.ID, secondAt, reminder.StatusCanceled)
}

func TestReminderConcurrentScansFireOnce(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	dueAt := platform.NormalizeTime(env.clock.Now()).Add(-time.Millisecond)
	created, err := env.todoService.Create(ctx, env.principal, todo.CreateInput{
		Title:    "Concurrent reminder",
		RemindAt: &dueAt,
	})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	start := make(chan struct{})
	results := make(chan int, 2)
	errorsCh := make(chan error, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			fired, err := env.scanner.ScanDue(ctx)
			results <- len(fired)
			errorsCh <- err
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	close(errorsCh)

	total := 0
	for length := range results {
		total += length
	}
	for err := range errorsCh {
		if err != nil {
			t.Fatalf("concurrent ScanDue() error = %v", err)
		}
	}
	if total != 1 {
		t.Fatalf("concurrent ScanDue() fired %d occurrences, want 1", total)
	}
	events := env.events(env.principal.WorkspaceID(), outbox.TopicReminderDue)
	if len(events) != 1 {
		t.Fatalf("reminder-due events = %d, want 1", len(events))
	}
	var payload outbox.ReminderDuePayload
	if err := json.Unmarshal(events[0].Payload, &payload); err != nil {
		t.Fatalf("decode reminder-due payload: %v", err)
	}
	if payload.TodoID != created.ID.String() {
		t.Fatalf("reminder-due Todo ID = %q, want %q", payload.TodoID, created.ID)
	}
}

func assertReminderStatus(t *testing.T, env *testEnv, todoID platform.ID, remindAt time.Time, want reminder.Status) {
	t.Helper()
	var status string
	if err := env.db.Reader().QueryRowContext(
		context.Background(),
		`SELECT status FROM todo_reminders WHERE workspace_id = ? AND todo_id = ? AND remind_at_ms = ?`,
		env.principal.WorkspaceID().String(),
		todoID.String(),
		platform.UnixMillis(remindAt),
	).Scan(&status); err != nil {
		t.Fatalf("read reminder status: %v", err)
	}
	if status != string(want) {
		t.Fatalf("reminder %s at %d status = %q, want %q", todoID, platform.UnixMillis(remindAt), status, want)
	}
}
