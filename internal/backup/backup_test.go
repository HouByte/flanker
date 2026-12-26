package backup

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/config"
	"github.com/HouByte/flanker/internal/core"
	"github.com/HouByte/flanker/internal/gateway"
	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/storage/sqlite"
	"github.com/HouByte/flanker/internal/todo"
)

type fixedClock struct{ now time.Time }

func (c fixedClock) Now() time.Time { return c.now }

func TestBackupRestoreRoundTripIncludesWALAndRebuildsProjections(t *testing.T) {
	ctx := context.Background()
	fixedNow := time.Date(2026, 12, 23, 5, 0, 0, 0, time.UTC)
	clock := fixedClock{now: fixedNow}
	dataDir := filepath.Join(t.TempDir(), "data")
	local, err := core.Open(ctx, config.Config{DataDir: dataDir}, core.Options{
		Clock:              clock,
		OutboxPollInterval: time.Hour,
		ReminderInterval:   time.Hour,
	})
	if err != nil {
		t.Fatalf("core.Open() error = %v", err)
	}
	workspaceID := local.Principal().WorkspaceID().String()

	remindAt := fixedNow.Add(2 * time.Hour).UnixMilli()
	createdJSON := invokeCapability(t, local, todo.CapabilityTodoCreate, "backup-create", map[string]any{
		"title":        "端到端备份恢复验证",
		"note":         "最近写入 WAL 的备注",
		"next_action":  "恢复后执行全文检索",
		"priority":     "P1",
		"remind_at_ms": remindAt,
		"tag_names":    []string{"备份", "重要"},
		"source_type":  "manual",
	})
	created := decodeDTO[todo.TodoDTO](t, createdJSON)
	if created.Revision != 1 || created.ID == "" || created.WorkspaceID != workspaceID {
		t.Fatalf("created Todo = %+v", created)
	}
	importantTagID := tagIDByName(t, created.Tags, "重要")

	updatedJSON := invokeCapability(t, local, todo.CapabilityTodoUpdate, "backup-update", map[string]any{
		"todo_id":           created.ID,
		"expected_revision": 1,
		"title":             "端到端备份恢复验证 已更新",
		"note":              "更新后的 WAL 备注",
		"status":            "doing",
	})
	updated := decodeDTO[todo.TodoDTO](t, updatedJSON)
	if updated.Revision != 2 || updated.Status != string(todo.StatusDoing) {
		t.Fatalf("updated Todo = %+v", updated)
	}

	recoveryTagJSON := invokeCapability(t, local, todo.CapabilityTodoCreateTag, "", map[string]any{"name": "恢复验证"})
	recoveryTag := decodeDTO[todo.TagDTO](t, recoveryTagJSON)
	replacedJSON := invokeCapability(t, local, todo.CapabilityTodoReplaceTags, "", map[string]any{
		"todo_id":           created.ID,
		"expected_revision": 2,
		"tag_ids":           []string{recoveryTag.ID, importantTagID},
	})
	replaced := decodeDTO[todo.TodoDTO](t, replacedJSON)
	if replaced.Revision != 3 || len(replaced.Tags) != 2 {
		t.Fatalf("replaced tags Todo = %+v", replaced)
	}

	commentedJSON := invokeCapability(t, local, todo.CapabilityTodoAddActivity, "backup-comment", map[string]any{
		"todo_id":           created.ID,
		"expected_revision": 3,
		"body":              "恢复后仍应看到这条评论",
	})
	commented := decodeDTO[todo.TodoDTO](t, commentedJSON)
	if commented.Revision != 4 {
		t.Fatalf("commented Todo revision = %d, want 4", commented.Revision)
	}

	linkedJSON := invokeCapability(t, local, todo.CapabilityTodoLink, "backup-link", map[string]any{
		"todo_id":           created.ID,
		"expected_revision": 4,
		"relation":          "reference",
		"target_type":       "conversation",
		"target_id":         "thread-backup-1",
		"label_snapshot":    "备份来源会话",
	})
	linked := decodeDTO[todo.LinkResultDTO](t, linkedJSON)
	if linked.Todo.Revision != 5 || linked.Link.LabelSnapshot == nil || *linked.Link.LabelSnapshot != "备份来源会话" {
		t.Fatalf("linked result = %+v", linked)
	}

	completedJSON := invokeCapability(t, local, todo.CapabilityTodoComplete, "", map[string]any{
		"todo_id":           created.ID,
		"expected_revision": 5,
	})
	completed := decodeDTO[todo.TodoDTO](t, completedJSON)
	if completed.Revision != 6 || completed.Status != string(todo.StatusDone) {
		t.Fatalf("completed Todo = %+v", completed)
	}
	reopenedJSON := invokeCapability(t, local, todo.CapabilityTodoReopen, "", map[string]any{
		"todo_id":           created.ID,
		"expected_revision": 6,
	})
	reopened := decodeDTO[todo.TodoDTO](t, reopenedJSON)
	if reopened.Revision != 7 || reopened.Status != string(todo.StatusOpen) {
		t.Fatalf("reopened Todo = %+v", reopened)
	}

	dbPath := filepath.Join(dataDir, "flanker.db")
	walInfo, walErr := os.Stat(dbPath + "-wal")
	if walErr != nil || walInfo.Size() == 0 {
		t.Fatalf("expected a non-empty WAL before backup, info=%v err=%v", walInfo, walErr)
	}

	backupPath := filepath.Join(t.TempDir(), "backup.flanker-backup")
	createdBackup, err := Create(ctx, dbPath, backupPath, CreateOptions{Clock: clock})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if createdBackup.Metadata.SchemaVersion < 1 || createdBackup.Metadata.SnapshotSize <= 0 || createdBackup.Metadata.SnapshotSHA256 == "" {
		t.Fatalf("backup metadata = %+v", createdBackup.Metadata)
	}
	assertOwnerOnlyBackup(t, backupPath)
	if _, err := Create(ctx, dbPath, backupPath, CreateOptions{Clock: clock}); !errors.Is(err, ErrBackupExists) {
		t.Fatalf("second Create() error = %v, want ErrBackupExists", err)
	}
	verification, err := Verify(ctx, backupPath)
	if err != nil || verification.Integrity != "ok" || verification.Metadata != createdBackup.Metadata {
		t.Fatalf("Verify() = %+v, err=%v", verification, err)
	}

	// Mutate and delete after the backup so restore must bring the earlier facts back.
	mutatedJSON := invokeCapability(t, local, todo.CapabilityTodoUpdate, "backup-mutate", map[string]any{
		"todo_id":           created.ID,
		"expected_revision": 7,
		"title":             "备份后被修改",
	})
	mutated := decodeDTO[todo.TodoDTO](t, mutatedJSON)
	deletedJSON := invokeCapability(t, local, todo.CapabilityTodoDelete, "", map[string]any{
		"todo_id":           created.ID,
		"expected_revision": mutated.Revision,
	})
	deleted := decodeDTO[todo.DeleteTodoDTO](t, deletedJSON)
	if !deleted.Deleted {
		t.Fatalf("delete result = %+v", deleted)
	}
	shutdownCore(t, local)

	fingerprintBefore := databaseFingerprint(t, dbPath)
	corruptPath := filepath.Join(t.TempDir(), "corrupt.flanker-backup")
	corruptBytes, err := os.ReadFile(backupPath)
	if err != nil {
		t.Fatalf("read backup: %v", err)
	}
	corruptBytes[len(corruptBytes)-1] ^= 0xff
	if err := os.WriteFile(corruptPath, corruptBytes, 0o600); err != nil {
		t.Fatalf("write corrupt backup: %v", err)
	}
	if _, err := Restore(ctx, corruptPath, dbPath, RestoreOptions{Clock: clock}); !errors.Is(err, ErrInvalidBackup) {
		t.Fatalf("Restore(corrupt) error = %v, want ErrInvalidBackup", err)
	}
	assertFingerprintUnchanged(t, dbPath, fingerprintBefore)

	foreignDB := filepath.Join(t.TempDir(), "foreign.sqlite")
	foreign, err := sqlite.Open(ctx, foreignDB)
	if err != nil {
		t.Fatalf("open foreign SQLite: %v", err)
	}
	if err := foreign.WriteTx(ctx, func(tx *sql.Tx) error {
		_, execErr := tx.ExecContext(ctx, `CREATE TABLE unrelated (id TEXT PRIMARY KEY, value TEXT NOT NULL)`)
		return execErr
	}); err != nil {
		t.Fatalf("create foreign table: %v", err)
	}
	if err := foreign.Close(); err != nil {
		t.Fatalf("close foreign SQLite: %v", err)
	}
	foreignBackup := filepath.Join(t.TempDir(), "foreign.flanker-backup")
	writeContainerFromDatabase(t, foreignDB, foreignBackup, 1)
	if _, err := Restore(ctx, foreignBackup, dbPath, RestoreOptions{Clock: clock}); !errors.Is(err, ErrInvalidBackup) {
		t.Fatalf("Restore(foreign) error = %v, want ErrInvalidBackup", err)
	}
	assertFingerprintUnchanged(t, dbPath, fingerprintBefore)

	latestVersion, err := sqlite.LatestMigrationVersion()
	if err != nil {
		t.Fatalf("LatestMigrationVersion() error = %v", err)
	}
	newerBackup := filepath.Join(t.TempDir(), "newer.flanker-backup")
	writeContainerFromDatabase(t, dbPath, newerBackup, latestVersion+1)
	if _, err := Restore(ctx, newerBackup, dbPath, RestoreOptions{Clock: clock}); !errors.Is(err, platform.ErrDatabaseNewer) {
		t.Fatalf("Restore(newer) error = %v, want ErrDatabaseNewer", err)
	}
	assertFingerprintUnchanged(t, dbPath, fingerprintBefore)

	restored, err := Restore(ctx, backupPath, dbPath, RestoreOptions{Clock: clock})
	if err != nil {
		t.Fatalf("Restore() error = %v", err)
	}
	if restored.Migrated || restored.SchemaVersion != latestVersion || restored.RollbackDir == "" || restored.RollbackBackup == "" {
		t.Fatalf("Restore() result = %+v", restored)
	}
	if !restored.RebuiltSearch || !restored.RebuiltReminders {
		t.Fatalf("restore projections were not rebuilt: %+v", restored)
	}
	if _, err := Verify(ctx, restored.RollbackBackup); err != nil {
		t.Fatalf("Verify(rollback backup) error = %v", err)
	}
	if runtime.GOOS != "windows" {
		if info, statErr := os.Stat(restored.RollbackDir); statErr != nil || info.Mode().Perm() != 0o700 {
			t.Fatalf("rollback dir mode = %v, err=%v", info, statErr)
		}
	}
	rollbackRaw := filepath.Join(restored.RollbackDir, filepath.Base(dbPath))
	assertRawTodoState(t, rollbackRaw, "备份后被修改", true)

	restoredDB, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open restored database: %v", err)
	}
	if err := sqlite.CheckIntegrity(ctx, restoredDB); err != nil {
		t.Fatalf("restored integrity check: %v", err)
	}
	if err := sqlite.ValidateRequiredSchema(ctx, restoredDB, latestVersion); err != nil {
		t.Fatalf("restored schema validation: %v", err)
	}
	assertRestoredFacts(t, ctx, restoredDB, created.ID, remindAt)
	snapshotReminders := reminderRows(t, ctx, restoredDB)
	reminderStore := sqlite.NewReminderStore(restoredDB, platform.NewULIDGenerator())
	if _, err := reminderStore.Rebuild(ctx, fixedNow); err != nil {
		t.Fatalf("first reminder rebuild: %v", err)
	}
	if _, err := reminderStore.Rebuild(ctx, fixedNow); err != nil {
		t.Fatalf("second reminder rebuild: %v", err)
	}
	if got := reminderRows(t, ctx, restoredDB); !reflect.DeepEqual(got, snapshotReminders) {
		t.Fatalf("reminder rebuild changed rows: before=%v after=%v", snapshotReminders, got)
	}
	if err := restoredDB.Close(); err != nil {
		t.Fatalf("close restored database: %v", err)
	}
	assertOwnerOnlyDatabase(t, dbPath)

	reopenedCore, err := core.Open(ctx, config.Config{DataDir: dataDir}, core.Options{Clock: clock})
	if err != nil {
		t.Fatalf("reopen restored core: %v", err)
	}
	defer shutdownCore(t, reopenedCore)
	page := decodeDTO[todo.TodoPageDTO](t, invokeCapability(t, reopenedCore, todo.CapabilityTodoList, "", map[string]any{
		"q": "端到端备份",
	}))
	if len(page.Items) != 1 || page.Items[0].ID != created.ID {
		t.Fatalf("restored FTS search page = %+v", page)
	}
	detail := decodeDTO[todo.TodoDetailDTO](t, invokeCapability(t, reopenedCore, todo.CapabilityTodoGet, "", map[string]any{
		"todo_id":       created.ID,
		"include_links": true,
	}))
	if detail.Revision != 7 || detail.Note == nil || *detail.Note != "更新后的 WAL 备注" {
		t.Fatalf("restored detail = %+v", detail)
	}
	if detail.Links == nil || len(*detail.Links) != 1 || (*detail.Links)[0].TargetID != "thread-backup-1" {
		t.Fatalf("restored links = %+v", detail.Links)
	}
}

