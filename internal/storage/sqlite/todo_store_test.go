package sqlite

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/todo"
)

func TestTodoLifecycleActivitiesAndOutbox(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	base := env.clock.Now()

	dueAt := base.Add(48 * time.Hour).Add(123456789 * time.Nanosecond)
	priority := todo.PriorityP1
	note := "Initial note"
	nextAction := "Write tests"
	acceptance := "All checks pass"
	owner := env.principal.User.ID

	created, err := env.todoService.Create(ctx, env.principal, todo.CreateInput{
		Title:              "  Ship M1 core  ",
		Note:               &note,
		NextAction:         &nextAction,
		AcceptanceCriteria: &acceptance,
		Priority:           &priority,
		Due:                todo.Due{Kind: todo.DueDatetime, At: &dueAt},
		Source:             todo.Source{Type: todo.SourceManual},
		OwnerUserID:        &owner,
		TagNames:           []string{"Work", "#urgent"},
	})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if created.Revision != 1 || created.Status != todo.StatusOpen || created.Title != "Ship M1 core" {
		t.Fatalf("created Todo = %+v", created)
	}
	if created.CreatedAt.Nanosecond()%int(time.Millisecond) != 0 || created.UpdatedAt.Nanosecond()%int(time.Millisecond) != 0 {
		t.Fatalf("timestamps are not millisecond-precise: %v / %v", created.CreatedAt, created.UpdatedAt)
	}
	if created.Due.At == nil || created.Due.At.Nanosecond()%int(time.Millisecond) != 0 {
		t.Fatalf("due timestamp = %v", created.Due.At)
	}
	if len(created.Tags) != 2 {
		t.Fatalf("created tags = %+v, want 2", created.Tags)
	}
	if created.OwnerUserID == nil || *created.OwnerUserID != owner {
		t.Fatalf("owner = %v, want %v", created.OwnerUserID, owner)
	}
	if created.ClosedAt != nil {
		t.Fatalf("open Todo closed_at = %v, want nil", created.ClosedAt)
	}

	activities := env.activities(created.ID)
	if len(activities) != 1 || activities[0].Kind != todo.ActivityCreated {
		t.Fatalf("initial activities = %+v", activities)
	}
	createdEvents := env.events(created.WorkspaceID, outbox.TopicTodoCreated)
	if len(createdEvents) != 1 {
		t.Fatalf("todo.created events = %d, want 1", len(createdEvents))
	}
	if len(env.events(created.WorkspaceID, outbox.TopicTagCreated)) != 2 {
		t.Fatalf("tag.created events = %d, want 2", len(env.events(created.WorkspaceID, outbox.TopicTagCreated)))
	}
	var createdPayload outbox.TodoEventPayload
	if err := json.Unmarshal(createdEvents[0].Payload, &createdPayload); err != nil {
		t.Fatalf("decode todo.created payload: %v", err)
	}
	if createdPayload.TodoID != created.ID.String() || createdPayload.Revision != 1 || createdPayload.Status != "open" {
		t.Fatalf("todo.created payload = %+v", createdPayload)
	}
	if createdPayload.ActivityID != activities[0].ID.String() || createdPayload.ActorID != env.principal.User.ID.String() {
		t.Fatalf("todo.created payload actor/activity = %+v", createdPayload)
	}
	fetchedEvent, err := env.outbox.Get(ctx, created.WorkspaceID, createdEvents[0].ID)
	if err != nil || fetchedEvent.Topic != outbox.TopicTodoCreated || string(fetchedEvent.Payload) != string(createdEvents[0].Payload) {
		t.Fatalf("OutboxStore.Get() = %+v, err = %v", fetchedEvent, err)
	}

	env.clock.Advance(time.Second)
	newTitle := "Ship M1 core and tests"
	updated, err := env.todoService.Update(ctx, env.principal, created.ID, 1, todo.UpdateInput{
		Title: todo.Some(newTitle),
		Note:  todo.Some[*string](nil),
	})
	if err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	if updated.Revision != 2 || updated.Title != newTitle || updated.Note != nil {
		t.Fatalf("updated Todo = %+v", updated)
	}
	if !updated.UpdatedAt.After(created.UpdatedAt) {
		t.Fatalf("updated_at = %v, want after %v", updated.UpdatedAt, created.UpdatedAt)
	}
	activities = env.activities(created.ID)
	if len(activities) != 2 || activities[1].Kind != todo.ActivityUpdated {
		t.Fatalf("activities after update = %+v", activities)
	}
	updateEvents := env.events(created.WorkspaceID, outbox.TopicTodoUpdated)
	if len(updateEvents) != 1 {
		t.Fatalf("todo.updated events = %d, want 1", len(updateEvents))
	}
	var updatePayload outbox.TodoEventPayload
	if err := json.Unmarshal(updateEvents[0].Payload, &updatePayload); err != nil {
		t.Fatalf("decode todo.updated payload: %v", err)
	}
	if updatePayload.Revision != 2 || len(updatePayload.ChangedFields) != 2 {
		t.Fatalf("todo.updated payload = %+v", updatePayload)
	}

	env.clock.Advance(time.Second)
	completed, err := env.todoService.Complete(ctx, env.principal, created.ID, 2)
	if err != nil {
		t.Fatalf("Complete() error = %v", err)
	}
	if completed.Revision != 3 || completed.Status != todo.StatusDone || completed.ClosedAt == nil {
		t.Fatalf("completed Todo = %+v", completed)
	}
	if !completed.ClosedAt.Equal(platform.NormalizeTime(env.clock.Now())) {
		t.Fatalf("closed_at = %v, want %v", completed.ClosedAt, env.clock.Now())
	}
	activities = env.activities(created.ID)
	if activities[len(activities)-1].Kind != todo.ActivityCompleted {
		t.Fatalf("last activity after complete = %+v", activities[len(activities)-1])
	}
	completedEvents := env.events(created.WorkspaceID, outbox.TopicTodoCompleted)
	if len(completedEvents) != 1 {
		t.Fatalf("todo.completed events = %d, want 1", len(completedEvents))
	}
	var completedPayload outbox.TodoEventPayload
	if err := json.Unmarshal(completedEvents[0].Payload, &completedPayload); err != nil {
		t.Fatalf("decode todo.completed payload: %v", err)
	}
	if completedPayload.ClosedAtMs == nil || completedPayload.Status != "done" || completedPayload.Revision != 3 {
		t.Fatalf("todo.completed payload = %+v", completedPayload)
	}

	env.clock.Advance(time.Second)
	reopened, err := env.todoService.Reopen(ctx, env.principal, created.ID, 3)
	if err != nil {
		t.Fatalf("Reopen() error = %v", err)
	}
	if reopened.Revision != 4 || reopened.Status != todo.StatusOpen || reopened.ClosedAt != nil {
		t.Fatalf("reopened Todo = %+v", reopened)
	}
	activities = env.activities(created.ID)
	if activities[len(activities)-1].Kind != todo.ActivityReopened {
		t.Fatalf("last activity after reopen = %+v", activities[len(activities)-1])
	}
	reopenedEvents := env.events(created.WorkspaceID, outbox.TopicTodoReopened)
	if len(reopenedEvents) != 1 {
		t.Fatal("todo.reopened event was not written")
	}
	var reopenedPayload outbox.TodoEventPayload
	if err := json.Unmarshal(reopenedEvents[0].Payload, &reopenedPayload); err != nil {
		t.Fatalf("decode todo.reopened payload: %v", err)
	}
	if reopenedPayload.Revision != 4 || reopenedPayload.Status != "open" || reopenedPayload.ActorID != env.principal.User.ID.String() {
		t.Fatalf("todo.reopened payload = %+v", reopenedPayload)
	}

	env.clock.Advance(time.Second)
	withComment, err := env.todoService.AddActivity(ctx, env.principal, created.ID, 4, todo.AddActivityInput{
		Body: "  Waiting on review  ",
	})
	if err != nil {
		t.Fatalf("AddActivity() error = %v", err)
	}
	if withComment.Revision != 5 {
		t.Fatalf("revision after comment = %d, want 5", withComment.Revision)
	}
	activities = env.activities(created.ID)
	lastActivity := activities[len(activities)-1]
	if lastActivity.Kind != todo.ActivityComment || lastActivity.Body == nil || *lastActivity.Body != "Waiting on review" {
		t.Fatalf("last activity = %+v", lastActivity)
	}
	commentEvents := env.events(created.WorkspaceID, outbox.TopicTodoActivityAdded)
	if len(commentEvents) != 1 {
		t.Fatal("todo.activity-added event was not written")
	}
	var commentPayload outbox.ActivityEventPayload
	if err := json.Unmarshal(commentEvents[0].Payload, &commentPayload); err != nil {
		t.Fatalf("decode todo.activity-added payload: %v", err)
	}
	if commentPayload.ActivityID != lastActivity.ID.String() || commentPayload.Kind != "comment" || commentPayload.Revision != 5 {
		t.Fatalf("todo.activity-added payload = %+v", commentPayload)
	}

	env.clock.Advance(time.Second)
	if err := env.todoService.Delete(ctx, env.principal, created.ID, 5); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if _, err := env.todoService.Get(ctx, env.principal, created.ID); !errors.Is(err, platform.ErrNotFound) {
		t.Fatalf("Get() after delete error = %v, want ErrNotFound", err)
	}
	activities = env.activities(created.ID)
	if activities[len(activities)-1].Kind != todo.ActivityDeleted {
		t.Fatalf("last activity after delete = %+v", activities[len(activities)-1])
	}
	deletedEvents := env.events(created.WorkspaceID, outbox.TopicTodoDeleted)
	if len(deletedEvents) != 1 {
		t.Fatalf("todo.deleted events = %d, want 1", len(deletedEvents))
	}
	var deletedPayload outbox.TodoEventPayload
	if err := json.Unmarshal(deletedEvents[0].Payload, &deletedPayload); err != nil {
		t.Fatalf("decode todo.deleted payload: %v", err)
	}
	if deletedPayload.Revision != 6 {
		t.Fatalf("todo.deleted revision = %d, want 6", deletedPayload.Revision)
	}
}

