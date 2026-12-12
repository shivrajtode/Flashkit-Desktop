package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Real-PC bug 2026-12-12: panel showed BOOTLOADER with
// serial "????????????", but Reboot to recovery failed
// immediately with "no adb device found (serial
// ????????????, state unknown)". The click-time
// `fastboot devices` probe had transiently listed nothing,
// so the flow fell through to the adb path and blamed adb
// for a fastboot phone. These tests pin the defences:
// probe retry, fresh device-list cache, wildcard matching,
// and transport-correct error messages.

// A probe that lists nothing once, then lists the phone,
// must not block the reboot.
func TestRebootWildcardTransientEmptyProbe(t *testing.T) {
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls.txt")
	count := filepath.Join(dir, "count.txt")
	fb := "#!/bin/sh\n" +
		"if [ \"$1\" = \"devices\" ]; then\n" +
		"  n=0; [ -f \"" + count + "\" ] && n=$(cat \"" + count + "\")\n" +
		"  n=$((n+1)); echo $n > \"" + count + "\"\n" +
		"  if [ $n -ge 2 ]; then printf '????????????\\tfastboot\\n'; fi\n" +
		"  exit 0\n" +
		"fi\n" +
		"echo \"$@\" >> \"" + calls + "\"\n" +
		"exit 0\n"
	adb := "#!/bin/sh\nprintf 'List of devices attached\\n\\n'\nexit 0\n"
	e := New()
	e.FastbootPath = filepath.Join(dir, "fastboot")
	e.AdbPath = filepath.Join(dir, "adb")
	if err := os.WriteFile(e.FastbootPath, []byte(fb), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.AdbPath, []byte(adb), 0o755); err != nil {
		t.Fatal(err)
	}
	j := e.Reboot("????????????", "recovery")
	waitJob(t, j)
	if j.Status != JobSuccess {
		t.Fatalf("Reboot status = %v, log: %v", j.Status, j.Lines())
	}
	if got := strings.TrimSpace(readCalls(t, calls)); got != "reboot-recovery" {
		t.Errorf("fastboot argv = %q, want %q (no -s)", got, "reboot-recovery")
	}
}

