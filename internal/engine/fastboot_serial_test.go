package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Real-PC bug 2026-12-11: tulip's bootloader reports its
// fastboot serial as "????????????". FlashKit passed it back
// as "-s ???????????? reboot-recovery" and fastboot sat at
// "< waiting for ???????????? >" forever. A '?'-serial must
// omit -s when it is the only fastboot device, and block when
// another fastboot phone is attached (omitting -s could aim
// flash/erase/reboot at the wrong phone).

func TestFastbootSerialArgs(t *testing.T) {
	cases := []struct {
		serial string
		count  int
		want   []string
		err    bool
	}{
		{"", 0, nil, false},
		{"ABC123", 1, []string{"-s", "ABC123"}, false},
		{"ABC123", 3, []string{"-s", "ABC123"}, false},
		{"????????????", 1, nil, false},
		{"????????????", 0, nil, false},
		{"????????????", 2, nil, true},
		{"AB?123", 1, nil, false},
		{"AB?123", 2, nil, true},
	}
	for _, c := range cases {
		got, err := fastbootSerialArgs(c.serial, c.count)
		if c.err {
			if err == nil {
				t.Errorf("fastbootSerialArgs(%q, %d): want error, got %v", c.serial, c.count, got)
			} else if !strings.Contains(err.Error(), "disconnect the other phone") {
				t.Errorf("fastbootSerialArgs(%q, %d) error = %q, want disconnect guidance", c.serial, c.count, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("fastbootSerialArgs(%q, %d): unexpected error %v", c.serial, c.count, err)
			continue
		}
		if strings.Join(got, " ") != strings.Join(c.want, " ") {
			t.Errorf("fastbootSerialArgs(%q, %d) = %v, want %v", c.serial, c.count, got, c.want)
		}
	}
}

// fakeFastbootSerial writes a fastboot script that answers
// `devices` from devicesOut, `getvar …` from getvarOut, and
// records every other invocation's argv (one line per call) to
// a calls file. A fake adb answering an empty list is included
// so Devices() can run. Returns the engine and calls file path.
func fakeFastbootSerial(t *testing.T, devicesOut, getvarOut string) (*Engine, string) {
	t.Helper()
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls.txt")
	write := func(name, content string, perm os.FileMode) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), perm); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write("devices.txt", devicesOut, 0o644)
	write("getvar.txt", getvarOut, 0o644)
	fb := "#!/bin/sh\n" +
		"if [ \"$1\" = \"devices\" ]; then cat \"" + dir + "/devices.txt\"; exit 0; fi\n" +
		"echo \"$@\" >> \"" + calls + "\"\n" +
		"if [ \"$1\" = \"getvar\" ] || [ \"$3\" = \"getvar\" ]; then cat \"" + dir + "/getvar.txt\"; exit 0; fi\n" +
		"exit 0\n"
	adb := "#!/bin/sh\nprintf 'List of devices attached\\n\\n'\nexit 0\n"
	e := New()
	e.FastbootPath = write("fastboot", fb, 0o755)
	e.AdbPath = write("adb", adb, 0o755)
	return e, calls
}

func waitJob(t *testing.T, j *Job) {
	t.Helper()
	select {
	case <-j.Done:
	case <-time.After(15 * time.Second):
		t.Fatalf("job %q did not finish; log: %v", j.Title, j.Lines())
	}
}

