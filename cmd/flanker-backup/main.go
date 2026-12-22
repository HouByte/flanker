package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/HouByte/flanker/internal/backup"
	"github.com/HouByte/flanker/internal/config"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		writeUsage(stderr)
		return 2
	}
	switch args[0] {
	case "create":
		return runCreate(args[1:], stdout, stderr)
	case "verify":
		return runVerify(args[1:], stdout, stderr)
	case "restore":
		return runRestore(args[1:], stdout, stderr)
	case "help", "-h", "--help":
		writeUsage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "flanker-backup: unknown command %q\n", args[0])
		writeUsage(stderr)
		return 2
	}
}

func runCreate(args []string, stdout, stderr io.Writer) int {
	warnWindowsDirectoryACL(stderr)
	flags := flag.NewFlagSet("create", flag.ContinueOnError)
	flags.SetOutput(stderr)
	dataDir := flags.String("data-dir", "", "Flanker data directory (defaults to FLANKER_DATA_DIR or OS user config)")
	dbPath := flags.String("db", "", "explicit source database path")
	output := flags.String("output", "", "backup file path; defaults to a timestamped file under <data-dir>/backups")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(stderr, "flanker-backup create: unexpected positional arguments")
		return 2
	}
	var resolvedDataDir string
	if strings.TrimSpace(*dbPath) == "" || strings.TrimSpace(*output) == "" {
		resolved, err := resolveDataDir(*dataDir)
		if err != nil {
			fmt.Fprintf(stderr, "flanker-backup create: %v\n", err)
			return 1
		}
		resolvedDataDir = resolved
	}
	source := strings.TrimSpace(*dbPath)
	if source == "" {
		source = filepath.Join(resolvedDataDir, "flanker.db")
	}
	destination := strings.TrimSpace(*output)
	if destination == "" {
		backupDir := filepath.Join(resolvedDataDir, "backups")
		if err := ensurePrivateDirectory(backupDir); err != nil {
			fmt.Fprintf(stderr, "flanker-backup create: prepare backup directory: %v\n", err)
			return 1
		}
		timestamp := time.Now().UTC().Format("20060102T150405.000000000")
		destination = filepath.Join(backupDir, "flanker-"+timestamp+backup.FileExtension)
	}

	result, err := backup.Create(context.Background(), source, destination, backup.CreateOptions{})
	if err != nil {
		fmt.Fprintf(stderr, "flanker-backup create: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "created %s\n", result.Path)
	fmt.Fprintf(stdout, "format_version=%d\n", result.Metadata.FormatVersion)
	fmt.Fprintf(stdout, "schema_version=%d\n", result.Metadata.SchemaVersion)
	fmt.Fprintf(stdout, "snapshot_bytes=%d\n", result.Metadata.SnapshotSize)
	fmt.Fprintf(stdout, "sha256=%s\n", result.Metadata.SnapshotSHA256)
	return 0
}

func runVerify(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("verify", flag.ContinueOnError)
	flags.SetOutput(stderr)
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 1 {
		fmt.Fprintln(stderr, "usage: flanker-backup verify <backup-file>")
		return 2
	}
	verification, err := backup.Verify(context.Background(), flags.Arg(0))
	if err != nil {
		fmt.Fprintf(stderr, "flanker-backup verify: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "verified %s\n", verification.Path)
	fmt.Fprintf(stdout, "integrity=%s\n", verification.Integrity)
	fmt.Fprintf(stdout, "schema_version=%d\n", verification.Metadata.SchemaVersion)
	fmt.Fprintf(stdout, "created_at_ms=%d\n", verification.Metadata.CreatedAtMs)
	fmt.Fprintf(stdout, "sha256=%s\n", verification.Metadata.SnapshotSHA256)
	return 0
}

func runRestore(args []string, stdout, stderr io.Writer) int {
	warnWindowsDirectoryACL(stderr)
	flags := flag.NewFlagSet("restore", flag.ContinueOnError)
	flags.SetOutput(stderr)
	dataDir := flags.String("data-dir", "", "Flanker data directory (defaults to FLANKER_DATA_DIR or OS user config)")
	dbPath := flags.String("db", "", "explicit target database path")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 1 {
		fmt.Fprintln(stderr, "usage: flanker-backup restore [--data-dir DIR | --db PATH] <backup-file>")
		return 2
	}
	target := strings.TrimSpace(*dbPath)
	if target == "" {
		resolvedDataDir, err := resolveDataDir(*dataDir)
		if err != nil {
			fmt.Fprintf(stderr, "flanker-backup restore: %v\n", err)
			return 1
		}
		target = filepath.Join(resolvedDataDir, "flanker.db")
	}
	fmt.Fprintln(stderr, "flanker-backup restore: stop flanker and flanker-server before restoring; this command replaces the database offline")
	result, err := backup.Restore(context.Background(), flags.Arg(0), target, backup.RestoreOptions{})
	if err != nil {
		fmt.Fprintf(stderr, "flanker-backup restore: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "restored %s\n", target)
	fmt.Fprintf(stdout, "schema_version=%d\n", result.SchemaVersion)
	fmt.Fprintf(stdout, "migrated=%t\n", result.Migrated)
	fmt.Fprintf(stdout, "search_rebuilt=%t\n", result.RebuiltSearch)
	fmt.Fprintf(stdout, "reminders_rebuilt=%t\n", result.RebuiltReminders)
	fmt.Fprintf(stdout, "integrity=%s\n", result.Backup.Integrity)
	if result.RollbackDir != "" {
		fmt.Fprintf(stdout, "rollback_dir=%s\n", result.RollbackDir)
	}
	if result.RollbackBackup != "" {
		fmt.Fprintf(stdout, "rollback_backup=%s\n", result.RollbackBackup)
	}
	return 0
}

func resolveDataDir(explicit string) (string, error) {
	if value := strings.TrimSpace(explicit); value != "" {
		absolute, err := filepath.Abs(value)
		if err != nil {
			return "", fmt.Errorf("resolve data directory: %w", err)
		}
		return absolute, nil
	}
	cfg, err := config.Load()
	if err != nil {
		return "", err
	}
	return cfg.DataDir, nil
}

func ensurePrivateDirectory(path string) error {
	if err := os.MkdirAll(path, 0o700); err != nil {
		return err
	}
	return os.Chmod(path, 0o700)
}

func warnWindowsDirectoryACL(writer io.Writer) {
	if runtime.GOOS == "windows" {
		fmt.Fprintln(writer, "flanker-backup: Windows mode bits are not enforced; keep database and backup directories inside a user-private folder")
	}
}

func writeUsage(writer io.Writer) {
	fmt.Fprintln(writer, "usage:")
	fmt.Fprintln(writer, "  flanker-backup create [--data-dir DIR] [--db PATH] [--output PATH]")
	fmt.Fprintln(writer, "  flanker-backup verify <backup-file>")
	fmt.Fprintln(writer, "  flanker-backup restore [--data-dir DIR] [--db PATH] <backup-file>")
	fmt.Fprintln(writer, "")
	fmt.Fprintln(writer, "The database must be offline while restore runs.")
}