func TestRestoreFromPreviousSchemaMigratesAndPreservesData(t *testing.T) {
	ctx := context.Background()
	clock := fixedClock{now: time.Date(2026, 12, 23, 6, 0, 0, 0, time.UTC)}
	dataDir := filepath.Join(t.TempDir(), "old-data")
	local, err := core.Open(ctx, config.Config{DataDir: dataDir}, core.Options{Clock: clock})
	if err != nil {
		t.Fatalf("core.Open() error = %v", err)
	}
	created := decodeDTO[todo.TodoDTO](t, invokeCapability(t, local, todo.CapabilityTodoCreate, "old-schema-create", map[string]any{
		"title": "旧版本备份迁移",
	}))
	shutdownCore(t, local)

	dbPath := filepath.Join(dataDir, "flanker.db")
	oldDB, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open database for downgrade: %v", err)
	}
	if err := oldDB.WriteTx(ctx, func(tx *sql.Tx) error {
		for _, statement := range []string{
			`DROP INDEX IF EXISTS ux_outbox_workspace_sequence`,
			`DROP INDEX IF EXISTS ux_outbox_global_sequence`,
			`DROP INDEX IF EXISTS ix_outbox_pending_workspace_sequence`,
			`ALTER TABLE outbox_events DROP COLUMN sequence`,
			`DROP INDEX IF EXISTS ix_todos_status_label`,
			`DROP INDEX IF EXISTS ix_todo_statuses_bucket`,
			`DROP INDEX IF EXISTS ix_tags_workspace_category`,
			`DROP INDEX IF EXISTS ix_tags_workspace_order`,
			`DROP TABLE IF EXISTS tag_order_state`,
			`ALTER TABLE tags DROP COLUMN sort_order`,
			`ALTER TABLE todos DROP COLUMN status_label_id`,
			`DROP TABLE IF EXISTS todo_statuses`,
			`DROP TABLE IF EXISTS model_usage_records`,
			`DROP TABLE IF EXISTS model_provider_catalog_cache`,
			`DROP TABLE IF EXISTS model_verification_runs`,
			`DROP TABLE IF EXISTS model_slot_assignments`,
			`DROP TABLE IF EXISTS model_bindings`,
			`DROP TABLE IF EXISTS model_connections`,
			`ALTER TABLE tags DROP COLUMN category_name`,
			`ALTER TABLE tags DROP COLUMN category_key`,
			`ALTER TABLE tags DROP COLUMN color`,
			`DELETE FROM schema_migrations WHERE version >= 5`,
		} {
			if _, err := tx.ExecContext(ctx, statement); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("downgrade schema to version 4: %v", err)
	}
	if err := sqlite.Checkpoint(ctx, oldDB); err != nil {
		t.Fatalf("checkpoint old schema: %v", err)
	}
	if err := oldDB.Close(); err != nil {
		t.Fatalf("close old schema database: %v", err)
	}

	backupPath := filepath.Join(t.TempDir(), "v4.flanker-backup")
	oldBackup, err := Create(ctx, dbPath, backupPath, CreateOptions{Clock: clock})
	if err != nil {
		t.Fatalf("Create(v4) error = %v", err)
	}
	if oldBackup.Metadata.SchemaVersion != 4 {
		t.Fatalf("v4 backup schema = %d, want 4", oldBackup.Metadata.SchemaVersion)
	}
	latestVersion, err := sqlite.LatestMigrationVersion()
	if err != nil {
		t.Fatalf("LatestMigrationVersion() error = %v", err)
	}

	restoredDir := filepath.Join(t.TempDir(), "restored-data")
	restoredPath := filepath.Join(restoredDir, "flanker.db")
	result, err := Restore(ctx, backupPath, restoredPath, RestoreOptions{Clock: clock})
	if err != nil {
		t.Fatalf("Restore(v4) error = %v", err)
	}
	if !result.Migrated || result.SchemaVersion != latestVersion {
		t.Fatalf("Restore(v4) result = %+v, want migrated to %d", result, latestVersion)
	}
	restoredCore, err := core.Open(ctx, config.Config{DataDir: restoredDir}, core.Options{Clock: clock})
	if err != nil {
		t.Fatalf("open migrated core: %v", err)
	}
	defer shutdownCore(t, restoredCore)
	found := decodeDTO[todo.TodoDTO](t, invokeCapability(t, restoredCore, todo.CapabilityTodoGet, "", map[string]any{"todo_id": created.ID}))
	if found.Title != "旧版本备份迁移" || found.Revision != 1 {
		t.Fatalf("migrated Todo = %+v", found)
	}
	shutdownCore(t, restoredCore)

	verified, err := sqlite.Open(ctx, restoredPath)
	if err != nil {
		t.Fatalf("open migrated database: %v", err)
	}
	defer verified.Close()
	var firstSequence, lastSequence, count int
	if err := verified.Reader().QueryRowContext(ctx, `SELECT min(sequence), max(sequence), count(*) FROM outbox_events`).Scan(&firstSequence, &lastSequence, &count); err != nil {
		t.Fatalf("query backfilled outbox sequences: %v", err)
	}
	if count == 0 || firstSequence != 1 || lastSequence != count {
		t.Fatalf("outbox sequences = %d..%d count=%d, want contiguous from 1", firstSequence, lastSequence, count)
	}
}

func TestRestoreRollsBackInstalledReplacementOnFailure(t *testing.T) {
	ctx := context.Background()
	clock := fixedClock{now: time.Date(2026, 12, 23, 7, 0, 0, 0, time.UTC)}
	dataDir := filepath.Join(t.TempDir(), "rollback-data")
	local, err := core.Open(ctx, config.Config{DataDir: dataDir}, core.Options{Clock: clock})
	if err != nil {
		t.Fatalf("core.Open() error = %v", err)
	}
	created := decodeDTO[todo.TodoDTO](t, invokeCapability(t, local, todo.CapabilityTodoCreate, "rollback-create", map[string]any{
		"title": "回滚测试原始值",
	}))
	shutdownCore(t, local)

	dbPath := filepath.Join(dataDir, "flanker.db")
	backupPath := filepath.Join(t.TempDir(), "rollback.flanker-backup")
	if _, err := Create(ctx, dbPath, backupPath, CreateOptions{Clock: clock}); err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	stateCore, err := core.Open(ctx, config.Config{DataDir: dataDir}, core.Options{Clock: clock})
	if err != nil {
		t.Fatalf("reopen core for current state: %v", err)
	}
	invokeCapability(t, stateCore, todo.CapabilityTodoUpdate, "rollback-update", map[string]any{
		"todo_id":           created.ID,
		"expected_revision": 1,
		"title":             "当前安全状态",
	})
	shutdownCore(t, stateCore)

	injected := errors.New("injected post-install failure")
	if _, err := restore(ctx, backupPath, dbPath, RestoreOptions{Clock: clock}, restoreHooks{
		afterInstall: func() error { return injected },
	}); !errors.Is(err, injected) {
		t.Fatalf("restore() error = %v, want injected failure", err)
	}

	checkCore, err := core.Open(ctx, config.Config{DataDir: dataDir}, core.Options{Clock: clock})
	if err != nil {
		t.Fatalf("open database after rollback: %v", err)
	}
	defer shutdownCore(t, checkCore)
	page := decodeDTO[todo.TodoPageDTO](t, invokeCapability(t, checkCore, todo.CapabilityTodoList, "", map[string]any{}))
	if len(page.Items) != 1 || page.Items[0].Title != "当前安全状态" || page.Items[0].Revision != 2 {
		t.Fatalf("rolled back Todo page = %+v", page)
	}
	verifyDB, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open rolled back database: %v", err)
	}
	defer verifyDB.Close()
	if err := sqlite.CheckIntegrity(ctx, verifyDB); err != nil {
		t.Fatalf("rolled back database integrity: %v", err)
	}
}

