package sqlite

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/todo"
)

func TestBuildDSNPathFormats(t *testing.T) {
	tests := []struct {
		name string
		path string
		want string
	}{
		{name: "Windows backslashes", path: `C:\Users\Flanker\flanker.db`, want: "file:///C:/Users/Flanker/flanker.db"},
		{name: "Windows slashes", path: "D:/data/flanker.db", want: "file:///D:/data/flanker.db"},
		{name: "Unix absolute", path: "/Users/flanker/Library/flanker.db", want: "file:///Users/flanker/Library/flanker.db"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dsn, err := buildDSN(tt.path, false)
			if err != nil {
				t.Fatalf("buildDSN(%q) error = %v", tt.path, err)
			}
			base, query, ok := strings.Cut(dsn, "?")
			if !ok || query == "" {
				t.Fatalf("buildDSN(%q) = %q, want URI query parameters", tt.path, dsn)
			}
			if base != tt.want {
				t.Fatalf("buildDSN(%q) base = %q, want %q", tt.path, base, tt.want)
			}
		})
	}

	memoryDSN, err := buildDSN(":memory:", true)
	if err != nil {
		t.Fatalf("buildDSN(:memory:) error = %v", err)
	}
	if !strings.HasPrefix(memoryDSN, "file:flanker-memory-") || !strings.Contains(memoryDSN, "mode=memory") || !strings.Contains(memoryDSN, "cache=shared") {
		t.Fatalf("buildDSN(:memory:) = %q, want unique shared memory URI", memoryDSN)
	}
	if _, err := buildDSN("relative/flanker.db", false); err == nil {
		t.Fatal("buildDSN() accepted a relative database path")
	}
}

func TestOpenCreatesOwnerOnlyDatabaseFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permission bits are not enforced on Windows")
	}
	path := filepath.Join(t.TempDir(), "private.db")
	db, err := Open(context.Background(), path)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer db.Close()

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat database file: %v", err)
	}
	if got, want := info.Mode().Perm(), os.FileMode(0o600); got != want {
		t.Fatalf("database file permissions = %o, want %o", got, want)
	}
}

