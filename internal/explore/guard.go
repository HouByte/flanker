package explore

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

var guardedPathFields = []string{"path", "file_path", "cwd", "root"}

// Guard enforces that mindctx arguments and results stay within configured roots.
type Guard struct {
	roots []string
}

// NewGuard creates a path guard for the supplied project roots.
func NewGuard(roots []string) *Guard {
	guard := &Guard{}
	for _, root := range roots {
		root = strings.TrimSpace(root)
		if root == "" {
			continue
		}
		if absolute, err := filepath.Abs(root); err == nil {
			root = absolute
		}
		guard.roots = append(guard.roots, filepath.Clean(root))
	}
	return guard
}

// CheckPath accepts only project-relative paths inside one configured root.
func (g *Guard) CheckPath(path string) error {
	if g == nil || len(g.roots) == 0 {
		return errors.New("no project root is attached")
	}
	if strings.TrimSpace(path) == "" {
		return errors.New("path must not be empty")
	}
	if filepath.IsAbs(path) || filepath.VolumeName(path) != "" {
		return errors.New("path must be project-relative")
	}
	for _, segment := range pathSegments(path) {
		if segment == ".." {
			return errors.New("path must not contain parent segments")
		}
	}
	clean := filepath.Clean(path)
	if clean == ".." || strings.HasPrefix(clean, ".."+string(os.PathSeparator)) {
		return errors.New("path must stay inside the project root")
	}
	for _, root := range g.roots {
		if err := validateWithinRoot(root, filepath.Join(root, clean)); err == nil {
			return nil
		}
	}
	return errors.New("path is outside the project root")
}

// CheckArguments validates every path-bearing tool argument before the MCP call.
func (g *Guard) CheckArguments(arguments map[string]any) error {
	for _, field := range guardedPathFields {
		value, exists := arguments[field]
		if !exists {
			continue
		}
		path, ok := value.(string)
		if !ok || strings.TrimSpace(path) == "" {
			return fmt.Errorf("%s must be a non-empty string path", field)
		}
		if err := g.CheckPath(path); err != nil {
			return fmt.Errorf("%s: %w", field, err)
		}
	}
	files, exists := arguments["files"]
	if !exists {
		return nil
	}
	switch entries := files.(type) {
	case []any:
		for index, raw := range entries {
			entry, ok := raw.(map[string]any)
			if !ok {
				return fmt.Errorf("files[%d] must be an object", index)
			}
			if err := g.checkFileEntry(entry); err != nil {
				return fmt.Errorf("files[%d]: %w", index, err)
			}
		}
	case []map[string]any:
		for index, entry := range entries {
			if err := g.checkFileEntry(entry); err != nil {
				return fmt.Errorf("files[%d]: %w", index, err)
			}
		}
	default:
		return errors.New("files must be an array")
	}
	return nil
}

func (g *Guard) checkFileEntry(entry map[string]any) error {
	raw, exists := entry["path"]
	if !exists {
		return errors.New("path is required")
	}
	path, ok := raw.(string)
	if !ok || strings.TrimSpace(path) == "" {
		return errors.New("path must be a non-empty string")
	}
	return g.CheckPath(path)
}

// CheckResult rejects path-bearing fields in a mindctx result that escape roots.
func (g *Guard) CheckResult(raw string) error {
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil
	}
	return g.checkResultValue(value)
}

func (g *Guard) checkResultValue(value any) error {
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			if isGuardedPathField(key) {
				path, ok := child.(string)
				if !ok {
					continue
				}
				if err := g.checkResultPath(path); err != nil {
					return fmt.Errorf("%s: %w", key, err)
				}
				continue
			}
			if err := g.checkResultValue(child); err != nil {
				return err
			}
		}
	case []any:
		for _, child := range typed {
			if err := g.checkResultValue(child); err != nil {
				return err
			}
		}
	}
	return nil
}

func (g *Guard) checkResultPath(path string) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("path must not be empty")
	}
	if !filepath.IsAbs(path) && filepath.VolumeName(path) == "" {
		return g.CheckPath(path)
	}
	if g == nil || len(g.roots) == 0 {
		return errors.New("no project root is attached")
	}
	clean := filepath.Clean(path)
	for _, root := range g.roots {
		if err := validateWithinRoot(root, clean); err == nil {
			return nil
		}
	}
	return errors.New("result path is outside the project root")
}

func validateWithinRoot(root, candidate string) error {
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return fmt.Errorf("resolve project root: %w", err)
	}
	resolvedCandidate, err := resolveExistingPrefix(candidate)
	if err != nil {
		return fmt.Errorf("resolve candidate path: %w", err)
	}
	relative, err := filepath.Rel(resolvedRoot, resolvedCandidate)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(os.PathSeparator)) || filepath.IsAbs(relative) {
		return errors.New("path is outside the project root")
	}
	return nil
}

func resolveExistingPrefix(path string) (string, error) {
	current := filepath.Clean(path)
	var suffix []string
	for {
		resolved, err := filepath.EvalSymlinks(current)
		if err == nil {
			for index := len(suffix) - 1; index >= 0; index-- {
				resolved = filepath.Join(resolved, suffix[index])
			}
			return resolved, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", err
		}
		suffix = append(suffix, filepath.Base(current))
		current = parent
	}
}

func pathSegments(path string) []string {
	return strings.FieldsFunc(path, func(r rune) bool { return r == '/' || r == '\\' })
}

func isGuardedPathField(name string) bool {
	for _, field := range guardedPathFields {
		if name == field {
			return true
		}
	}
	return false
}
