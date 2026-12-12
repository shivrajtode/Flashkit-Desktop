//go:build !windows

package driverfix

import "os/exec"

func hideChildConsole(cmd *exec.Cmd) {}