func TestBackupRejectsMissingSource(t *testing.T) {
	// Missing sources must never create an empty database.
	ctx := context.Background()
	dir := t.TempDir()
	source := filepath.Join(dir, "missing.db")
	destination := filepath.Join(dir, "backup.flanker-backup")
	if _, err := Create(ctx, source, destination, CreateOptions{}); err == nil {
		t.Fatal("Create() accepted a missing source database")
	}
	if _, err := os.Stat(source); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Create() created missing source file: stat err=%v", err)
	}
	if _, err := os.Stat(destination); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Create() created destination after source error: stat err=%v", err)
	}
}

func invokeCapability(t *testing.T, local *core.Core, capabilityName, idempotencyKey string, input any) json.RawMessage {
	t.Helper()
	encodedInput, err := json.Marshal(input)
	if err != nil {
		t.Fatalf("marshal %s input: %v", capabilityName, err)
	}
	requestID := fmt.Sprintf("req-backup-%s-%d", strings.ReplaceAll(capabilityName, ".", "-"), time.Now().UnixNano())
	envelope := local.InvokeJSON(context.Background(), mustMarshalJSON(t, gateway.Request{
		RequestID:      requestID,
		WorkspaceID:    local.Principal().WorkspaceID().String(),
		Capability:     capabilityName,
		IdempotencyKey: idempotencyKey,
		Input:          encodedInput,
	}), requestID)
	if envelope.Error != nil {
		t.Fatalf("%s error = %+v", capabilityName, envelope.Error)
	}
	return envelope.Data
}

