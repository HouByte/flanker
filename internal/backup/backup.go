package backup

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/HouByte/flanker/internal/fault"
	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/storage/sqlite"
)

const (
	// FormatVersion is the current backup container format.
	FormatVersion = 1
	// FileExtension is the conventional suffix for Flanker backup files.
	FileExtension = ".flanker-backup"

	containerMagic      = "FLNBK001"
	containerHeaderSize = len(containerMagic) + 4
	maxMetadataBytes    = 64 << 10
)

var (
	// ErrInvalidBackup means the container, checksum, or embedded database is invalid.
	ErrInvalidBackup = errors.New("invalid backup")
	// ErrBackupExists means Create refused to overwrite an existing destination.
	ErrBackupExists = errors.New("backup destination already exists")

	errSimulatedRestoreCrash = errors.New("simulated restore crash")
)

type restoreHooks struct {
	beforeMoveOld    func() error
	afterMoveOldFile func(string) error
	afterMoveOld     func() error
	beforeInstall    func() error
	afterInstall     func() error
	beforeVerify     func() error
	afterVerify      func() error
}

type databasePreflight struct {
	SchemaVersion int
	Migrated      bool
}

// Metadata describes one embedded SQLite snapshot without exposing source paths.
type Metadata struct {
	FormatVersion  int    `json:"format_version"`
	SchemaVersion  int    `json:"schema_version"`
	SnapshotSize   int64  `json:"snapshot_size"`
	SnapshotSHA256 string `json:"snapshot_sha256"`
	CreatedAtMs    int64  `json:"created_at_ms"`
	Producer       string `json:"producer"`
}

// CreateOptions overrides the clock used for backup metadata and rollback names.
type CreateOptions struct {
	Clock platform.Clock
}

// CreateResult describes a completed backup.
type CreateResult struct {
	Path     string
	Metadata Metadata
}

// Verification describes a fully validated backup.
type Verification struct {
	Path      string
	Metadata  Metadata
	Integrity string
}

// RestoreOptions overrides clocks and IDs used while preparing a restored database.
type RestoreOptions struct {
	Clock platform.Clock
	IDs   platform.Generator
}

// RestoreResult describes a completed atomic restore.
type RestoreResult struct {
	Backup           Verification
	SchemaVersion    int
	Migrated         bool
	RebuiltSearch    bool
	RebuiltReminders bool
	RollbackDir      string
	RollbackBackup   string
}

