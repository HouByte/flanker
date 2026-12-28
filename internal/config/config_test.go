package config

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestResolveDataDirFromOverride(t *testing.T) {
	override := filepath.Join(t.TempDir(), "flanker-data")
	dir, err := resolveDataDir(
		mapLookup(map[string]string{DataDirEnv: "  " + override + "  "}),
		func() (string, error) { return "", errors.New("must not be called") },
		EditionRelease,
	)
	if err != nil {
		t.Fatalf("resolveDataDir() error = %v", err)
	}
	if dir != override {
		t.Fatalf("data dir = %q, want %q", dir, override)
	}
}

func TestResolveDataDirMakesRelativeOverrideAbsolute(t *testing.T) {
	dir, err := resolveDataDir(mapLookup(map[string]string{DataDirEnv: "relative-data"}), nil, EditionRelease)
	if err != nil {
		t.Fatalf("resolveDataDir() error = %v", err)
	}
	if !filepath.IsAbs(dir) {
		t.Fatalf("data dir = %q, want an absolute path", dir)
	}
	if got, want := filepath.Base(dir), "relative-data"; got != want {
		t.Fatalf("data dir base = %q, want %q", got, want)
	}
}

func TestResolveDataDirRejectsEmptyOverride(t *testing.T) {
	_, err := resolveDataDir(mapLookup(map[string]string{DataDirEnv: "   "}), nil, EditionRelease)
	if !errors.Is(err, errEmptyDataDir) {
		t.Fatalf("resolveDataDir() error = %v, want %v", err, errEmptyDataDir)
	}
}

func TestResolveDataDirUsesUserConfigDirectory(t *testing.T) {
	base := filepath.Join(t.TempDir(), "Application Support")
	dir, err := resolveDataDir(
		mapLookup(nil),
		func() (string, error) { return base, nil },
		EditionRelease,
	)
	if err != nil {
		t.Fatalf("resolveDataDir() error = %v", err)
	}
	if got, want := dir, filepath.Join(base, "flanker"); got != want {
		t.Fatalf("data dir = %q, want %q", got, want)
	}
}

func TestResolveLogLevel(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want slog.Level
	}{
		{name: "debug", raw: "DEBUG", want: slog.LevelDebug},
		{name: "info", raw: "info", want: slog.LevelInfo},
		{name: "warn", raw: "warning", want: slog.LevelWarn},
		{name: "error", raw: "error", want: slog.LevelError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			level, err := resolveLogLevel(mapLookup(map[string]string{LogLevelEnv: tt.raw}))
			if err != nil {
				t.Fatalf("resolveLogLevel() error = %v", err)
			}
			if level != tt.want {
				t.Fatalf("level = %v, want %v", level, tt.want)
			}
		})
	}
}

func TestResolveLogLevelDefaultsToInfo(t *testing.T) {
	level, err := resolveLogLevel(mapLookup(nil))
	if err != nil {
		t.Fatalf("resolveLogLevel() error = %v", err)
	}
	if level != slog.LevelInfo {
		t.Fatalf("level = %v, want %v", level, slog.LevelInfo)
	}
}

func TestResolveLogLevelRejectsUnknownValue(t *testing.T) {
	_, err := resolveLogLevel(mapLookup(map[string]string{LogLevelEnv: "verbose"}))
	if err == nil || !strings.Contains(err.Error(), LogLevelEnv) {
		t.Fatalf("resolveLogLevel() error = %v, want error naming %s", err, LogLevelEnv)
	}
}

func TestEnsureDataDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", "flanker")
	cfg := Config{DataDir: dir}

	if err := cfg.EnsureDataDir(); err != nil {
		t.Fatalf("EnsureDataDir() error = %v", err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("stat data dir: %v", err)
	}
	if !info.IsDir() {
		t.Fatalf("%q is not a directory", dir)
	}
	if runtime.GOOS != "windows" {
		if got, want := info.Mode().Perm(), os.FileMode(0o700); got != want {
			t.Fatalf("data dir permissions = %o, want %o", got, want)
		}
	}
}

func TestEnsureDataDirTightensExistingDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permission bits are not enforced on Windows")
	}
	dir := filepath.Join(t.TempDir(), "existing")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatalf("Mkdir() error = %v", err)
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatalf("Chmod() setup error = %v", err)
	}
	if err := (Config{DataDir: dir}).EnsureDataDir(); err != nil {
		t.Fatalf("EnsureDataDir() error = %v", err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("stat data dir: %v", err)
	}
	if got, want := info.Mode().Perm(), os.FileMode(0o700); got != want {
		t.Fatalf("data dir permissions = %o, want %o", got, want)
	}
}

func mapLookup(values map[string]string) func(string) (string, bool) {
	return func(key string) (string, bool) {
		value, ok := values[key]
		return value, ok
	}
}

func TestLoadReadsEnvironment(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "flanker-data")
	t.Setenv(DataDirEnv, dir)
	t.Setenv(LogLevelEnv, "debug")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.DataDir != dir {
		t.Fatalf("DataDir = %q, want %q", cfg.DataDir, dir)
	}
	if cfg.LogLevel != slog.LevelDebug {
		t.Fatalf("LogLevel = %v, want %v", cfg.LogLevel, slog.LevelDebug)
	}
}

func TestResolveDataDirKeepsBetaEditionSeparate(t *testing.T) {
	base := filepath.Join(t.TempDir(), "Application Support")
	dir, err := resolveDataDir(
		mapLookup(nil),
		func() (string, error) { return base, nil },
		EditionBeta,
	)
	if err != nil {
		t.Fatalf("resolveDataDir() error = %v", err)
	}
	if got, want := dir, filepath.Join(base, "flanker-beta"); got != want {
		t.Fatalf("data dir = %q, want %q", got, want)
	}
}
