//go:build windows

package updater

import (
	"context"
	"os/exec"
	"testing"
	"time"
)

func TestHideConsoleWindowDisablesForegroundConsole(t *testing.T) {
	command := exec.Command("installer.exe")
	hideConsoleWindow(command)
	assertConsoleFree(t, command)
}

func TestDetachProcessDisablesForegroundConsole(t *testing.T) {
	command := exec.Command("installer.exe")
	detachProcess(command)
	assertConsoleFree(t, command)
}

func TestHelperLaunchDisablesForegroundConsole(t *testing.T) {
	ready := `{"event":"update.ready","version":"1.2.3","release":"/prepared/release.json"}` + "\n"
	waiting := `{"event":"update.progress","phase":"waiting"}` + "\n"
	var prepared, applied *exec.Cmd
	var call int
	manager := newTestManager(t, func(path string, args ...string) *exec.Cmd {
		index := call
		call++
		output := ready
		if index > 0 {
			output = waiting
		}
		command := fakeCommand(nil, output, 50*time.Millisecond, 0)(path, args...)
		if index == 0 {
			prepared = command
		} else {
			applied = command
		}
		return command
	}, nil)
	if err := manager.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := manager.StartUpdate(4242); err != nil {
		t.Fatal(err)
	}
	assertConsoleFree(t, prepared)
	assertConsoleFree(t, applied)
}

func assertConsoleFree(t *testing.T, command *exec.Cmd) {
	t.Helper()
	if command == nil {
		t.Fatal("helper command was not created")
	}
	if command.SysProcAttr == nil {
		t.Fatal("helper process attributes are missing")
	}
	if !command.SysProcAttr.HideWindow {
		t.Fatal("helper window is not hidden")
	}
	if command.SysProcAttr.CreationFlags&createNoWindow == 0 {
		t.Fatalf("creation flags = %#x, want CREATE_NO_WINDOW", command.SysProcAttr.CreationFlags)
	}
}
