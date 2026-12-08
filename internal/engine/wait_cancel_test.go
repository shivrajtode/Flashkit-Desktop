package engine

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestWaitForAdbStateRespectsCancel is a regression test for a live
// bug found 2026-12-06: pressing Cancel during a Sideload job that
// was waiting for the target to enter sideload mode did nothing —
// the job kept "Running" for the full 120s wait and then Failed,
// because waitForAdbState polled GetState in a loop that never
// looked at the job's context. A cancelled context must end the
// wait within a couple of seconds.
func TestWaitForAdbStateRespectsCancel(t *testing.T) {
	dir := t.TempDir()
	// Fake adb: get-state always answers "device", never "sideload".
	adb := "#!/bin/sh\necho device\nexit 0\n"
	if err := os.WriteFile(filepath.Join(dir, "adb"), []byte(adb), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	e := New()
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(200 * time.Millisecond)
		cancel()
	}()
	start := time.Now()
	if got := e.waitForAdbState(ctx, "ABC123", "sideload", 30*time.Second); got {
		t.Error("waitForAdbState returned true for a state the device never entered")
	}
	if dt := time.Since(start); dt > 5*time.Second {
		t.Errorf("waitForAdbState ignored the cancelled context: took %v (want < 5s)", dt)
	}
}

// TestWaitForFastbootdRespectsCancel is the same regression test for
// the GSI flow's fastbootd wait.
func TestWaitForFastbootdRespectsCancel(t *testing.T) {
	dir := t.TempDir()
	// Fake fastboot: getvar is-userspace never answers "yes".
	fb := "#!/bin/sh\necho \"is-userspace: no\"\nexit 0\n"
	if err := os.WriteFile(filepath.Join(dir, "fastboot"), []byte(fb), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	e := New()
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(200 * time.Millisecond)
		cancel()
	}()
	start := time.Now()
	if got := e.waitForFastbootd(ctx, "ABC123", 30*time.Second); got {
		t.Error("waitForFastbootd returned true for a device that never entered fastbootd")
	}
	if dt := time.Since(start); dt > 5*time.Second {
		t.Errorf("waitForFastbootd ignored the cancelled context: took %v (want < 5s)", dt)
	}
}
