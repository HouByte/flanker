//go:build windows

package updater

import (
	"fmt"
	"os/exec"
	"syscall"
)

// applyPrepared hands the downloaded package to the Windows Installer. The
// package closes the running application through the Restart Manager and
// starts the new version after the files are replaced, so no additional
// executable has to be shipped with the application.
func applyPrepared(prepared preparedRelease, opts applyOptions) error {
	command := exec.Command("msiexec", msiInstallArguments(prepared.path)...)
	command.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: createNoWindow | detachProcess,
	}
	if err := command.Start(); err != nil {
		return fmt.Errorf("start windows installer: %w", err)
	}
	go func() { _ = command.Wait() }()
	return nil
}

// msiInstallArguments returns the Windows Installer arguments used to apply a
// downloaded package. The installer closes the running application through the
// Restart Manager and never asks the system to restart the machine.
func msiInstallArguments(path string) []string {
	return []string{"/i", path, "/passive", "/norestart", "REBOOT=ReallySuppress"}
}
