package explore

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func guardFixture(t *testing.T) (*Guard, string) {
	t.Helper()
	base := t.TempDir()
	root := filepath.Join(base, "project")
	outside := filepath.Join(base, "outside")
	for _, dir := range []string{filepath.Join(root, "internal"), outside} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("create %s: %v", dir, err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "internal", "router.go"), []byte("package internal\n"), 0o644); err != nil {
		t.Fatalf("write fixture file: %v", err)
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("secret\n"), 0o644); err != nil {
		t.Fatalf("write outside file: %v", err)
	}
	return NewGuard([]string{root}), root
}

func TestGuardAcceptsRelativePathInsideRoot(t *testing.T) {
	guard, _ := guardFixture(t)
	for _, path := range []string{"internal/router.go", "internal", ".", "internal/missing.go"} {
		if err := guard.CheckPath(path); err != nil {
			t.Fatalf("CheckPath(%q) error = %v, want nil", path, err)
		}
	}
}

func TestGuardRejectsParentSegment(t *testing.T) {
	guard, _ := guardFixture(t)
	for _, path := range []string{"../secret", "internal/../../outside/secret.txt", ".."} {
		if err := guard.CheckPath(path); err == nil {
			t.Fatalf("CheckPath(%q) must reject a parent segment", path)
		}
	}
}

func TestGuardRejectsAbsolutePath(t *testing.T) {
	guard, root := guardFixture(t)
	outside := filepath.Join(filepath.Dir(root), "outside", "secret.txt")
	if err := guard.CheckPath(outside); err == nil {
		t.Fatalf("CheckPath(%q) must reject an absolute path outside the root", outside)
	}
	if err := guard.CheckPath(filepath.Join(root, "internal", "router.go")); err == nil {
		t.Fatal("CheckPath() must reject an absolute path argument")
	}
}

func TestGuardRejectsEmptyPath(t *testing.T) {
	guard, _ := guardFixture(t)
	for _, path := range []string{"", "   "} {
		if err := guard.CheckPath(path); err == nil {
			t.Fatalf("CheckPath(%q) must reject an empty path", path)
		}
	}
}

func TestGuardRejectsSymlinkEscape(t *testing.T) {
	guard, root := guardFixture(t)
	outside := filepath.Join(filepath.Dir(root), "outside")
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Skipf("symlinks are unavailable: %v", err)
	}
	for _, path := range []string{"link", "link/secret.txt"} {
		if err := guard.CheckPath(path); err == nil {
			t.Fatalf("CheckPath(%q) must reject a symlink that escapes the root", path)
		}
	}
}

func TestGuardWithoutRootsRejectsEveryPath(t *testing.T) {
	guard := NewGuard(nil)
	if err := guard.CheckPath("internal/router.go"); err == nil {
		t.Fatal("CheckPath() must reject every path without a root")
	}
}

func TestGuardChecksPathArguments(t *testing.T) {
	guard, root := guardFixture(t)
	arguments := map[string]any{
		"pattern": "func ",
		"path":    "internal",
		"glob":    []any{"**/*.go"},
	}
	if err := guard.CheckArguments(arguments); err != nil {
		t.Fatalf("CheckArguments() error = %v, want nil", err)
	}

	rejected := []map[string]any{
		{"path": "../outside"},
		{"file_path": filepath.Join(filepath.Dir(root), "outside", "secret.txt")},
		{"cwd": ".."},
		{"root": ""},
		{"files": []any{map[string]any{"path": "../outside/secret.txt"}}},
		{"path": 42},
		{"files": "internal/router.go"},
		{"files": []any{map[string]any{"path": 42}}},
	}
	for _, arguments := range rejected {
		if err := guard.CheckArguments(arguments); err == nil {
			t.Fatalf("CheckArguments(%v) must be rejected", arguments)
		}
	}

	accepted := map[string]any{"files": []any{map[string]any{"path": "internal/router.go", "offset": 1}}}
	if err := guard.CheckArguments(accepted); err != nil {
		t.Fatalf("CheckArguments() error = %v, want nil", err)
	}
}

func TestGuardChecksResultPaths(t *testing.T) {
	guard, root := guardFixture(t)
	inside := filepath.Join(root, "internal", "router.go")
	insidePayload, err := json.Marshal(map[string]any{
		"text": "internal/router.go:1",
		"next_call": map[string]any{
			"files": []any{map[string]any{"path": "internal/router.go"}},
			"path":  inside,
		},
	})
	if err != nil {
		t.Fatalf("encode payload: %v", err)
	}
	if err := guard.CheckResult(string(insidePayload)); err != nil {
		t.Fatalf("CheckResult() error = %v, want nil", err)
	}

	outsidePayload := `{"files":[{"path":"../outside/secret.txt"}]}`
	if err := guard.CheckResult(outsidePayload); err == nil {
		t.Fatal("CheckResult() must reject a path outside the root")
	}
	absoluteOutside := `{"file_path":"` + filepath.ToSlash(filepath.Join(filepath.Dir(root), "outside", "secret.txt")) + `"}`
	if err := guard.CheckResult(absoluteOutside); err == nil {
		t.Fatal("CheckResult() must reject an absolute path outside the root")
	}
}

func TestGuardAcceptsResultWithoutPaths(t *testing.T) {
	guard, _ := guardFixture(t)
	for _, raw := range []string{"", "plain text result", `{"text":"internal/router.go:1"}`, `{"path":42}`} {
		if err := guard.CheckResult(raw); err != nil {
			t.Fatalf("CheckResult(%q) error = %v, want nil", raw, err)
		}
	}
}
