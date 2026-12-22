package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/todo"
)

func TestOutboxStoreGetScopesWorkspaceAndGlobalEvents(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	if _, err := env.todoService.Create(ctx, env.principal, todo.CreateInput{Title: "Workspace event"}); err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	workspaceEvents := env.events(env.principal.WorkspaceID(), outbox.TopicTodoCreated)
	if len(workspaceEvents) != 1 {
		t.Fatalf("workspace todo.created events = %d, want 1", len(workspaceEvents))
	}
	workspaceEvent := workspaceEvents[0]

	globalID := env.mustID()
	globalEvent, err := outbox.NewEvent(
		globalID,
		nil,
		"system.test",
		"system",
		"global-1",
		map[string]string{"kind": "global"},
		env.clock.Now(),
	)
	if err != nil {
		t.Fatalf("global NewEvent() error = %v", err)
	}
	if err := env.db.WriteTx(ctx, func(tx *sql.Tx) error {
		_, err := insertOutboxTx(ctx, tx, globalEvent)
		return err
	}); err != nil {
		t.Fatalf("insert global outbox event: %v", err)
	}

	gotGlobal, err := env.outbox.GetGlobal(ctx, globalID)
	if err != nil {
		t.Fatalf("GetGlobal() error = %v", err)
	}
	if gotGlobal.ID != globalID || gotGlobal.WorkspaceID != nil || gotGlobal.Topic != "system.test" {
		t.Fatalf("GetGlobal() = %+v", gotGlobal)
	}
	if _, err := env.outbox.Get(ctx, env.principal.WorkspaceID(), globalID); !errors.Is(err, platform.ErrNotFound) {
		t.Fatalf("workspace Get() read global event: %v", err)
	}
	if _, err := env.outbox.GetGlobal(ctx, workspaceEvent.ID); !errors.Is(err, platform.ErrNotFound) {
		t.Fatalf("GetGlobal() read workspace event: %v", err)
	}
	gotWorkspace, err := env.outbox.Get(ctx, env.principal.WorkspaceID(), workspaceEvent.ID)
	if err != nil {
		t.Fatalf("workspace Get() error = %v", err)
	}
	if gotWorkspace.ID != workspaceEvent.ID || gotWorkspace.WorkspaceID == nil ||
		*gotWorkspace.WorkspaceID != env.principal.WorkspaceID() {
		t.Fatalf("workspace Get() = %+v", gotWorkspace)
	}
}
