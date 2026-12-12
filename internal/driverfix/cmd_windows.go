//go:build windows

package driverfix

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// hideChildConsole keeps pnputil from flashing a console window
// behind the GUI app.
func hideChildConsole(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_NO_WINDOW
}
