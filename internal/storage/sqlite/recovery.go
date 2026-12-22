package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/HouByte/flanker/internal/fault"
)

var requiredBaseSchemaTables = []string{
	"schema_migrations",
	"workspaces",
	"users",
	"workspace_members",
	"todos",
	"tags",
	"todo_tags",
	"todo_links",
	"todo_activities",
	"outbox_events",
	"todo_reminders",
	"todo_fts",
}

var requiredSchemaTablesByVersion = map[int][]string{
	2: {"capability_idempotency", "capability_audit_logs"},
	3: {"ui_event_consumers"},
}

type requiredColumnSet struct {
	minVersion int
	table      string
	columns    []string
}

var requiredSchemaColumns = []requiredColumnSet{
	{minVersion: 1, table: "workspaces", columns: []string{"id", "name", "slug", "status", "default_timezone", "settings", "revision", "created_at_ms", "updated_at_ms"}},
	{minVersion: 1, table: "users", columns: []string{"id", "display_name", "primary_email", "email_key", "timezone", "locale", "status", "revision", "created_at_ms", "updated_at_ms", "deleted_at_ms"}},
	{minVersion: 1, table: "workspace_members", columns: []string{"workspace_id", "user_id", "role", "status", "joined_at_ms", "updated_at_ms"}},
	{minVersion: 1, table: "todos", columns: []string{
		"id", "workspace_id", "owner_user_id", "title", "note", "next_action", "acceptance_criteria",
		"status", "status_reason", "priority", "due_kind", "due_day", "due_at_ms", "remind_at_ms",
		"source_type", "source_id", "created_by_type", "created_by_id", "revision", "created_at_ms",
		"updated_at_ms", "closed_at_ms", "deleted_at_ms",
	}},
	{minVersion: 1, table: "tags", columns: []string{"id", "workspace_id", "name", "normalized_key", "created_at_ms", "updated_at_ms"}},
	{minVersion: 4, table: "tags", columns: []string{"revision"}},
	{minVersion: 1, table: "todo_tags", columns: []string{"workspace_id", "todo_id", "tag_id", "created_at_ms"}},
	{minVersion: 1, table: "todo_links", columns: []string{"id", "workspace_id", "todo_id", "relation", "target_type", "target_id", "target_revision", "label_snapshot", "created_by_type", "created_by_id", "created_at_ms"}},
	{minVersion: 1, table: "todo_activities", columns: []string{"id", "workspace_id", "todo_id", "kind", "actor_type", "actor_id", "body", "data", "created_at_ms"}},
	{minVersion: 1, table: "outbox_events", columns: []string{"id", "workspace_id", "topic", "aggregate_type", "aggregate_id", "payload", "event_version", "status", "attempts", "occurred_at_ms", "available_at_ms", "published_at_ms", "created_at_ms", "updated_at_ms"}},
	{minVersion: 5, table: "outbox_events", columns: []string{"sequence"}},
	{minVersion: 1, table: "todo_reminders", columns: []string{"id", "workspace_id", "todo_id", "remind_at_ms", "status", "fired_at_ms", "outbox_event_id", "created_at_ms", "updated_at_ms"}},
	{minVersion: 1, table: "todo_fts", columns: []string{"workspace_id", "todo_id", "title", "note", "next_action", "acceptance_criteria", "tags"}},
	{minVersion: 2, table: "capability_idempotency", columns: []string{"workspace_id", "principal_hash", "capability", "key_hash", "request_hash", "result_json", "created_at_ms", "updated_at_ms", "expires_at_ms"}},
	{minVersion: 2, table: "capability_audit_logs", columns: []string{"id", "workspace_id", "request_id", "capability", "target_type", "target_id", "actor_type", "actor_id", "outcome", "error_code", "replayed", "duration_ms", "created_at_ms"}},
	{minVersion: 3, table: "ui_event_consumers", columns: []string{"workspace_id", "consumer_id", "last_sequence", "updated_at_ms"}},
}

type requiredIndex struct {
	minVersion int
	name       string
}