func TestFutureStatusesAndAgentLifecycleAreRejected(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	for _, status := range []todo.Status{todo.Status("review"), todo.StatusDone, todo.StatusCanceled} {
		if _, err := env.todoService.Create(ctx, env.principal, todo.CreateInput{
			Title:  "Invalid initial status",
			Status: status,
		}); !errors.Is(err, platform.ErrValidation) {
			t.Fatalf("Create(status=%q) error = %v, want validation error", status, err)
		}
	}

	created, err := env.todoService.Create(ctx, env.principal, todo.CreateInput{Title: "Agent target"})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	if _, err := env.todoService.Update(ctx, env.principal, created.ID, 1, todo.UpdateInput{
		Status: todo.Some(todo.Status("review")),
	}); !errors.Is(err, platform.ErrValidation) {
		t.Fatalf("Update(review) error = %v, want validation error", err)
	}

	agentPrincipal := env.principal
	agentPrincipal.Actor = identity.Actor{Type: identity.ActorAgent, ID: "agent-1"}
	if _, err := env.todoService.Update(ctx, agentPrincipal, created.ID, 1, todo.UpdateInput{
		Status: todo.Some(todo.StatusDone),
	}); !errors.Is(err, platform.ErrForbidden) {
		t.Fatalf("agent Update(done) error = %v, want forbidden", err)
	}
	if _, err := env.todoService.Complete(ctx, agentPrincipal, created.ID, 1); !errors.Is(err, platform.ErrForbidden) {
		t.Fatalf("agent Complete() error = %v, want forbidden", err)
	}
	if _, err := env.todoService.AddActivity(ctx, agentPrincipal, created.ID, 1, todo.AddActivityInput{Body: "progress"}); !errors.Is(err, platform.ErrForbidden) {
		t.Fatalf("agent AddActivity() error = %v, want forbidden", err)
	}
	if err := env.todoService.Delete(ctx, agentPrincipal, created.ID, 1); !errors.Is(err, platform.ErrForbidden) {
		t.Fatalf("agent Delete() error = %v, want forbidden", err)
	}
	if _, err := env.todoService.AddActivity(ctx, env.principal, created.ID, 1, todo.AddActivityInput{Kind: todo.ActivityKind("agent_progress"), Body: "future"}); !errors.Is(err, platform.ErrValidation) {
		t.Fatalf("future activity kind error = %v, want validation error", err)
	}
	if _, err := env.todoService.AddActivity(ctx, env.principal, created.ID, 1, todo.AddActivityInput{Body: "   "}); !errors.Is(err, platform.ErrValidation) {
		t.Fatalf("empty activity body error = %v, want validation error", err)
	}

	completed, err := env.todoService.Complete(ctx, env.principal, created.ID, 1)
	if err != nil {
		t.Fatalf("Complete() error = %v", err)
	}
	if completed.Revision != 2 || completed.Status != todo.StatusDone {
		t.Fatalf("completed Todo = %+v", completed)
	}
	for _, status := range []todo.Status{todo.StatusCanceled, todo.StatusDone} {
		if _, err := env.todoService.Update(ctx, agentPrincipal, created.ID, 2, todo.UpdateInput{
			Status: todo.Some(status),
		}); !errors.Is(err, platform.ErrForbidden) {
			t.Fatalf("agent closed-state Update(%q) error = %v, want forbidden", status, err)
		}
	}
	if _, err := env.todoService.Reopen(ctx, agentPrincipal, created.ID, 2); !errors.Is(err, platform.ErrForbidden) {
		t.Fatalf("agent Reopen() error = %v, want forbidden", err)
	}

	stillDone, err := env.todoService.Get(ctx, env.principal, created.ID)
	if err != nil {
		t.Fatalf("Get(done) error = %v", err)
	}
	if stillDone.Revision != 2 || stillDone.Status != todo.StatusDone {
		t.Fatalf("denied closed-state mutations changed Todo: %+v", stillDone)
	}
	if len(env.activities(created.ID)) != 2 {
		t.Fatalf("activities after denied closed-state mutations = %d, want 2", len(env.activities(created.ID)))
	}
	if len(env.events(env.principal.WorkspaceID(), outbox.TopicTodoUpdated)) != 0 {
		t.Fatal("denied closed-state mutations emitted todo.updated")
	}

	canceled, err := env.todoService.Update(ctx, env.principal, created.ID, 2, todo.UpdateInput{
		Status: todo.Some(todo.StatusCanceled),
	})
	if err != nil {
		t.Fatalf("user closed-state Update() error = %v", err)
	}
	if canceled.Revision != 3 || canceled.Status != todo.StatusCanceled {
		t.Fatalf("canceled Todo = %+v", canceled)
	}
	if _, err := env.todoService.Update(ctx, agentPrincipal, created.ID, 3, todo.UpdateInput{
		Status: todo.Some(todo.StatusDone),
	}); !errors.Is(err, platform.ErrForbidden) {
		t.Fatalf("agent canceled->done error = %v, want forbidden", err)
	}

	mcpPrincipal := env.principal
	mcpPrincipal.Actor = identity.Actor{Type: identity.ActorMCPClient, ID: "mcp-client-1"}
	mcpTarget, err := env.todoService.Create(ctx, env.principal, todo.CreateInput{Title: "MCP lifecycle target"})
	if err != nil {
		t.Fatalf("create MCP lifecycle target: %v", err)
	}
	mcpDone, err := env.todoService.Complete(ctx, mcpPrincipal, mcpTarget.ID, 1)
	if err != nil || mcpDone.Status != todo.StatusDone || mcpDone.Revision != 2 {
		t.Fatalf("MCP client Complete() = %+v, err = %v", mcpDone, err)
	}
	mcpReopened, err := env.todoService.Reopen(ctx, mcpPrincipal, mcpTarget.ID, 2)
	if err != nil || mcpReopened.Status != todo.StatusOpen || mcpReopened.Revision != 3 {
		t.Fatalf("MCP client Reopen() = %+v, err = %v", mcpReopened, err)
	}
	if err := env.todoService.Delete(ctx, mcpPrincipal, mcpTarget.ID, 3); !errors.Is(err, platform.ErrForbidden) {
		t.Fatalf("MCP client Delete() error = %v, want forbidden", err)
	}
}