func TestOpenConfiguresSQLiteAndFTS5(t *testing.T) {
	env := newTestEnv(t)

	var journalMode string
	if err := env.db.Reader().QueryRowContext(context.Background(), "PRAGMA journal_mode").Scan(&journalMode); err != nil {
		t.Fatalf("read journal_mode: %v", err)
	}
	if journalMode != "wal" {
		t.Fatalf("journal_mode = %q, want wal", journalMode)
	}
	var foreignKeys, busyTimeout int
	if err := env.db.Reader().QueryRowContext(context.Background(), "PRAGMA foreign_keys").Scan(&foreignKeys); err != nil {
		t.Fatalf("read foreign_keys: %v", err)
	}
	if foreignKeys != 1 {
		t.Fatalf("foreign_keys = %d, want 1", foreignKeys)
	}
	if err := env.db.Reader().QueryRowContext(context.Background(), "PRAGMA busy_timeout").Scan(&busyTimeout); err != nil {
		t.Fatalf("read busy_timeout: %v", err)
	}
	if busyTimeout != busyTimeoutMs {
		t.Fatalf("busy_timeout = %d, want %d", busyTimeout, busyTimeoutMs)
	}

	required := []string{
		"workspaces", "users", "workspace_members", "todo_statuses", "todos", "tags", "todo_tags",
		"todo_links", "todo_activities", "schema_migrations", "outbox_events",
		"todo_reminders", "todo_fts", "capability_idempotency", "capability_audit_logs", "ui_event_consumers",
	}
	for _, name := range required {
		var count int
		if err := env.db.Reader().QueryRowContext(
			context.Background(),
			`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`,
			name,
		).Scan(&count); err != nil {
			t.Fatalf("check table %s: %v", name, err)
		}
		if count != 1 {
			t.Fatalf("table %s count = %d, want 1", name, count)
		}
	}

	workspaceID := env.mustID()
	todoID := env.mustID()
	if err := env.db.WriteTx(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.ExecContext(
			context.Background(),
			`INSERT INTO todo_fts (workspace_id, todo_id, title, note, next_action, acceptance_criteria, tags)
			 VALUES (?, ?, ?, '', '', '', ?)`,
			workspaceID.String(), todoID.String(), "Build Dashboard 桌面管理任务", "工作",
		)
		return err
	}); err != nil {
		t.Fatalf("insert FTS projection: %v", err)
	}
	var englishCount, chineseCount, shortChineseCount int
	if err := env.db.Reader().QueryRowContext(
		context.Background(),
		`SELECT count(*) FROM todo_fts WHERE workspace_id = ? AND todo_fts MATCH ?`,
		workspaceID.String(), `"board"`,
	).Scan(&englishCount); err != nil {
		t.Fatalf("query English FTS substring: %v", err)
	}
	if err := env.db.Reader().QueryRowContext(
		context.Background(),
		`SELECT count(*) FROM todo_fts WHERE workspace_id = ? AND todo_fts MATCH ?`,
		workspaceID.String(), `"管理任务"`,
	).Scan(&chineseCount); err != nil {
		t.Fatalf("query Chinese FTS substring: %v", err)
	}
	if err := env.db.Reader().QueryRowContext(
		context.Background(),
		`SELECT count(*) FROM todo_fts WHERE workspace_id = ? AND title LIKE ?`,
		workspaceID.String(), "%任务%",
	).Scan(&shortChineseCount); err != nil {
		t.Fatalf("query short Chinese FTS fallback: %v", err)
	}
	if englishCount != 1 || chineseCount != 1 || shortChineseCount != 1 {
		t.Fatalf("FTS counts = english:%d chinese:%d short:%d, want 1 each", englishCount, chineseCount, shortChineseCount)
	}
}

