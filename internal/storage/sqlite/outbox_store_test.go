package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/identity"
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

func TestOutboxSequenceLookupIsWorkspaceScoped(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	if _, err := env.todoService.Create(ctx, env.principal, todo.CreateInput{Title: "Sequence event"}); err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	events := env.events(env.principal.WorkspaceID(), outbox.TopicTodoCreated)
	if len(events) != 1 {
		t.Fatalf("todo.created events = %d, want 1", len(events))
	}
	latest, err := env.outbox.LatestSequence(ctx, env.principal.WorkspaceID())
	if err != nil {
		t.Fatalf("LatestSequence() error = %v", err)
	}
	if latest != events[0].Sequence {
		t.Fatalf("LatestSequence() = %d, want %d", latest, events[0].Sequence)
	}
	exists, err := env.outbox.SequenceExists(ctx, env.principal.WorkspaceID(), events[0].Sequence)
	if err != nil || !exists {
		t.Fatalf("SequenceExists() = %v, %v, want true", exists, err)
	}
	otherWorkspace, err := platform.NewULIDGenerator().NewID()
	if err != nil {
		t.Fatalf("generate workspace ID: %v", err)
	}
	latest, err = env.outbox.LatestSequence(ctx, otherWorkspace)
	if err != nil || latest != 0 {
		t.Fatalf("other LatestSequence() = %d, %v, want 0", latest, err)
	}
	exists, err = env.outbox.SequenceExists(ctx, otherWorkspace, events[0].Sequence)
	if err != nil || exists {
		t.Fatalf("other SequenceExists() = %v, %v, want false", exists, err)
	}
}

func TestOutboxSequencesAreMonotonicPerWorkspace(t *testing.T) {
	env := newTestEnv(t)
	other := env.newOtherPrincipal("sequence-b")
	ctx := context.Background()

	firstA, err := env.todoService.Create(ctx, env.principal, todo.CreateInput{Title: "A first"})
	if err != nil {
		t.Fatalf("create A first: %v", err)
	}
	firstB, err := env.todoService.Create(ctx, other, todo.CreateInput{Title: "B first"})
	if err != nil {
		t.Fatalf("create B first: %v", err)
	}
	if _, err := env.todoService.Update(ctx, env.principal, firstA.ID, 1, todo.UpdateInput{Title: todo.Some("A updated")}); err != nil {
		t.Fatalf("update A: %v", err)
	}
	if _, err := env.todoService.Update(ctx, other, firstB.ID, 1, todo.UpdateInput{Title: todo.Some("B updated")}); err != nil {
		t.Fatalf("update B: %v", err)
	}

	eventsA := env.events(env.principal.WorkspaceID(), "")
	eventsB := env.events(other.WorkspaceID(), "")
	if len(eventsA) != 2 || len(eventsB) != 2 {
		t.Fatalf("event counts = A:%d B:%d, want 2 each", len(eventsA), len(eventsB))
	}
	for i, event := range eventsA {
		if event.Sequence != int64(i+1) {
			t.Fatalf("workspace A sequence[%d] = %d, want %d", i, event.Sequence, i+1)
		}
	}
	for i, event := range eventsB {
		if event.Sequence != int64(i+1) {
			t.Fatalf("workspace B sequence[%d] = %d, want %d", i, event.Sequence, i+1)
		}
	}
	latestA, err := env.outbox.LatestSequence(ctx, env.principal.WorkspaceID())
	if err != nil || latestA != 2 {
		t.Fatalf("workspace A latest = %d, %v, want 2", latestA, err)
	}
	latestB, err := env.outbox.LatestSequence(ctx, other.WorkspaceID())
	if err != nil || latestB != 2 {
		t.Fatalf("workspace B latest = %d, %v, want 2", latestB, err)
	}
}

