//go:build windows

package updater

import (
	"os/exec"
	"syscall"
)

// createNoWindow runs a console helper without allocating a visible console window.
const createNoWindow = 0x08000000

func hideConsoleWindow(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: createNoWindow,
		HideWindow:    true,
	}
}

func detachProcess(command *exec.Cmd) {
	hideConsoleWindow(command)
}
