//go:build !windows

package engine

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Off Windows there is no console window to suppress, so
// hideChildConsole must be a no-op that leaves the command alone.
func TestHideChildConsoleIsNoop(t *testing.T) {
	cmd := exec.Command("adb", "devices")
	hideChildConsole(cmd)
	if cmd.SysProcAttr != nil {
		t.Errorf("hideChildConsole set SysProcAttr = %+v off Windows, want nil (no-op)", cmd.SysProcAttr)
	}
}

// runOutput must still capture output and report failures after the
// hideChildConsole call was added at its exec.CommandContext site.
func TestRunOutputStillCaptures(t *testing.T) {
	dir := fakeAdb(t, false)
	out, err := runOutput(filepath.Join(dir, "adb"), []string{"devices"}, 10*time.Second)
	if err != nil {
		t.Fatalf("runOutput(fake adb devices) = %v", err)
	}
	if !strings.Contains(out, "List of devices attached") {
		t.Errorf("runOutput output = %q, want it to contain the device list", out)
	}
	if _, err := runOutput(filepath.Join(dir, "adb"), []string{"-s", "NOPE", "get-state"}, 10*time.Second); err != nil {
		t.Errorf("runOutput of a succeeding fake adb = %v, want nil", err)
	}
}
