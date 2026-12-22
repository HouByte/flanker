package eventstream

import (
	"crypto/rand"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/platform"
)

func testIDSequence(t *testing.T, count int) []platform.ID {
	t.Helper()
	fixed := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	ids := platform.NewULIDGeneratorWith(func() time.Time { return fixed }, rand.Reader)
	result := make([]platform.ID, 0, count)
	for i := 0; i < count; i++ {
		id, err := ids.NewID()
		if err != nil {
			t.Fatalf("generate test ID: %v", err)
		}
		result = append(result, id)
	}
	return result
}

func testTodoEvent(t *testing.T, id, workspaceID, todoID platform.ID, topic string, revision platform.Revision, at time.Time) outbox.Event {
	t.Helper()
	event, err := outbox.NewEvent(
		id, &workspaceID, topic, outbox.AggregateTodo, todoID.String(),
		outbox.TodoEventPayload{
			WorkspaceID: workspaceID.String(), TodoID: todoID.String(),
			Revision: revision, Status: "open", ActorType: "user", ActorID: "user-1",
		},
		at,
	)
	if err != nil {
		t.Fatalf("NewEvent(): %v", err)
	}
	event.Sequence = 1
	return event
}

func TestMergerCoalescesTodoEventsWithinWindow(t *testing.T) {
	ids := testIDSequence(t, 10)
	workspaceID := ids[0]
	todoID := ids[1]
	base := time.Date(2026, 12, 22, 1, 0, 0, 0, time.UTC)
	merger := NewMerger(40 * time.Millisecond)

	updated := testTodoEvent(t, ids[2], workspaceID, todoID, outbox.TopicTodoUpdated, 2, base)
	tagged := testTodoEvent(t, ids[3], workspaceID, todoID, outbox.TopicTodoTagsReplaced, 3, base.Add(10*time.Millisecond))
	reminder, err := outbox.NewEvent(
		ids[4], &workspaceID, outbox.TopicReminderDue, outbox.AggregateReminder, ids[5].String(),
		outbox.ReminderDuePayload{
			WorkspaceID: workspaceID.String(), ReminderID: ids[5].String(), TodoID: todoID.String(),
			RemindAtMs: platform.UnixMillis(base), FiredAtMs: platform.UnixMillis(base.Add(20 * time.Millisecond)),
			TodoRevision: 3,
		},
		base.Add(20*time.Millisecond),
	)
	if err != nil {
		t.Fatalf("NewEvent(reminder): %v", err)
	}

	for _, event := range []outbox.Event{updated, tagged, reminder, updated} {
		now := base
		switch event.ID {
		case tagged.ID:
			now = base.Add(10 * time.Millisecond)
		case reminder.ID:
			now = base.Add(20 * time.Millisecond)
		}
		if err := merger.Add(event, now); err != nil {
			t.Fatalf("Add() error = %v", err)
		}
	}
	if merger.Len() != 1 || !merger.Has(updated.ID) || !merger.Has(reminder.ID) {
		t.Fatalf("pending merger state len=%d", merger.Len())
	}
	if batches := merger.Flush(base.Add(39*time.Millisecond), false); len(batches) != 0 {
		t.Fatalf("Flush before window returned %d batches", len(batches))
	}
	deadline, ok := merger.NextDeadline()
	if !ok || !deadline.Equal(base.Add(40*time.Millisecond)) {
		t.Fatalf("NextDeadline() = %v/%v, want %v", deadline, ok, base.Add(40*time.Millisecond))
	}

	batches := merger.Flush(base.Add(40*time.Millisecond), false)
	if len(batches) != 1 {
		t.Fatalf("Flush at window returned %d batches, want 1", len(batches))
	}
	batch := batches[0]
	if batch.WorkspaceID != workspaceID.String() || batch.AggregateType != "todo" || batch.TodoID != todoID.String() {
		t.Fatalf("batch key = %+v", batch)
	}
	if batch.Revision != 3 {
		t.Fatalf("batch revision = %d, want highest 3", batch.Revision)
	}
	wantTopics := []string{"reminder-due", "todo.tags-replaced", "todo.updated"}
	if len(batch.Topics) != len(wantTopics) {
		t.Fatalf("batch topics = %v, want %v", batch.Topics, wantTopics)
	}
	for i := range wantTopics {
		if batch.Topics[i] != wantTopics[i] {
			t.Fatalf("batch topics = %v, want %v", batch.Topics, wantTopics)
		}
	}
	if len(batch.ReminderDue) != 1 || batch.ReminderDue[0].ReminderID != ids[5].String() ||
		batch.ReminderDue[0].TodoID != todoID.String() {
		t.Fatalf("reminder notices = %+v", batch.ReminderDue)
	}
	if len(batch.EventIDs) != 3 {
		t.Fatalf("batch event IDs = %v, want 3 unique IDs", batch.EventIDs)
	}
	if merger.Has(updated.ID) || merger.Len() != 0 {
		t.Fatal("merger retained flushed events")
	}
}

