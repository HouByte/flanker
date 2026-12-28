//go:build darwin

package updater

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestSwapScriptWaitsForTheRunningApplication(t *testing.T) {
	script := swapScript("/Applications/Flanker", "flanker.app", "/tmp/staging/flanker.app", 4242)
	if !strings.Contains(script, "kill -0 4242") {
		t.Fatalf("script does not wait for the running application:\n%s", script)
	}
	if !strings.Contains(script, filepath.Join("/Applications/Flanker", "flanker.app")) {
		t.Fatalf("script does not replace the installed bundle:\n%s", script)
	}
	if !strings.Contains(script, "open ") {
		t.Fatalf("script does not start the new version:\n%s", script)
	}
}

func TestShellQuoteProtectsSpaces(t *testing.T) {
	quoted := shellQuote("/Applications/Flanker Beta/flanker.app")
	if !strings.HasPrefix(quoted, "'") || !strings.HasSuffix(quoted, "'") {
		t.Fatalf("quoted value = %q", quoted)
	}
}