func mustMarshalJSON(t *testing.T, value any) []byte {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal JSON: %v", err)
	}
	return encoded
}

func decodeDTO[T any](t *testing.T, raw json.RawMessage) T {
	t.Helper()
	var result T
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatalf("decode DTO %s: %v", raw, err)
	}
	return result
}

func tagIDByName(t *testing.T, tags []todo.TagDTO, name string) string {
	t.Helper()
	for _, tag := range tags {
		if tag.Name == name {
			return tag.ID
		}
	}
	t.Fatalf("tag %q not found in %+v", name, tags)
	return ""
}

func shutdownCore(t *testing.T, local *core.Core) {
	t.Helper()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := local.Shutdown(shutdownCtx); err != nil {
		t.Fatalf("core.Shutdown() error = %v", err)
	}
}

func assertOwnerOnlyBackup(t *testing.T, path string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		return
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat backup: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("backup permissions = %o, want 600", info.Mode().Perm())
	}
}

func assertOwnerOnlyDatabase(t *testing.T, path string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		return
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat database: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("database permissions = %o, want 600", info.Mode().Perm())
	}
}

type fileFingerprint struct {
	Exists bool
	Hash   string
	Mode   os.FileMode
}

func databaseFingerprint(t *testing.T, dbPath string) map[string]fileFingerprint {
	t.Helper()
	result := make(map[string]fileFingerprint)
	for _, suffix := range []string{"", "-wal", "-shm"} {
		path := dbPath + suffix
		info, err := os.Stat(path)
		if errors.Is(err, os.ErrNotExist) {
			result[suffix] = fileFingerprint{}
			continue
		}
		if err != nil {
			t.Fatalf("stat %s: %v", path, err)
		}
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		sum := sha256.Sum256(content)
		result[suffix] = fileFingerprint{Exists: true, Hash: hex.EncodeToString(sum[:]), Mode: info.Mode().Perm()}
	}
	return result
}

