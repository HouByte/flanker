//go:build windows

package explore

import (
	"os/exec"
	"syscall"
)

const createNoWindow = 0x08000000

func hideCommandWindow(command *exec.Cmd) {
	if command == nil {
		return
	}
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}