func readCalls(t *testing.T, calls string) string {
	t.Helper()
	b, err := os.ReadFile(calls)
	if os.IsNotExist(err) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The exact Shiva case: lone '?'-serial phone, Reboot to
// recovery must run `fastboot reboot-recovery` with no -s.
func TestRebootWildcardSerialOmitsDashS(t *testing.T) {
	e, calls := fakeFastbootSerial(t, "????????????\tfastboot\n", "")
	j := e.Reboot("????????????", "recovery")
	waitJob(t, j)
	if j.Status != JobSuccess {
		t.Fatalf("Reboot status = %v, log: %v", j.Status, j.Lines())
	}
	if got := strings.TrimSpace(readCalls(t, calls)); got != "reboot-recovery" {
		t.Errorf("fastboot argv = %q, want %q (no -s)", got, "reboot-recovery")
	}
}

// A normal serial keeps -s, even with other phones attached.
func TestRebootNormalSerialKeepsDashS(t *testing.T) {
	e, calls := fakeFastbootSerial(t, "ABC123\tfastboot\n????????????\tfastboot\n", "")
	j := e.Reboot("ABC123", "recovery")
	waitJob(t, j)
	if j.Status != JobSuccess {
		t.Fatalf("Reboot status = %v, log: %v", j.Status, j.Lines())
	}
	if got := strings.TrimSpace(readCalls(t, calls)); got != "-s ABC123 reboot-recovery" {
		t.Errorf("fastboot argv = %q, want %q", got, "-s ABC123 reboot-recovery")
	}
}

// '?'-serial plus another fastboot phone: block, never guess.
func TestRebootWildcardSerialMultiDeviceBlocked(t *testing.T) {
	e, calls := fakeFastbootSerial(t, "????????????\tfastboot\nABC123\tfastboot\n", "")
	j := e.Reboot("????????????", "recovery")
	waitJob(t, j)
	if j.Status != JobFailed {
		t.Fatalf("Reboot status = %v, want Failed; log: %v", j.Status, j.Lines())
	}
	if log := strings.Join(j.Lines(), "\n"); !strings.Contains(log, "disconnect the other phone") {
		t.Errorf("job log = %q, want disconnect guidance", log)
	}
	if got := readCalls(t, calls); got != "" {
		t.Errorf("fastboot was called with %q, want no command run", got)
	}
}

// '?'-serial but no fastboot device attached: block instead of
// letting fastboot wait for any device forever.
func TestRunWildcardSerialNoDeviceBlocked(t *testing.T) {
	e, calls := fakeFastbootSerial(t, "", "")
	j := e.Run("fastboot", "????????????", []string{"reboot"}, "Reboot", time.Minute)
	waitJob(t, j)
	if j.Status != JobFailed {
		t.Fatalf("Run status = %v, want Failed; log: %v", j.Status, j.Lines())
	}
	if got := readCalls(t, calls); got != "" {
		t.Errorf("fastboot was called with %q, want no command run", got)
	}
}

// A '-s ????????????' typed by hand in the console is stripped.
func TestRunConsoleWildcardSerialFlagStripped(t *testing.T) {
	e, calls := fakeFastbootSerial(t, "????????????\tfastboot\n", "")
	j := e.Run("fastboot", "????????????",
		[]string{"-s", "????????????", "reboot"}, "Console", time.Minute)
	waitJob(t, j)
	if j.Status != JobSuccess {
		t.Fatalf("Run status = %v, log: %v", j.Status, j.Lines())
	}
	if got := strings.TrimSpace(readCalls(t, calls)); got != "reboot" {
		t.Errorf("fastboot argv = %q, want %q", got, "reboot")
	}
}

// Devices() still lists the '?'-serial as reported, and the
// getvar probe runs without -s so product/slot still fill in.
func TestDevicesWildcardSerialProbe(t *testing.T) {
	e, calls := fakeFastbootSerial(t,
		"????????????\tfastboot\n",
		"(bootloader) product: tulip\n(bootloader) is-userspace: no\n(bootloader) current-slot: _a\n")
	devs, err := e.Devices()
	if err != nil {
		t.Fatal(err)
	}
	if len(devs) != 1 || devs[0].Serial != "????????????" ||
		devs[0].State != "bootloader" || devs[0].Product != "tulip" || devs[0].Slot != "a" {
		t.Errorf("Devices() = %+v, want lone ???????????? bootloader tulip slot a", devs)
	}
	if got := strings.TrimSpace(readCalls(t, calls)); got != "getvar all" {
		t.Errorf("getvar argv = %q, want %q (no -s)", got, "getvar all")
	}
	if st := e.GetState("????????????"); st != "bootloader" {
		t.Errorf("GetState(????????????) = %q, want bootloader", st)
	}
}
