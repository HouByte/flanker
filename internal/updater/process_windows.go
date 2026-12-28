//go:build windows

package updater

import (
	"os/exec"
	"syscall"
)

const (
	// createNoWindow runs a console helper without allocating a visible console window.
	createNoWindow = 0x08000000
	// detachProcess keeps a child process running after the parent exits.
	detachProcess = 0x00000008
)

// hideConsoleWindow runs a console helper without allocating a visible console window.
func hideConsoleWindow(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: createNoWindow,
		HideWindow:    true,
	}
}

// detachProcessCommand keeps a child process running after the parent exits.
func detachProcessCommand(command *exec.Cmd) {
	hideConsoleWindow(command)
}
