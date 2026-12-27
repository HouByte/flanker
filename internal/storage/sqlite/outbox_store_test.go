package sqlite

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/todo"
)

func TestOutboxStoreGetAndList(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	if _, err := env.todoService.Create(ctx, env.principal, todo.CreateInput{Title: "Outbox event"}); err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	events := env.events(outbox.TopicTodoCreated)
	if len(events) != 1 {
		t.Fatalf("todo.created events = %d, want 1", len(events))
	}
	event := events[0]

	systemID := env.mustID()
	systemEvent, err := outbox.NewEvent(
		systemID,
		"system.test",
		"system",
		"system-1",
		map[string]string{"kind": "system"},
		env.clock.Now(),
	)
	if err != nil {
		t.Fatalf("NewEvent() error = %v", err)
	}
	if err := env.db.WriteTx(ctx, func(tx *sql.Tx) error {
		_, err := insertOutboxTx(ctx, tx, systemEvent)
		return err
	}); err != nil {
		t.Fatalf("insert system outbox event: %v", err)
	}

	gotEvent, err := env.outbox.Get(ctx, event.ID)
	if err != nil {
		t.Fatalf("Get(todo event) error = %v", err)
	}
	if gotEvent.ID != event.ID || gotEvent.Topic != outbox.TopicTodoCreated {
		t.Fatalf("Get(todo event) = %+v", gotEvent)
	}
	gotSystem, err := env.outbox.Get(ctx, systemID)
	if err != nil {
		t.Fatalf("Get(system event) error = %v", err)
	}
	if gotSystem.ID != systemID || gotSystem.Topic != "system.test" {
		t.Fatalf("Get(system event) = %+v", gotSystem)
	}
}

func TestOutboxSequenceLookup(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	if _, err := env.todoService.Create(ctx, env.principal, todo.CreateInput{Title: "Sequence event"}); err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	events := env.events(outbox.TopicTodoCreated)
	if len(events) != 1 {
		t.Fatalf("todo.created events = %d, want 1", len(events))
	}
	latest, err := env.outbox.LatestSequence(ctx)
	if err != nil {
		t.Fatalf("LatestSequence() error = %v", err)
	}
	if latest != events[0].Sequence {
		t.Fatalf("LatestSequence() = %d, want %d", latest, events[0].Sequence)
	}
	exists, err := env.outbox.SequenceExists(ctx, events[0].Sequence)
	if err != nil || !exists {
		t.Fatalf("SequenceExists() = %v, %v, want true", exists, err)
	}
	exists, err = env.outbox.SequenceExists(ctx, 999999)
	if err != nil || exists {
		t.Fatalf("SequenceExists(999999) = %v, %v, want false", exists, err)
	}
}

func TestOutboxSequencesAreMonotonicGlobally(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	first, err := env.todoService.Create(ctx, env.principal, todo.CreateInput{Title: "First"})
	if err != nil {
		t.Fatalf("create first Todo: %v", err)
	}
	second, err := env.todoService.Create(ctx, env.principal, todo.CreateInput{Title: "Second"})
	if err != nil {
		t.Fatalf("create second Todo: %v", err)
	}
	if _, err := env.todoService.Update(ctx, env.principal, first.ID, 1, todo.UpdateInput{Title: todo.Some("First updated")}); err != nil {
		t.Fatalf("update first Todo: %v", err)
	}
	if _, err := env.todoService.Update(ctx, env.principal, second.ID, 1, todo.UpdateInput{Title: todo.Some("Second updated")}); err != nil {
		t.Fatalf("update second Todo: %v", err)
	}

	events := env.events("")
	if len(events) != 4 {
		t.Fatalf("outbox events = %d, want 4", len(events))
	}
	for index, event := range events {
		if event.Sequence != int64(index+1) {
			t.Fatalf("sequence[%d] = %d, want %d", index, event.Sequence, index+1)
		}
	}
	latest, err := env.outbox.LatestSequence(ctx)
	if err != nil || latest != 4 {
		t.Fatalf("latest sequence = %d, %v, want 4", latest, err)
	}
}

func TestOutboxSequenceQueriesUseGlobalIndexWithoutTempBTree(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	cases := []struct {
		name  string
		query string
		args  []any
	}{
		{
			name:  "list after",
			query: `EXPLAIN QUERY PLAN SELECT ` + outboxColumns + ` FROM outbox_events WHERE sequence > ? ORDER BY sequence LIMIT ?`,
			args:  []any{0, 100},
		},
		{
			name:  "latest",
			query: `EXPLAIN QUERY PLAN SELECT MAX(sequence) FROM outbox_events`,
		},
		{
			name:  "exists",
			query: `EXPLAIN QUERY PLAN SELECT count(*) FROM outbox_events WHERE sequence = ?`,
			args:  []any{1},
		},
	}
	for _, testCase := range cases {
		rows, err := env.db.Reader().QueryContext(ctx, testCase.query, testCase.args...)
		if err != nil {
			t.Fatalf("%s explain query: %v", testCase.name, err)
		}
		var details []string
		for rows.Next() {
			var id, parent, notUsed int
			var detail string
			if err := rows.Scan(&id, &parent, &notUsed, &detail); err != nil {
				_ = rows.Close()
				t.Fatalf("%s scan plan: %v", testCase.name, err)
			}
			details = append(details, detail)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			t.Fatalf("%s iterate plan: %v", testCase.name, err)
		}
		_ = rows.Close()
		plan := strings.Join(details, " | ")
		if !strings.Contains(plan, "ux_outbox_sequence") {
			t.Fatalf("%s plan = %q, want global sequence index", testCase.name, plan)
		}
		if strings.Contains(strings.ToUpper(plan), "TEMP B-TREE") {
			t.Fatalf("%s plan = %q, must not use TEMP B-TREE", testCase.name, plan)
		}
	}
}