// Create writes a checksummed container around a transactionally consistent SQLite snapshot.
func Create(ctx context.Context, sourcePath, destinationPath string, options CreateOptions) (CreateResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if options.Clock == nil {
		options.Clock = platform.SystemClock{}
	}
	if strings.TrimSpace(sourcePath) == "" {
		return CreateResult{}, errors.New("source database path is required")
	}
	if strings.TrimSpace(destinationPath) == "" {
		return CreateResult{}, errors.New("backup destination path is required")
	}

	sourceAbs, err := filepath.Abs(sourcePath)
	if err != nil {
		return CreateResult{}, fault.Wrap(err, "resolve source database path")
	}
	if _, err := sqlite.RecoverPendingRestore(ctx, sourceAbs); err != nil {
		return CreateResult{}, fault.Wrap(err, "recover interrupted database restore before backup")
	}
	destinationAbs, err := filepath.Abs(destinationPath)
	if err != nil {
		return CreateResult{}, fault.Wrap(err, "resolve backup destination path")
	}
	if sourceAbs == destinationAbs {
		return CreateResult{}, fmt.Errorf("%w: %s", ErrBackupExists, destinationAbs)
	}
	info, err := os.Stat(sourceAbs)
	if err != nil {
		return CreateResult{}, fault.Wrap(err, "stat source database")
	}
	if !info.Mode().IsRegular() {
		return CreateResult{}, errors.New("source database is not a regular file")
	}
	if _, err := os.Stat(destinationAbs); err == nil {
		return CreateResult{}, fmt.Errorf("%w: %s", ErrBackupExists, destinationAbs)
	} else if !errors.Is(err, os.ErrNotExist) {
		return CreateResult{}, fault.Wrap(err, "check backup destination")
	}

	parent := filepath.Dir(destinationAbs)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return CreateResult{}, fault.Wrap(err, "create backup parent directory")
	}
	stageDir, err := os.MkdirTemp(parent, ".flanker-backup-*")
	if err != nil {
		return CreateResult{}, fault.Wrap(err, "create backup staging directory")
	}
	defer func() {
		_ = os.RemoveAll(stageDir)
	}()
	if err := os.Chmod(stageDir, 0o700); err != nil {
		return CreateResult{}, fault.Wrap(err, "secure backup staging directory")
	}

	snapshotPath := filepath.Join(stageDir, "snapshot.sqlite")
	sourceDB, err := sqlite.Open(ctx, sourceAbs)
	if err != nil {
		return CreateResult{}, fault.Wrap(err, "open source database for backup")
	}
	vacuumErr := sqlite.VacuumInto(ctx, sourceDB, snapshotPath)
	closeErr := sourceDB.Close()
	if vacuumErr != nil {
		return CreateResult{}, vacuumErr
	}
	if closeErr != nil {
		return CreateResult{}, fault.Wrap(closeErr, "close source database after backup")
	}
	if err := os.Chmod(snapshotPath, 0o600); err != nil {
		return CreateResult{}, fault.Wrap(err, "secure snapshot file")
	}

	schemaVersion, err := validateSnapshot(ctx, snapshotPath)
	if err != nil {
		return CreateResult{}, err
	}
	snapshotInfo, err := os.Stat(snapshotPath)
	if err != nil {
		return CreateResult{}, fault.Wrap(err, "stat backup snapshot")
	}
	checksum, err := hashFile(snapshotPath)
	if err != nil {
		return CreateResult{}, err
	}
	metadata := Metadata{
		FormatVersion:  FormatVersion,
		SchemaVersion:  schemaVersion,
		SnapshotSize:   snapshotInfo.Size(),
		SnapshotSHA256: checksum,
		CreatedAtMs:    platform.UnixMillis(platform.NormalizeTime(options.Clock.Now())),
		Producer:       "flanker-backup/1",
	}
	if err := writeContainer(destinationAbs, metadata, snapshotPath); err != nil {
		return CreateResult{}, err
	}
	if err := syncDir(parent); err != nil {
		return CreateResult{}, err
	}
	return CreateResult{Path: destinationAbs, Metadata: metadata}, nil
}

// Verify checks the container, checksum, SQLite integrity, schema compatibility, and derived projections.
func Verify(ctx context.Context, backupPath string) (Verification, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	absolute, err := filepath.Abs(backupPath)
	if err != nil {
		return Verification{}, fault.Wrap(err, "resolve backup path")
	}
	stageDir, err := os.MkdirTemp("", "flanker-backup-verify-*")
	if err != nil {
		return Verification{}, fault.Wrap(err, "create verification directory")
	}
	defer func() {
		_ = os.RemoveAll(stageDir)
	}()
	if err := os.Chmod(stageDir, 0o700); err != nil {
		return Verification{}, fault.Wrap(err, "secure verification directory")
	}
	snapshotPath := filepath.Join(stageDir, "snapshot.sqlite")
	metadata, err := extractAndHash(absolute, snapshotPath)
	if err != nil {
		return Verification{}, err
	}
	db, err := sqlite.Open(ctx, snapshotPath)
	if err != nil {
		return Verification{}, fault.Wrap(err, "open backup snapshot for verification")
	}
	preflightErr := func() error {
		if _, err := preflightRestoredDatabase(ctx, db, metadata, platform.NewULIDGenerator(), time.Now()); err != nil {
			return err
		}
		return sqlite.Checkpoint(ctx, db)
	}()
	closeErr := db.Close()
	if preflightErr != nil {
		return Verification{}, preflightErr
	}
	if closeErr != nil {
		return Verification{}, fault.Wrap(closeErr, "close verified backup snapshot")
	}
	return Verification{Path: absolute, Metadata: metadata, Integrity: "ok"}, nil
}

// Restore atomically replaces dbPath with a backup after validating, migrating, and rebuilding derived projections.
// The caller must stop the desktop app and standalone server before invoking Restore.
func Restore(ctx context.Context, backupPath, dbPath string, options RestoreOptions) (RestoreResult, error) {
	return restore(ctx, backupPath, dbPath, options, restoreHooks{})
}