func assertFingerprintUnchanged(t *testing.T, dbPath string, before map[string]fileFingerprint) {
	t.Helper()
	after := databaseFingerprint(t, dbPath)
	if !reflect.DeepEqual(after, before) {
		t.Fatalf("active database changed after rejected restore: before=%v after=%v", before, after)
	}
}

func writeContainerFromDatabase(t *testing.T, dbPath, containerPath string, schemaVersion int) {
	t.Helper()
	info, err := os.Stat(dbPath)
	if err != nil {
		t.Fatalf("stat snapshot source: %v", err)
	}
	checksum, err := hashFile(dbPath)
	if err != nil {
		t.Fatalf("hash snapshot source: %v", err)
	}
	metadata := Metadata{
		FormatVersion:  FormatVersion,
		SchemaVersion:  schemaVersion,
		SnapshotSize:   info.Size(),
		SnapshotSHA256: checksum,
		CreatedAtMs:    1_800_000_000_000,
		Producer:       "test",
	}
	if err := writeContainer(containerPath, metadata, dbPath); err != nil {
		t.Fatalf("writeContainer(): %v", err)
	}
}

func assertRawTodoState(t *testing.T, dbPath, title string, deleted bool) {
	t.Helper()
	db, err := sqlite.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("open raw database %s: %v", dbPath, err)
	}
	defer db.Close()
	var storedTitle string
	var deletedAt sql.NullInt64
	if err := db.Reader().QueryRowContext(
		context.Background(),
		`SELECT title, deleted_at_ms FROM todos ORDER BY created_at_ms DESC LIMIT 1`,
	).Scan(&storedTitle, &deletedAt); err != nil {
		t.Fatalf("query raw Todo state: %v", err)
	}
	if storedTitle != title || deletedAt.Valid != deleted {
		t.Fatalf("raw Todo state = title %q deleted=%v, want %q deleted=%v", storedTitle, deletedAt.Valid, title, deleted)
	}
}