func TestMigrationChecksumsNormalizeCRLF(t *testing.T) {
	lfV1SQL := `CREATE TABLE schema_migrations (
	version INTEGER PRIMARY KEY,
	name TEXT NOT NULL,
	checksum TEXT NOT NULL,
	applied_at_ms INTEGER NOT NULL
);
CREATE TABLE normalized_probe (id TEXT PRIMARY KEY);
`
	crlfV1SQL := strings.ReplaceAll(lfV1SQL, "\n", "\r\n")
	v1LF := migrationWithSQL(migration{Version: 1, Name: "normalized"}, []byte(lfV1SQL))
	v1CRLF := migrationWithSQL(migration{Version: 1, Name: "normalized"}, []byte(crlfV1SQL))
	if v1LF.Checksum != v1CRLF.Checksum {
		t.Fatalf("CRLF checksum = %s, want %s", v1CRLF.Checksum, v1LF.Checksum)
	}
	if strings.Contains(v1CRLF.SQL, "\r") {
		t.Fatalf("normalized migration SQL still contains CR: %q", v1CRLF.SQL)
	}

	v2SQL := "CREATE TABLE crlf_upgrade_probe (id TEXT PRIMARY KEY);\r\n"
	v2 := migrationWithSQL(migration{Version: 2, Name: "upgrade"}, []byte(v2SQL))
	db, err := Open(context.Background(), filepath.Join(t.TempDir(), "crlf.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer db.Close()

	if err := migrateSet(context.Background(), db, []migration{v1LF}, time.Now); err != nil {
		t.Fatalf("migrateSet(LF v1) error = %v", err)
	}
	if err := migrateSet(context.Background(), db, []migration{v1CRLF, v2}, time.Now); err != nil {
		t.Fatalf("migrateSet(CRLF v1 + v2) error = %v", err)
	}

	var count int
	if err := db.Reader().QueryRowContext(
		context.Background(),
		`SELECT count(*) FROM schema_migrations WHERE version IN (1, 2)`,
	).Scan(&count); err != nil {
		t.Fatalf("count migrated versions: %v", err)
	}
	if count != 2 {
		t.Fatalf("migrated version count = %d, want 2", count)
	}
	var storedChecksum string
	if err := db.Reader().QueryRowContext(
		context.Background(),
		`SELECT checksum FROM schema_migrations WHERE version = 1`,
	).Scan(&storedChecksum); err != nil {
		t.Fatalf("read stored checksum: %v", err)
	}
	if storedChecksum != v1LF.Checksum {
		t.Fatalf("stored checksum = %s, want %s", storedChecksum, v1LF.Checksum)
	}
	var probeCount int
	if err := db.Reader().QueryRowContext(
		context.Background(),
		`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'crlf_upgrade_probe'`,
	).Scan(&probeCount); err != nil {
		t.Fatalf("check upgraded table: %v", err)
	}
	if probeCount != 1 {
		t.Fatalf("crlf_upgrade_probe count = %d, want 1", probeCount)
	}
}

func TestMigrateRefusesNewerDatabase(t *testing.T) {
	env := newTestEnv(t)
	if err := env.db.WriteTx(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.ExecContext(
			context.Background(),
			`INSERT INTO schema_migrations (version, name, checksum, applied_at_ms) VALUES (99, 'future', 'abc', 1)`,
		)
		return err
	}); err != nil {
		t.Fatalf("insert future migration: %v", err)
	}
	if err := Migrate(context.Background(), env.db); !errors.Is(err, platform.ErrDatabaseNewer) {
		t.Fatalf("Migrate() error = %v, want ErrDatabaseNewer", err)
	}
}

func TestMigrateRejectsChecksumMismatch(t *testing.T) {
	env := newTestEnv(t)
	if err := env.db.WriteTx(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.ExecContext(
			context.Background(),
			`UPDATE schema_migrations SET checksum = 'tampered' WHERE version = 1`,
		)
		return err
	}); err != nil {
		t.Fatalf("tamper migration checksum: %v", err)
	}
	if err := Migrate(context.Background(), env.db); !errors.Is(err, platform.ErrMigrationChecksum) {
		t.Fatalf("Migrate() error = %v, want ErrMigrationChecksum", err)
	}
}

func TestMigrateSetRollsBackFailedMigrationTransaction(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rollback.db")
	db, err := Open(context.Background(), path)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer db.Close()

	migrations := []migration{
		{
			Version:  1,
			Name:     "base",
			Checksum: "one",
			SQL: `CREATE TABLE schema_migrations (
				version INTEGER PRIMARY KEY, name TEXT NOT NULL, checksum TEXT NOT NULL, applied_at_ms INTEGER NOT NULL
			);
			CREATE TABLE rollback_probe (id TEXT PRIMARY KEY);`,
		},
		{
			Version:  2,
			Name:     "broken",
			Checksum: "two",
			SQL: `CREATE TABLE second_probe (id TEXT PRIMARY KEY);
			INSERT INTO missing_table (id) VALUES ('x');`,
		},
	}
	fixedNow := func() time.Time { return time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC) }
	err = migrateSet(context.Background(), db, migrations, fixedNow)
	if err == nil || !errors.Is(err, platform.ErrMigrationFailed) {
		t.Fatalf("migrateSet() error = %v, want ErrMigrationFailed", err)
	}

	for _, name := range []string{"schema_migrations", "rollback_probe", "second_probe"} {
		var count int
		if err := db.Reader().QueryRowContext(
			context.Background(),
			`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`,
			name,
		).Scan(&count); err != nil {
			t.Fatalf("check %s after rollback: %v", name, err)
		}
		if count != 0 {
			t.Fatalf("table %s exists after failed migration transaction", name)
		}
	}
}