func restore(
	ctx context.Context,
	backupPath, dbPath string,
	options RestoreOptions,
	hooks restoreHooks,
) (result RestoreResult, retErr error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if options.Clock == nil {
		options.Clock = platform.SystemClock{}
	}
	if options.IDs == nil {
		options.IDs = platform.NewULIDGenerator()
	}
	if strings.TrimSpace(backupPath) == "" {
		return RestoreResult{}, errors.New("backup path is required")
	}
	if strings.TrimSpace(dbPath) == "" {
		return RestoreResult{}, errors.New("target database path is required")
	}

	backupAbs, err := filepath.Abs(backupPath)
	if err != nil {
		return RestoreResult{}, fault.Wrap(err, "resolve backup path")
	}
	targetAbs, err := filepath.Abs(dbPath)
	if err != nil {
		return RestoreResult{}, fault.Wrap(err, "resolve target database path")
	}
	if backupAbs == targetAbs {
		return RestoreResult{}, errors.New("backup and target database paths must differ")
	}
	if _, err := sqlite.RecoverPendingRestore(ctx, targetAbs); err != nil {
		return RestoreResult{}, fault.Wrap(err, "recover previous interrupted database restore")
	}
	parent := filepath.Dir(targetAbs)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return RestoreResult{}, fault.Wrap(err, "create target database directory")
	}

	stageDir, err := os.MkdirTemp(parent, ".flanker-restore-*")
	if err != nil {
		return RestoreResult{}, fault.Wrap(err, "create restore staging directory")
	}
	defer func() {
		_ = os.RemoveAll(stageDir)
	}()
	if err := os.Chmod(stageDir, 0o700); err != nil {
		return RestoreResult{}, fault.Wrap(err, "secure restore staging directory")
	}
	stagePath := filepath.Join(stageDir, "flanker.db")
	metadata, err := extractAndHash(backupAbs, stagePath)
	if err != nil {
		return RestoreResult{}, err
	}

	latestVersion, err := sqlite.LatestMigrationVersion()
	if err != nil {
		return RestoreResult{}, err
	}
	if metadata.SchemaVersion > latestVersion {
		return RestoreResult{}, fmt.Errorf("%w: backup schema %d, binary supports up to %d", platform.ErrDatabaseNewer, metadata.SchemaVersion, latestVersion)
	}
	if metadata.SchemaVersion < latestVersion {
		return RestoreResult{}, fmt.Errorf("%w: backup schema %d is no longer supported by this build (schema %d)", ErrInvalidBackup, metadata.SchemaVersion, latestVersion)
	}

	stageDB, err := sqlite.Open(ctx, stagePath)
	if err != nil {
		return RestoreResult{}, fault.Wrap(err, "open staging database")
	}
	preflight, err := preflightRestoredDatabase(ctx, stageDB, metadata, options.IDs, options.Clock.Now())
	if err != nil {
		_ = stageDB.Close()
		return RestoreResult{}, err
	}
	if err := sqlite.Checkpoint(ctx, stageDB); err != nil {
		_ = stageDB.Close()
		return RestoreResult{}, fault.Wrap(err, "checkpoint restored database")
	}
	if err := stageDB.Close(); err != nil {
		return RestoreResult{}, fault.Wrap(err, "close restored database stage")
	}
	if err := removeSQLiteSidecars(stagePath); err != nil {
		return RestoreResult{}, fault.Wrap(err, "remove staging SQLite sidecars")
	}
	if err := os.Chmod(stagePath, 0o600); err != nil {
		return RestoreResult{}, fault.Wrap(err, "secure restored database file")
	}
	if err := syncFile(stagePath); err != nil {
		return RestoreResult{}, err
	}

	result = RestoreResult{
		Backup: Verification{
			Path:      backupAbs,
			Metadata:  metadata,
			Integrity: "ok",
		},
		SchemaVersion:    preflight.SchemaVersion,
		Migrated:         preflight.Migrated,
		RebuiltSearch:    true,
		RebuiltReminders: true,
	}

	_, statErr := os.Stat(targetAbs)
	hadTarget := statErr == nil
	if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
		return RestoreResult{}, fault.Wrap(statErr, "inspect target database")
	}
	rollbackDir := ""
	if hadTarget {
		rollbackDir, err = uniqueRollbackDir(targetAbs, options.Clock.Now())
		if err != nil {
			return RestoreResult{}, err
		}
		if err := os.Mkdir(rollbackDir, 0o700); err != nil {
			return RestoreResult{}, fault.Wrap(err, "create rollback directory")
		}
		rollbackBackup := filepath.Join(rollbackDir, "current.flanker-backup")
		if _, backupErr := Create(ctx, targetAbs, rollbackBackup, CreateOptions{Clock: options.Clock}); backupErr == nil {
			result.RollbackBackup = rollbackBackup
		}
		result.RollbackDir = rollbackDir
	}

	journal := sqlite.RestoreJournal{
		RollbackDir: filepath.Base(rollbackDir),
		StageDir:    filepath.Base(stageDir),
		StageFile:   filepath.Base(stagePath),
		HadTarget:   hadTarget,
		CreatedAtMs: platform.UnixMillis(platform.NormalizeTime(options.Clock.Now())),
	}
	if !hadTarget {
		journal.RollbackDir = ""
	}
	if err := sqlite.WriteRestoreJournal(ctx, targetAbs, journal); err != nil {
		return RestoreResult{}, fault.Wrap(err, "write restore journal")
	}
	journalWritten := true
	defer func() {
		if retErr == nil || !journalWritten || errors.Is(retErr, errSimulatedRestoreCrash) {
			return
		}
		if _, recoveryErr := sqlite.RecoverPendingRestore(context.WithoutCancel(ctx), targetAbs); recoveryErr != nil {
			retErr = errors.Join(retErr, fault.Wrap(recoveryErr, "recover failed database restore"))
		}
	}()

	if err := callRestoreHook(hooks.beforeMoveOld); err != nil {
		return result, err
	}
	if hadTarget {
		if err := moveDatabaseFilesToRollback(targetAbs, rollbackDir, hooks.afterMoveOldFile); err != nil {
			return result, err
		}
		if err := syncDir(rollbackDir); err != nil {
			return result, err
		}
		if err := syncDir(parent); err != nil {
			return result, err
		}
	}
	if err := callRestoreHook(hooks.afterMoveOld); err != nil {
		return result, err
	}
	if err := removeSQLiteSidecars(targetAbs); err != nil {
		return result, fault.Wrap(err, "remove stale SQLite sidecars")
	}
	if err := callRestoreHook(hooks.beforeInstall); err != nil {
		return result, err
	}
	if err := os.Rename(stagePath, targetAbs); err != nil {
		return result, fault.Wrap(err, "install restored database")
	}
	if err := syncDir(parent); err != nil {
		return result, err
	}
	if err := callRestoreHook(hooks.afterInstall); err != nil {
		return result, err
	}
	if err := callRestoreHook(hooks.beforeVerify); err != nil {
		return result, err
	}
	if err := verifyInstalledDatabase(ctx, targetAbs, preflight.SchemaVersion); err != nil {
		return result, fault.Wrap(err, "verify installed database")
	}
	if err := callRestoreHook(hooks.afterVerify); err != nil {
		return result, err
	}
	if err := sqlite.RemoveRestoreJournal(ctx, targetAbs); err != nil {
		return result, fault.Wrap(err, "remove restore journal")
	}
	journalWritten = false
	return result, nil
}

