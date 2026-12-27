package agent_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestAgentAndTranslationPackagesCarryNoTenantScope guards the single local
// instance model. The deployment instance is the only tenant boundary, so the
// agent and translation packages must not reintroduce tenant or workspace
// concepts in code, storage, or transport.
func TestAgentAndTranslationPackagesCarryNoTenantScope(t *testing.T) {
	root := repoRoot(t)
	targets := []string{
		filepath.Join(root, "internal", "agent"),
		filepath.Join(root, "internal", "translation"),
		filepath.Join(root, "prompts"),
		filepath.Join(root, "internal", "core", "agent.go"),
		filepath.Join(root, "internal", "httpapi", "agent.go"),
		filepath.Join(root, "internal", "model", "usage_context.go"),
		filepath.Join(root, "internal", "storage", "sqlite", "agent_store.go"),
		filepath.Join(root, "internal", "storage", "sqlite", "migrations", "0002_agent_runtime.sql"),
	}
	forbidden := []string{"workspace", "tenant", "workspaces"}
	for _, target := range targets {
		err := filepath.Walk(target, func(path string, entry os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				return nil
			}
			if filepath.Base(path) == "architecture_test.go" {
				return nil
			}
			// The lexicon is a general English-Chinese dictionary asset; English
			// headwords such as "tenant" are data, not tenant-scope concepts.
			if strings.Contains(filepath.ToSlash(path), "/internal/translation/lexicon/") {
				return nil
			}
			if !strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, ".sql") &&
				!strings.HasSuffix(path, ".json") && !strings.HasSuffix(path, ".md") {
				return nil
			}
			content, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			lower := strings.ToLower(string(content))
			for _, word := range forbidden {
				if strings.Contains(lower, word) {
					rel, relErr := filepath.Rel(root, path)
					if relErr != nil {
						rel = path
					}
					t.Errorf("%s must not mention %s", rel, word)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", target, err)
		}
	}
}

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("working directory: %v", err)
	}
	return filepath.Clean(filepath.Join(wd, "..", ".."))
}
