package sqlite

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/HouByte/flanker/internal/fault"
)

const (
	restoreJournalVersion = 1
	restoreJournalPhase   = "prepared"
	restoreJournalSuffix  = ".restore-journal.json"
)

// RestoreJournal records the paths involved in one online-to-offline database replacement.
type RestoreJournal struct {
	Version     int    `json:"version"`
	Phase       string `json:"phase"`
	TargetName  string `json:"target_name"`
	RollbackDir string `json:"rollback_dir,omitempty"`
	StageDir    string `json:"stage_dir"`
	StageFile   string `json:"stage_file"`
	HadTarget   bool   `json:"had_target"`
	CreatedAtMs int64  `json:"created_at_ms"`
}

// RestoreRecovery describes what a pending restore journal recovery changed on disk.
type RestoreRecovery struct {
	Recovered      bool
	RestoredOld    bool
	RemovedPartial bool
	KeptExisting   bool
	JournalPath    string
}

// RestoreJournalPath returns the durable journal path associated with dbPath.
func RestoreJournalPath(dbPath string) string {
	return dbPath + restoreJournalSuffix
}

// WriteRestoreJournal durably records restore paths before any database rename occurs.
func WriteRestoreJournal(ctx context.Context, dbPath string, journal RestoreJournal) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	journalPath, parent, err := resolveJournalPath(dbPath)
	if err != nil {
		return err
	}
	journal.Version = restoreJournalVersion
	journal.Phase = restoreJournalPhase
	journal.TargetName = filepath.Base(dbPath)
	if journal.CreatedAtMs <= 0 {
		journal.CreatedAtMs = time.Now().UTC().UnixMilli()
	}
	if err := validateRestoreJournal(journal, dbPath); err != nil {
		return err
	}
	if _, err := os.Lstat(journalPath); err == nil {
		return fmt.Errorf("restore journal already exists: %s", journalPath)
	} else if !errors.Is(err, os.ErrNotExist) {
		return fault.Wrap(err, "inspect restore journal path")
	}
	encoded, err := json.Marshal(journal)
	if err != nil {
		return fault.Wrap(err, "encode restore journal")
	}
	encoded = append(encoded, '\n')

	tempFile, err := os.CreateTemp(parent, ".flanker-restore-journal-*")
	if err != nil {
		return fault.Wrap(err, "create restore journal staging file")
	}
	tempPath := tempFile.Name()
	defer func() {
		_ = os.Remove(tempPath)
	}()
	if err := tempFile.Chmod(0o600); err != nil {
		_ = tempFile.Close()
		return fault.Wrap(err, "secure restore journal staging file")
	}
	if _, err := tempFile.Write(encoded); err != nil {
		_ = tempFile.Close()
		return fault.Wrap(err, "write restore journal staging file")
	}
	if err := tempFile.Sync(); err != nil {
		_ = tempFile.Close()
		return fault.Wrap(err, "sync restore journal staging file")
	}
	if err := tempFile.Close(); err != nil {
		return fault.Wrap(err, "close restore journal staging file")
	}
	if err := os.Rename(tempPath, journalPath); err != nil {
		return fault.Wrap(err, "publish restore journal")
	}
	if err := syncRestoreDir(parent); err != nil {
		return err
	}
	return nil
}

// ReadRestoreJournal loads and validates a pending restore journal if one exists.
func ReadRestoreJournal(ctx context.Context, dbPath string) (RestoreJournal, bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return RestoreJournal{}, false, err
	}
	journalPath, _, err := resolveJournalPath(dbPath)
	if err != nil {
		return RestoreJournal{}, false, err
	}
	encoded, err := os.ReadFile(journalPath)
	if errors.Is(err, os.ErrNotExist) {
		return RestoreJournal{}, false, nil
	}
	if err != nil {
		return RestoreJournal{}, true, fault.Wrap(err, "read restore journal")
	}
	var journal RestoreJournal
	if err := json.Unmarshal(encoded, &journal); err != nil {
		return RestoreJournal{}, true, fmt.Errorf("decode restore journal: %w", err)
	}
	if err := validateRestoreJournal(journal, dbPath); err != nil {
		return RestoreJournal{}, true, err
	}
	return journal, true, nil
}

