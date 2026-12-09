package engine

// Real-device flash check: runs FlashKit's own engine against an
// Android emulator on the GitHub ubuntu runner (see
// .github/workflows/device-flash.yml, same emulator setup as
// appbackup-android's smoke.yml). Gated on FLASHKIT_DEVICE_CHECK=1.
//
// What it proves, in order:
//  1. adb push (the Storage Push path) + pull round-trip.
//  2. adb reboot bootloader, then fastboot sees the device.
//  3. fastboot flash boot with the emulator's OWN boot image
//     (pulled from the device first, so the exact bytes go back),
//     then fastboot reboot and the device comes back to adb.
//     That is a real flash, end to end — not a dry run.
// If pulling the boot image fails, the flash still runs with a
// small scratch file and only the flash command's success is
// checked (the emulator is disposable; the reboot check is skipped
// in that case).

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func runJob(t *testing.T, e *Engine, tool, serial string, args []string, title string, timeout time.Duration) []string {
	t.Helper()
	j := e.Run(tool, serial, args, title, timeout)
	select {
	case <-j.Done:
	case <-time.After(timeout + 30*time.Second):
		t.Fatalf("%s: job did not finish", title)
	}
	if j.Status != JobSuccess {
		t.Fatalf("%s: status=%v lines=%v", title, j.Status, j.Lines())
	}
	return j.Lines()
}

func TestDeviceCheck(t *testing.T) {
	if os.Getenv("FLASHKIT_DEVICE_CHECK") == "" {
		t.Skip("set FLASHKIT_DEVICE_CHECK=1 to run the real-device flash check")
	}
	e := New()
	adb, fb, err := e.DetectTools()
	if err != nil {
		t.Fatalf("DetectTools: %v", err)
	}
	if adb == "" || fb == "" {
		t.Fatalf("DetectTools found adb=%q fastboot=%q, want both", adb, fb)
	}
	t.Logf("adb=%s fastboot=%s", adb, fb)

	// Wait for the emulator to appear in `adb devices`.
	var serial string
	deadline := time.Now().Add(180 * time.Second)
	for time.Now().Before(deadline) {
		out, err := runOutput(adb, []string{"devices"}, 15*time.Second)
		if err == nil {
			for _, line := range strings.Split(out, "\n") {
				f := strings.Fields(strings.TrimSpace(line))
				if len(f) >= 2 && f[1] == "device" {
					serial = f[0]
					break
				}
			}
		}
		if serial != "" {
			break
		}
		time.Sleep(5 * time.Second)
	}
	if serial == "" {
		t.Fatal("no adb device appeared in 180s")
	}
	t.Logf("device serial: %s", serial)

	ctx := context.Background()

	// 1. Push + pull round-trip (Storage Push path).
	dir := t.TempDir()
	local := filepath.Join(dir, "flashkit-test.txt")
	payload := []byte("flashkit-device-check\n")
	if err := os.WriteFile(local, payload, 0o644); err != nil {
		t.Fatal(err)
	}
	remote := "/sdcard/Download/flashkit-test.txt"
	runJob(t, e, "adb", serial, []string{"push", local, remote}, "push test file", 60*time.Second)
	out, err := runOutput(adb, []string{"-s", serial, "shell", "ls", remote}, 15*time.Second)
	if err != nil || !strings.Contains(out, "flashkit-test.txt") {
		t.Fatalf("pushed file not on device: out=%q err=%v", out, err)
	}
	back := filepath.Join(dir, "back.txt")
	runJob(t, e, "adb", serial, []string{"pull", remote, back}, "pull test file", 60*time.Second)
	got, err := os.ReadFile(back)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(payload) {
		t.Fatalf("pull round-trip mismatch: got %q", got)
	}
	t.Log("push/pull round-trip: OK")

	// 2. Pull the emulator's own boot image, to flash it back.
	bootImg := filepath.Join(dir, "boot.img")
	roundTrip := false
	if _, err := runOutput(adb, []string{"-s", serial, "pull", "/dev/block/by-name/boot", bootImg}, 120*time.Second); err == nil {
		if fi, err := os.Stat(bootImg); err == nil && fi.Size() > 1024*1024 {
			roundTrip = true
			t.Logf("pulled real boot.img (%d bytes)", fi.Size())
		}
	}
	if !roundTrip {
		// Fallback: a small scratch image; only the flash command
		// itself is checked, the reboot check is skipped below.
		bootImg = filepath.Join(dir, "scratch.img")
		if err := os.WriteFile(bootImg, make([]byte, 1024*1024), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Log("WARNING: could not pull the real boot image; flashing a scratch image instead")
	}

	// 3. Reboot to bootloader, fastboot must see the device.
	runJob(t, e, "adb", serial, []string{"reboot", "bootloader"}, "reboot to bootloader", 60*time.Second)
	fbDeadline := time.Now().Add(120 * time.Second)
	for time.Now().Before(fbDeadline) {
		if e.isFastbootDevice(serial) {
			break
		}
		time.Sleep(5 * time.Second)
	}
	if !e.isFastbootDevice(serial) {
		t.Fatal("device never appeared in fastboot mode")
	}
	t.Log("fastboot sees the device: OK")
	fbOut, err := runOutput(fb, []string{"-s", serial, "getvar", "product"}, 15*time.Second)
	if err != nil {
		t.Fatalf("fastboot getvar: %v", err)
	}
	t.Logf("fastboot getvar product: %s", strings.TrimSpace(fbOut))

	// 4. THE FLASH: fastboot flash boot <image>.
	lines := runJob(t, e, "fastboot", serial, []string{"flash", "boot", bootImg}, "flash boot", 300*time.Second)
	joined := strings.Join(lines, "\n")
	if !strings.Contains(strings.ToLower(joined), "finished") && !strings.Contains(strings.ToLower(joined), "okay") {
		t.Fatalf("flash output lacks Finished/OKAY: %q", joined)
	}
	t.Log("fastboot flash boot: OK")

	if !roundTrip {
		t.Log("flash command accepted; reboot check skipped (scratch image)")
		return
	}

	// 5. Reboot back to Android and confirm the device returns.
	runJob(t, e, "fastboot", serial, []string{"reboot"}, "reboot to Android", 60*time.Second)
	if !e.waitForAdbState(ctx, serial, "device", 180*time.Second) {
		t.Fatal("device did not come back to adb after the flash + reboot")
	}
	t.Log("device back on adb after flash + reboot: FLASH WORKS")
}