var requiredSchemaIndexes = []requiredIndex{
	{minVersion: 1, name: "ix_workspaces_status"},
	{minVersion: 1, name: "ux_users_email_key"},
	{minVersion: 1, name: "ix_users_status"},
	{minVersion: 1, name: "ix_workspace_members_user"},
	{minVersion: 1, name: "ix_workspace_members_role"},
	{minVersion: 1, name: "ix_todos_due"},
	{minVersion: 1, name: "ix_todos_due_day"},
	{minVersion: 1, name: "ix_todos_owner"},
	{minVersion: 1, name: "ix_todos_updated"},
	{minVersion: 1, name: "ix_todos_active_updated"},
	{minVersion: 1, name: "ix_todos_source"},
	{minVersion: 1, name: "ix_todos_remind"},
	{minVersion: 1, name: "ix_tags_workspace_name"},
	{minVersion: 1, name: "ix_todo_tags_lookup"},
	{minVersion: 1, name: "ix_todo_tags_todo"},
	{minVersion: 1, name: "ix_todo_links_todo"},
	{minVersion: 1, name: "ix_todo_links_target"},
	{minVersion: 1, name: "ix_todo_activities_todo"},
	{minVersion: 1, name: "ix_todo_activities_actor"},
	{minVersion: 1, name: "ix_outbox_pending"},
	{minVersion: 1, name: "ix_outbox_workspace_topic"},
	{minVersion: 1, name: "ix_todo_reminders_due"},
	{minVersion: 1, name: "ix_todo_reminders_todo"},
	{minVersion: 2, name: "ix_capability_idempotency_expires"},
	{minVersion: 2, name: "ix_capability_audit_workspace_created"},
	{minVersion: 2, name: "ix_capability_audit_request"},
	{minVersion: 2, name: "ix_capability_audit_outcome"},
	{minVersion: 3, name: "ix_ui_event_consumers_updated"},
	{minVersion: 5, name: "ux_outbox_workspace_sequence"},
	{minVersion: 5, name: "ux_outbox_global_sequence"},
	{minVersion: 5, name: "ix_outbox_pending_workspace_sequence"},
}

type requiredForeignKey struct {
	minVersion      int
	table           string
	referencedTable string
}

var requiredSchemaForeignKeys = []requiredForeignKey{
	{minVersion: 1, table: "workspace_members", referencedTable: "workspaces"},
	{minVersion: 1, table: "workspace_members", referencedTable: "users"},
	{minVersion: 1, table: "todos", referencedTable: "workspaces"},
	{minVersion: 1, table: "todos", referencedTable: "workspace_members"},
	{minVersion: 1, table: "tags", referencedTable: "workspaces"},
	{minVersion: 1, table: "todo_tags", referencedTable: "todos"},
	{minVersion: 1, table: "todo_tags", referencedTable: "tags"},
	{minVersion: 1, table: "todo_links", referencedTable: "todos"},
	{minVersion: 1, table: "todo_activities", referencedTable: "todos"},
	{minVersion: 1, table: "outbox_events", referencedTable: "workspaces"},
	{minVersion: 1, table: "todo_reminders", referencedTable: "todos"},
	{minVersion: 1, table: "todo_reminders", referencedTable: "outbox_events"},
	{minVersion: 2, table: "capability_idempotency", referencedTable: "workspaces"},
	{minVersion: 2, table: "capability_audit_logs", referencedTable: "workspaces"},
	{minVersion: 3, table: "ui_event_consumers", referencedTable: "workspaces"},
}

// LatestMigrationVersion returns the highest schema version embedded in the binary.
func LatestMigrationVersion() (int, error) {
	migrations, err := loadMigrations()
	if err != nil {
		return 0, err
	}
	return migrations[len(migrations)-1].Version, nil
}

// DatabaseSchemaVersion returns the highest applied schema version, or zero for an uninitialized database.
func DatabaseSchemaVersion(ctx context.Context, db *DB) (int, error) {
	if db == nil || db.sql == nil {
		return 0, platformError("database is not open")
	}
	var exists int
	if err := db.sql.QueryRowContext(
		ctx,
		`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'schema_migrations'`,
	).Scan(&exists); err != nil {
		return 0, fault.Wrap(err, "check migration table")
	}
	if exists == 0 {
		return 0, nil
	}
	var version sql.NullInt64
	if err := db.sql.QueryRowContext(ctx, `SELECT max(version) FROM schema_migrations`).Scan(&version); err != nil {
		return 0, fault.Wrap(err, "read database schema version")
	}
	if !version.Valid {
		return 0, nil
	}
	return int(version.Int64), nil
}

