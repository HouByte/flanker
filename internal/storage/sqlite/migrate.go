package sqlite

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/HouByte/flanker/internal/fault"
	"github.com/HouByte/flanker/internal/platform"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

type migration struct {
	Version  int
	Name     string
	SQL      string
	Checksum string
}

type appliedMigration struct {
	Version  int
	Name     string
	Checksum string
}

// Migrate applies embedded SQLite migrations transactionally and verifies checksums.
func Migrate(ctx context.Context, db *DB) error {
	migrations, err := loadMigrations()
	if err != nil {
		return err
	}
	return migrateSet(ctx, db, migrations, time.Now)
}

func loadMigrations() ([]migration, error) {
	entries, err := fs.ReadDir(migrationFiles, "migrations")
	if err != nil {
		return nil, fault.Wrap(err, "read embedded migrations")
	}
	migrations := make([]migration, 0, len(entries))
	seen := make(map[int]struct{}, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		parsed, err := parseMigrationFilename(entry.Name())
		if err != nil {
			return nil, err
		}
		if _, exists := seen[parsed.Version]; exists {
			return nil, fmt.Errorf("duplicate migration version %d", parsed.Version)
		}
		seen[parsed.Version] = struct{}{}

		content, err := migrationFiles.ReadFile("migrations/" + entry.Name())
		if err != nil {
			return nil, fault.Wrap(err, "read migration "+entry.Name())
		}
		migrations = append(migrations, migrationWithSQL(parsed, content))
	}
	sort.Slice(migrations, func(i, j int) bool { return migrations[i].Version < migrations[j].Version })
	if len(migrations) == 0 {
		return nil, errors.New("no SQLite migrations are embedded")
	}
	return migrations, nil
}

func migrationWithSQL(parsed migration, content []byte) migration {
	normalized := strings.ReplaceAll(string(content), "\r\n", "\n")
	sum := sha256.Sum256([]byte(normalized))
	parsed.SQL = normalized
	parsed.Checksum = hex.EncodeToString(sum[:])
	return parsed
}

func parseMigrationFilename(name string) (migration, error) {
	base := strings.TrimSuffix(name, ".sql")
	parts := strings.SplitN(base, "_", 2)
	if len(parts) != 2 {
		return migration{}, fmt.Errorf("migration filename %q must start with <version>_", name)
	}
	version, err := strconv.Atoi(parts[0])
	if err != nil || version <= 0 {
		return migration{}, fmt.Errorf("migration filename %q has an invalid version", name)
	}
	if strings.TrimSpace(parts[1]) == "" {
		return migration{}, fmt.Errorf("migration filename %q has no name", name)
	}
	return migration{Version: version, Name: parts[1]}, nil
}

func migrateSet(ctx context.Context, db *DB, migrations []migration, now func() time.Time) error {
	if db == nil {
		return platform.NewValidation("database", "unconfigured", "database is required")
	}
	if len(migrations) == 0 {
		return errors.New("no migrations supplied")
	}
	if now == nil {
		now = time.Now
	}

	return db.WriteTx(ctx, func(tx *sql.Tx) error {
		exists, err := tableExists(ctx, tx, "schema_migrations")
		if err != nil {
			return err
		}

		applied := make(map[int]appliedMigration)
		maxApplied := 0
		if exists {
			rows, err := tx.QueryContext(ctx, `SELECT version, name, checksum FROM schema_migrations ORDER BY version`)
			if err != nil {
				return fault.Wrap(err, "query applied migrations")
			}
			for rows.Next() {
				var item appliedMigration
				if err := rows.Scan(&item.Version, &item.Name, &item.Checksum); err != nil {
					_ = rows.Close()
					return fault.Wrap(err, "scan applied migration")
				}
				applied[item.Version] = item
				if item.Version > maxApplied {
					maxApplied = item.Version
				}
			}
			if err := rows.Err(); err != nil {
				_ = rows.Close()
				return fault.Wrap(err, "iterate applied migrations")
			}
			if err := rows.Close(); err != nil {
				return fault.Wrap(err, "close applied migration rows")
			}
		}

		latest := migrations[len(migrations)-1].Version
		if maxApplied > latest {
			return fmt.Errorf("%w: applied version %d, binary supports up to %d", platform.ErrDatabaseNewer, maxApplied, latest)
		}

		known := make(map[int]migration, len(migrations))
		for _, item := range migrations {
			known[item.Version] = item
		}
		for version, item := range applied {
			expected, ok := known[version]
			if !ok {
				return fmt.Errorf("%w: unexpected applied version %d", platform.ErrMigrationChecksum, version)
			}
			if item.Name != expected.Name || item.Checksum != expected.Checksum {
				return fmt.Errorf("%w: version %d does not match embedded migration", platform.ErrMigrationChecksum, version)
			}
		}

		appliedAt := platform.UnixMillis(now())
		for _, item := range migrations {
			if _, ok := applied[item.Version]; ok {
				continue
			}
			if _, err := tx.ExecContext(ctx, item.SQL); err != nil {
				return &platform.MigrationError{Version: item.Version, Name: item.Name, Err: err}
			}
			if _, err := tx.ExecContext(
				ctx,
				`INSERT INTO schema_migrations (version, name, checksum, applied_at_ms) VALUES (?, ?, ?, ?)`,
				item.Version,
				item.Name,
				item.Checksum,
				appliedAt,
			); err != nil {
				return &platform.MigrationError{Version: item.Version, Name: item.Name, Err: err}
			}
		}
		return nil
	})
}

func tableExists(ctx context.Context, tx *sql.Tx, name string) (bool, error) {
	var count int
	if err := tx.QueryRowContext(
		ctx,
		`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`,
		name,
	).Scan(&count); err != nil {
		return false, fault.Wrap(err, "check SQLite table existence")
	}
	return count > 0, nil
}