func preflightRestoredDatabase(
	ctx context.Context,
	db *sqlite.DB,
	metadata Metadata,
	ids platform.Generator,
	now time.Time,
) (databasePreflight, error) {
	if ids == nil {
		ids = platform.NewULIDGenerator()
	}
	if err := sqlite.CheckIntegrity(ctx, db); err != nil {
		return databasePreflight{}, fmt.Errorf("%w: %v", ErrInvalidBackup, err)
	}
	actualVersion, err := sqlite.DatabaseSchemaVersion(ctx, db)
	if err != nil {
		return databasePreflight{}, err
	}
	if actualVersion != metadata.SchemaVersion {
		return databasePreflight{}, fmt.Errorf("%w: metadata schema %d does not match database schema %d", ErrInvalidBackup, metadata.SchemaVersion, actualVersion)
	}
	latestVersion, err := sqlite.LatestMigrationVersion()
	if err != nil {
		return databasePreflight{}, err
	}
	if actualVersion > latestVersion {
		return databasePreflight{}, fmt.Errorf("%w: database schema %d is newer than binary %d", platform.ErrDatabaseNewer, actualVersion, latestVersion)
	}
	if err := sqlite.ValidateRequiredSchema(ctx, db, actualVersion); err != nil {
		return databasePreflight{}, fmt.Errorf("%w: %v", ErrInvalidBackup, err)
	}

	migrated := false
	restoredVersion := actualVersion
	if actualVersion < latestVersion {
		if err := sqlite.Migrate(ctx, db); err != nil {
			return databasePreflight{}, fault.Wrap(err, "migrate backup database")
		}
		migrated = true
		restoredVersion = latestVersion
		if err := sqlite.ValidateRequiredSchema(ctx, db, restoredVersion); err != nil {
			return databasePreflight{}, fmt.Errorf("%w: %v", ErrInvalidBackup, err)
		}
	}
	if err := sqlite.NewTodoStore(db, ids).RebuildSearch(ctx); err != nil {
		return databasePreflight{}, fmt.Errorf("%w: rebuild search projection: %v", ErrInvalidBackup, err)
	}
	if _, err := sqlite.NewReminderStore(db, ids).Rebuild(ctx, now); err != nil {
		return databasePreflight{}, fmt.Errorf("%w: rebuild reminder projection: %v", ErrInvalidBackup, err)
	}
	if err := sqlite.CheckIntegrity(ctx, db); err != nil {
		return databasePreflight{}, fmt.Errorf("%w: %v", ErrInvalidBackup, err)
	}
	return databasePreflight{SchemaVersion: restoredVersion, Migrated: migrated}, nil
}

