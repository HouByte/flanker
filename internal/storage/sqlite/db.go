package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/HouByte/flanker/internal/fault"
	_ "modernc.org/sqlite"
)

const (
	driverName     = "sqlite"
	busyTimeoutMs  = 5000
	defaultMaxConn = 8
)

var memoryDBCounter atomic.Uint64

// DB owns the SQLite connection pool and the in-process single-writer coordinator.
type txContextKey struct{}

type DB struct {
	sql     *sql.DB
	path    string
	writeMu sync.Mutex
}

// Open configures a pure-Go SQLite connection pool with foreign keys, busy
// timeout, immediate write transactions, and a verified FTS5 trigram tokenizer.
// File databases use WAL; :memory: opens use a unique named shared-cache URI.
func Open(ctx context.Context, path string) (*DB, error) {
	if strings.TrimSpace(path) == "" {
		return nil, platformError("database path is required")
	}

	memory := path == ":memory:"
	if !memory {
		absolute, err := filepath.Abs(path)
		if err != nil {
			return nil, fault.Wrap(err, "resolve SQLite path")
		}
		if err := os.MkdirAll(filepath.Dir(absolute), 0o700); err != nil {
			return nil, fault.Wrap(err, "create SQLite parent directory")
		}
		path = absolute
		if err := ensureSQLiteFile(path); err != nil {
			return nil, fault.Wrap(err, "prepare SQLite database file")
		}
	}

	dsn, err := buildDSN(path, memory)
	if err != nil {
		return nil, fault.Wrap(err, "build SQLite DSN")
	}

	sqlDB, err := sql.Open(driverName, dsn)
	if err != nil {
		return nil, fault.Wrap(err, "open SQLite")
	}

	maxConns := defaultMaxConn
	if memory {
		// Shared-cache memory databases return SQLITE_LOCKED across readers and
		// writers, which busy_timeout does not resolve; serialize the pool instead.
		maxConns = 1
	}
	sqlDB.SetMaxOpenConns(maxConns)
	sqlDB.SetMaxIdleConns(maxConns)

	if err := sqlDB.PingContext(ctx); err != nil {
		_ = sqlDB.Close()
		return nil, fault.Wrap(err, "connect SQLite")
	}
	if err := verifyPragmas(ctx, sqlDB, memory); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}
	if err := verifyFTS5(ctx, sqlDB); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}

	return &DB{sql: sqlDB, path: path}, nil
}

// Close releases the database connection pool.
func (d *DB) Close() error {
	if d == nil || d.sql == nil {
		return nil
	}
	return d.sql.Close()
}

// Path returns the opened database path.
func (d *DB) Path() string {
	if d == nil {
		return ""
	}
	return d.path
}

// Reader exposes the connection pool for read-only queries.
func (d *DB) Reader() Queryer {
	if d == nil {
		return nil
	}
	return d.sql
}

// ReadTx runs fn in a read-only snapshot transaction for consistent multi-query reads.
// When fn runs under an outer WriteTx, it reuses that transaction.
func (d *DB) ReadTx(ctx context.Context, fn func(*sql.Tx) error) error {
	if d == nil || d.sql == nil {
		return platformError("database is not open")
	}
	if fn == nil {
		return platformError("read transaction callback is required")
	}
	if tx, ok := txFromContext(ctx); ok {
		return fn(tx)
	}

	tx, err := d.sql.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return fault.Wrap(err, "begin SQLite read transaction")
	}
	defer func() {
		_ = tx.Rollback()
	}()
	return fn(tx)
}

// WriteTx serializes in-process writers and runs fn in one immediate transaction.
// Nested writes reuse the transaction already carried by ctx.
func (d *DB) WriteTx(ctx context.Context, fn func(*sql.Tx) error) error {
	if fn == nil {
		return platformError("write transaction callback is required")
	}
	return d.WithinTx(ctx, func(txCtx context.Context) error {
		tx, ok := txFromContext(txCtx)
		if !ok {
			return platformError("write transaction context is missing")
		}
		return fn(tx)
	})
}

// WithinTx runs fn with a transaction carried in context so repositories can
// compose domain writes, idempotency results, and audit records atomically.
func (d *DB) WithinTx(ctx context.Context, fn func(context.Context) error) error {
	if d == nil || d.sql == nil {
		return platformError("database is not open")
	}
	if fn == nil {
		return platformError("write transaction callback is required")
	}
	if _, ok := txFromContext(ctx); ok {
		return fn(ctx)
	}

	d.writeMu.Lock()
	defer d.writeMu.Unlock()

	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return fault.Wrap(err, "begin SQLite write transaction")
	}
	defer func() {
		_ = tx.Rollback()
	}()

	txCtx := context.WithValue(ctx, txContextKey{}, tx)
	if err := fn(txCtx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fault.Wrap(err, "commit SQLite write transaction")
	}
	return nil
}

