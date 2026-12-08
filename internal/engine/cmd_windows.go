//go:build windows

package engine

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// hideChildConsole marks a child process to run with no console
// window.
//
// Why: FlashKit itself is a GUI-subsystem exe (built with
// -H windowsgui), so it has no console of its own. But adb.exe and
// fastboot.exe are console-subsystem binaries. When a GUI process
// with no console launches a console-subsystem child with plain
// exec.Command, Windows allocates a NEW console window for that
// child — so every adb/fastboot launch (device polling, presets,
// sideload, flash, push/pull, Repair) popped a black terminal
// window on the user's PC. CREATE_NO_WINDOW tells Windows to run
// the child with no console at all. Output capture is unaffected:
// the child still writes to the pipes we attach (StdoutPipe /
// StderrPipe / CombinedOutput), so progress parsing, exit codes
// and cancel/timeout behaviour are unchanged. argv is untouched
// and no shell is involved.
func hideChildConsole(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_NO_WINDOW
}
