//go:build !windows

package updater

import (
	"os/exec"
	"syscall"
)

// hideConsoleWindow is a no-op because Unix processes never allocate a console window.
func hideConsoleWindow(command *exec.Cmd) {}

// detachProcessCommand runs the command in its own session so it survives the
// exit of the application that started it.
func detachProcessCommand(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}
