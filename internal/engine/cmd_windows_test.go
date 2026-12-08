//go:build windows

package engine

import (
	"os/exec"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// Regression test for the terminal-popup bug (2026-12-08): on a real
// Windows PC, every adb/fastboot launch popped a black console
// window, because FlashKit is a GUI-subsystem exe and adb.exe /
// fastboot.exe are console-subsystem binaries — Windows allocates a
// new console for a console-subsystem child of a GUI process unless
// CREATE_NO_WINDOW is set. hideChildConsole must set that flag on
// every child command, without changing argv or output capture.
func TestHideChildConsoleSetsNoWindow(t *testing.T) {
	cmd := exec.Command("adb", "devices")
	hideChildConsole(cmd)
	if cmd.SysProcAttr == nil {
		t.Fatal("hideChildConsole did not set SysProcAttr")
	}
	if cmd.SysProcAttr.CreationFlags&windows.CREATE_NO_WINDOW == 0 {
		t.Errorf("CreationFlags = %#x, CREATE_NO_WINDOW (%#x) not set", cmd.SysProcAttr.CreationFlags, windows.CREATE_NO_WINDOW)
	}
	// Idempotent, and must not clobber flags already set by a caller.
	cmd.SysProcAttr.CreationFlags |= 0x08000000 // CREATE_NEW_PROCESS_GROUP, arbitrary pre-existing flag
	hideChildConsole(cmd)
	if cmd.SysProcAttr.CreationFlags&windows.CREATE_NO_WINDOW == 0 {
		t.Error("CREATE_NO_WINDOW lost after second hideChildConsole call")
	}
	if cmd.SysProcAttr.CreationFlags&0x08000000 == 0 {
		t.Error("pre-existing CreationFlags were clobbered")
	}
}

// runOutput (engine.go) and runCmdMode (jobs.go) both call
// hideChildConsole; output capture, progress and exit codes must
// still work exactly as before. cmd.exe is itself a
// console-subsystem binary, so this also exercises the no-window
// path end to end.
func TestRunOutputStillCapturesOnWindows(t *testing.T) {
	out, err := runOutput("cmd.exe", []string{"/c", "echo", "hello-flashkit"}, 10*time.Second)
	if err != nil {
		t.Fatalf("runOutput(cmd.exe /c echo) = %v", err)
	}
	if !strings.Contains(out, "hello-flashkit") {
		t.Errorf("runOutput output = %q, want it to contain hello-flashkit", out)
	}
	if _, err := runOutput("cmd.exe", []string{"/c", "exit", "3"}, 10*time.Second); err == nil {
		t.Error("runOutput of a failing command returned nil error, want non-nil")
	}
}
