package sqlite

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"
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