func verifyInstalledDatabase(ctx context.Context, dbPath string, expectedVersion int) error {
	db, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		return err
	}
	verifyErr := sqlite.CheckIntegrity(ctx, db)
	if verifyErr == nil {
		var version int
		version, verifyErr = sqlite.DatabaseSchemaVersion(ctx, db)
		if verifyErr == nil && version != expectedVersion {
			verifyErr = fmt.Errorf("installed schema version = %d, want %d", version, expectedVersion)
		}
		if verifyErr == nil {
			verifyErr = sqlite.ValidateRequiredSchema(ctx, db, version)
		}
		if verifyErr == nil {
			verifyErr = sqlite.Checkpoint(ctx, db)
		}
	}
	closeErr := db.Close()
	if verifyErr != nil {
		return verifyErr
	}
	return closeErr
}

func callRestoreHook(hook func() error) error {
	if hook == nil {
		return nil
	}
	return hook()
}

func moveDatabaseFilesToRollback(targetPath, rollbackDir string, afterFile func(string) error) error {
	for _, name := range []string{filepath.Base(targetPath), filepath.Base(targetPath) + "-wal", filepath.Base(targetPath) + "-shm"} {
		source := filepath.Join(filepath.Dir(targetPath), name)
		if _, err := os.Stat(source); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return fault.Wrap(err, "inspect database file for rollback")
		}
		if err := os.Rename(source, filepath.Join(rollbackDir, name)); err != nil {
			return fault.Wrap(err, "move database file to rollback directory")
		}
		if err := syncDir(rollbackDir); err != nil {
			return err
		}
		if err := syncDir(filepath.Dir(targetPath)); err != nil {
			return err
		}
		if afterFile != nil {
			if err := afterFile(name); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateSnapshot(ctx context.Context, snapshotPath string) (int, error) {
	db, err := sqlite.Open(ctx, snapshotPath)
	if err != nil {
		return 0, fault.Wrap(err, "open snapshot for validation")
	}
	defer func() {
		_ = db.Close()
	}()
	if err := sqlite.CheckIntegrity(ctx, db); err != nil {
		return 0, fmt.Errorf("%w: %v", ErrInvalidBackup, err)
	}
	version, err := sqlite.DatabaseSchemaVersion(ctx, db)
	if err != nil {
		return 0, err
	}
	latest, err := sqlite.LatestMigrationVersion()
	if err != nil {
		return 0, err
	}
	if version > latest {
		return 0, fmt.Errorf("%w: database schema %d is newer than binary %d", platform.ErrDatabaseNewer, version, latest)
	}
	if version < latest {
		return 0, fmt.Errorf("%w: database schema %d is no longer supported by this build (schema %d)", ErrInvalidBackup, version, latest)
	}
	if err := sqlite.ValidateRequiredSchema(ctx, db, version); err != nil {
		return 0, fmt.Errorf("%w: %v", ErrInvalidBackup, err)
	}
	return version, nil
}

func writeContainer(destination string, metadata Metadata, snapshotPath string) error {
	metadataBytes, err := json.Marshal(metadata)
	if err != nil {
		return fault.Wrap(err, "encode backup metadata")
	}
	if len(metadataBytes) == 0 || len(metadataBytes) > maxMetadataBytes {
		return errors.New("backup metadata exceeds supported size")
	}
	snapshot, err := os.Open(snapshotPath)
	if err != nil {
		return fault.Wrap(err, "open snapshot for backup")
	}
	defer snapshot.Close()

	file, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("%w: %s", ErrBackupExists, destination)
		}
		return fault.Wrap(err, "create backup file")
	}
	committed := false
	defer func() {
		if !committed {
			_ = file.Close()
			_ = os.Remove(destination)
		}
	}()
	if err := file.Chmod(0o600); err != nil {
		return fault.Wrap(err, "set backup file permissions")
	}
	if _, err := file.WriteString(containerMagic); err != nil {
		return fault.Wrap(err, "write backup magic")
	}
	var length [4]byte
	binary.BigEndian.PutUint32(length[:], uint32(len(metadataBytes)))
	if _, err := file.Write(length[:]); err != nil {
		return fault.Wrap(err, "write backup metadata length")
	}
	if _, err := file.Write(metadataBytes); err != nil {
		return fault.Wrap(err, "write backup metadata")
	}
	if _, err := io.Copy(file, snapshot); err != nil {
		return fault.Wrap(err, "write backup snapshot")
	}
	if err := file.Sync(); err != nil {
		return fault.Wrap(err, "sync backup file")
	}
	if err := file.Close(); err != nil {
		return fault.Wrap(err, "close backup file")
	}
	committed = true
	return nil
}

