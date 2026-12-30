package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/HouByte/flanker/internal/fault"
)

var requiredSchemaTables = []string{
	"schema_migrations",
	"users",
	"todos",
	"tags",
	"todo_tags",
	"todo_links",
	"todo_activities",
	"outbox_events",
	"todo_reminders",
	"todo_fts",
	"todo_statuses",
	"tag_order_state",
	"capability_idempotency",
	"capability_audit_logs",
	"ui_event_consumers",
	"model_connections",
	"model_bindings",
	"model_slot_assignments",
	"model_verification_runs",
	"model_provider_catalog_cache",
	"model_usage_records",
	"sessions",
	"agent_publications",
	"portal_settings",
	"agent_runs",
	"agent_run_steps",
}

type requiredColumnSet struct {
	table   string
	columns []string
}

var requiredSchemaColumns = []requiredColumnSet{
	{table: "users", columns: []string{"id", "display_name", "primary_email", "email_key", "timezone", "locale", "status", "revision", "created_at_ms", "updated_at_ms", "deleted_at_ms"}},
	{table: "todos", columns: []string{
		"id", "owner_user_id", "title", "note", "next_action", "acceptance_criteria", "status", "status_label_id",
		"status_reason", "priority", "due_kind", "due_day", "due_at_ms", "remind_at_ms", "source_type", "source_id",
		"created_by_type", "created_by_id", "revision", "created_at_ms", "updated_at_ms", "closed_at_ms", "deleted_at_ms",
	}},
	{table: "tags", columns: []string{"id", "name", "normalized_key", "category_name", "category_key", "color", "sort_order", "revision", "created_at_ms", "updated_at_ms"}},
	{table: "todo_tags", columns: []string{"todo_id", "tag_id", "created_at_ms"}},
	{table: "todo_links", columns: []string{"id", "todo_id", "relation", "target_type", "target_id", "target_revision", "label_snapshot", "created_by_type", "created_by_id", "created_at_ms"}},
	{table: "todo_activities", columns: []string{"id", "todo_id", "kind", "actor_type", "actor_id", "body", "data", "created_at_ms"}},
	{table: "outbox_events", columns: []string{"sequence", "id", "topic", "aggregate_type", "aggregate_id", "payload", "event_version", "status", "attempts", "occurred_at_ms", "available_at_ms", "published_at_ms", "created_at_ms", "updated_at_ms"}},
	{table: "todo_reminders", columns: []string{"id", "todo_id", "remind_at_ms", "status", "fired_at_ms", "outbox_event_id", "created_at_ms", "updated_at_ms"}},
	{table: "todo_fts", columns: []string{"todo_id", "title", "note", "next_action", "acceptance_criteria", "tags"}},
	{table: "todo_statuses", columns: []string{"id", "name", "normalized_key", "bucket", "revision", "created_at_ms", "updated_at_ms", "archived_at_ms"}},
	{table: "tag_order_state", columns: []string{"id", "revision", "updated_at_ms"}},
	{table: "capability_idempotency", columns: []string{"principal_hash", "capability", "key_hash", "request_hash", "result_json", "created_at_ms", "updated_at_ms", "expires_at_ms"}},
	{table: "capability_audit_logs", columns: []string{"id", "request_id", "capability", "target_type", "target_id", "actor_type", "actor_id", "outcome", "error_code", "replayed", "duration_ms", "created_at_ms"}},
	{table: "ui_event_consumers", columns: []string{"consumer_id", "last_sequence", "updated_at_ms"}},
	{table: "model_connections", columns: []string{"id", "provider_key", "variant_key", "name", "name_key", "name_locked", "endpoint_url", "credential_ref", "auth_type", "extra_headers_json", "enabled", "verify_status", "last_verified_at_ms", "last_error_code", "revision", "created_at_ms", "updated_at_ms", "deleted_at_ms"}},
	{table: "model_bindings", columns: []string{"id", "connection_id", "remote_model_id", "display_name", "alias", "native_formats_json", "recommended_format", "upstream_format", "resolved_base_url", "capabilities_json", "supports_tools", "supports_stream", "supports_vision", "context_window", "max_output_tokens", "verify_status", "last_verified_at_ms", "revision", "created_at_ms", "updated_at_ms", "deleted_at_ms"}},
	{table: "model_slot_assignments", columns: []string{"slot_key", "connection_id", "model_binding_id", "revision", "updated_at_ms"}},
	{table: "model_verification_runs", columns: []string{"id", "connection_id", "binding_id", "upstream_format", "status", "error_code", "latency_ms", "checks_json", "checked_at_ms", "revision"}},
	{table: "model_provider_catalog_cache", columns: []string{"connection_id", "payload_json", "synced_at_ms", "revision"}},
	{table: "model_usage_records", columns: []string{"id", "connection_id", "binding_id", "prompt_tokens", "completion_tokens", "total_tokens", "recorded_at_ms", "revision"}},
	{table: "agent_runs", columns: []string{"id", "agent_key", "agent_version", "prompt_version", "prompt_digest", "invocation_kind", "session_id", "initiator_type", "initiator_id", "status", "input_json", "output_json", "usage_json", "model_binding_id", "error_code", "request_id", "claim_token", "attempt", "created_at_ms", "started_at_ms", "ended_at_ms", "updated_at_ms", "revision"}},
	{table: "agent_run_steps", columns: []string{"id", "run_id", "sequence_no", "kind", "payload_json", "created_at_ms"}},
	{table: "sessions", columns: []string{"id", "channel", "title", "publication_id", "visitor_key", "visitor_ip", "status", "revision", "created_at_ms", "updated_at_ms", "deleted_at_ms"}},
	{table: "agent_publications", columns: []string{"id", "slug", "portal_name", "portal_desc", "prompt_text", "prompt_sha256", "knowledge_dirs_json", "visibility", "model_binding_id", "reasoning_effort", "quick_links_json", "status", "revision", "created_at_ms", "updated_at_ms", "deleted_at_ms"}},
	{table: "portal_settings", columns: []string{"id", "portal_name", "revision", "created_at_ms", "updated_at_ms"}},
}