func TestWorkspaceOutboxSequenceMigrationBackfillsLegacyRows(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "outbox-sequence-upgrade.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer db.Close()
	migrations, err := loadMigrations()
	if err != nil {
		t.Fatalf("loadMigrations() error = %v", err)
	}
	if len(migrations) < 5 {
		t.Fatalf("embedded migrations = %d, want at least 5", len(migrations))
	}
	if err := migrateSet(ctx, db, migrations[:4], time.Now); err != nil {
		t.Fatalf("migrate pre-sequence schema: %v", err)
	}
	clock := newTestClock()
	ids := platform.NewULIDGeneratorWith(clock.Now, nil)
	principal, err := identity.NewBootstrapper(NewIdentityStore(db), ids, clock).Run(ctx)
	if err != nil {
		t.Fatalf("bootstrap default workspace: %v", err)
	}
	workspaceA := principal.WorkspaceID()
	workspaceB, err := ids.NewID()
	if err != nil {
		t.Fatalf("generate workspace B: %v", err)
	}
	nowMs := platform.UnixMillis(clock.Now())
	if err := db.WriteTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO workspaces (id, name, slug, status, default_timezone, settings, revision, created_at_ms, updated_at_ms)
			 VALUES (?, ?, ?, ?, ?, NULL, 1, ?, ?)`,
			workspaceB.String(), "Workspace B", "workspace-b", "active", "UTC", nowMs, nowMs,
		); err != nil {
			return err
		}
		return nil
	}); err != nil {
		t.Fatalf("insert workspace B: %v", err)
	}

	idsByKey := map[string]platform.ID{}
	for _, key := range []string{"a1", "b1", "g1", "a2", "b2", "g2"} {
		id, err := ids.NewID()
		if err != nil {
			t.Fatalf("generate event ID %s: %v", key, err)
		}
		idsByKey[key] = id
	}
	legacyRows := []struct {
		key         string
		workspaceID *platform.ID
	}{
		{key: "a1", workspaceID: &workspaceA},
		{key: "b1", workspaceID: &workspaceB},
		{key: "g1"},
		{key: "a2", workspaceID: &workspaceA},
		{key: "b2", workspaceID: &workspaceB},
		{key: "g2"},
	}
	rowIDs := make(map[string]int64, len(legacyRows))
	if err := db.WriteTx(ctx, func(tx *sql.Tx) error {
		for _, row := range legacyRows {
			var workspace any
			if row.workspaceID != nil {
				workspace = row.workspaceID.String()
			}
			result, err := tx.ExecContext(ctx,
				`INSERT INTO outbox_events
				 (id, workspace_id, topic, aggregate_type, aggregate_id, payload, event_version,
				  status, attempts, occurred_at_ms, available_at_ms, published_at_ms, created_at_ms, updated_at_ms)
				 VALUES (?, ?, ?, ?, ?, ?, 1, 'pending', 0, ?, ?, NULL, ?, ?)`,
				idsByKey[row.key].String(), workspace, outbox.TopicTodoCreated, outbox.AggregateTodo,
				idsByKey[row.key].String(), `{"legacy":true}`, nowMs, nowMs, nowMs, nowMs,
			)
			if err != nil {
				return err
			}
			rowIDs[row.key], err = result.LastInsertId()
			if err != nil {
				return err
			}
		}
		for _, consumer := range []struct {
			workspace  platform.ID
			consumerID string
			rowID      int64
		}{
			{workspace: workspaceA, consumerID: "legacy-a", rowID: rowIDs["a2"]},
			{workspace: workspaceB, consumerID: "legacy-b", rowID: rowIDs["b1"]},
		} {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO ui_event_consumers (workspace_id, consumer_id, last_sequence, updated_at_ms)
				 VALUES (?, ?, ?, ?)`,
				consumer.workspace.String(), consumer.consumerID, consumer.rowID, nowMs,
			); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("insert legacy events: %v", err)
	}

	if err := Migrate(ctx, db); err != nil {
		t.Fatalf("Migrate() upgrade error = %v", err)
	}
	wantSequences := map[string]int64{"a1": 1, "b1": 1, "g1": 1, "a2": 2, "b2": 2, "g2": 2}
	for key, want := range wantSequences {
		var got int64
		if err := db.Reader().QueryRowContext(ctx,
			`SELECT sequence FROM outbox_events WHERE id = ?`, idsByKey[key].String(),
		).Scan(&got); err != nil {
			t.Fatalf("read backfilled sequence %s: %v", key, err)
		}
		if got != want {
			t.Fatalf("backfilled sequence %s = %d, want %d", key, got, want)
		}
	}
	for _, want := range []struct {
		workspace  platform.ID
		consumerID string
		sequence   int64
	}{
		{workspace: workspaceA, consumerID: "legacy-a", sequence: 2},
		{workspace: workspaceB, consumerID: "legacy-b", sequence: 1},
	} {
		var got int64
		if err := db.Reader().QueryRowContext(ctx,
			`SELECT last_sequence FROM ui_event_consumers WHERE workspace_id = ? AND consumer_id = ?`,
			want.workspace.String(), want.consumerID,
		).Scan(&got); err != nil {
			t.Fatalf("read remapped consumer %s: %v", want.consumerID, err)
		}
		if got != want.sequence {
			t.Fatalf("remapped consumer %s sequence = %d, want %d", want.consumerID, got, want.sequence)
		}
	}

	insertPostMigration := func(workspaceID platform.ID) int64 {
		t.Helper()
		eventID, err := ids.NewID()
		if err != nil {
			t.Fatalf("generate post-migration event ID: %v", err)
		}
		aggregateID, err := ids.NewID()
		if err != nil {
			t.Fatalf("generate post-migration aggregate ID: %v", err)
		}
		event, err := outbox.NewEvent(
			eventID, &workspaceID, outbox.TopicTodoUpdated, outbox.AggregateTodo,
			aggregateID.String(), outbox.TodoEventPayload{WorkspaceID: workspaceID.String(), TodoID: aggregateID.String(), Revision: 2},
			clock.Now(),
		)
		if err != nil {
			t.Fatalf("NewEvent post-migration: %v", err)
		}
		var inserted outbox.Event
		if err := db.WriteTx(ctx, func(tx *sql.Tx) error {
			var err error
			inserted, err = insertOutboxTx(ctx, tx, event)
			return err
		}); err != nil {
			t.Fatalf("insert post-migration event: %v", err)
		}
		return inserted.Sequence
	}
	if seq := insertPostMigration(workspaceA); seq != 3 {
		t.Fatalf("post-migration workspace A sequence = %d, want 3", seq)
	}
	if seq := insertPostMigration(workspaceB); seq != 3 {
		t.Fatalf("post-migration workspace B sequence = %d, want 3", seq)
	}
}