func TestTodoCreationSourceIsImmutable(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	originalSourceID := "conversation-42"
	created, err := env.todoService.Create(ctx, env.principal, todo.CreateInput{
		Title:  "Immutable source",
		Source: todo.Source{Type: todo.SourceConversation, ID: &originalSourceID},
	})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if created.Source.Type != todo.SourceConversation || created.Source.ID == nil || *created.Source.ID != originalSourceID {
		t.Fatalf("created source = %+v", created.Source)
	}

	newSourceID := "import-7"
	if _, err := env.todoService.Update(ctx, env.principal, created.ID, 1, todo.UpdateInput{
		Source: todo.Some(todo.Source{Type: todo.SourceImport, ID: &newSourceID}),
	}); !errors.Is(err, platform.ErrValidation) {
		t.Fatalf("Update(Source) error = %v, want validation error", err)
	}
	afterRejected, err := env.todoService.Get(ctx, env.principal, created.ID)
	if err != nil {
		t.Fatalf("Get() after rejected source patch error = %v", err)
	}
	if afterRejected.Revision != 1 || afterRejected.Source.Type != todo.SourceConversation ||
		afterRejected.Source.ID == nil || *afterRejected.Source.ID != originalSourceID {
		t.Fatalf("rejected PATCH changed source: %+v", afterRejected)
	}
	if len(env.activities(created.ID)) != 1 || len(env.events(created.WorkspaceID, outbox.TopicTodoUpdated)) != 0 {
		t.Fatal("rejected source PATCH changed activity or outbox state")
	}

	env.clock.Advance(time.Second)
	now := platform.NormalizeTime(env.clock.Now())
	direct := afterRejected
	direct.Title = "Direct update"
	direct.Revision = 2
	direct.UpdatedAt = now
	direct.Source = todo.Source{Type: todo.SourceImport, ID: &newSourceID}
	activityID := env.mustID()
	eventID := env.mustID()
	workspaceID := env.principal.WorkspaceID()
	event, err := outbox.NewEvent(
		eventID,
		&workspaceID,
		outbox.TopicTodoUpdated,
		outbox.AggregateTodo,
		created.ID.String(),
		outbox.TodoEventPayload{
			WorkspaceID: workspaceID.String(),
			TodoID:      created.ID.String(),
			Revision:    2,
			Status:      string(todo.StatusOpen),
			ActorType:   string(env.principal.Actor.Type),
			ActorID:     env.principal.Actor.ID,
			ActivityID:  activityID.String(),
		},
		now,
	)
	if err != nil {
		t.Fatalf("NewEvent() error = %v", err)
	}
	saved, err := env.todos.Save(ctx, todo.SaveParams{
		WorkspaceID:      workspaceID,
		ExpectedRevision: 1,
		Todo:             direct,
		Activity: todo.Activity{
			ID:          activityID,
			WorkspaceID: workspaceID,
			TodoID:      created.ID,
			Kind:        todo.ActivityUpdated,
			Actor:       env.principal.Actor,
			CreatedAt:   now,
		},
		Event: event,
		Now:   now,
	})
	if err != nil {
		t.Fatalf("direct Save() error = %v", err)
	}
	if saved.Source.Type != todo.SourceConversation || saved.Source.ID == nil || *saved.Source.ID != originalSourceID {
		t.Fatalf("direct Save() changed immutable source: %+v", saved.Source)
	}
	reloaded, err := env.todoService.Get(ctx, env.principal, created.ID)
	if err != nil {
		t.Fatalf("Get() after direct Save error = %v", err)
	}
	if reloaded.Source.Type != todo.SourceConversation || reloaded.Source.ID == nil || *reloaded.Source.ID != originalSourceID {
		t.Fatalf("stored source changed: %+v", reloaded.Source)
	}
}