// The listing the user is looking at showed the phone in
// the bootloader; a click-time probe listing nothing must
// not override that while the listing is fresh.
func TestRebootWildcardFreshCacheFallback(t *testing.T) {
	e, calls := fakeFastbootSerial(t, "????????????\tfastboot\n", "")
	devs, err := e.Devices()
	if err != nil || len(devs) != 1 || devs[0].State != "bootloader" {
		t.Fatalf("Devices() = %+v, err %v", devs, err)
	}
	// Probe now transiently lists nothing.
	dir := filepath.Dir(calls)
	if err := os.WriteFile(filepath.Join(dir, "devices.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if st := e.GetState("????????????"); st != "bootloader" {
		t.Errorf("GetState = %q, want bootloader from fresh listing", st)
	}
	j := e.Reboot("????????????", "recovery")
	waitJob(t, j)
	if j.Status != JobSuccess {
		t.Fatalf("Reboot status = %v, log: %v", j.Status, j.Lines())
	}
	if got := strings.TrimSpace(readCalls(t, calls)); !strings.HasSuffix(got, "reboot-recovery") || strings.Contains(got, "-s") {
		t.Errorf("fastboot argv = %q, want reboot-recovery with no -s", got)
	}
}

// Once the listing is stale and nothing answers, reboot
// must fail clearly — naming the real problem, not adb.
func TestRebootWildcardExpiredCacheBlocked(t *testing.T) {
	e, calls := fakeFastbootSerial(t, "????????????\tfastboot\n", "")
	if _, err := e.Devices(); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(calls)
	if err := os.WriteFile(filepath.Join(dir, "devices.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	e.devicesMu.Lock()
	e.lastDevicesAt = time.Now().Add(-time.Minute)
	e.devicesMu.Unlock()
	// Drop the getvar probe record from Devices().
	_ = os.Remove(calls)
	j := e.Reboot("????????????", "recovery")
	waitJob(t, j)
	if j.Status != JobFailed {
		t.Fatalf("Reboot status = %v, want Failed; log: %v", j.Status, j.Lines())
	}
	log := strings.Join(j.Lines(), "\n")
	if strings.Contains(log, "no adb device") {
		t.Errorf("job log blames adb for a fastboot phone: %q", log)
	}
	if !strings.Contains(log, "not found") {
		t.Errorf("job log = %q, want a clear not-found message", log)
	}
	if got := readCalls(t, calls); got != "" {
		t.Errorf("fastboot was called with %q, want no command run", got)
	}
}

// The '?'-serial phone was swapped for another fastboot
// phone after selection: omitting -s would reboot the
// wrong phone, so block.
func TestRebootWildcardSwappedPhoneBlocked(t *testing.T) {
	e, calls := fakeFastbootSerial(t, "ABC123\tfastboot\n", "")
	j := e.Reboot("????????????", "recovery")
	waitJob(t, j)
	if j.Status != JobFailed {
		t.Fatalf("Reboot status = %v, want Failed; log: %v", j.Status, j.Lines())
	}
	if got := readCalls(t, calls); got != "" {
		t.Errorf("fastboot was called with %q, want no command run", got)
	}
}

// A stale adb "offline" entry for the '?'-serial must not
// mask the phone answering fastboot.
func TestGetStateWildcardStaleAdbEntry(t *testing.T) {
	e, _ := fakeFastbootSerial(t, "????????????\tfastboot\n", "")
	dir := filepath.Dir(e.AdbPath)
	adb := "#!/bin/sh\nprintf 'List of devices attached\\n????????????\\toffline\\n'\nexit 0\n"
	if err := os.WriteFile(filepath.Join(dir, "adb"), []byte(adb), 0o755); err != nil {
		t.Fatal(err)
	}
	if st := e.GetState("????????????"); st != "bootloader" {
		t.Errorf("GetState = %q, want bootloader", st)
	}
}

// Booted adb device: reboot still goes through adb with -s.
func TestRebootAdbDeviceUnchanged(t *testing.T) {
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls.txt")
	adb := "#!/bin/sh\n" +
		"if [ \"$1\" = \"devices\" ]; then printf 'List of devices attached\\nABC123\\tdevice\\n'; exit 0; fi\n" +
		"echo \"$@\" >> \"" + calls + "\"\n" +
		"exit 0\n"
	fb := "#!/bin/sh\nexit 0\n"
	e := New()
	e.AdbPath = filepath.Join(dir, "adb")
	e.FastbootPath = filepath.Join(dir, "fastboot")
	if err := os.WriteFile(e.AdbPath, []byte(adb), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.FastbootPath, []byte(fb), 0o755); err != nil {
		t.Fatal(err)
	}
	j := e.Reboot("ABC123", "recovery")
	waitJob(t, j)
	if j.Status != JobSuccess {
		t.Fatalf("Reboot status = %v, log: %v", j.Status, j.Lines())
	}
	if got := strings.TrimSpace(readCalls(t, calls)); got != "-s ABC123 reboot recovery" {
		t.Errorf("adb argv = %q, want %q", got, "-s ABC123 reboot recovery")
	}
}

// Sideload aimed at a fastboot phone must say so, not
// claim no adb device was found.
func TestSideloadFromBootloaderMessage(t *testing.T) {
	e, _ := fakeFastbootSerial(t, "????????????\tfastboot\n", "")
	zip := filepath.Join(t.TempDir(), "rom.zip")
	if err := os.WriteFile(zip, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	j := e.Sideload("????????????", zip)
	waitJob(t, j)
	if j.Status != JobFailed {
		t.Fatalf("Sideload status = %v, want Failed; log: %v", j.Status, j.Lines())
	}
	log := strings.Join(j.Lines(), "\n")
	if !strings.Contains(log, "fastboot mode") || strings.Contains(log, "no adb device") {
		t.Errorf("job log = %q, want fastboot-mode guidance", log)
	}
}
