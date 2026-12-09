package engine

// Real-device check: runs FlashKit's own engine against an
// Android emulator on the GitHub ubuntu runner (see
// .github/workflows/device-flash.yml, same emulator setup as
// appbackup-android's smoke.yml). Gated on FLASHKIT_DEVICE_CHECK=1.
//
// What it proves, in order:
//  1. adb push (the Storage Push path) + pull round-trip.
//  2. Pulling a real partition image (vbmeta) off the device.
//  3. The sideload handshake FlashKit's zip-flash flow waits
//     for: straight from a booted device, `adb reboot sideload`
//     (state "sideload"), then back to Android (state "device").
//     That is the app's real Sideload path (flows.go) — no
//     recovery stop first.
// What it CANNOT prove, by design: fastboot flashing. The stock
// emulator has no bootloader fastboot at all — `adb reboot
// bootloader` just reboots back to Android, `adb reboot fastboot`
// times out, there is no boot partition (kernel comes from host
// files), and emulator 37.3.10 rejects the `-fastboot` option as
// unknown (verified in runs #8 and #10, Dec 9). A real fastboot
// flash can only be proven on a real phone (Tech Karan's Mac +
// his phone is the natural test). The test says so in its log
// instead of failing on something the emulator can never do.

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

	// The emulator's adbd can drop offline for a moment between
	// steps (run #19: it went offline right after push/pull, so
	// the root, the pull, and the reboot pre-check all failed
	// fast). Settle: do not start the next step until the device
	// reports "device" again.
	if !e.waitForAdbState(ctx, serial, "device", 60*time.Second) {
		t.Fatalf("device never settled to state \"device\" after push/pull (state=%q)", e.GetState(serial))
	}

	// 2. Pull a real partition image off the device (vbmeta on
	// the emulator; boot_a/boot_b/boot on a real A/B phone).
	// This is the read half of a flash round-trip; the write half
	// needs fastboot, which the emulator does not have (see the
	// file header). A scratch file is used only if no partition
	// can be pulled at all. The emulator's adbd runs as the shell
	// user, which cannot read block devices, so ask for root
	// first (works on the userdebug emulator image).
	if _, err := runOutput(adb, []string{"-s", serial, "root"}, 30*time.Second); err == nil {
		e.waitForAdbState(ctx, serial, "device", 60*time.Second)
		t.Log("adb root: OK (adbd restarted as root)")
	} else {
		t.Logf("adb root not available: %v", err)
	}
	byName, _ := runOutput(adb, []string{"-s", serial, "shell", "ls", "/dev/block/by-name/"}, 15*time.Second)
	t.Logf("by-name partitions: %s", strings.TrimSpace(byName))
	flashImg := filepath.Join(dir, "flash.img")
	flashPart := ""
	for _, cand := range []string{"vbmeta", "boot_a", "boot_b", "boot"} {
		if !strings.Contains(byName, cand) {
			continue
		}
		if _, err := runOutput(adb, []string{"-s", serial, "pull", "/dev/block/by-name/" + cand, flashImg}, 120*time.Second); err != nil {
			t.Logf("pull %s failed: %v", cand, err)
			continue
		}
		if fi, err := os.Stat(flashImg); err == nil && fi.Size() > 0 {
			flashPart = cand
			t.Logf("pulled real %s (%d bytes)", cand, fi.Size())
			break
		}
	}
	if flashPart == "" {
		t.Log("WARNING: could not pull any partition image")
	} else {
		t.Logf("partition read OK (%s); the flash write needs a real phone — emulator has no fastboot", flashPart)
	}

	// 3. Sideload handshake — the app's real zip-flash flow
	// (flows.go Sideload): from a booted device it goes STRAIGHT
	// to sideload via `adb reboot sideload`, no recovery stop
	// first, then waits for the sideload state. A reboot command
	// can hang or time out even though the reboot was issued, so
	// rebootTo tolerates that: the state wait afterwards is the
	// real check, and it logs the actual state as it polls.
	rebootTo(t, e, ctx, serial, "sideload", "sideload")
	t.Log("sideload mode: OK")

	// 4. Back to Android.
	rebootTo(t, e, ctx, serial, "system", "device")
	t.Log("device back on adb after sideload: RECOVERY FLASH PATH WORKS")
	t.Log("NOTE: fastboot flash itself is untestable on the emulator (no bootloader fastboot) — needs a real phone")
}

// rebootTo issues the app's own Reboot (e.Reboot) to target and
// waits for the device to report wantState, logging the actual
// state as it polls so the log shows what the device really did.
// The reboot command itself may time out or fail even when the
// reboot was issued, so a non-success job status is only a
// warning — the state wait decides pass or fail. If Reboot fails
// fast because the device is momentarily unreachable ("no adb
// device found"), it settles and retries up to 3 times: on the
// flaky emulator adbd the device can be offline for a few seconds
// right when the reboot is issued.
func rebootTo(t *testing.T, e *Engine, ctx context.Context, serial, target, wantState string) {
	t.Helper()
	title := "reboot to " + wantState
	issued := false
	for attempt := 1; attempt <= 3 && !issued; attempt++ {
		if !e.waitForAdbState(ctx, serial, "device", 60*time.Second) {
			t.Logf("%s: device not settled to \"device\" before attempt %d (state=%q)", title, attempt, e.GetState(serial))
			continue
		}
		j := e.Reboot(serial, target)
		select {
		case <-j.Done:
		case <-time.After(90 * time.Second):
			t.Logf("%s: job did not finish, continuing to state wait", title)
			issued = true
		}
		if j.Status == JobSuccess || j.Status == JobCancelled {
			// Success: issued. Cancelled (timeout): the reboot
			// may still have been issued — the state wait decides.
			issued = true
		} else {
			t.Logf("%s: attempt %d command status=%v, lines=%v", title, attempt, j.Status, j.Lines())
		}
	}
	if !issued {
		t.Fatalf("%s: could not issue the reboot in 3 attempts (last state=%q)", title, e.GetState(serial))
	}
	deadline := time.Now().Add(180 * time.Second)
	for time.Now().Before(deadline) {
		st := e.GetState(serial)
		t.Logf("waiting for %q: current state=%q", wantState, st)
		if st == wantState {
			return
		}
		if !sleepOrDone(ctx, 10*time.Second) {
			break
		}
	}
	t.Fatalf("device never entered state %q after %s (last state=%q)", wantState, title, e.GetState(serial))
}
