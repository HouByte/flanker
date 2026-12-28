//go:build windows

package updater

import (
	"os/exec"
	"strings"
	"testing"
)

func TestMsiInstallArgumentsInstallWithoutReboot(t *testing.T) {
	arguments := msiInstallArguments(`C:\Users\test\flanker-0.0.5.msi`)
	joined := strings.Join(arguments, " ")
	for _, expected := range []string{"/i", "/passive", "/norestart", "REBOOT=ReallySuppress"} {
		if !strings.Contains(joined, expected) {
			t.Fatalf("arguments %q are missing %q", joined, expected)
		}
	}
}

func TestHideConsoleWindowDisablesForegroundConsole(t *testing.T) {
	command := exec.Command("msiexec.exe")
	hideConsoleWindow(command)
	assertConsoleFree(t, command)
}

func TestDetachProcessCommandDisablesForegroundConsole(t *testing.T) {
	command := exec.Command("msiexec.exe")
	detachProcessCommand(command)
	assertConsoleFree(t, command)
}

func assertConsoleFree(t *testing.T, command *exec.Cmd) {
	t.Helper()
	if command == nil {
		t.Fatal("command was not created")
	}
	if command.SysProcAttr == nil {
		t.Fatal("command process attributes are missing")
	}
	if !command.SysProcAttr.HideWindow {
		t.Fatal("command window is not hidden")
	}
	if command.SysProcAttr.CreationFlags&createNoWindow == 0 {
		t.Fatalf("creation flags = %#x, want CREATE_NO_WINDOW", command.SysProcAttr.CreationFlags)
	}
}
