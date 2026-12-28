//go:build !windows

package updater

import (
	"os/exec"
	"syscall"
)

// hideConsoleWindow is a no-op because Unix processes never allocate a console window.
func hideConsoleWindow(command *exec.Cmd) {}

func detachProcess(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}