func TestUpdateCanCompleteButCannotReopenClosedStatus(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	created, err := env.todoService.Create(ctx, env.principal, todo.CreateInput{Title: "Patch completion"})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	completed, err := env.todoService.Update(ctx, env.principal, created.ID, 1, todo.UpdateInput{
		Status: todo.Some(todo.StatusDone),
	})
	if err != nil {
		t.Fatalf("Update(done) error = %v", err)
	}
	if completed.Revision != 2 || completed.Status != todo.StatusDone || completed.ClosedAt == nil {
		t.Fatalf("completed via patch = %+v", completed)
	}
	if len(env.events(env.principal.WorkspaceID(), outbox.TopicTodoCompleted)) != 1 {
		t.Fatal("PATCH completion did not emit todo.completed")
	}
	if _, err := env.todoService.Update(ctx, env.principal, created.ID, 2, todo.UpdateInput{
		Status: todo.Some(todo.StatusOpen),
	}); !errors.Is(err, platform.ErrInvalidTransition) {
		t.Fatalf("Update(open closed Todo) error = %v, want ErrInvalidTransition", err)
	}
	reopened, err := env.todoService.Reopen(ctx, env.principal, created.ID, 2)
	if err != nil || reopened.Status != todo.StatusOpen || reopened.ClosedAt != nil {
		t.Fatalf("Reopen() = %+v, err = %v", reopened, err)
	}
}