func TestBootstrapIsIdempotentAndPersistsAcrossReopen(t *testing.T) {
	env := newTestEnv(t)
	first := env.principal
	if first.Workspace.ID == "" || first.User.ID == "" || first.Membership.WorkspaceID != first.Workspace.ID ||
		first.Workspace.Name != "Flanker" {
		t.Fatalf("unexpected bootstrap principal: %+v", first)
	}

	second, err := env.bootstrapper.Run(context.Background())
	if err != nil {
		t.Fatalf("second bootstrap error = %v", err)
	}
	if second.Workspace.ID != first.Workspace.ID || second.User.ID != first.User.ID {
		t.Fatalf("bootstrap IDs changed: first=%+v second=%+v", first, second)
	}

	for _, table := range []string{"workspaces", "users", "workspace_members"} {
		var count int
		if err := env.db.Reader().QueryRowContext(context.Background(), `SELECT count(*) FROM `+table).Scan(&count); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		if count != 1 {
			t.Fatalf("%s count = %d, want 1", table, count)
		}
	}

	reopened := env.reopen()
	third, err := reopened.bootstrapper.Run(context.Background())
	if err != nil {
		t.Fatalf("bootstrap after reopen error = %v", err)
	}
	if third.Workspace.ID != first.Workspace.ID || third.User.ID != first.User.ID {
		t.Fatalf("bootstrap IDs changed after reopen: got %+v, want %+v", third, first)
	}
	if third.Workspace.Status != "active" || third.Membership.Role != "owner" || third.Membership.Status != "active" {
		t.Fatalf("unexpected bootstrap state: %+v", third)
	}

	var wsStatus, role, memberStatus string
	if err := reopened.db.Reader().QueryRowContext(
		context.Background(),
		`SELECT w.status, wm.role, wm.status
		 FROM workspaces w JOIN workspace_members wm ON wm.workspace_id = w.id
		 WHERE w.id = ?`,
		first.Workspace.ID.String(),
	).Scan(&wsStatus, &role, &memberStatus); err != nil {
		t.Fatalf("read bootstrap rows: %v", err)
	}
	if wsStatus != "active" || role != "owner" || memberStatus != "active" {
		t.Fatalf("bootstrap rows = %q/%q/%q", wsStatus, role, memberStatus)
	}
}

func TestBootstrapMigratesLegacyDefaultWorkspaceName(t *testing.T) {
	env := newTestEnv(t)
	if err := env.db.WriteTx(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.ExecContext(
			context.Background(),
			`UPDATE workspaces SET name = 'FLANKER', revision = 2, updated_at_ms = 1234 WHERE id = ?`,
			env.principal.Workspace.ID.String(),
		)
		return err
	}); err != nil {
		t.Fatalf("seed legacy workspace name: %v", err)
	}

	principal, err := env.bootstrapper.Run(context.Background())
	if err != nil {
		t.Fatalf("bootstrap legacy workspace: %v", err)
	}
	if principal.Workspace.Name != "Flanker" || principal.Workspace.Revision != 3 {
		t.Fatalf("migrated workspace = %+v", principal.Workspace)
	}

	again, err := env.bootstrapper.Run(context.Background())
	if err != nil {
		t.Fatalf("repeat bootstrap: %v", err)
	}
	if again.Workspace.Name != "Flanker" || again.Workspace.Revision != 3 {
		t.Fatalf("repeated bootstrap changed workspace = %+v", again.Workspace)
	}
}

func TestInitialMigrationCreatesDraftIndexes(t *testing.T) {
	env := newTestEnv(t)
	expected := []string{
		"ix_workspaces_status",
		"ux_users_email_key",
		"ix_users_status",
		"ix_workspace_members_user",
		"ix_workspace_members_role",
		"ix_todos_due",
		"ix_todos_due_day",
		"ix_todos_owner",
		"ix_todos_updated",
		"ix_todos_active_updated",
		"ix_todos_source",
		"ix_todos_remind",
		"ix_todos_status_label",
		"ix_todo_statuses_bucket",
		"ix_tags_workspace_name",
		"ix_tags_workspace_category",
		"ix_todo_tags_lookup",
		"ix_todo_tags_todo",
		"ix_todo_links_todo",
		"ix_todo_links_target",
		"ix_todo_activities_todo",
		"ix_todo_activities_actor",
		"ix_outbox_pending",
		"ix_outbox_workspace_topic",
		"ix_todo_reminders_due",
		"ix_todo_reminders_todo",
	}
	for _, name := range expected {
		var count int
		if err := env.db.Reader().QueryRowContext(
			context.Background(),
			`SELECT count(*) FROM sqlite_master WHERE type = 'index' AND name = ?`,
			name,
		).Scan(&count); err != nil {
			t.Fatalf("check index %s: %v", name, err)
		}
		if count != 1 {
			t.Fatalf("index %s count = %d, want 1", name, count)
		}
	}
}