func assertRestoredFacts(t *testing.T, ctx context.Context, db *sqlite.DB, todoID string, remindAt int64) {
	t.Helper()
	var deletedAt sql.NullInt64
	var storedTitle string
	var storedRemindAt int64
	if err := db.Reader().QueryRowContext(
		ctx,
		`SELECT title, remind_at_ms, deleted_at_ms FROM todos WHERE id = ?`,
		todoID,
	).Scan(&storedTitle, &storedRemindAt, &deletedAt); err != nil {
		t.Fatalf("query restored Todo: %v", err)
	}
	if storedTitle != "端到端备份恢复验证 已更新" || storedRemindAt != remindAt || deletedAt.Valid {
		t.Fatalf("restored Todo row = title %q remind %d deleted=%v", storedTitle, storedRemindAt, deletedAt.Valid)
	}

	var tagNames []string
	rows, err := db.Reader().QueryContext(
		ctx,
		`SELECT tg.name FROM todo_tags tt JOIN tags tg ON tg.workspace_id = tt.workspace_id AND tg.id = tt.tag_id WHERE tt.todo_id = ? ORDER BY tg.name`,
		todoID,
	)
	if err != nil {
		t.Fatalf("query restored tags: %v", err)
	}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			t.Fatalf("scan restored tag: %v", err)
		}
		tagNames = append(tagNames, name)
	}
	if err := rows.Close(); err != nil {
		t.Fatalf("close restored tag rows: %v", err)
	}
	if !reflect.DeepEqual(tagNames, []string{"恢复验证", "重要"}) && !reflect.DeepEqual(tagNames, []string{"重要", "恢复验证"}) {
		t.Fatalf("restored tags = %v", tagNames)
	}

	var linkCount int
	if err := db.Reader().QueryRowContext(ctx, `SELECT count(*) FROM todo_links WHERE todo_id = ? AND target_id = ?`, todoID, "thread-backup-1").Scan(&linkCount); err != nil {
		t.Fatalf("count restored links: %v", err)
	}
	if linkCount != 1 {
		t.Fatalf("restored link count = %d, want 1", linkCount)
	}

	activityKinds := make(map[string]bool)
	activityRows, err := db.Reader().QueryContext(ctx, `SELECT kind, body FROM todo_activities WHERE todo_id = ?`, todoID)
	if err != nil {
		t.Fatalf("query restored activities: %v", err)
	}
	foundComment := false
	for activityRows.Next() {
		var kind string
		var body sql.NullString
		if err := activityRows.Scan(&kind, &body); err != nil {
			activityRows.Close()
			t.Fatalf("scan restored activity: %v", err)
		}
		activityKinds[kind] = true
		if body.Valid && body.String == "恢复后仍应看到这条评论" {
			foundComment = true
		}
	}
	if err := activityRows.Close(); err != nil {
		t.Fatalf("close restored activity rows: %v", err)
	}
	for _, kind := range []string{"created", "status_changed", "tags_changed", "comment", "link_added", "completed", "reopened"} {
		if !activityKinds[kind] {
			t.Fatalf("restored activities missing %q: %v", kind, activityKinds)
		}
	}
	if !foundComment {
		t.Fatal("restored comment activity was not found")
	}

	topics := make(map[string]bool)
	sequenceRows, err := db.Reader().QueryContext(ctx, `SELECT sequence, topic FROM outbox_events ORDER BY sequence`)
	if err != nil {
		t.Fatalf("query restored outbox: %v", err)
	}
	expectedSequence := int64(1)
	for sequenceRows.Next() {
		var sequence int64
		var topic string
		if err := sequenceRows.Scan(&sequence, &topic); err != nil {
			sequenceRows.Close()
			t.Fatalf("scan restored outbox: %v", err)
		}
		if sequence != expectedSequence {
			sequenceRows.Close()
			t.Fatalf("outbox sequence = %d, want %d", sequence, expectedSequence)
		}
		expectedSequence++
		topics[topic] = true
	}
	if err := sequenceRows.Close(); err != nil {
		t.Fatalf("close restored outbox rows: %v", err)
	}
	for _, topic := range []string{"todo.created", "todo.updated", "todo.tags-replaced", "todo.activity-added", "todo.completed", "todo.reopened"} {
		if !topics[topic] {
			t.Fatalf("restored outbox missing %q: %v", topic, topics)
		}
	}

	var pendingReminders int
	if err := db.Reader().QueryRowContext(ctx, `SELECT count(*) FROM todo_reminders WHERE todo_id = ? AND remind_at_ms = ? AND status = 'pending'`, todoID, remindAt).Scan(&pendingReminders); err != nil {
		t.Fatalf("query restored reminder projection: %v", err)
	}
	if pendingReminders != 1 {
		t.Fatalf("pending restored reminder count = %d, want 1", pendingReminders)
	}
}

func reminderRows(t *testing.T, ctx context.Context, db *sqlite.DB) []string {
	t.Helper()
	rows, err := db.Reader().QueryContext(ctx, `SELECT id || '|' || status || '|' || remind_at_ms FROM todo_reminders ORDER BY id`)
	if err != nil {
		t.Fatalf("query reminder rows: %v", err)
	}
	defer rows.Close()
	var result []string
	for rows.Next() {
		var row string
		if err := rows.Scan(&row); err != nil {
			t.Fatalf("scan reminder row: %v", err)
		}
		result = append(result, row)
	}
	return result
}

