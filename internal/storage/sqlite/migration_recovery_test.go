package sqlite

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/platform"
)

func TestMigrationFromEmptyReachesLatestSchema(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "empty.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer db.Close()

	latest, err := LatestMigrationVersion()
	if err != nil {
		t.Fatalf("LatestMigrationVersion() error = %v", err)
	}
	if err := Migrate(ctx, db); err != nil {
		t.Fatalf("Migrate() error = %v", err)
	}
	if err := Migrate(ctx, db); err != nil {
		t.Fatalf("second Migrate() error = %v", err)
	}
	version, err := DatabaseSchemaVersion(ctx, db)
	if err != nil {
		t.Fatalf("DatabaseSchemaVersion() error = %v", err)
	}
	if version != latest {
		t.Fatalf("schema version = %d, want %d", version, latest)
	}
	if err := ValidateRequiredSchema(ctx, db, version); err != nil {
		t.Fatalf("ValidateRequiredSchema() error = %v", err)
	}
	if err := CheckIntegrity(ctx, db); err != nil {
		t.Fatalf("CheckIntegrity() error = %v", err)
	}
	assertMigrationVersions(t, ctx, db, latest)
}

func TestMigrationFromPreviousVersionPreservesDataAndBackfillsSequence(t *testing.T) {
	ctx := context.Background()
	migrations, err := loadMigrations()
	if err != nil {
		t.Fatalf("loadMigrations() error = %v", err)
	}
	if len(migrations) < 5 {
		t.Fatalf("embedded migrations = %d, want at least 5", len(migrations))
	}
	db, err := Open(ctx, filepath.Join(t.TempDir(), "previous.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer db.Close()
	if err := migrateSet(ctx, db, migrations[:4], time.Now); err != nil {
		t.Fatalf("migrateSet(previous) error = %v", err)
	}

	now := platform.UnixMillis(time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC))
	workspaceID, err := platform.NewULIDGenerator().NewID()
	if err != nil {
		t.Fatalf("generate workspace ID: %v", err)
	}
	userID, err := platform.NewULIDGenerator().NewID()
	if err != nil {
		t.Fatalf("generate user ID: %v", err)
	}
	todoID, err := platform.NewULIDGenerator().NewID()
	if err != nil {
		t.Fatalf("generate Todo ID: %v", err)
	}
	tagID, err := platform.NewULIDGenerator().NewID()
	if err != nil {
		t.Fatalf("generate tag ID: %v", err)
	}
	eventID, err := platform.NewULIDGenerator().NewID()
	if err != nil {
		t.Fatalf("generate event ID: %v", err)
	}
	if err := db.WriteTx(ctx, func(tx *sql.Tx) error {
		statements := []struct {
			query string
			args  []any
		}{
			{`INSERT INTO workspaces (id, name, slug, status, default_timezone, settings, revision, created_at_ms, updated_at_ms)
			  VALUES (?, 'Default', 'default', 'active', 'UTC', NULL, 1, ?, ?)`, []any{workspaceID.String(), now, now}},
			{`INSERT INTO users (id, display_name, primary_email, email_key, timezone, locale, status, revision, created_at_ms, updated_at_ms, deleted_at_ms)
			  VALUES (?, 'Local User', NULL, NULL, NULL, 'zh-CN', 'active', 1, ?, ?, NULL)`, []any{userID.String(), now, now}},
			{`INSERT INTO workspace_members (workspace_id, user_id, role, status, joined_at_ms, updated_at_ms)
			  VALUES (?, ?, 'owner', 'active', ?, ?)`, []any{workspaceID.String(), userID.String(), now, now}},
			{`INSERT INTO todos (id, workspace_id, owner_user_id, title, note, next_action, acceptance_criteria, status,
			   status_reason, priority, due_kind, due_day, due_at_ms, remind_at_ms, source_type, source_id,
			   created_by_type, created_by_id, revision, created_at_ms, updated_at_ms, closed_at_ms, deleted_at_ms)
			  VALUES (?, ?, NULL, 'Données conservées', NULL, NULL, NULL, 'open', NULL, 'P1', 'none', NULL, NULL, NULL,
			   'manual', NULL, 'user', ?, 1, ?, ?, NULL, NULL)`, []any{todoID.String(), workspaceID.String(), userID.String(), now, now}},
			{`INSERT INTO tags (id, workspace_id, name, normalized_key, revision, created_at_ms, updated_at_ms)
			  VALUES (?, ?, 'Migration', 'migration', 1, ?, ?)`, []any{tagID.String(), workspaceID.String(), now, now}},
			{`INSERT INTO todo_tags (workspace_id, todo_id, tag_id, created_at_ms) VALUES (?, ?, ?, ?)`,
				[]any{workspaceID.String(), todoID.String(), tagID.String(), now}},
			{`INSERT INTO outbox_events (id, workspace_id, topic, aggregate_type, aggregate_id, payload, event_version,
			   status, attempts, occurred_at_ms, available_at_ms, published_at_ms, created_at_ms, updated_at_ms)
			  VALUES (?, ?, 'todo.created', 'todo', ?, '{"workspace_id":"test"}', 1, 'pending', 0, ?, ?, NULL, ?, ?)`,
				[]any{eventID.String(), workspaceID.String(), todoID.String(), now, now, now, now}},
		}
		for _, statement := range statements {
			if _, err := tx.ExecContext(ctx, statement.query, statement.args...); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("seed previous schema: %v", err)
	}

	if err := Migrate(ctx, db); err != nil {
		t.Fatalf("Migrate(previous -> latest) error = %v", err)
	}
	var title, tagName string
	var todoCount, tagCount, eventCount, sequence int
	if err := db.Reader().QueryRowContext(ctx, `SELECT title FROM todos WHERE id = ?`, todoID.String()).Scan(&title); err != nil {
		t.Fatalf("read preserved Todo: %v", err)
	}
	if err := db.Reader().QueryRowContext(ctx, `SELECT name FROM tags WHERE id = ?`, tagID.String()).Scan(&tagName); err != nil {
		t.Fatalf("read preserved tag: %v", err)
	}
	if err := db.Reader().QueryRowContext(ctx, `SELECT count(*) FROM todo_tags`).Scan(&todoCount); err != nil {
		t.Fatalf("count preserved associations: %v", err)
	}
	if err := db.Reader().QueryRowContext(ctx, `SELECT count(*) FROM tags`).Scan(&tagCount); err != nil {
		t.Fatalf("count tags: %v", err)
	}
	if err := db.Reader().QueryRowContext(ctx, `SELECT count(*) FROM outbox_events`).Scan(&eventCount); err != nil {
		t.Fatalf("count outbox events: %v", err)
	}
	if err := db.Reader().QueryRowContext(ctx, `SELECT sequence FROM outbox_events WHERE id = ?`, eventID.String()).Scan(&sequence); err != nil {
		t.Fatalf("read backfilled sequence: %v", err)
	}
	if title != "Données conservées" || tagName != "Migration" || todoCount != 1 || tagCount != 1 || eventCount != 1 || sequence != 1 {
		t.Fatalf("previous data after migration: title=%q tag=%q todoTags=%d tags=%d events=%d sequence=%d", title, tagName, todoCount, tagCount, eventCount, sequence)
	}
	latest := migrations[len(migrations)-1].Version
	assertMigrationVersions(t, ctx, db, latest)
	if err := ValidateRequiredSchema(ctx, db, latest); err != nil {
		t.Fatalf("ValidateRequiredSchema() after upgrade error = %v", err)
	}
	if err := CheckIntegrity(ctx, db); err != nil {
		t.Fatalf("CheckIntegrity() after upgrade error = %v", err)
	}
}

func TestFailedMigrationPreservesPreviouslyCommittedData(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "failed-upgrade.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer db.Close()
	first := migration{
		Version:  1,
		Name:     "base",
		Checksum: "base-checksum",
		SQL: `CREATE TABLE schema_migrations (
			version INTEGER PRIMARY KEY, name TEXT NOT NULL, checksum TEXT NOT NULL, applied_at_ms INTEGER NOT NULL
		);
		CREATE TABLE retained_data (id TEXT PRIMARY KEY, value TEXT NOT NULL);`,
	}
	if err := migrateSet(ctx, db, []migration{first}, time.Now); err != nil {
		t.Fatalf("initial migrateSet() error = %v", err)
	}
	if err := db.WriteTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO retained_data (id, value) VALUES ('one', 'preserved')`)
		return err
	}); err != nil {
		t.Fatalf("insert retained data: %v", err)
	}
	broken := migration{
		Version:  2,
		Name:     "broken",
		Checksum: "broken-checksum",
		SQL:      `CREATE TABLE rolled_back (id TEXT PRIMARY KEY); INSERT INTO missing_table (id) VALUES ('x');`,
	}
	if err := migrateSet(ctx, db, []migration{first, broken}, time.Now); err == nil {
		t.Fatal("migrateSet() succeeded for a broken migration")
	}
	var value string
	if err := db.Reader().QueryRowContext(ctx, `SELECT value FROM retained_data WHERE id = 'one'`).Scan(&value); err != nil {
		t.Fatalf("read retained data: %v", err)
	}
	if value != "preserved" {
		t.Fatalf("retained value = %q, want preserved", value)
	}
	var count int
	if err := db.Reader().QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'rolled_back'`).Scan(&count); err != nil {
		t.Fatalf("check rolled back table: %v", err)
	}
	if count != 0 {
		t.Fatalf("rolled_back table count = %d, want 0", count)
	}
}

func assertMigrationVersions(t *testing.T, ctx context.Context, db *DB, latest int) {
	t.Helper()
	rows, err := db.Reader().QueryContext(ctx, `SELECT version FROM schema_migrations ORDER BY version`)
	if err != nil {
		t.Fatalf("query migration versions: %v", err)
	}
	defer rows.Close()
	expected := 1
	for rows.Next() {
		var version int
		if err := rows.Scan(&version); err != nil {
			t.Fatalf("scan migration version: %v", err)
		}
		if version != expected {
			t.Fatalf("migration version = %d, want %d", version, expected)
		}
		expected++
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate migration versions: %v", err)
	}
	if expected-1 != latest {
		t.Fatalf("applied migrations = %d, want %d", expected-1, latest)
	}
}