func TestCompositeWorkspaceConstraintsRejectCrossWorkspaceAssociations(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	other := env.newOtherPrincipal("constraint-other")

	ownTodo, err := env.todoService.Create(ctx, env.principal, todo.CreateInput{Title: "Own Todo"})
	if err != nil {
		t.Fatalf("create own Todo: %v", err)
	}
	otherTodo, err := env.todoService.Create(ctx, other, todo.CreateInput{Title: "Other Todo"})
	if err != nil {
		t.Fatalf("create other Todo: %v", err)
	}
	ownTags, err := env.tagService.Ensure(ctx, env.principal, []string{"OwnTag"})
	if err != nil {
		t.Fatalf("ensure own tag: %v", err)
	}
	otherTags, err := env.tagService.Ensure(ctx, other, []string{"OtherTag"})
	if err != nil {
		t.Fatalf("ensure other tag: %v", err)
	}

	err = env.db.WriteTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(
			ctx,
			`INSERT INTO todo_tags (workspace_id, todo_id, tag_id, created_at_ms) VALUES (?, ?, ?, ?)`,
			env.principal.WorkspaceID().String(),
			ownTodo.ID.String(),
			otherTags[0].ID.String(),
			platform.UnixMillis(env.clock.Now()),
		)
		return err
	})
	if err == nil {
		t.Fatal("composite FK allowed own Todo to reference another workspace's tag")
	}

	err = env.db.WriteTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(
			ctx,
			`INSERT INTO todo_tags (workspace_id, todo_id, tag_id, created_at_ms) VALUES (?, ?, ?, ?)`,
			other.WorkspaceID().String(),
			otherTodo.ID.String(),
			ownTags[0].ID.String(),
			platform.UnixMillis(env.clock.Now()),
		)
		return err
	})
	if err == nil {
		t.Fatal("composite FK allowed other Todo to reference own workspace's tag")
	}

	err = env.db.WriteTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(
			ctx,
			`UPDATE todos SET owner_user_id = ? WHERE workspace_id = ? AND id = ?`,
			other.User.ID.String(),
			env.principal.WorkspaceID().String(),
			ownTodo.ID.String(),
		)
		return err
	})
	if err == nil {
		t.Fatal("composite owner FK allowed another workspace's user as owner")
	}

}