func TestRevisionConflictAndConcurrentUpdates(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	created, err := env.todoService.Create(ctx, env.principal, todo.CreateInput{Title: "Versioned"})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	if _, err := env.todoService.Update(ctx, env.principal, created.ID, 1, todo.UpdateInput{
		Title: todo.Some("First update"),
	}); err != nil {
		t.Fatalf("first Update() error = %v", err)
	}
	_, err = env.todoService.Update(ctx, env.principal, created.ID, 1, todo.UpdateInput{
		Title: todo.Some("Stale update"),
	})
	var conflict *platform.RevisionConflictError
	if !errors.As(err, &conflict) || conflict.Expected != 1 || conflict.Actual != 2 {
		t.Fatalf("stale Update() error = %v, want revision conflict 1 -> 2", err)
	}

	created2, err := env.todoService.Create(ctx, env.principal, todo.CreateInput{Title: "Concurrent"})
	if err != nil {
		t.Fatalf("Create(concurrent) error = %v", err)
	}

	start := make(chan struct{})
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for _, title := range []string{"A", "B"} {
		wg.Add(1)
		go func(title string) {
			defer wg.Done()
			<-start
			_, err := env.todoService.Update(ctx, env.principal, created2.ID, 1, todo.UpdateInput{
				Title: todo.Some(title),
			})
			results <- err
		}(title)
	}
	close(start)
	wg.Wait()
	close(results)

	successes, conflicts := 0, 0
	for err := range results {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, platform.ErrRevisionConflict):
			conflicts++
		default:
			t.Fatalf("unexpected concurrent update error: %v", err)
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("concurrent results successes=%d conflicts=%d, want 1/1", successes, conflicts)
	}
	final, err := env.todoService.Get(ctx, env.principal, created2.ID)
	if err != nil {
		t.Fatalf("Get(concurrent) error = %v", err)
	}
	if final.Revision != 2 {
		t.Fatalf("final revision = %d, want 2", final.Revision)
	}
	if len(env.activities(created2.ID)) != 2 {
		t.Fatalf("activities after concurrency = %d, want 2", len(env.activities(created2.ID)))
	}
	if len(env.events(env.principal.WorkspaceID(), outbox.TopicTodoUpdated)) != 2 {
		t.Fatalf("todo.updated events should include one update per Todo: %d", len(env.events(env.principal.WorkspaceID(), outbox.TopicTodoUpdated)))
	}
}

