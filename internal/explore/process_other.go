//go:build !windows

package explore

import "os/exec"

func hideCommandWindow(*exec.Cmd) {}