func TestMemoryOpenUsesIsolatedSharedCacheInstances(t *testing.T) {
	ctx := context.Background()
	dsn1, err := buildDSN(":memory:", true)
	if err != nil {
		t.Fatalf("buildDSN() error = %v", err)
	}
	dsn2, err := buildDSN(":memory:", true)
	if err != nil {
		t.Fatalf("buildDSN() error = %v", err)
	}
	if dsn1 == dsn2 {
		t.Fatalf("memory DSNs are not unique per open: %q", dsn1)
	}
	for _, dsn := range []string{dsn1, dsn2} {
		if !strings.Contains(dsn, "cache=shared") || !strings.Contains(dsn, "mode=memory") {
			t.Fatalf("memory DSN %q is missing shared in-memory URI parameters", dsn)
		}
	}

	clock := newTestClock()
	openMemory := func() (*DB, identity.Principal, *todo.Service) {
		t.Helper()
		db, err := Open(ctx, ":memory:")
		if err != nil {
			t.Fatalf("Open(:memory:) error = %v", err)
		}
		if err := Migrate(ctx, db); err != nil {
			_ = db.Close()
			t.Fatalf("Migrate(:memory:) error = %v", err)
		}
		ids := platform.NewULIDGeneratorWith(clock.Now, rand.Reader)
		principal, err := identity.NewBootstrapper(NewIdentityStore(db), ids, clock).Run(ctx)
		if err != nil {
			_ = db.Close()
			t.Fatalf("bootstrap memory database: %v", err)
		}
		service := todo.NewService(NewTodoStore(db, ids), ids, clock)
		return db, principal, service
	}

	db1, principal1, service1 := openMemory()
	defer db1.Close()
	db2, principal2, service2 := openMemory()
	defer db2.Close()

	if db1.sql.Stats().MaxOpenConnections != 1 || db2.sql.Stats().MaxOpenConnections != 1 {
		t.Fatalf("memory pool max connections = (%d, %d), want (1, 1)",
			db1.sql.Stats().MaxOpenConnections, db2.sql.Stats().MaxOpenConnections)
	}
	if principal1.Workspace.ID == principal2.Workspace.ID {
		t.Fatalf("two :memory: opens shared bootstrap state: workspace %s", principal1.Workspace.ID)
	}

	created, err := service1.Create(ctx, principal1, todo.CreateInput{Title: "First instance only"})
	if err != nil {
		t.Fatalf("Create() in first memory DB error = %v", err)
	}
	if _, err := service2.Get(ctx, principal2, created.ID); !errors.Is(err, platform.ErrNotFound) {
		t.Fatalf("second memory DB saw first instance Todo: %v", err)
	}
	var count1, count2 int
	if err := db1.Reader().QueryRowContext(ctx, `SELECT count(*) FROM todos`).Scan(&count1); err != nil {
		t.Fatalf("count first memory DB todos: %v", err)
	}
	if err := db2.Reader().QueryRowContext(ctx, `SELECT count(*) FROM todos`).Scan(&count2); err != nil {
		t.Fatalf("count second memory DB todos: %v", err)
	}
	if count1 != 1 || count2 != 0 {
		t.Fatalf("memory DB Todo counts = (%d, %d), want (1, 0)", count1, count2)
	}
}

func TestMemoryReadTxAndWriteSerializeWithoutLockedError(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open(:memory:) error = %v", err)
	}
	defer db.Close()
	if err := Migrate(ctx, db); err != nil {
		t.Fatalf("Migrate(:memory:) error = %v", err)
	}
	if db.sql.Stats().MaxOpenConnections != 1 {
		t.Fatalf("memory pool max connections = %d, want 1", db.sql.Stats().MaxOpenConnections)
	}

	clock := newTestClock()
	ids := platform.NewULIDGeneratorWith(clock.Now, rand.Reader)
	principal, err := identity.NewBootstrapper(NewIdentityStore(db), ids, clock).Run(ctx)
	if err != nil {
		t.Fatalf("bootstrap memory database: %v", err)
	}
	service := todo.NewService(NewTodoStore(db, ids), ids, clock)
	created, err := service.Create(ctx, principal, todo.CreateInput{Title: "Memory snapshot"})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	readReady := make(chan struct{})
	readRelease := make(chan struct{})
	readResult := make(chan error, 1)
	go func() {
		readResult <- db.ReadTx(ctx, func(tx *sql.Tx) error {
			item, err := loadActiveTodoWithTags(ctx, tx, principal.WorkspaceID(), created.ID)
			if err != nil {
				return err
			}
			if item.Title != "Memory snapshot" {
				return errors.New("memory read transaction saw unexpected Todo state")
			}
			close(readReady)
			<-readRelease
			return nil
		})
	}()

	select {
	case <-readReady:
	case err := <-readResult:
		t.Fatalf("ReadTx failed before holding the memory connection: %v", err)
	case <-time.After(5 * time.Second):
		close(readRelease)
		t.Fatal("timed out waiting for memory read transaction to start")
	}

	baseWaitCount := db.sql.Stats().WaitCount
	writeResult := make(chan error, 1)
	go func() {
		_, err := service.Update(ctx, principal, created.ID, 1, todo.UpdateInput{
			Title: todo.Some("Memory updated"),
		})
		writeResult <- err
	}()

	deadline := time.Now().Add(5 * time.Second)
	for {
		select {
		case err := <-writeResult:
			close(readRelease)
			<-readResult
			t.Fatalf("write did not serialize behind memory read transaction: %v", err)
		default:
		}
		if db.sql.Stats().WaitCount > baseWaitCount {
			break
		}
		if time.Now().After(deadline) {
			close(readRelease)
			<-readResult
			t.Fatal("timed out waiting for writer to block on the single-connection memory pool")
		}
		time.Sleep(time.Millisecond)
	}

	close(readRelease)
	readErr := <-readResult
	writeErr := <-writeResult
	if readErr != nil {
		t.Fatalf("memory ReadTx error = %v", readErr)
	}
	if writeErr != nil {
		t.Fatalf("memory concurrent Update() error = %v", writeErr)
	}

	current, err := service.Get(ctx, principal, created.ID)
	if err != nil {
		t.Fatalf("Get() after memory write error = %v", err)
	}
	if current.Title != "Memory updated" || current.Revision != 2 {
		t.Fatalf("memory Todo after serialized write = %+v", current)
	}
}