func TestSaveRollsBackWhenOutboxInsertFails(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	created, err := env.todoService.Create(ctx, env.principal, todo.CreateInput{Title: "Reliable"})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	existingEvents := env.events(env.principal.WorkspaceID(), outbox.TopicTodoCreated)
	if len(existingEvents) != 1 {
		t.Fatalf("todo.created events = %d, want 1", len(existingEvents))
	}

	env.clock.Advance(2 * time.Second)
	now := platform.NormalizeTime(env.clock.Now())
	updated := created
	updated.Title = "Should roll back"
	updated.Revision = 2
	updated.UpdatedAt = now

	activityID := env.mustID()
	activity := todo.Activity{
		ID:          activityID,
		WorkspaceID: created.WorkspaceID,
		TodoID:      created.ID,
		Kind:        todo.ActivityUpdated,
		Actor:       env.principal.Actor,
		CreatedAt:   now,
	}
	workspaceID := created.WorkspaceID
	duplicateEvent, err := outbox.NewEvent(
		existingEvents[0].ID,
		&workspaceID,
		outbox.TopicTodoUpdated,
		outbox.AggregateTodo,
		created.ID.String(),
		outbox.TodoEventPayload{
			WorkspaceID: created.WorkspaceID.String(),
			TodoID:      created.ID.String(),
			Revision:    2,
			Status:      string(todo.StatusOpen),
			ActorType:   string(env.principal.Actor.Type),
			ActorID:     env.principal.Actor.ID,
			ActivityID:  activityID.String(),
		},
		now,
	)
	if err != nil {
		t.Fatalf("NewEvent() error = %v", err)
	}

	_, err = env.todos.Save(ctx, todo.SaveParams{
		WorkspaceID:      created.WorkspaceID,
		ExpectedRevision: 1,
		Todo:             updated,
		Activity:         activity,
		Event:            duplicateEvent,
		Now:              now,
	})
	if err == nil {
		t.Fatal("Save() unexpectedly succeeded with duplicate outbox event ID")
	}

	after, err := env.todoService.Get(ctx, env.principal, created.ID)
	if err != nil {
		t.Fatalf("Get() after rollback error = %v", err)
	}
	if after.Title != "Reliable" || after.Revision != 1 {
		t.Fatalf("Todo changed after rollback: %+v", after)
	}
	if len(env.activities(created.ID)) != 1 {
		t.Fatalf("activities after rollback = %d, want 1", len(env.activities(created.ID)))
	}
	if len(env.events(env.principal.WorkspaceID(), outbox.TopicTodoUpdated)) != 0 {
		t.Fatal("outbox update event survived failed transaction")
	}
}