func extractAndHash(backupPath, destinationPath string) (Metadata, error) {
	file, err := os.Open(backupPath)
	if err != nil {
		return Metadata{}, fault.Wrap(err, "open backup file")
	}
	defer file.Close()
	metadata, dataOffset, err := readMetadata(file)
	if err != nil {
		return Metadata{}, err
	}
	fileInfo, err := file.Stat()
	if err != nil {
		return Metadata{}, fault.Wrap(err, "stat backup file")
	}
	available := fileInfo.Size() - dataOffset
	if available != metadata.SnapshotSize {
		return Metadata{}, fmt.Errorf("%w: snapshot size mismatch, metadata %d, file %d", ErrInvalidBackup, metadata.SnapshotSize, available)
	}
	snapshotSection := io.NewSectionReader(file, dataOffset, metadata.SnapshotSize)
	hasher := sha256.New()
	destination, err := os.OpenFile(destinationPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return Metadata{}, fault.Wrap(err, "create snapshot extraction file")
	}
	written, copyErr := io.Copy(io.MultiWriter(destination, hasher), snapshotSection)
	syncErr := destination.Sync()
	closeErr := destination.Close()
	if copyErr != nil {
		_ = os.Remove(destinationPath)
		return Metadata{}, fault.Wrap(copyErr, "extract backup snapshot")
	}
	if syncErr != nil {
		_ = os.Remove(destinationPath)
		return Metadata{}, fault.Wrap(syncErr, "sync extracted snapshot")
	}
	if closeErr != nil {
		_ = os.Remove(destinationPath)
		return Metadata{}, fault.Wrap(closeErr, "close extracted snapshot")
	}
	if written != metadata.SnapshotSize {
		_ = os.Remove(destinationPath)
		return Metadata{}, fmt.Errorf("%w: extracted %d bytes, want %d", ErrInvalidBackup, written, metadata.SnapshotSize)
	}
	actualChecksum := hex.EncodeToString(hasher.Sum(nil))
	if actualChecksum != metadata.SnapshotSHA256 {
		_ = os.Remove(destinationPath)
		return Metadata{}, fmt.Errorf("%w: checksum mismatch", ErrInvalidBackup)
	}
	if err := os.Chmod(destinationPath, 0o600); err != nil {
		_ = os.Remove(destinationPath)
		return Metadata{}, fault.Wrap(err, "secure extracted snapshot")
	}
	return metadata, nil
}

