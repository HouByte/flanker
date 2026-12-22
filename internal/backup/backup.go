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
)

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

// Verify checks the container, checksum, SQLite integrity, and schema compatibility without modifying the backup.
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
	if err := validateExistingSnapshot(ctx, snapshotPath, metadata); err != nil {
		return Verification{}, err
	}
	return Verification{Path: absolute, Metadata: metadata, Integrity: "ok"}, nil
}

// Restore atomically replaces dbPath with a backup after validating, migrating, and rebuilding derived projections.
// The caller must stop the desktop app and standalone server before invoking Restore.
func Restore(ctx context.Context, backupPath, dbPath string, options RestoreOptions) (RestoreResult, error) {
	return restore(ctx, backupPath, dbPath, options, nil)
}

func restore(ctx context.Context, backupPath, dbPath string, options RestoreOptions, postInstallHook func() error) (RestoreResult, error) {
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

	stageDB, err := sqlite.Open(ctx, stagePath)
	if err != nil {
		return RestoreResult{}, fault.Wrap(err, "open staging database")
	}
	closeStage := func() error {
		if err := sqlite.Checkpoint(ctx, stageDB); err != nil {
			_ = stageDB.Close()
			return fault.Wrap(err, "checkpoint restored database")
		}
		return stageDB.Close()
	}
	if err := sqlite.CheckIntegrity(ctx, stageDB); err != nil {
		_ = stageDB.Close()
		return RestoreResult{}, fmt.Errorf("%w: %v", ErrInvalidBackup, err)
	}
	actualVersion, err := sqlite.DatabaseSchemaVersion(ctx, stageDB)
	if err != nil {
		_ = stageDB.Close()
		return RestoreResult{}, err
	}
	if actualVersion != metadata.SchemaVersion {
		_ = stageDB.Close()
		return RestoreResult{}, fmt.Errorf("%w: metadata schema %d does not match database schema %d", ErrInvalidBackup, metadata.SchemaVersion, actualVersion)
	}
	if err := sqlite.ValidateRequiredSchema(ctx, stageDB, actualVersion); err != nil {
		_ = stageDB.Close()
		return RestoreResult{}, fmt.Errorf("%w: %v", ErrInvalidBackup, err)
	}

	migrated := false
	restoredVersion := actualVersion
	if actualVersion < latestVersion {
		if err := sqlite.Migrate(ctx, stageDB); err != nil {
			_ = stageDB.Close()
			return RestoreResult{}, fault.Wrap(err, "migrate restored database")
		}
		migrated = true
		restoredVersion = latestVersion
	}
	if err := sqlite.NewTodoStore(stageDB, options.IDs).RebuildSearch(ctx, nil); err != nil {
		_ = stageDB.Close()
		return RestoreResult{}, fault.Wrap(err, "rebuild restored Todo search projection")
	}
	if _, err := sqlite.NewReminderStore(stageDB, options.IDs).Rebuild(ctx, options.Clock.Now()); err != nil {
		_ = stageDB.Close()
		return RestoreResult{}, fault.Wrap(err, "rebuild restored reminder projection")
	}
	if err := sqlite.CheckIntegrity(ctx, stageDB); err != nil {
		_ = stageDB.Close()
		return RestoreResult{}, fault.Wrap(err, "verify restored database")
	}
	if err := closeStage(); err != nil {
		return RestoreResult{}, err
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

	backupVerification := Verification{Path: backupAbs, Metadata: metadata, Integrity: "ok"}
	result := RestoreResult{
		Backup:           backupVerification,
		SchemaVersion:    restoredVersion,
		Migrated:         migrated,
		RebuiltSearch:    true,
		RebuiltReminders: true,
	}

	var (
		rollbackDir   string
		movedOLDFiles []string
	)
	if _, statErr := os.Stat(targetAbs); statErr == nil {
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
		} else if !errors.Is(backupErr, ErrBackupExists) {
			// A corrupt active database still gets raw rollback files below.
			_ = backupErr
		}
		movedOLDFiles, err = moveExistingDatabaseFiles(targetAbs, rollbackDir)
		if err != nil {
			return RestoreResult{}, err
		}
		result.RollbackDir = rollbackDir
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return RestoreResult{}, fault.Wrap(statErr, "inspect target database")
	}

	if err := removeSQLiteSidecars(targetAbs); err != nil {
		restoreErr := restoreMovedFiles(targetAbs, rollbackDir, movedOLDFiles)
		return RestoreResult{}, errors.Join(fault.Wrap(err, "remove stale SQLite sidecars"), restoreErr)
	}
	if err := os.Rename(stagePath, targetAbs); err != nil {
		restoreErr := restoreMovedFiles(targetAbs, rollbackDir, movedOLDFiles)
		return RestoreResult{}, errors.Join(fault.Wrap(err, "install restored database"), restoreErr)
	}
	if postInstallHook != nil {
		if hookErr := postInstallHook(); hookErr != nil {
			_ = removeSQLiteSidecars(targetAbs)
			_ = os.Remove(targetAbs)
			restoreErr := restoreMovedFiles(targetAbs, rollbackDir, movedOLDFiles)
			return RestoreResult{}, errors.Join(hookErr, restoreErr)
		}
	}

	verifyDB, verifyErr := sqlite.Open(ctx, targetAbs)
	if verifyErr == nil {
		verifyErr = sqlite.CheckIntegrity(ctx, verifyDB)
	}
	if verifyErr == nil {
		var installedVersion int
		installedVersion, verifyErr = sqlite.DatabaseSchemaVersion(ctx, verifyDB)
		if verifyErr == nil && installedVersion != restoredVersion {
			verifyErr = fmt.Errorf("installed schema version = %d, want %d", installedVersion, restoredVersion)
		}
		if verifyErr == nil {
			verifyErr = sqlite.ValidateRequiredSchema(ctx, verifyDB, installedVersion)
		}
		if verifyErr == nil {
			verifyErr = sqlite.Checkpoint(ctx, verifyDB)
		}
	}
	if verifyDB != nil {
		if closeErr := verifyDB.Close(); verifyErr == nil {
			verifyErr = closeErr
		}
	}
	if verifyErr != nil {
		_ = removeSQLiteSidecars(targetAbs)
		_ = os.Remove(targetAbs)
		restoreErr := restoreMovedFiles(targetAbs, rollbackDir, movedOLDFiles)
		return RestoreResult{}, errors.Join(fault.Wrap(verifyErr, "verify installed database"), restoreErr)
	}
	_ = removeSQLiteSidecars(targetAbs)
	if err := syncDir(parent); err != nil {
		_ = removeSQLiteSidecars(targetAbs)
		_ = os.Remove(targetAbs)
		restoreErr := restoreMovedFiles(targetAbs, rollbackDir, movedOLDFiles)
		return RestoreResult{}, errors.Join(fault.Wrap(err, "sync restored database directory"), restoreErr)
	}
	return result, nil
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
	if err := sqlite.ValidateRequiredSchema(ctx, db, version); err != nil {
		return 0, fmt.Errorf("%w: %v", ErrInvalidBackup, err)
	}
	return version, nil
}

