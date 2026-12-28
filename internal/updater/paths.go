package updater

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// PackagedManifest returns the product manifest shipped with the application.
func PackagedManifest(executable string) (string, error) {
	if executable == "" {
		return "", fmt.Errorf("application executable path is empty")
	}
	resolved, err := filepath.EvalSymlinks(executable)
	if err != nil {
		return "", fmt.Errorf("resolve application executable: %w", err)
	}
	resolved, err = filepath.Abs(resolved)
	if err != nil {
		return "", fmt.Errorf("resolve application executable path: %w", err)
	}
	var directory string
	switch runtime.GOOS {
	case "darwin":
		directory = filepath.Join(filepath.Dir(filepath.Dir(resolved)), "Resources", "updater")
	case "windows":
		directory = filepath.Join(filepath.Dir(resolved), "resources", "updater")
	default:
		return "", fmt.Errorf("built-in updates are not supported on %s", runtime.GOOS)
	}
	return filepath.Join(directory, "product.yaml"), nil
}

// ApplicationPath returns the stable absolute path the installer should relaunch.
func ApplicationPath(executable string) (string, error) {
	if executable == "" {
		return "", fmt.Errorf("application executable path is empty")
	}
	resolved, err := filepath.EvalSymlinks(executable)
	if err != nil {
		return "", fmt.Errorf("resolve application executable: %w", err)
	}
	resolved, err = filepath.Abs(resolved)
	if err != nil {
		return "", fmt.Errorf("resolve application executable path: %w", err)
	}
	if runtime.GOOS == "darwin" {
		bundle := filepath.Dir(filepath.Dir(filepath.Dir(resolved)))
		if filepath.Ext(bundle) == ".app" {
			if _, err := os.Stat(bundle); err == nil {
				return bundle, nil
			}
		}
	}
	return resolved, nil
}