func readMetadata(file *os.File) (Metadata, int64, error) {
	magic := make([]byte, len(containerMagic))
	if _, err := io.ReadFull(file, magic); err != nil {
		return Metadata{}, 0, fmt.Errorf("%w: missing backup header", ErrInvalidBackup)
	}
	if string(magic) != containerMagic {
		return Metadata{}, 0, fmt.Errorf("%w: unsupported backup format", ErrInvalidBackup)
	}
	var lengthBytes [4]byte
	if _, err := io.ReadFull(file, lengthBytes[:]); err != nil {
		return Metadata{}, 0, fmt.Errorf("%w: truncated backup metadata length", ErrInvalidBackup)
	}
	length := binary.BigEndian.Uint32(lengthBytes[:])
	if length == 0 || length > maxMetadataBytes {
		return Metadata{}, 0, fmt.Errorf("%w: invalid metadata length", ErrInvalidBackup)
	}
	metadataBytes := make([]byte, length)
	if _, err := io.ReadFull(file, metadataBytes); err != nil {
		return Metadata{}, 0, fmt.Errorf("%w: truncated backup metadata", ErrInvalidBackup)
	}
	var metadata Metadata
	if err := json.Unmarshal(metadataBytes, &metadata); err != nil {
		return Metadata{}, 0, fmt.Errorf("%w: metadata is not valid JSON", ErrInvalidBackup)
	}
	if metadata.FormatVersion != FormatVersion {
		return Metadata{}, 0, fmt.Errorf("%w: unsupported format version %d", ErrInvalidBackup, metadata.FormatVersion)
	}
	if metadata.SchemaVersion < 1 || metadata.SnapshotSize <= 0 {
		return Metadata{}, 0, fmt.Errorf("%w: invalid snapshot metadata", ErrInvalidBackup)
	}
	checksum, err := hex.DecodeString(metadata.SnapshotSHA256)
	if err != nil || len(checksum) != sha256.Size || strings.ToLower(metadata.SnapshotSHA256) != metadata.SnapshotSHA256 {
		return Metadata{}, 0, fmt.Errorf("%w: invalid snapshot checksum metadata", ErrInvalidBackup)
	}
	offset := int64(containerHeaderSize) + int64(length)
	return metadata, offset, nil
}

func hashFile(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", fault.Wrap(err, "open snapshot for checksum")
	}
	defer file.Close()
	hasher := sha256.New()
	if _, err := io.Copy(hasher, file); err != nil {
		return "", fault.Wrap(err, "hash snapshot")
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

func uniqueRollbackDir(targetPath string, now time.Time) (string, error) {
	base := targetPath + ".rollback-" + platform.NormalizeTime(now).UTC().Format("20060102T150405.000000000")
	candidate := base
	for index := 1; index < 1000; index++ {
		if _, err := os.Stat(candidate); errors.Is(err, os.ErrNotExist) {
			return candidate, nil
		} else if err != nil {
			return "", fault.Wrap(err, "inspect rollback path")
		}
		candidate = fmt.Sprintf("%s-%d", base, index)
	}
	return "", errors.New("unable to allocate a unique rollback directory")
}

func removeSQLiteSidecars(path string) error {
	var errs []error
	for _, suffix := range []string{"-wal", "-shm"} {
		if err := os.Remove(path + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, fault.Wrap(err, "remove SQLite sidecar "+suffix))
		}
	}
	return errors.Join(errs...)
}

func syncFile(path string) error {
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return fault.Wrap(err, "open restored database for sync")
	}
	defer file.Close()
	if err := file.Sync(); err != nil {
		return fault.Wrap(err, "sync restored database")
	}
	return nil
}

func syncDir(path string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	dir, err := os.Open(path)
	if err != nil {
		return fault.Wrap(err, "open directory for sync")
	}
	defer dir.Close()
	if err := dir.Sync(); err != nil {
		return fault.Wrap(err, "sync directory")
	}
	return nil
}