// RecoverPendingRestore rolls back an interrupted replacement to its pre-restore database state.
// Recovery prefers the saved old database and refuses to continue when old data cannot be found.
func RecoverPendingRestore(ctx context.Context, dbPath string) (RestoreRecovery, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return RestoreRecovery{}, err
	}
	journal, found, err := ReadRestoreJournal(ctx, dbPath)
	if err != nil {
		return RestoreRecovery{}, err
	}
	if !found {
		return RestoreRecovery{}, nil
	}
	journalPath, parent, err := resolveJournalPath(dbPath)
	if err != nil {
		return RestoreRecovery{}, err
	}
	paths, err := validateRestoreJournalPaths(journal, dbPath)
	if err != nil {
		return RestoreRecovery{}, err
	}
	recovery := RestoreRecovery{Recovered: true, JournalPath: journalPath}

	rollbackFiles := make(map[string]bool, 3)
	if journal.RollbackDir != "" {
		for _, name := range restoreTargetFileNames(journal.TargetName) {
			info, statErr := os.Stat(filepath.Join(paths.rollbackDir, name))
			if statErr == nil && !info.IsDir() {
				rollbackFiles[name] = true
			} else if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
				return RestoreRecovery{}, fault.Wrap(statErr, "inspect restore rollback file")
			}
		}
	}

	if len(rollbackFiles) > 0 {
		targetMainExists, err := pathExists(paths.targetPath)
		if err != nil {
			return RestoreRecovery{}, err
		}
		if targetMainExists && rollbackFiles[journal.TargetName] {
			// The old main file was already moved and a replacement was installed.
			for _, name := range restoreTargetFileNames(journal.TargetName) {
				if err := removePathIfExists(paths.targetPathFor(name)); err != nil {
					return RestoreRecovery{}, err
				}
			}
		}
		for _, name := range restoreTargetFileNames(journal.TargetName) {
			if !rollbackFiles[name] {
				continue
			}
			destination := paths.targetPathFor(name)
			if err := removePathIfExists(destination); err != nil {
				return RestoreRecovery{}, err
			}
			source := filepath.Join(paths.rollbackDir, name)
			if err := os.Rename(source, destination); err != nil {
				return RestoreRecovery{}, fault.Wrap(err, "restore rollback database file "+name)
			}
		}
		if err := syncRestoreDir(parent); err != nil {
			return RestoreRecovery{}, err
		}
		if journal.RollbackDir != "" {
			if err := syncRestoreDir(paths.rollbackDir); err != nil && !errors.Is(err, os.ErrNotExist) {
				return RestoreRecovery{}, err
			}
		}
		if journal.HadTarget {
			exists, err := pathExists(paths.targetPath)
			if err != nil {
				return RestoreRecovery{}, err
			}
			if !exists {
				return RestoreRecovery{}, errors.New("restore recovery could not restore the previous database")
			}
		}
		recovery.RestoredOld = true
	} else if journal.HadTarget {
		exists, err := pathExists(paths.targetPath)
		if err != nil {
			return RestoreRecovery{}, err
		}
		if !exists {
			return RestoreRecovery{}, errors.New("restore recovery found neither the previous database nor rollback files")
		}
		recovery.KeptExisting = true
	} else {
		removed := false
		for _, name := range restoreTargetFileNames(journal.TargetName) {
			destination := paths.targetPathFor(name)
			exists, existsErr := pathExists(destination)
			if existsErr != nil {
				return RestoreRecovery{}, existsErr
			}
			if !exists {
				continue
			}
			if err := removePathIfExists(destination); err != nil {
				return RestoreRecovery{}, err
			}
			removed = true
		}
		recovery.RemovedPartial = removed
	}

	if err := os.RemoveAll(paths.stageDir); err != nil {
		return RestoreRecovery{}, fault.Wrap(err, "remove interrupted restore stage")
	}
	if err := RemoveRestoreJournal(ctx, dbPath); err != nil {
		return RestoreRecovery{}, err
	}
	if err := syncRestoreDir(parent); err != nil {
		return RestoreRecovery{}, err
	}
	return recovery, nil
}

