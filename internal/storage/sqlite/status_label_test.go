package sqlite

import (
	"context"
	"errors"
	"testing"

	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/todo"
)

func TestCustomStatusLabelsDriveTodoDisplayAndLifecycle(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	waiting, err := env.statusLabelService.Create(ctx, env.principal, "等外部确认", todo.StatusWaiting)
	if err != nil {
		t.Fatalf("Create(waiting) error = %v", err)
	}
	item, err := env.todoService.Create(ctx, env.principal, todo.CreateInput{
		Title:         "Confirm certificate",
		StatusLabelID: &waiting.ID,
	})
	if err != nil {
		t.Fatalf("Create(Todo) error = %v", err)
	}
	if item.Status != todo.StatusWaiting || item.StatusLabel == nil || item.StatusLabel.Name != "等外部确认" {
		t.Fatalf("created Todo status = %+v", item)
	}

	renamed, err := env.statusLabelService.Rename(ctx, env.principal, waiting.ID, waiting.Revision, "等管理员确认")
	if err != nil {
		t.Fatalf("Rename() error = %v", err)
	}
	loaded, err := env.todoService.Get(ctx, env.principal, item.ID)
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if loaded.StatusLabel == nil || loaded.StatusLabel.Name != renamed.Name {
		t.Fatalf("Todo did not see renamed label: %+v", loaded.StatusLabel)
	}
	if err := env.statusLabelService.Archive(ctx, env.principal, renamed.ID, renamed.Revision); !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("Archive(in-use) error = %v, want conflict", err)
	}

	done, err := env.statusLabelService.Create(ctx, env.principal, "已交付", todo.StatusDone)
	if err != nil {
		t.Fatalf("Create(done) error = %v", err)
	}
	updated, err := env.todoService.Update(ctx, env.principal, item.ID, loaded.Revision, todo.UpdateInput{
		StatusLabelID: todo.Some(&done.ID),
	})
	if err != nil {
		t.Fatalf("Update(done label) error = %v", err)
	}
	if updated.Status != todo.StatusDone || updated.StatusLabel == nil || updated.StatusLabel.Name != "已交付" || updated.ClosedAt == nil {
		t.Fatalf("done custom status = %+v", updated)
	}
	reopened, err := env.todoService.Reopen(ctx, env.principal, updated.ID, updated.Revision)
	if err != nil {
		t.Fatalf("Reopen() error = %v", err)
	}
	if reopened.Status != todo.StatusOpen || reopened.StatusLabelID != nil || reopened.StatusLabel != nil {
		t.Fatalf("reopened custom status = %+v", reopened)
	}

	unused, err := env.statusLabelService.Create(ctx, env.principal, "联调中", todo.StatusDoing)
	if err != nil {
		t.Fatalf("Create(unused) error = %v", err)
	}
	if err := env.statusLabelService.Archive(ctx, env.principal, unused.ID, unused.Revision); err != nil {
		t.Fatalf("Archive(unused) error = %v", err)
	}
	if len(env.events(env.principal.WorkspaceID(), outbox.TopicTodoStatusLabelCreated)) != 3 {
		t.Fatal("custom status creation did not emit three events")
	}
	if len(env.events(env.principal.WorkspaceID(), outbox.TopicTodoStatusLabelArchived)) != 1 {
		t.Fatal("custom status archive did not emit an event")
	}
}

func TestCustomStatusLabelValidation(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	if _, err := env.statusLabelService.Create(ctx, env.principal, "待验收", todo.Status("review")); !errors.Is(err, platform.ErrValidation) {
		t.Fatalf("review bucket error = %v, want validation", err)
	}
	if _, err := env.statusLabelService.Create(ctx, env.principal, "等待", todo.StatusWaiting); !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("built-in duplicate error = %v, want conflict", err)
	}
	if _, err := env.statusLabelService.Create(ctx, env.principal, "评审中", todo.StatusDoing); err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if _, err := env.statusLabelService.Create(ctx, env.principal, "评审中", todo.StatusWaiting); !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("custom duplicate error = %v, want conflict", err)
	}
}