func TestRestoreCrashRecoveryAtEveryRenameBoundary(t *testing.T) {
	cases := []struct {
		name  string
		hooks func() restoreHooks
		crash bool
	}{
		{
			name: "before moving old files",
			hooks: func() restoreHooks {
				return restoreHooks{beforeMoveOld: func() error { return errSimulatedRestoreCrash }}
			},
			crash: true,
		},
		{
			name: "after moving main database file",
			hooks: func() restoreHooks {
				return restoreHooks{afterMoveOldFile: func(string) error { return errSimulatedRestoreCrash }}
			},
			crash: true,
		},
		{
			name: "after moving all old files",
			hooks: func() restoreHooks {
				return restoreHooks{afterMoveOld: func() error { return errSimulatedRestoreCrash }}
			},
			crash: true,
		},
		{
			name: "before installing new database",
			hooks: func() restoreHooks {
				return restoreHooks{beforeInstall: func() error { return errSimulatedRestoreCrash }}
			},
			crash: true,
		},
		{
			name: "after installing new database",
			hooks: func() restoreHooks {
				return restoreHooks{afterInstall: func() error { return errSimulatedRestoreCrash }}
			},
			crash: true,
		},
		{
			name: "crash at verification boundary",
			hooks: func() restoreHooks {
				return restoreHooks{beforeVerify: func() error { return errSimulatedRestoreCrash }}
			},
			crash: true,
		},
		{
			name: "verification failure after install",
			hooks: func() restoreHooks {
				return restoreHooks{beforeVerify: func() error { return errors.New("injected verification failure") }}
			},
			crash: false,
		},
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			fixture := newRestoreCrashFixture(t)
			_, err := restore(ctx, fixture.backupPath, fixture.dbPath, RestoreOptions{Clock: fixture.clock}, tt.hooks())
			if err == nil {
				t.Fatal("restore() succeeded, want injected failure")
			}
			if tt.crash && !errors.Is(err, errSimulatedRestoreCrash) {
				t.Fatalf("restore() error = %v, want simulated crash", err)
			}
			if !tt.crash && !strings.Contains(err.Error(), "injected verification failure") {
				t.Fatalf("restore() error = %v, want verification failure", err)
			}

			journalPath := sqlite.RestoreJournalPath(fixture.dbPath)
			_, journalErr := os.Stat(journalPath)
			if tt.crash {
				if journalErr != nil {
					t.Fatalf("crash left no recovery journal: %v", journalErr)
				}
				if runtime.GOOS != "windows" {
					info, statErr := os.Stat(journalPath)
					if statErr != nil || info.Mode().Perm() != 0o600 {
						t.Fatalf("journal permissions = %v, err=%v", info, statErr)
					}
				}
			} else {
				if !errors.Is(journalErr, os.ErrNotExist) {
					t.Fatalf("journal remained after in-process recovery: err=%v", journalErr)
				}
			}

			// Core.Open is the restart path: it must recover the journal before SQLite can create a new file.
			recovered, openErr := core.Open(ctx, config.Config{DataDir: fixture.dataDir}, core.Options{Clock: fixture.clock})
			if openErr != nil {
				t.Fatalf("core.Open() recovery error = %v", openErr)
			}
			assertCoreTodoTitle(t, recovered, "备份后变化")
			shutdownCore(t, recovered)

			if _, statErr := os.Stat(journalPath); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("recovery journal still exists after Core.Open: %v", statErr)
			}
			integrityDB, err := sqlite.Open(ctx, fixture.dbPath)
			if err != nil {
				t.Fatalf("open recovered database: %v", err)
			}
			if err := sqlite.CheckIntegrity(ctx, integrityDB); err != nil {
				_ = integrityDB.Close()
				t.Fatalf("recovered database integrity: %v", err)
			}
			_ = integrityDB.Close()
		})
	}
}

func TestRestoreEntryRecoversPendingJournalBeforeRestoring(t *testing.T) {
	ctx := context.Background()
	fixture := newRestoreCrashFixture(t)
	if _, err := restore(ctx, fixture.backupPath, fixture.dbPath, RestoreOptions{Clock: fixture.clock}, restoreHooks{
		afterInstall: func() error { return errSimulatedRestoreCrash },
	}); !errors.Is(err, errSimulatedRestoreCrash) {
		t.Fatalf("simulated restore error = %v", err)
	}
	if _, err := os.Stat(sqlite.RestoreJournalPath(fixture.dbPath)); err != nil {
		t.Fatalf("expected pending journal: %v", err)
	}

	result, err := Restore(ctx, fixture.backupPath, fixture.dbPath, RestoreOptions{Clock: fixture.clock})
	if err != nil {
		t.Fatalf("Restore() after pending journal error = %v", err)
	}
	if result.SchemaVersion < 1 {
		t.Fatalf("restored schema version = %d", result.SchemaVersion)
	}
	if _, err := os.Stat(sqlite.RestoreJournalPath(fixture.dbPath)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("journal remains after second restore: %v", err)
	}
	restored, err := core.Open(ctx, config.Config{DataDir: fixture.dataDir}, core.Options{Clock: fixture.clock})
	if err != nil {
		t.Fatalf("core.Open() after second restore: %v", err)
	}
	assertCoreTodoTitle(t, restored, "当前目标")
	shutdownCore(t, restored)
}

func TestRestoreJournalRecordsTargetRollbackAndStage(t *testing.T) {
	ctx := context.Background()
	fixture := newRestoreCrashFixture(t)
	var captured sqlite.RestoreJournal
	_, err := restore(ctx, fixture.backupPath, fixture.dbPath, RestoreOptions{Clock: fixture.clock}, restoreHooks{
		beforeMoveOld: func() error {
			journal, found, readErr := sqlite.ReadRestoreJournal(ctx, fixture.dbPath)
			if readErr != nil {
				return readErr
			}
			if !found {
				return errors.New("restore journal was not written before moving old files")
			}
			captured = journal
			return errSimulatedRestoreCrash
		},
	})
	if !errors.Is(err, errSimulatedRestoreCrash) {
		t.Fatalf("restore() error = %v, want simulated crash", err)
	}
	if captured.Phase != "prepared" || captured.TargetName != filepath.Base(fixture.dbPath) || !captured.HadTarget || !strings.HasPrefix(captured.StageDir, ".flanker-restore-") || !strings.HasPrefix(captured.RollbackDir, filepath.Base(fixture.dbPath)+".rollback-") {
		t.Fatalf("captured journal = %+v", captured)
	}
	if _, err := sqlite.RecoverPendingRestore(ctx, fixture.dbPath); err != nil {
		t.Fatalf("RecoverPendingRestore() error = %v", err)
	}
}