func TestReadTxProvidesSnapshotConsistency(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	created, err := env.todoService.Create(ctx, env.principal, todo.CreateInput{
		Title:    "Snapshot original",
		TagNames: []string{"Before"},
	})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	beforeTag := env.tagsByKey()["before"]
	afterTags, err := env.tagService.Ensure(ctx, env.principal, []string{"After"})
	if err != nil || len(afterTags) != 1 {
		t.Fatalf("Ensure(After) = %+v, err = %v", afterTags, err)
	}

	snapshotReady := make(chan struct{})
	writerDone := make(chan struct{})
	readResult := make(chan error, 1)
	go func() {
		readResult <- env.db.ReadTx(ctx, func(tx *sql.Tx) error {
			first, err := loadActiveTodoWithTags(ctx, tx, env.principal.WorkspaceID(), created.ID)
			if err != nil {
				return err
			}
			if first.Title != "Snapshot original" || len(first.Tags) != 1 || first.Tags[0].ID != beforeTag.ID {
				return errors.New("snapshot initial aggregate read did not match pre-write state")
			}
			close(snapshotReady)
			<-writerDone

			second, err := loadActiveTodoWithTags(ctx, tx, env.principal.WorkspaceID(), created.ID)
			if err != nil {
				return err
			}
			if second.Title != "Snapshot original" || len(second.Tags) != 1 || second.Tags[0].ID != beforeTag.ID {
				return errors.New("read transaction observed a post-snapshot write")
			}
			return nil
		})
	}()

	select {
	case <-snapshotReady:
	case err := <-readResult:
		t.Fatalf("ReadTx failed before establishing snapshot: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for snapshot transaction to establish")
	}

	_, writeErr := env.todoService.Update(ctx, env.principal, created.ID, 1, todo.UpdateInput{
		Title: todo.Some("Snapshot updated"),
		Tags:  todo.Some([]platform.ID{afterTags[0].ID}),
	})
	close(writerDone)
	readErr := <-readResult
	if writeErr != nil {
		t.Fatalf("concurrent Update() error = %v", writeErr)
	}
	if readErr != nil {
		t.Fatalf("ReadTx snapshot error = %v", readErr)
	}

	current, err := env.todoService.Get(ctx, env.principal, created.ID)
	if err != nil {
		t.Fatalf("Get() after snapshot error = %v", err)
	}
	if current.Title != "Snapshot updated" || len(current.Tags) != 1 || current.Tags[0].ID != afterTags[0].ID {
		t.Fatalf("normal read after snapshot = %+v", current)
	}
}