func TestMergerSeparatesAggregatesAndPreservesTagMergeAndReminderNotices(t *testing.T) {
	ids := testIDSequence(t, 12)
	workspaceID := ids[0]
	todoA, todoB := ids[1], ids[2]
	targetTag := ids[3]
	base := time.Date(2026, 12, 22, 2, 0, 0, 0, time.UTC)
	merger := NewMerger(20 * time.Millisecond)

	merged, err := outbox.NewEvent(
		ids[4], &workspaceID, outbox.TopicTagMerged, outbox.AggregateTag, targetTag.String(),
		outbox.TagMergePayload{
			WorkspaceID: workspaceID.String(), TargetTagID: targetTag.String(),
			SourceTagIDs:    []string{ids[5].String()},
			AffectedTodoIDs: []string{todoB.String(), todoA.String()},
			ActorType:       "user", ActorID: "user-1",
		},
		base,
	)
	if err != nil {
		t.Fatalf("NewEvent(tag merged): %v", err)
	}
	reminder, err := outbox.NewEvent(
		ids[6], &workspaceID, outbox.TopicReminderDue, outbox.AggregateReminder, ids[7].String(),
		outbox.ReminderDuePayload{
			WorkspaceID: workspaceID.String(), ReminderID: ids[7].String(), TodoID: todoB.String(),
			RemindAtMs: platform.UnixMillis(base), FiredAtMs: platform.UnixMillis(base), TodoRevision: 5,
		},
		base,
	)
	if err != nil {
		t.Fatalf("NewEvent(reminder): %v", err)
	}
	otherTodo := testTodoEvent(t, ids[8], workspaceID, todoA, outbox.TopicTodoUpdated, 4, base)

	if err := merger.Add(merged, base); err != nil {
		t.Fatalf("Add(tag): %v", err)
	}
	if err := merger.Add(reminder, base); err != nil {
		t.Fatalf("Add(reminder): %v", err)
	}
	if err := merger.Add(otherTodo, base); err != nil {
		t.Fatalf("Add(todo): %v", err)
	}
	batches := merger.Flush(base.Add(20*time.Millisecond), false)
	if len(batches) != 3 {
		t.Fatalf("Flush returned %d batches, want separate tag, reminder, and Todo batches", len(batches))
	}
	var tagBatch, reminderBatch, todoBatch Batch
	for _, batch := range batches {
		switch {
		case batch.AggregateType == "tag":
			tagBatch = batch
		case batch.TodoID == todoB.String():
			reminderBatch = batch
		case batch.TodoID == todoA.String():
			todoBatch = batch
		}
	}
	if tagBatch.AggregateID != targetTag.String() || len(tagBatch.AffectedTodoIDs) != 2 ||
		tagBatch.AffectedTodoIDs[0] != todoA.String() || tagBatch.AffectedTodoIDs[1] != todoB.String() {
		t.Fatalf("tag batch = %+v", tagBatch)
	}
	if reminderBatch.TodoID != todoB.String() || reminderBatch.Revision != 5 || len(reminderBatch.ReminderDue) != 1 ||
		reminderBatch.ReminderDue[0].TodoID != todoB.String() {
		t.Fatalf("reminder batch = %+v", reminderBatch)
	}
	if todoBatch.TodoID != todoA.String() || todoBatch.Revision != 4 {
		t.Fatalf("todo batch = %+v", todoBatch)
	}
}