// CheckIntegrity runs SQLite integrity and foreign-key checks and requires clean results.
func CheckIntegrity(ctx context.Context, db *DB) error {
	if db == nil || db.sql == nil {
		return platformError("database is not open")
	}
	rows, err := db.sql.QueryContext(ctx, `PRAGMA integrity_check`)
	if err != nil {
		return fault.Wrap(err, "run SQLite integrity_check")
	}
	var results []string
	for rows.Next() {
		var result string
		if err := rows.Scan(&result); err != nil {
			_ = rows.Close()
			return fault.Wrap(err, "scan SQLite integrity_check result")
		}
		results = append(results, result)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fault.Wrap(err, "iterate SQLite integrity_check results")
	}
	if err := rows.Close(); err != nil {
		return fault.Wrap(err, "close SQLite integrity_check results")
	}
	if len(results) != 1 || !strings.EqualFold(strings.TrimSpace(results[0]), "ok") {
		detail := strings.Join(results, "; ")
		if detail == "" {
			detail = "no result"
		}
		return fmt.Errorf("SQLite integrity_check failed: %s", detail)
	}

	fkRows, err := db.sql.QueryContext(ctx, `PRAGMA foreign_key_check`)
	if err != nil {
		return fault.Wrap(err, "run SQLite foreign_key_check")
	}
	hasViolation := fkRows.Next()
	if err := fkRows.Err(); err != nil {
		_ = fkRows.Close()
		return fault.Wrap(err, "iterate SQLite foreign_key_check results")
	}
	if err := fkRows.Close(); err != nil {
		return fault.Wrap(err, "close SQLite foreign_key_check results")
	}
	if hasViolation {
		return errors.New("SQLite foreign_key_check reported violations")
	}
	return nil
}

// ValidateRequiredSchema checks that a database contains the tables and columns expected for version.
func ValidateRequiredSchema(ctx context.Context, db *DB, version int) error {
	if db == nil || db.sql == nil {
		return platformError("database is not open")
	}
	if version < 1 {
		return errors.New("database has no Flanker schema version")
	}
	for _, table := range requiredBaseSchemaTables {
		ok, err := tableExistsDB(ctx, db.sql, table)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("required table %q is missing", table)
		}
	}
	for minVersion, tables := range requiredSchemaTablesByVersion {
		if version < minVersion {
			continue
		}
		for _, table := range tables {
			ok, err := tableExistsDB(ctx, db.sql, table)
			if err != nil {
				return err
			}
			if !ok {
				return fmt.Errorf("required table %q is missing for schema version %d", table, version)
			}
		}
	}
	for _, set := range requiredSchemaColumns {
		if version < set.minVersion {
			continue
		}
		for _, column := range set.columns {
			ok, err := columnExistsDB(ctx, db.sql, set.table, column)
			if err != nil {
				return err
			}
			if !ok {
				return fmt.Errorf("required column %s.%s is missing", set.table, column)
			}
		}
	}
	for _, required := range requiredSchemaIndexes {
		if version < required.minVersion {
			continue
		}
		ok, err := indexExistsDB(ctx, db.sql, required.name)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("required index %q is missing", required.name)
		}
	}
	for _, required := range requiredSchemaForeignKeys {
		if version < required.minVersion {
			continue
		}
		ok, err := foreignKeyExistsDB(ctx, db.sql, required.table, required.referencedTable)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("required foreign key %s -> %s is missing", required.table, required.referencedTable)
		}
	}
	return validateMigrationHistory(ctx, db, version)
}

func validateMigrationHistory(ctx context.Context, db *DB, version int) error {
	migrations, err := loadMigrations()
	if err != nil {
		return err
	}
	known := make(map[int]migration, len(migrations))
	for _, item := range migrations {
		known[item.Version] = item
	}
	rows, err := db.sql.QueryContext(ctx, `SELECT version, name, checksum FROM schema_migrations ORDER BY version`)
	if err != nil {
		return fault.Wrap(err, "query schema migration history")
	}
	defer rows.Close()
	expected := 1
	for rows.Next() {
		var applied appliedMigration
		if err := rows.Scan(&applied.Version, &applied.Name, &applied.Checksum); err != nil {
			return fault.Wrap(err, "scan schema migration history")
		}
		if applied.Version != expected || applied.Version > version {
			return fmt.Errorf("schema migration history is not contiguous at version %d", applied.Version)
		}
		expectedMigration, ok := known[applied.Version]
		if !ok || applied.Name != expectedMigration.Name || applied.Checksum != expectedMigration.Checksum {
			return fmt.Errorf("schema migration %d does not match embedded migration", applied.Version)
		}
		expected++
	}
	if err := rows.Err(); err != nil {
		return fault.Wrap(err, "iterate schema migration history")
	}
	if expected-1 != version {
		return fmt.Errorf("schema migration history ends at %d, want %d", expected-1, version)
	}
	return nil
}