func txFromContext(ctx context.Context) (*sql.Tx, bool) {
	if ctx == nil {
		return nil, false
	}
	tx, ok := ctx.Value(txContextKey{}).(*sql.Tx)
	return tx, ok && tx != nil
}

func buildDSN(path string, memory bool) (string, error) {
	values := url.Values{}
	values.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", busyTimeoutMs))
	values.Add("_pragma", "foreign_keys(ON)")
	values.Add("_pragma", "synchronous(NORMAL)")
	values.Set("_txlock", "immediate")
	if !memory {
		values.Add("_pragma", "journal_mode(WAL)")
	}

	if memory {
		values.Set("mode", "memory")
		values.Set("cache", "shared")
		name := fmt.Sprintf("flanker-memory-%d", memoryDBCounter.Add(1))
		return "file:" + name + "?" + values.Encode(), nil
	}
	uriPath, err := sqliteURIPath(path)
	if err != nil {
		return "", err
	}
	u := url.URL{Scheme: "file", Path: uriPath}
	u.RawQuery = values.Encode()
	return u.String(), nil
}

func sqliteURIPath(path string) (string, error) {
	normalized := strings.ReplaceAll(path, "\\", "/")
	if len(normalized) >= 3 && isASCIIAlpha(normalized[0]) && normalized[1] == ':' && normalized[2] == '/' {
		return "/" + normalized, nil
	}
	if strings.HasPrefix(normalized, "/") {
		return normalized, nil
	}
	return "", errors.New("SQLite path must be absolute or :memory:")
}

func isASCIIAlpha(value byte) bool {
	return (value >= 'a' && value <= 'z') || (value >= 'A' && value <= 'Z')
}

func ensureSQLiteFile(path string) error {
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	return file.Close()
}

func verifyPragmas(ctx context.Context, db *sql.DB, memory bool) error {
	var journalMode string
	if err := db.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&journalMode); err != nil {
		return fault.Wrap(err, "read SQLite journal_mode")
	}
	if memory {
		if !strings.EqualFold(journalMode, "memory") {
			return fmt.Errorf("SQLite in-memory journal_mode = %q, want memory", journalMode)
		}
	} else if !strings.EqualFold(journalMode, "wal") {
		return fmt.Errorf("SQLite journal_mode = %q, want wal", journalMode)
	}

	var foreignKeys int
	if err := db.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&foreignKeys); err != nil {
		return fault.Wrap(err, "read SQLite foreign_keys")
	}
	if foreignKeys != 1 {
		return fmt.Errorf("SQLite foreign_keys = %d, want 1", foreignKeys)
	}

	var timeout int
	if err := db.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&timeout); err != nil {
		return fault.Wrap(err, "read SQLite busy_timeout")
	}
	if timeout != busyTimeoutMs {
		return fmt.Errorf("SQLite busy_timeout = %d, want %d", timeout, busyTimeoutMs)
	}
	return nil
}

func verifyFTS5(ctx context.Context, db *sql.DB) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return fault.Wrap(err, "acquire SQLite connection for FTS5 probe")
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, "DROP TABLE IF EXISTS temp.fts5_probe"); err != nil {
		return fault.Wrap(err, "reset FTS5 probe")
	}
	if _, err := conn.ExecContext(ctx, "CREATE VIRTUAL TABLE temp.fts5_probe USING fts5(content, tokenize='trigram')"); err != nil {
		return fault.Wrap(err, "create FTS5 trigram probe")
	}
	defer func() {
		_, _ = conn.ExecContext(context.Background(), "DROP TABLE IF EXISTS temp.fts5_probe")
	}()
	if _, err := conn.ExecContext(ctx, "INSERT INTO temp.fts5_probe(content) VALUES ('flanker')"); err != nil {
		return fault.Wrap(err, "populate FTS5 probe")
	}
	var count int
	if err := conn.QueryRowContext(ctx, "SELECT count(*) FROM temp.fts5_probe WHERE fts5_probe MATCH 'ank'").Scan(&count); err != nil {
		return fault.Wrap(err, "query FTS5 probe")
	}
	if count != 1 {
		return fmt.Errorf("FTS5 trigram probe count = %d, want 1", count)
	}
	return nil
}