func TestMergerZeroWindowFlushesImmediatelyAndForceDrains(t *testing.T) {
	ids := testIDSequence(t, 5)
	workspaceID := ids[0]
	todoID := ids[1]
	base := time.Date(2026, 12, 22, 3, 0, 0, 0, time.UTC)
	event, err := outbox.NewEvent(
		ids[2], &workspaceID, outbox.TopicTodoUpdated, outbox.AggregateTodo, todoID.String(),
		outbox.TodoEventPayload{WorkspaceID: workspaceID.String(), TodoID: todoID.String(), Revision: 2},
		base,
	)
	if err != nil {
		t.Fatalf("NewEvent(): %v", err)
	}
	merger := NewMerger(0)
	if err := merger.Add(event, base); err != nil {
		t.Fatalf("Add(): %v", err)
	}
	if batches := merger.Flush(base, false); len(batches) != 1 {
		t.Fatalf("zero-window Flush returned %d batches", len(batches))
	}
	if err := merger.Add(event, base); err != nil {
		t.Fatalf("Add(after flush): %v", err)
	}
	if batches := merger.Flush(base, true); len(batches) != 1 {
		t.Fatalf("forced Flush returned %d batches", len(batches))
	}
}

func TestMergerIncludesTagRenameAndDeleteAffectedTodos(t *testing.T) {
	ids := testIDSequence(t, 8)
	workspaceID := ids[0]
	todoA, todoB := ids[1], ids[2]
	renamedTag, deletedTag := ids[3], ids[4]
	base := time.Date(2026, 12, 22, 2, 30, 0, 0, time.UTC)
	merger := NewMerger(10 * time.Millisecond)

	renamed, err := outbox.NewEvent(
		ids[5], &workspaceID, outbox.TopicTagRenamed, outbox.AggregateTag, renamedTag.String(),
		outbox.TagEventPayload{
			WorkspaceID: workspaceID.String(), TagID: renamedTag.String(),
			Name: "Renamed", NormalizedKey: "renamed",
			ActorType: "user", ActorID: "user-1",
			AffectedTodoIDs: []string{todoA.String()},
		},
		base,
	)
	if err != nil {
		t.Fatalf("NewEvent(tag renamed): %v", err)
	}
	deleted, err := outbox.NewEvent(
		ids[6], &workspaceID, outbox.TopicTagDeleted, outbox.AggregateTag, deletedTag.String(),
		outbox.TagEventPayload{
			WorkspaceID: workspaceID.String(), TagID: deletedTag.String(),
			Name: "Deleted", NormalizedKey: "deleted",
			ActorType: "user", ActorID: "user-1",
			AffectedTodoIDs: []string{todoB.String(), todoA.String()},
		},
		base,
	)
	if err != nil {
		t.Fatalf("NewEvent(tag deleted): %v", err)
	}
	if err := merger.Add(renamed, base); err != nil {
		t.Fatalf("Add(renamed): %v", err)
	}
	if err := merger.Add(deleted, base); err != nil {
		t.Fatalf("Add(deleted): %v", err)
	}
	batches := merger.Flush(base.Add(10*time.Millisecond), false)
	if len(batches) != 2 {
		t.Fatalf("tag affected-ID batches = %d, want 2", len(batches))
	}
	byTag := map[string]Batch{}
	for _, batch := range batches {
		byTag[batch.AggregateID] = batch
	}
	renameBatch := byTag[renamedTag.String()]
	if len(renameBatch.AffectedTodoIDs) != 1 || renameBatch.AffectedTodoIDs[0] != todoA.String() {
		t.Fatalf("rename batch affected Todos = %v, want [%s]", renameBatch.AffectedTodoIDs, todoA)
	}
	deleteBatch := byTag[deletedTag.String()]
	if len(deleteBatch.AffectedTodoIDs) != 2 ||
		deleteBatch.AffectedTodoIDs[0] != todoA.String() || deleteBatch.AffectedTodoIDs[1] != todoB.String() {
		t.Fatalf("delete batch affected Todos = %v, want sorted [%s %s]", deleteBatch.AffectedTodoIDs, todoA, todoB)
	}
}