func validateExistingSnapshot(ctx context.Context, snapshotPath string, metadata Metadata) error {
	version, err := validateSnapshot(ctx, snapshotPath)
	if err != nil {
		return err
	}
	if version != metadata.SchemaVersion {
		return fmt.Errorf("%w: metadata schema %d does not match database schema %d", ErrInvalidBackup, metadata.SchemaVersion, version)
	}
	return nil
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

func moveExistingDatabaseFiles(targetPath, rollbackDir string) ([]string, error) {
	var moved []string
	for _, source := range []string{targetPath, targetPath + "-wal", targetPath + "-shm"} {
		if _, err := os.Stat(source); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return moved, fault.Wrap(err, "inspect database file for rollback")
		}
		destination := filepath.Join(rollbackDir, filepath.Base(source))
		if err := os.Rename(source, destination); err != nil {
			restoreErr := restoreMovedFiles(targetPath, rollbackDir, moved)
			return nil, errors.Join(fault.Wrap(err, "move database file to rollback directory"), restoreErr)
		}
		moved = append(moved, filepath.Base(source))
	}
	return moved, nil
}

func restoreMovedFiles(targetPath, rollbackDir string, moved []string) error {
	var errs []error
	for _, name := range moved {
		source := filepath.Join(rollbackDir, name)
		destination := filepath.Join(filepath.Dir(targetPath), name)
		if err := os.Rename(source, destination); err != nil {
			errs = append(errs, fault.Wrap(err, "restore rollback file "+name))
		}
	}
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	return nil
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
