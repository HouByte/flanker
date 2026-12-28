//go:build darwin

package updater

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// applyPrepared mounts the downloaded disk image, copies the application bundle
// into a staging directory and hands the replacement to the system shell so it
// runs after this process exits.
func applyPrepared(prepared preparedRelease, opts applyOptions) error {
	mount, err := os.MkdirTemp("", "flanker-update-mount-")
	if err != nil {
		return fmt.Errorf("create disk image mount point: %w", err)
	}
	defer os.RemoveAll(mount)
	if err := runTool("hdiutil", "attach", "-nobrowse", "-readonly", "-mountpoint", mount, prepared.path); err != nil {
		return err
	}
	defer func() { _ = runTool("hdiutil", "detach", mount) }()

	bundle, err := findBundle(mount)
	if err != nil {
		return err
	}
	installRoot, bundleName, err := installedBundle(opts.RelaunchPath)
	if err != nil {
		return err
	}
	staging := filepath.Join(opts.StableDir, "staging")
	if err := os.MkdirAll(staging, 0o700); err != nil {
		return fmt.Errorf("create staging directory: %w", err)
	}
	staged := filepath.Join(staging, bundleName)
	if err := os.RemoveAll(staged); err != nil {
		return fmt.Errorf("clear staging directory: %w", err)
	}
	if err := runTool("ditto", filepath.Join(mount, bundle), staged); err != nil {
		return err
	}
	command := exec.Command("/bin/sh", "-c", swapScript(installRoot, bundleName, staged, opts.PID))
	detachProcessCommand(command)
	if err := command.Start(); err != nil {
		return fmt.Errorf("start replacement script: %w", err)
	}
	go func() { _ = command.Wait() }()
	return nil
}

// findBundle returns the application bundle inside a mounted disk image.
func findBundle(mount string) (string, error) {
	entries, err := os.ReadDir(mount)
	if err != nil {
		return "", fmt.Errorf("read mounted disk image: %w", err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".app") {
			return entry.Name(), nil
		}
	}
	return "", fmt.Errorf("mounted disk image has no application bundle")
}

// installedBundle returns the install root and bundle name of the running app.
func installedBundle(relaunchPath string) (string, string, error) {
	if strings.TrimSpace(relaunchPath) == "" {
		return "", "", fmt.Errorf("application path is unknown")
	}
	bundle := filepath.Clean(relaunchPath)
	if filepath.Ext(bundle) != ".app" {
		return "", "", fmt.Errorf("application path %q is not an application bundle", relaunchPath)
	}
	return filepath.Dir(bundle), filepath.Base(bundle), nil
}

// swapScript returns the shell program that replaces the installed bundle once
// the running application has exited.
func swapScript(installRoot, bundleName, stagedPath string, pid int) string {
	installed := filepath.Join(installRoot, bundleName)
	backup := filepath.Join(installRoot, "."+bundleName+".previous")
	lines := []string{
		"set -e",
		fmt.Sprintf("while kill -0 %d 2>/dev/null; do sleep 0.2; done", pid),
		fmt.Sprintf("mv %s %s", shellQuote(installed), shellQuote(backup)),
		fmt.Sprintf("mv %s %s", shellQuote(stagedPath), shellQuote(installed)),
		fmt.Sprintf("rm -rf %s", shellQuote(backup)),
		fmt.Sprintf("open %s", shellQuote(installed)),
	}
	return strings.Join(lines, "\n")
}

// runTool runs a system tool and reports its failure.
func runTool(name string, arguments ...string) error {
	command := exec.Command(name, arguments...)
	output, err := command.CombinedOutput()
	if err != nil {
		return fmt.Errorf("run %s: %w: %s", name, err, strings.TrimSpace(string(output)))
	}
	return nil
}
