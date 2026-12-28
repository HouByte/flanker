package config

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/HouByte/flanker/internal/fault"
)

const (
	// DataDirEnv overrides the default application data directory.
	DataDirEnv = "FLANKER_DATA_DIR"
	// LogLevelEnv selects the structured logger threshold.
	LogLevelEnv = "FLANKER_LOG_LEVEL"
)

const (
	// EditionRelease is the released application edition.
	EditionRelease = ""
	// EditionBeta is the local test edition that keeps its own data directory.
	EditionBeta = "beta"
)

var errEmptyDataDir = errors.New("data directory override is empty")

// Config contains the runtime settings required during startup.
type Config struct {
	DataDir  string
	LogLevel slog.Level
}

// Load resolves runtime configuration from environment variables and OS defaults.
func Load() (Config, error) {
	return LoadForEdition(EditionRelease)
}

// LoadForEdition resolves runtime configuration for one application edition.
// Editions that are not the release build keep a separate data directory so a
// test build never opens the database of the installed application.
func LoadForEdition(edition string) (Config, error) {
	dataDir, err := resolveDataDir(os.LookupEnv, os.UserConfigDir, edition)
	if err != nil {
		return Config{}, fault.Wrap(err, "resolve data directory")
	}

	level, err := resolveLogLevel(os.LookupEnv)
	if err != nil {
		return Config{}, fault.Wrap(err, "resolve log level")
	}

	return Config{DataDir: dataDir, LogLevel: level}, nil
}

// EnsureDataDir creates the application data directory. On Unix it tightens the
// directory to 0700. Windows relies on the ACL inherited from a user-private profile.
func (c Config) EnsureDataDir() error {
	if err := os.MkdirAll(c.DataDir, 0o700); err != nil {
		return fault.Wrap(err, "create data directory")
	}
	if runtime.GOOS == "windows" {
		return nil
	}
	if err := os.Chmod(c.DataDir, 0o700); err != nil {
		return fault.Wrap(err, "tighten data directory permissions")
	}
	return nil
}

func resolveDataDir(lookup func(string) (string, bool), userConfigDir func() (string, error), edition string) (string, error) {
	if override, ok := lookup(DataDirEnv); ok {
		override = strings.TrimSpace(override)
		if override == "" {
			return "", fmt.Errorf("%s: %w", DataDirEnv, errEmptyDataDir)
		}
		return absolutePath(override)
	}

	base, err := userConfigDir()
	if err != nil {
		return "", fault.Wrap(err, "locate user config directory")
	}
	if strings.TrimSpace(base) == "" {
		return "", errors.New("user config directory is empty")
	}
	return absolutePath(filepath.Join(base, DataDirName(edition)))
}

func resolveLogLevel(lookup func(string) (string, bool)) (slog.Level, error) {
	raw, ok := lookup(LogLevelEnv)
	if !ok {
		return slog.LevelInfo, nil
	}

	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("%s must be one of debug, info, warn, or error, got %q", LogLevelEnv, raw)
	}
}

func absolutePath(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", fault.Wrap(err, "resolve absolute path")
	}
	return absolute, nil
}

// DataDirName returns the data directory name of one application edition.
func DataDirName(edition string) string {
	if strings.TrimSpace(edition) == EditionBeta {
		return "flanker-beta"
	}
	return "flanker"
}
