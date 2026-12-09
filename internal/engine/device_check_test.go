package engine

// Real-device flash check: runs FlashKit's own engine against an
// Android emulator on the GitHub ubuntu runner (see
// .github/workflows/device-flash.yml, same emulator setup as
// appbackup-android's smoke.yml). Gated on FLASHKIT_DEVICE_CHECK=1.
//
// What it proves, in order:
//  1. adb push (the Storage Push path) + pull round-trip.
//  2. adb reboot bootloader, then fastboot sees the device.
//  3. fastboot flash with the emulator's OWN image of that
//     partition (pulled from the device first, so the exact bytes
//     go back), then fastboot reboot and the device comes back to
//     adb. That is a real flash, end to end — not a dry run.
//     The emulator has no boot partition at all (its kernel is
//     loaded from host files) and no fastboot interface unless it
//     is started with `-fastboot <port>` (see device-flash.yml),
//     so the flash target is discovered from by-name: vbmeta
//     first (small, present on the emulator), then boot_a/boot_b/
//     boot. If the device never shows in bootloader fastboot, it
//     falls back to userspace fastbootd (`adb reboot fastboot`).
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

	// 2. Pull the emulator's own image of a real partition, to
	// flash it back. The emulator has no boot partition (its
	// kernel comes from host files), so vbmeta — small, and
	// present in by-name — is the flash target there; boot_a/
	// boot_b/boot are the targets on a real A/B phone.
	byName, _ := runOutput(adb, []string{"-s", serial, "shell", "ls", "/dev/block/by-name/"}, 15*time.Second)
	t.Logf("by-name partitions: %s", strings.TrimSpace(byName))
	flashImg := filepath.Join(dir, "flash.img")
	flashPart := ""
	roundTrip := false
	for _, cand := range []string{"vbmeta", "boot_a", "boot_b", "boot"} {
		if !strings.Contains(byName, cand) {
			continue
		}
		if _, err := runOutput(adb, []string{"-s", serial, "pull", "/dev/block/by-name/" + cand, flashImg}, 120*time.Second); err != nil {
			t.Logf("pull %s failed: %v", cand, err)
			continue
		}
		if fi, err := os.Stat(flashImg); err == nil && fi.Size() > 0 {
			roundTrip = true
			flashPart = cand
			t.Logf("pulled real %s (%d bytes)", cand, fi.Size())
			break
		}
	}
	if !roundTrip {
		// Fallback: a small scratch image; only the flash command
		// itself is checked, the reboot check is skipped below.
		flashPart = "boot"
		flashImg = filepath.Join(dir, "scratch.img")
		if err := os.WriteFile(flashImg, make([]byte, 1024*1024), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Log("WARNING: could not pull a real partition image; flashing a scratch image instead")
	}

	// 3. Reboot to bootloader, fastboot must see the device.
	// Log both adb and fastboot listings while waiting, so the log
	// shows what the emulator actually did (stayed in bootloader,
	// rebooted back to Android, or vanished).
	runJob(t, e, "adb", serial, []string{"reboot", "bootloader"}, "reboot to bootloader", 60*time.Second)
	inFastboot := waitForFastboot(t, e, adb, fb, serial, 180*time.Second)
	if !inFastboot && e.GetState(serial) == "device" {
		// The emulator came back to Android instead of staying in
		// the bootloader: try userspace fastboot (fastbootd).
		t.Log("device came back to adb instead of fastboot; trying fastbootd")
		runJob(t, e, "adb", serial, []string{"reboot", "fastboot"}, "reboot to fastbootd", 60*time.Second)
		inFastboot = waitForFastboot(t, e, adb, fb, serial, 180*time.Second)
	}
	if !inFastboot {
		t.Fatal("device never appeared in fastboot mode (bootloader or fastbootd)")
	}
	t.Log("fastboot sees the device: OK")
	fbOut, err := runOutput(fb, []string{"-s", serial, "getvar", "product"}, 15*time.Second)
	if err != nil {
		t.Fatalf("fastboot getvar: %v", err)
	}
	t.Logf("fastboot getvar product: %s", strings.TrimSpace(fbOut))

	// 4. THE FLASH: fastboot flash <partition> <image>.
	lines := runJob(t, e, "fastboot", serial, []string{"flash", flashPart, flashImg}, "flash "+flashPart, 300*time.Second)
	joined := strings.Join(lines, "\n")
	if !strings.Contains(strings.ToLower(joined), "finished") && !strings.Contains(strings.ToLower(joined), "okay") {
		t.Fatalf("flash output lacks Finished/OKAY: %q", joined)
	}
	t.Logf("fastboot flash %s: OK", flashPart)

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

// waitForFastboot polls `fastboot devices` until serial shows up,
// logging the adb/fastboot listings as it goes so a failure shows
// what the emulator actually did.
func waitForFastboot(t *testing.T, e *Engine, adb, fb, serial string, timeout time.Duration) bool {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if e.isFastbootDevice(serial) {
			t.Log("fastboot sees the device: OK")
			return true
		}
		adbOut, _ := runOutput(adb, []string{"devices"}, 10*time.Second)
		fbOut, _ := runOutput(fb, []string{"devices"}, 10*time.Second)
		t.Logf("waiting for fastboot: adb devices=%q fastboot devices=%q", strings.TrimSpace(adbOut), strings.TrimSpace(fbOut))
		time.Sleep(10 * time.Second)
	}
	return e.isFastbootDevice(serial)
}
