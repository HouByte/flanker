package sqlite

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/gateway"
	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/todo"
)

func TestTodoListActivitiesReturnsNewestFirstWithinWorkspace(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	created, err := env.todoService.Create(ctx, env.principal, todo.CreateInput{Title: "Activity history"})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	env.clock.Advance(time.Second)
	updated, err := env.todoService.Update(ctx, env.principal, created.ID, created.Revision, todo.UpdateInput{
		Status: todo.Some(todo.StatusDoing),
	})
	if err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	env.clock.Advance(time.Second)
	commented, err := env.todoService.AddActivity(ctx, env.principal, updated.ID, updated.Revision, todo.AddActivityInput{Body: "Waiting on review"})
	if err != nil {
		t.Fatalf("AddActivity() error = %v", err)
	}
	if commented.Revision != 3 {
		t.Fatalf("comment revision = %d, want 3", commented.Revision)
	}

	items, err := env.todoService.ListActivities(ctx, env.principal, created.ID, 2)
	if err != nil {
		t.Fatalf("ListActivities(limit 2) error = %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("ListActivities(limit 2) returned %d items, want 2", len(items))
	}
	if items[0].Kind != todo.ActivityComment || items[0].Body == nil || *items[0].Body != "Waiting on review" {
		t.Fatalf("newest activity = %+v, want comment", items[0])
	}
	if items[1].Kind != todo.ActivityStatusChanged {
		t.Fatalf("second activity kind = %q, want %q", items[1].Kind, todo.ActivityStatusChanged)
	}

	all, err := env.todoService.ListActivities(ctx, env.principal, created.ID, 0)
	if err != nil {
		t.Fatalf("ListActivities(default limit) error = %v", err)
	}
	if len(all) != 3 {
		t.Fatalf("ListActivities(default limit) returned %d items, want 3", len(all))
	}
	if all[2].Kind != todo.ActivityCreated {
		t.Fatalf("oldest activity kind = %q, want %q", all[2].Kind, todo.ActivityCreated)
	}

	if _, err := env.todoService.ListActivities(ctx, env.principal, created.ID, todo.MaxActivityListLimit+1); !errors.Is(err, platform.ErrValidation) {
		t.Fatalf("ListActivities(over limit) error = %v, want validation", err)
	}
	if _, err := env.todoService.ListActivities(ctx, env.principal, created.ID, -1); !errors.Is(err, platform.ErrValidation) {
		t.Fatalf("ListActivities(negative limit) error = %v, want validation", err)
	}

	other := env.newOtherPrincipal("activity-other")
	if _, err := env.todoService.ListActivities(ctx, other, created.ID, 10); !errors.Is(err, platform.ErrNotFound) {
		t.Fatalf("cross-workspace ListActivities() error = %v, want not found", err)
	}
	otherTodo, err := env.todoService.Create(ctx, other, todo.CreateInput{Title: "Private activity"})
	if err != nil {
		t.Fatalf("create other workspace Todo: %v", err)
	}
	if _, err := env.todoService.ListActivities(ctx, env.principal, otherTodo.ID, 10); !errors.Is(err, platform.ErrNotFound) {
		t.Fatalf("foreign Todo activity list error = %v, want not found", err)
	}
}

func TestTodoListActivitiesCapabilityIsScopedAndStable(t *testing.T) {
	h := newM2Harness(t)
	workspaceID := h.principal.WorkspaceID().String()
	created := createTodoViaGateway(t, h, "Review timeline", "activity-create-key")

	commentResponse := invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID:      "req_activity_comment",
		WorkspaceID:    workspaceID,
		Capability:     todo.CapabilityTodoAddActivity,
		IdempotencyKey: "activity-comment-key",
		Input: inputJSON(t, map[string]any{
			"todo_id":           created.ID,
			"expected_revision": created.Revision,
			"body":              "Please verify the API shape",
		}),
	})
	commented := decodeSuccess[todo.TodoDTO](t, commentResponse)
	if commented.Revision != 2 {
		t.Fatalf("comment revision = %d, want 2", commented.Revision)
	}

	listResponse := invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID:   "req_activity_list",
		WorkspaceID: workspaceID,
		Capability:  todo.CapabilityTodoListActivities,
		Input: inputJSON(t, map[string]any{
			"todo_id": created.ID,
			"limit":   10,
		}),
	})
	page := decodeSuccess[todo.TodoActivityListDTO](t, listResponse)
	if len(page.Items) != 2 {
		t.Fatalf("activity count = %d, want 2", len(page.Items))
	}
	comment := page.Items[0]
	if comment.WorkspaceID != workspaceID || comment.TodoID != created.ID || comment.Kind != string(todo.ActivityComment) {
		t.Fatalf("activity identity = %+v", comment)
	}
	if comment.ActorType != "user" || comment.ActorID != h.principal.User.ID.String() {
		t.Fatalf("activity actor = %s/%s, want user/%s", comment.ActorType, comment.ActorID, h.principal.User.ID)
	}
	if comment.Body == nil || *comment.Body != "Please verify the API shape" {
		t.Fatalf("activity body = %v", comment.Body)
	}
	if string(comment.Data) != "null" {
		t.Fatalf("activity data = %s, want null", string(comment.Data))
	}
	if comment.CreatedAtMs <= 0 {
		t.Fatalf("activity created_at_ms = %d, want positive", comment.CreatedAtMs)
	}
	if page.Items[1].Kind != string(todo.ActivityCreated) {
		t.Fatalf("second activity kind = %q, want %q", page.Items[1].Kind, todo.ActivityCreated)
	}

	limitOne := decodeSuccess[todo.TodoActivityListDTO](t, invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID:   "req_activity_limit_one",
		WorkspaceID: workspaceID,
		Capability:  todo.CapabilityTodoListActivities,
		Input:       inputJSON(t, map[string]any{"todo_id": created.ID, "limit": 1}),
	}))
	if len(limitOne.Items) != 1 || limitOne.Items[0].ID != comment.ID {
		t.Fatalf("limited activity list = %+v, want newest comment only", limitOne.Items)
	}

	invalidLimit := invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID:   "req_activity_invalid_limit",
		WorkspaceID: workspaceID,
		Capability:  todo.CapabilityTodoListActivities,
		Input:       inputJSON(t, map[string]any{"todo_id": created.ID, "limit": todo.MaxActivityListLimit + 1}),
	})
	mustGatewayError(t, invalidLimit, gateway.CodeValidationFailed)

	other := h.newOtherPrincipal("activity-other")
	crossWorkspace := invokeM2(t, h.gateway, other, gateway.Request{
		RequestID:   "req_activity_cross_workspace",
		WorkspaceID: other.WorkspaceID().String(),
		Capability:  todo.CapabilityTodoListActivities,
		Input:       inputJSON(t, map[string]any{"todo_id": created.ID, "limit": 10}),
	})
	mustGatewayError(t, crossWorkspace, gateway.CodeNotFound)
	var leaked map[string]any
	if err := json.Unmarshal(crossWorkspace.Data, &leaked); err == nil && len(leaked) > 0 {
		t.Fatalf("cross-workspace activity response leaked data: %v", leaked)
	}
}