func TestVerifyRejectsMissingRequiredColumnWithValidChecksum(t *testing.T) {
	ctx := context.Background()
	clock := fixedClock{now: time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)}
	dataDir := filepath.Join(t.TempDir(), "source-data")
	local, err := core.Open(ctx, config.Config{DataDir: dataDir}, core.Options{Clock: clock})
	if err != nil {
		t.Fatalf("core.Open() error = %v", err)
	}
	invokeCapability(t, local, todo.CapabilityTodoCreate, "verify-column-create", map[string]any{"title": "列校验"})
	shutdownCore(t, local)

	dbPath := filepath.Join(dataDir, "flanker.db")
	mutatedPath := filepath.Join(t.TempDir(), "mutated.sqlite")
	copyFile(t, dbPath, mutatedPath)
	mutated, err := sqlite.Open(ctx, mutatedPath)
	if err != nil {
		t.Fatalf("open mutated database: %v", err)
	}
	if err := mutated.WriteTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `ALTER TABLE todos DROP COLUMN note`)
		return err
	}); err != nil {
		_ = mutated.Close()
		t.Fatalf("drop todos.note: %v", err)
	}
	if err := sqlite.Checkpoint(ctx, mutated); err != nil {
		_ = mutated.Close()
		t.Fatalf("checkpoint mutated database: %v", err)
	}
	if err := mutated.Close(); err != nil {
		t.Fatalf("close mutated database: %v", err)
	}
	latestVersion, err := sqlite.LatestMigrationVersion()
	if err != nil {
		t.Fatalf("LatestMigrationVersion() error = %v", err)
	}
	backupPath := filepath.Join(t.TempDir(), "missing-column.flanker-backup")
	writeContainerFromDatabase(t, mutatedPath, backupPath, latestVersion)

	if _, err := Verify(ctx, backupPath); !errors.Is(err, ErrInvalidBackup) {
		t.Fatalf("Verify() error = %v, want ErrInvalidBackup", err)
	}
	targetPath := filepath.Join(t.TempDir(), "target", "flanker.db")
	if _, err := Restore(ctx, backupPath, targetPath, RestoreOptions{Clock: clock}); !errors.Is(err, ErrInvalidBackup) {
		t.Fatalf("Restore() error = %v, want ErrInvalidBackup", err)
	}
	if _, err := os.Stat(targetPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Restore() created target after invalid backup: %v", err)
	}
}

type restoreCrashFixture struct {
	dataDir    string
	dbPath     string
	backupPath string
	clock      fixedClock
}

func newRestoreCrashFixture(t *testing.T) restoreCrashFixture {
	t.Helper()
	ctx := context.Background()
	clock := fixedClock{now: time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)}
	dataDir := filepath.Join(t.TempDir(), "data")
	local, err := core.Open(ctx, config.Config{DataDir: dataDir}, core.Options{Clock: clock})
	if err != nil {
		t.Fatalf("core.Open() error = %v", err)
	}
	created := decodeDTO[todo.TodoDTO](t, invokeCapability(t, local, todo.CapabilityTodoCreate, "crash-fixture-create", map[string]any{
		"title": "当前目标",
	}))
	shutdownCore(t, local)

	dbPath := filepath.Join(dataDir, "flanker.db")
	backupPath := filepath.Join(t.TempDir(), "crash-fixture.flanker-backup")
	if _, err := Create(ctx, dbPath, backupPath, CreateOptions{Clock: clock}); err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	current, err := core.Open(ctx, config.Config{DataDir: dataDir}, core.Options{Clock: clock})
	if err != nil {
		t.Fatalf("reopen core for current state: %v", err)
	}
	invokeCapability(t, current, todo.CapabilityTodoUpdate, "crash-fixture-update", map[string]any{
		"todo_id":           created.ID,
		"expected_revision": 1,
		"title":             "备份后变化",
	})
	shutdownCore(t, current)
	return restoreCrashFixture{dataDir: dataDir, dbPath: dbPath, backupPath: backupPath, clock: clock}
}

func assertCoreTodoTitle(t *testing.T, local *core.Core, want string) {
	t.Helper()
	page := decodeDTO[todo.TodoPageDTO](t, invokeCapability(t, local, todo.CapabilityTodoList, "", map[string]any{}))
	if len(page.Items) != 1 || page.Items[0].Title != want {
		t.Fatalf("Todo page = %+v, want one item titled %q", page, want)
	}
}

func copyFile(t *testing.T, source, destination string) {
	t.Helper()
	data, err := os.ReadFile(source)
	if err != nil {
		t.Fatalf("read %s: %v", source, err)
	}
	if err := os.WriteFile(destination, data, 0o600); err != nil {
		t.Fatalf("write %s: %v", destination, err)
	}
}

func TestCoreOpenRefusesToIgnoreCorruptRestoreJournal(t *testing.T) {
	ctx := context.Background()
	fixture := newRestoreCrashFixture(t)
	journalPath := sqlite.RestoreJournalPath(fixture.dbPath)
	if err := os.WriteFile(journalPath, []byte("{corrupt"), 0o600); err != nil {
		t.Fatalf("write corrupt journal: %v", err)
	}
	if _, err := core.Open(ctx, config.Config{DataDir: fixture.dataDir}, core.Options{Clock: fixture.clock}); err == nil {
		t.Fatal("core.Open() ignored a corrupt restore journal")
	}
	if err := os.Remove(journalPath); err != nil {
		t.Fatalf("remove corrupt journal: %v", err)
	}
	recovered, err := core.Open(ctx, config.Config{DataDir: fixture.dataDir}, core.Options{Clock: fixture.clock})
	if err != nil {
		t.Fatalf("core.Open() after journal removal: %v", err)
	}
	assertCoreTodoTitle(t, recovered, "备份后变化")
	shutdownCore(t, recovered)
}
