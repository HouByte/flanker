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
	if version >= 4 {
		ok, err := columnExistsDB(ctx, db.sql, "tags", "revision")
		if err != nil {
			return err
		}
		if !ok {
			return errors.New("required column tags.revision is missing")
		}
	}
	if version >= 5 {
		ok, err := columnExistsDB(ctx, db.sql, "outbox_events", "sequence")
		if err != nil {
			return err
		}
		if !ok {
			return errors.New("required column outbox_events.sequence is missing")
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