// Checkpoint truncates the WAL after all writes have been committed by the caller.
func Checkpoint(ctx context.Context, db *DB) error {
	if db == nil || db.sql == nil {
		return platformError("database is not open")
	}
	if db.path == ":memory:" {
		return nil
	}
	rows, err := db.sql.QueryContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`)
	if err != nil {
		return fault.Wrap(err, "checkpoint SQLite WAL")
	}
	defer rows.Close()
	if rows.Next() {
		var busy, logFrames, checkpointed int64
		if err := rows.Scan(&busy, &logFrames, &checkpointed); err != nil {
			return fault.Wrap(err, "read SQLite checkpoint result")
		}
		if busy != 0 {
			return fmt.Errorf("SQLite WAL checkpoint remained busy with %d uncheckpointed frames", logFrames-checkpointed)
		}
	}
	if err := rows.Err(); err != nil {
		return fault.Wrap(err, "iterate SQLite checkpoint result")
	}
	return nil
}

// VacuumInto writes a transactionally consistent SQLite snapshot to destination.
func VacuumInto(ctx context.Context, db *DB, destination string) error {
	if db == nil || db.sql == nil {
		return platformError("database is not open")
	}
	if strings.TrimSpace(destination) == "" {
		return platformError("snapshot destination is required")
	}
	if db.path != ":memory:" {
		// Passive checkpoint keeps the snapshot close to the main file without
		// blocking active readers or writers. VACUUM INTO still reads the latest
		// committed snapshot, including any frames that remain in the WAL.
		_, _ = db.sql.ExecContext(ctx, `PRAGMA wal_checkpoint(PASSIVE)`)
	}
	if _, err := db.sql.ExecContext(ctx, `VACUUM INTO ?`, destination); err != nil {
		return fault.Wrap(err, "create SQLite snapshot")
	}
	return nil
}

func tableExistsDB(ctx context.Context, db *sql.DB, name string) (bool, error) {
	var count int
	if err := db.QueryRowContext(
		ctx,
		`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`,
		name,
	).Scan(&count); err != nil {
		return false, fault.Wrap(err, "check required table presence")
	}
	return count > 0, nil
}

func indexExistsDB(ctx context.Context, db *sql.DB, name string) (bool, error) {
	var count int
	if err := db.QueryRowContext(
		ctx,
		`SELECT count(*) FROM sqlite_master WHERE type = 'index' AND name = ?`,
		name,
	).Scan(&count); err != nil {
		return false, fault.Wrap(err, "check required index presence")
	}
	return count > 0, nil
}

func foreignKeyExistsDB(ctx context.Context, db *sql.DB, table, referencedTable string) (bool, error) {
	rows, err := db.QueryContext(ctx, `PRAGMA foreign_key_list(`+quoteIdentifier(table)+`)`)
	if err != nil {
		return false, fault.Wrap(err, "inspect required foreign keys")
	}
	defer rows.Close()
	for rows.Next() {
		var (
			id, seq           int
			referenced, from  string
			to, onUpdate, del sql.NullString
			match             string
		)
		if err := rows.Scan(&id, &seq, &referenced, &from, &to, &onUpdate, &del, &match); err != nil {
			return false, fault.Wrap(err, "scan foreign key metadata")
		}
		if referenced == referencedTable {
			return true, nil
		}
	}
	if err := rows.Err(); err != nil {
		return false, fault.Wrap(err, "iterate foreign key metadata")
	}
	return false, nil
}

func columnExistsDB(ctx context.Context, db *sql.DB, table, column string) (bool, error) {
	rows, err := db.QueryContext(ctx, `PRAGMA table_info(`+quoteIdentifier(table)+`)`)
	if err != nil {
		return false, fault.Wrap(err, "inspect required table columns")
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, columnType string
		var notNull int
		var defaultValue sql.NullString
		var primaryKey int
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			return false, fault.Wrap(err, "scan table column metadata")
		}
		if name == column {
			return true, nil
		}
	}
	if err := rows.Err(); err != nil {
		return false, fault.Wrap(err, "iterate table column metadata")
	}
	return false, nil
}

func quoteIdentifier(value string) string {
	return `"` + strings.ReplaceAll(value, `"`, `""`) + `"`
}