func TestOutboxSequenceQueriesUseWorkspaceIndexWithoutTempBTree(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	workspaceID := env.principal.WorkspaceID().String()
	cases := []struct {
		name  string
		query string
		args  []any
	}{
		{
			name:  "list after",
			query: `EXPLAIN QUERY PLAN SELECT ` + outboxColumns + ` FROM outbox_events WHERE workspace_id = ? AND sequence > ? ORDER BY sequence LIMIT ?`,
			args:  []any{workspaceID, 0, 100},
		},
		{
			name:  "latest",
			query: `EXPLAIN QUERY PLAN SELECT MAX(sequence) FROM outbox_events WHERE workspace_id = ?`,
			args:  []any{workspaceID},
		},
		{
			name:  "exists",
			query: `EXPLAIN QUERY PLAN SELECT count(*) FROM outbox_events WHERE workspace_id = ? AND sequence = ?`,
			args:  []any{workspaceID, 1},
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
		if !strings.Contains(plan, "ux_outbox_workspace_sequence") {
			t.Fatalf("%s plan = %q, want workspace sequence index", testCase.name, plan)
		}
		if strings.Contains(strings.ToUpper(plan), "TEMP B-TREE") {
			t.Fatalf("%s plan = %q, must not use TEMP B-TREE", testCase.name, plan)
		}
	}
}
