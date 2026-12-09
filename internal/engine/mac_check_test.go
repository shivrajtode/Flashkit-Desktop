package engine

// Mac function check: adb/fastboot and the Console job path on macOS.
// Run on the GitHub macOS runner by macos-smoke.yml.
// Gated on FLASHKIT_MAC_CHECK=1. Needs real platform-tools installed
// at the standard macOS location ~/Library/Android/sdk/platform-tools
// (NOT on PATH), so DetectTools must find them via the darwin case in
// platformToolsDirs. No Android device is attached on the runner, so
// `adb devices` must succeed with an empty list, never crash.

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestMacCheck(t *testing.T) {
	if os.Getenv("FLASHKIT_MAC_CHECK") == "" {
		t.Skip("set FLASHKIT_MAC_CHECK=1 to run the macOS function check")
	}
	e := New()
	adb, fb, err := e.DetectTools()
	if err != nil {
		t.Fatalf("DetectTools: %v", err)
	}
	if adb == "" || fb == "" {
		t.Fatalf("DetectTools found adb=%q fastboot=%q, want both", adb, fb)
	}
	// Must be the ~/Library/Android/sdk copy: proves the darwin
	// auto-detect path, not a PATH fallback.
	if !strings.Contains(adb, "Library/Android/sdk") {
		t.Errorf("adb found at %q, want the ~/Library/Android/sdk copy", adb)
	}
	if !strings.Contains(fb, "Library/Android/sdk") {
		t.Errorf("fastboot found at %q, want the ~/Library/Android/sdk copy", fb)
	}

	out, err := runOutput(adb, []string{"version"}, 15*time.Second)
	if err != nil {
		t.Fatalf("adb version: %v", err)
	}
	if !strings.Contains(out, "Android Debug Bridge") {
		t.Errorf("adb version output lacks Android Debug Bridge: %q", out)
	}

	out, err = runOutput(fb, []string{"--version"}, 15*time.Second)
	if err != nil {
		t.Fatalf("fastboot --version: %v", err)
	}
	if !strings.Contains(out, "fastboot") {
		t.Errorf("fastboot --version output lacks fastboot: %q", out)
	}

	// No device attached: must list zero devices and succeed.
	out, err = runOutput(adb, []string{"devices"}, 15*time.Second)
	if err != nil {
		t.Fatalf("adb devices: %v", err)
	}
	if !strings.Contains(out, "List of devices attached") {
		t.Errorf("adb devices output lacks device list header: %q", out)
	}

	// Console path: the same Run() the Console tab uses. The job
	// must finish successfully and stream the version output.
	j := e.Run("adb", "", []string{"version"}, "mac-check", 30*time.Second)
	select {
	case <-j.Done:
	case <-time.After(35 * time.Second):
		t.Fatal("console job did not finish")
	}
	if j.Status != JobSuccess {
		t.Errorf("console job status=%v lines=%v", j.Status, j.Lines())
	}
	joined := strings.Join(j.Lines(), "\n")
	if !strings.Contains(joined, "Android Debug Bridge") {
		t.Errorf("console job lines lack Android Debug Bridge: %q", joined)
	}
}