var requiredSchemaIndexes = []string{
	"ux_users_email_key", "ix_users_status",
	"ix_todos_due", "ix_todos_due_day", "ix_todos_owner", "ix_todos_updated", "ix_todos_active_updated", "ix_todos_source", "ix_todos_remind", "ix_todos_status_label",
	"ix_tags_name", "ix_tags_category", "ix_tags_order",
	"ix_todo_tags_lookup", "ix_todo_tags_todo", "ix_todo_links_todo", "ix_todo_links_target",
	"ix_todo_activities_todo", "ix_todo_activities_actor", "ix_todo_reminders_due", "ix_todo_reminders_todo",
	"ix_todo_statuses_bucket", "ux_outbox_sequence", "ix_outbox_pending", "ix_outbox_topic", "ix_ui_event_consumers_updated",
	"ix_capability_idempotency_expires", "ix_capability_audit_created", "ix_capability_audit_request", "ix_capability_audit_outcome",
	"ux_model_connections_name", "ix_model_connections_created", "ux_model_bindings_remote", "ix_model_bindings_connection",
	"ix_model_verification_runs_binding", "ix_model_verification_runs_connection", "ix_model_usage_records_binding",
	"ix_agent_runs_queue", "ix_agent_runs_recent", "ix_sessions_channel", "ix_sessions_visitor", "ix_agent_publications_status",
}

type requiredForeignKey struct {
	table           string
	referencedTable string
}

var requiredSchemaForeignKeys = []requiredForeignKey{
	{table: "todo_tags", referencedTable: "todos"},
	{table: "todo_tags", referencedTable: "tags"},
	{table: "todo_links", referencedTable: "todos"},
	{table: "todo_activities", referencedTable: "todos"},
	{table: "todo_reminders", referencedTable: "todos"},
	{table: "todo_reminders", referencedTable: "outbox_events"},
	{table: "model_bindings", referencedTable: "model_connections"},
	{table: "model_slot_assignments", referencedTable: "model_connections"},
	{table: "model_slot_assignments", referencedTable: "model_bindings"},
	{table: "model_verification_runs", referencedTable: "model_connections"},
	{table: "model_verification_runs", referencedTable: "model_bindings"},
	{table: "model_provider_catalog_cache", referencedTable: "model_connections"},
	{table: "model_usage_records", referencedTable: "model_connections"},
	{table: "model_usage_records", referencedTable: "model_bindings"},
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
	return validateSchema(ctx, db, version)
}

func validateSchema(ctx context.Context, db *DB, version int) error {
	for _, table := range requiredSchemaTables {
		ok, err := tableExistsDB(ctx, db.sql, table)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("required table %q is missing", table)
		}
	}
	for _, set := range requiredSchemaColumns {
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
		ok, err := indexExistsDB(ctx, db.sql, required)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("required index %q is missing", required)
		}
	}
	for _, required := range requiredSchemaForeignKeys {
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