func TestQuickCreateTagsAtomicallyAndRejectsEmptyTitle(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	created, err := env.todoService.QuickCreate(ctx, env.principal, "  写周报  #工作 #Urgent #urgent  ")
	if err != nil {
		t.Fatalf("QuickCreate() error = %v", err)
	}
	if created.Title != "写周报" {
		t.Fatalf("title = %q, want 写周报", created.Title)
	}
	if len(created.Tags) != 2 {
		t.Fatalf("tags = %+v, want 2", created.Tags)
	}
	tagNames := map[string]bool{}
	for _, tag := range created.Tags {
		tagNames[tag.Name] = true
	}
	if !tagNames["工作"] || !tagNames["Urgent"] {
		t.Fatalf("tag names = %#v", tagNames)
	}
	if len(env.events(created.WorkspaceID, outbox.TopicTagCreated)) != 2 {
		t.Fatalf("tag.created events = %d, want 2", len(env.events(created.WorkspaceID, outbox.TopicTagCreated)))
	}

	beforeOutbox := len(env.events(created.WorkspaceID, ""))
	if _, err := env.todoService.QuickCreate(ctx, env.principal, "#one #two"); !errors.Is(err, platform.ErrValidation) {
		t.Fatalf("QuickCreate(empty title) error = %v, want validation error", err)
	}
	afterOutbox := len(env.events(created.WorkspaceID, ""))
	if afterOutbox != beforeOutbox {
		t.Fatalf("outbox count changed after rejected quick create: %d -> %d", beforeOutbox, afterOutbox)
	}
	tags, err := env.tagService.List(ctx, env.principal)
	if err != nil {
		t.Fatalf("List tags error = %v", err)
	}
	if len(tags) != 2 {
		t.Fatalf("tags after rejected quick create = %d, want 2", len(tags))
	}

	second, err := env.todoService.QuickCreate(ctx, env.principal, "Follow up #工作")
	if err != nil {
		t.Fatalf("second QuickCreate() error = %v", err)
	}
	if len(second.Tags) != 1 || second.Tags[0].Name != "工作" {
		t.Fatalf("second tags = %+v", second.Tags)
	}
	if len(env.events(created.WorkspaceID, outbox.TopicTagCreated)) != 2 {
		t.Fatal("existing tag emitted a duplicate tag.created event")
	}

	now := platform.NormalizeTime(env.clock.Now())
	badTodo := todo.Todo{
		ID:          created.ID,
		WorkspaceID: env.principal.WorkspaceID(),
		Title:       "Duplicate ID",
		Status:      todo.StatusOpen,
		Due:         todo.Due{Kind: todo.DueNone},
		Source:      todo.Source{Type: todo.SourceManual},
		CreatedBy:   env.principal.Actor,
		Revision:    1,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	newTagID := env.mustID()
	activityID := env.mustID()
	eventID := env.mustID()
	tagEventID := env.mustID()
	workspaceID := env.principal.WorkspaceID()
	tagEvent, err := outbox.NewEvent(
		tagEventID,
		&workspaceID,
		outbox.TopicTagCreated,
		outbox.AggregateTag,
		newTagID.String(),
		outbox.TagEventPayload{
			WorkspaceID:   workspaceID.String(),
			TagID:         newTagID.String(),
			Name:          "Rollback",
			NormalizedKey: "rollback",
			ActorType:     string(env.principal.Actor.Type),
			ActorID:       env.principal.Actor.ID,
		},
		now,
	)
	if err != nil {
		t.Fatalf("tag NewEvent() error = %v", err)
	}
	todoEvent, err := outbox.NewEvent(
		eventID,
		&workspaceID,
		outbox.TopicTodoCreated,
		outbox.AggregateTodo,
		badTodo.ID.String(),
		outbox.TodoEventPayload{
			WorkspaceID: workspaceID.String(),
			TodoID:      badTodo.ID.String(),
			Revision:    1,
			Status:      "open",
			ActorType:   string(env.principal.Actor.Type),
			ActorID:     env.principal.Actor.ID,
			ActivityID:  activityID.String(),
		},
		now,
	)
	if err != nil {
		t.Fatalf("Todo NewEvent() error = %v", err)
	}
	_, err = env.todos.Create(ctx, todo.CreateParams{
		WorkspaceID: workspaceID,
		Todo:        badTodo,
		TagSpecs: []todo.TagSpec{{
			Name:          "Rollback",
			NormalizedKey: "rollback",
			ID:            newTagID,
			CreatedEvent:  &tagEvent,
		}},
		Activity: todo.Activity{
			ID:          activityID,
			WorkspaceID: workspaceID,
			TodoID:      badTodo.ID,
			Kind:        todo.ActivityCreated,
			Actor:       env.principal.Actor,
			CreatedAt:   now,
		},
		Event:            todoEvent,
		Now:              now,
		AllowTagCreation: true,
	})
	if err == nil {
		t.Fatal("Create() with duplicate Todo ID unexpectedly succeeded")
	}
	tags, err = env.tagService.List(ctx, env.principal)
	if err != nil {
		t.Fatalf("List tags after rollback error = %v", err)
	}
	if len(tags) != 2 {
		t.Fatalf("rollback left extra tags: %+v", tags)
	}
	if len(env.events(workspaceID, outbox.TopicTagCreated)) != 2 {
		t.Fatal("rollback left extra tag.created outbox event")
	}
}

func TestCrossWorkspaceIsolationReturnsNotFound(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	other := env.newOtherPrincipal("other")

	created, err := env.todoService.Create(ctx, env.principal, todo.CreateInput{
		Title:    "Private workspace Todo",
		TagNames: []string{"Private"},
	})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	ownTags, err := env.tagService.List(ctx, env.principal)
	if err != nil || len(ownTags) != 1 {
		t.Fatalf("own tags = %+v, err = %v", ownTags, err)
	}
	otherTag, err := env.tagService.Ensure(ctx, other, []string{"OtherTag"})
	if err != nil || len(otherTag) != 1 {
		t.Fatalf("other Ensure() = %+v, err = %v", otherTag, err)
	}

	badOwner := other.User.ID
	if _, err := env.todoService.Create(ctx, env.principal, todo.CreateInput{
		Title:       "Invalid owner",
		OwnerUserID: &badOwner,
		TagNames:    []string{"NeverCreated"},
	}); !errors.Is(err, platform.ErrValidation) {
		t.Fatalf("Create(with foreign owner) error = %v, want validation error", err)
	}
	if _, exists := env.tagsByKey()["nevercreated"]; exists {
		t.Fatal("failed Create left a tag behind")
	}
	if _, err := env.todoService.Update(ctx, env.principal, created.ID, 1, todo.UpdateInput{
		OwnerUserID: todo.Some(&badOwner),
	}); !errors.Is(err, platform.ErrValidation) {
		t.Fatalf("Update(with foreign owner) error = %v, want validation error", err)
	}

	createdEvents := env.events(env.principal.WorkspaceID(), outbox.TopicTodoCreated)
	if len(createdEvents) != 1 {
		t.Fatalf("todo.created events = %d, want 1", len(createdEvents))
	}
	if _, err := env.outbox.Get(ctx, other.WorkspaceID(), createdEvents[0].ID); !errors.Is(err, platform.ErrNotFound) {
		t.Fatalf("cross-workspace OutboxStore.Get() error = %v, want ErrNotFound", err)
	}
	if _, err := env.outbox.Get(ctx, env.principal.WorkspaceID(), createdEvents[0].ID); err != nil {
		t.Fatalf("same-workspace OutboxStore.Get() error = %v", err)
	}

	if _, err := env.todoService.Get(ctx, other, created.ID); !errors.Is(err, platform.ErrNotFound) {
		t.Fatalf("cross-workspace Get error = %v, want ErrNotFound", err)
	}
	if _, err := env.todoService.Update(ctx, other, created.ID, 1, todo.UpdateInput{Title: todo.Some("hijack")}); !errors.Is(err, platform.ErrNotFound) {
		t.Fatalf("cross-workspace Update error = %v, want ErrNotFound", err)
	}
	if _, err := env.todoService.Complete(ctx, other, created.ID, 1); !errors.Is(err, platform.ErrNotFound) {
		t.Fatalf("cross-workspace Complete error = %v, want ErrNotFound", err)
	}
	if err := env.todoService.Delete(ctx, other, created.ID, 1); !errors.Is(err, platform.ErrNotFound) {
		t.Fatalf("cross-workspace Delete error = %v, want ErrNotFound", err)
	}
	if _, err := env.tagService.Rename(ctx, other, ownTags[0].ID, ownTags[0].Revision, "Hijacked"); !errors.Is(err, platform.ErrNotFound) {
		t.Fatalf("cross-workspace tag Rename error = %v, want ErrNotFound", err)
	}
	if err := env.tagService.Delete(ctx, other, ownTags[0].ID, ownTags[0].Revision); !errors.Is(err, platform.ErrNotFound) {
		t.Fatalf("cross-workspace tag Delete error = %v, want ErrNotFound", err)
	}
	if _, err := env.tagService.ListForTodo(ctx, other, created.ID); !errors.Is(err, platform.ErrNotFound) {
		t.Fatalf("cross-workspace ListForTodo error = %v, want ErrNotFound", err)
	}

	otherPage, err := env.todoService.List(ctx, other, todo.ListInput{})
	if err != nil {
		t.Fatalf("other List() error = %v", err)
	}
	if len(otherPage.Items) != 0 {
		t.Fatalf("other workspace sees Todos: %+v", otherPage.Items)
	}
	otherTags, err := env.tagService.List(ctx, other)
	if err != nil || len(otherTags) != 1 || otherTags[0].ID != otherTag[0].ID {
		t.Fatalf("other tags = %+v, err = %v", otherTags, err)
	}

	if _, err := env.todoService.ReplaceTags(ctx, env.principal, created.ID, 1, []platform.ID{otherTag[0].ID}); !errors.Is(err, platform.ErrNotFound) {
		t.Fatalf("cross-workspace tag association error = %v, want ErrNotFound", err)
	}
	unchanged, err := env.todoService.Get(ctx, env.principal, created.ID)
	if err != nil || unchanged.Revision != 1 {
		t.Fatalf("Todo changed after rejected cross-workspace association: %+v, err = %v", unchanged, err)
	}

	otherTodo, err := env.todoService.Create(ctx, other, todo.CreateInput{Title: "Other Todo"})
	if err != nil {
		t.Fatalf("other Create() error = %v", err)
	}
	page, err := env.todoService.List(ctx, env.principal, todo.ListInput{})
	if err != nil {
		t.Fatalf("default List() error = %v", err)
	}
	if len(page.Items) != 1 || page.Items[0].ID != created.ID || page.Items[0].ID == otherTodo.ID {
		t.Fatalf("default workspace List() = %+v", page.Items)
	}

	if err := env.todoService.Delete(ctx, env.principal, created.ID, 1); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	var tombstoneCount int
	if err := env.db.Reader().QueryRowContext(
		ctx,
		`SELECT count(*) FROM todos WHERE workspace_id = ? AND id = ? AND deleted_at_ms IS NOT NULL`,
		env.principal.WorkspaceID().String(),
		created.ID.String(),
	).Scan(&tombstoneCount); err != nil {
		t.Fatalf("check soft-deleted row: %v", err)
	}
	if tombstoneCount != 1 {
		t.Fatalf("soft-deleted row count = %d, want 1", tombstoneCount)
	}
}

func TestTodoPersistsAcrossDatabaseReopen(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	created, err := env.todoService.Create(ctx, env.principal, todo.CreateInput{
		Title:    "Persistent M1 Todo",
		Note:     stringPtr("Persist this note"),
		TagNames: []string{"Persistence", "核心"},
	})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if _, err := env.todoService.Update(ctx, env.principal, created.ID, 1, todo.UpdateInput{
		Title: todo.Some("Persistent M1 Todo Updated"),
	}); err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	env.db.Close()

	reopened := openTestEnv(t, env.path)
	if reopened.principal.Workspace.ID != env.principal.Workspace.ID || reopened.principal.User.ID != env.principal.User.ID {
		t.Fatalf("bootstrap principal changed after reopen: %+v", reopened.principal)
	}
	got, err := reopened.todoService.Get(ctx, reopened.principal, created.ID)
	if err != nil {
		t.Fatalf("Get() after reopen error = %v", err)
	}
	if got.Revision != 2 || got.Title != "Persistent M1 Todo Updated" || got.Note == nil || *got.Note != "Persist this note" {
		t.Fatalf("reloaded Todo = %+v", got)
	}
	if len(got.Tags) != 2 {
		t.Fatalf("reloaded tags = %+v", got.Tags)
	}
	if len(reopened.activities(created.ID)) != 2 {
		t.Fatalf("reloaded activities = %d, want 2", len(reopened.activities(created.ID)))
	}
	page, err := reopened.todoService.List(ctx, reopened.principal, todo.ListInput{})
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("List() after reopen = %+v, err = %v", page, err)
	}
	searchPage, err := reopened.todoService.List(ctx, reopened.principal, todo.ListInput{Query: "persistent", Limit: 10})
	if err != nil || len(searchPage.Items) != 1 || searchPage.Items[0].ID != created.ID {
		t.Fatalf("FTS search after reopen = %+v, err = %v", searchPage, err)
	}
}

func stringPtr(value string) *string { return &value }
