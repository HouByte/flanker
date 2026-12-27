package translation_test

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// forbiddenImports lists the packages the translation domain must not depend on.
// The translation module only submits agent runs; every model call belongs to
// the generic agent runtime.
var forbiddenImports = []string{
	"github.com/cloudwego/eino",
	"github.com/HouByte/flanker/internal/model",
	"github.com/HouByte/flanker/internal/model/provider",
	"github.com/HouByte/flanker/internal/model/einoruntime",
	"github.com/HouByte/flanker/internal/agent/runtime",
}

func TestTranslationPackageDoesNotDependOnModelsOrEino(t *testing.T) {
	root := repoRoot(t)
	err := filepath.WalkDir(filepath.Join(root, "internal", "translation"), func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imported := range file.Imports {
			value, err := strconv.Unquote(imported.Path.Value)
			if err != nil {
				continue
			}
			for _, forbidden := range forbiddenImports {
				if value == forbidden || strings.HasPrefix(value, forbidden+"/") {
					t.Errorf("%s must not import %s", path, value)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk translation package: %v", err)
	}
}

func TestAgentKernelDoesNotKnowTheTranslationAgent(t *testing.T) {
	root := repoRoot(t)
	err := filepath.WalkDir(filepath.Join(root, "internal", "agent"), func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(strings.ToLower(string(content)), "translation") {
			t.Errorf("%s must not contain translation specific logic", path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk agent package: %v", err)
	}
}

func TestSystemPromptLivesOnlyInThePromptAssets(t *testing.T) {
	root := repoRoot(t)
	promptPath := filepath.Join(root, "prompts", "agents", "translation", "v1", "system.md")
	prompt, err := os.ReadFile(promptPath)
	if err != nil {
		t.Fatalf("read translation system prompt: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(prompt)), "\n")
	if len(lines) < 3 {
		t.Fatal("the translation system prompt is unexpectedly short")
	}
	markers := []string{strings.TrimSpace(lines[0]), strings.TrimSpace(lines[len(lines)-1])}

	err = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			switch entry.Name() {
			case ".git", "node_modules", "dist", "build", "third_party":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, marker := range markers {
			if marker == "" {
				continue
			}
			if strings.Contains(string(content), marker) {
				t.Errorf("%s must not contain the translation system prompt", path)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk repository: %v", err)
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