// RemoveRestoreJournal deletes the journal after the replacement is committed or recovered.
func RemoveRestoreJournal(ctx context.Context, dbPath string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	journalPath, parent, err := resolveJournalPath(dbPath)
	if err != nil {
		return err
	}
	if err := os.Remove(journalPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fault.Wrap(err, "remove restore journal")
	}
	return syncRestoreDir(parent)
}

type restoreJournalPaths struct {
	targetPath  string
	rollbackDir string
	stageDir    string
	stageFile   string
}

func (p restoreJournalPaths) targetPathFor(name string) string {
	return filepath.Join(filepath.Dir(p.targetPath), name)
}

func resolveJournalPath(dbPath string) (string, string, error) {
	if strings.TrimSpace(dbPath) == "" {
		return "", "", errors.New("database path is required for restore journal")
	}
	absolute, err := filepath.Abs(dbPath)
	if err != nil {
		return "", "", fault.Wrap(err, "resolve restore journal database path")
	}
	return RestoreJournalPath(absolute), filepath.Dir(absolute), nil
}

func validateRestoreJournal(journal RestoreJournal, dbPath string) error {
	if journal.Version != restoreJournalVersion {
		return fmt.Errorf("unsupported restore journal version %d", journal.Version)
	}
	if journal.Phase != restoreJournalPhase {
		return fmt.Errorf("unsupported restore journal phase %q", journal.Phase)
	}
	if journal.CreatedAtMs <= 0 {
		return errors.New("restore journal timestamp is invalid")
	}
	_, err := validateRestoreJournalPaths(journal, dbPath)
	return err
}

func validateRestoreJournalPaths(journal RestoreJournal, dbPath string) (restoreJournalPaths, error) {
	absolute, err := filepath.Abs(dbPath)
	if err != nil {
		return restoreJournalPaths{}, fault.Wrap(err, "resolve target database path")
	}
	parent := filepath.Dir(absolute)
	if journal.TargetName == "" || filepath.Base(journal.TargetName) != journal.TargetName || journal.TargetName == "." || journal.TargetName == ".." {
		return restoreJournalPaths{}, errors.New("restore journal target name is invalid")
	}
	if filepath.Base(absolute) != journal.TargetName {
		return restoreJournalPaths{}, errors.New("restore journal target does not match database path")
	}
	if journal.StageDir == "" || filepath.Base(journal.StageDir) != journal.StageDir || !strings.HasPrefix(journal.StageDir, ".flanker-restore-") {
		return restoreJournalPaths{}, errors.New("restore journal stage directory is invalid")
	}
	if journal.StageFile == "" || filepath.Base(journal.StageFile) != journal.StageFile || journal.StageFile == "." || journal.StageFile == ".." {
		return restoreJournalPaths{}, errors.New("restore journal stage file is invalid")
	}
	if journal.HadTarget {
		if journal.RollbackDir == "" || filepath.Base(journal.RollbackDir) != journal.RollbackDir || !strings.HasPrefix(journal.RollbackDir, journal.TargetName+".rollback-") {
			return restoreJournalPaths{}, errors.New("restore journal rollback directory is invalid")
		}
	} else if journal.RollbackDir != "" {
		return restoreJournalPaths{}, errors.New("restore journal has rollback directory without an existing target")
	}
	rollbackDir := ""
	if journal.RollbackDir != "" {
		rollbackDir = filepath.Join(parent, journal.RollbackDir)
	}
	return restoreJournalPaths{
		targetPath:  absolute,
		rollbackDir: rollbackDir,
		stageDir:    filepath.Join(parent, journal.StageDir),
		stageFile:   filepath.Join(parent, journal.StageDir, journal.StageFile),
	}, nil
}

func restoreTargetFileNames(targetName string) []string {
	return []string{targetName, targetName + "-wal", targetName + "-shm"}
}

func removePathIfExists(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fault.Wrap(err, "remove interrupted restore file")
	}
	return nil
}

func pathExists(path string) (bool, error) {
	_, err := os.Lstat(path)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return false, fault.Wrap(err, "inspect restore path")
}

func syncRestoreDir(path string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	dir, err := os.Open(path)
	if err != nil {
		return fault.Wrap(err, "open restore directory for sync")
	}
	defer dir.Close()
	if err := dir.Sync(); err != nil {
		return fault.Wrap(err, "sync restore directory")
	}
	return nil
}
