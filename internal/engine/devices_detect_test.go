package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeTools writes adb/fastboot shell scripts with the given bodies
// and puts them first on PATH.
func fakeTools(t *testing.T, adbBody, fbBody string) {
	t.Helper()
	dir := t.TempDir()
	if adbBody != "" {
		if err := os.WriteFile(filepath.Join(dir, "adb"), []byte("#!/bin/sh\n"+adbBody), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if fbBody != "" {
		if err := os.WriteFile(filepath.Join(dir, "fastboot"), []byte("#!/bin/sh\n"+fbBody), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// On Linux without udev rules adb reports the phone as
// "????????????  no permissions (...)". That line used to be
// dropped as an unknown state, so a plugged-in phone showed as
// "No device attached" with no hint of the real problem.
func TestParseAdbDevicesNoPermissions(t *testing.T) {
	out := "List of devices attached\n" +
		"????????????\tno permissions (user in plugdev group; are your udev rules wrong?)\n" +
		"ABC123\tauthorizing\n" +
		"DEF456\tconnecting\n" +
		"GHI789\trescue\n\n"
	devs := parseAdbDevices(out)
	want := []string{"no-permissions", "unauthorized", "offline", "recovery"}
	if len(devs) != len(want) {
		t.Fatalf("got %d devices, want %d: %+v", len(devs), len(want), devs)
	}
	for i, w := range want {
		if devs[i].State != w {
			t.Errorf("device[%d] state = %q, want %q", i, devs[i].State, w)
		}
	}
	if connectionHint("no-permissions") == "" || connectionHint("unauthorized") == "" ||
		connectionHint("offline") == "" || connectionHint("device") != "" {
		t.Error("connectionHint must cover the hand-fixable states only")
	}
}

func TestParseFastbootDevices(t *testing.T) {
	out := "< waiting for any device >\nFAST123\tfastboot\nFAST123\tfastboot\n\nOTHER1\tsomething\n"
	got := parseFastbootDevices(out)
	if len(got) != 1 || got[0] != "FAST123" {
		t.Errorf("parseFastbootDevices = %v, want [FAST123]", got)
	}
}

func TestParseGetvarAll(t *testing.T) {
	out := "(bootloader) product: tulip\n(bootloader) is-userspace: yes\n" +
		"(bootloader) current-slot: b\nall: Done\nFinished. Total time: 0.001s\n"
	vars := parseGetvarAll(out)
	if vars["product"] != "tulip" || vars["is-userspace"] != "yes" || vars["current-slot"] != "b" {
		t.Errorf("parseGetvarAll = %v", vars)
	}
	if _, ok := vars["all"]; ok {
		t.Errorf("parseGetvarAll kept the trailer line: %v", vars)
	}
}

// `fastboot devices` looks the same for the bootloader and for
// fastbootd; only getvar is-userspace tells them apart. The list
// must say fastbootd (and carry product + slot) so the user knows
// logical partitions can flash.
func TestDevicesFastbootdProbe(t *testing.T) {
	fakeTools(t,
		"printf 'List of devices attached\\n\\n'\n",
		"if [ \"$2\" = \"devices\" ] || [ \"$1\" = \"devices\" ]; then printf 'FAST123\\tfastboot\\n'; exit 0; fi\n"+
			"printf '(bootloader) product: tulip\\n(bootloader) is-userspace: yes\\n(bootloader) current-slot: a\\nall: Done\\n'\n")
	e := New()
	devs, err := e.Devices()
	if err != nil {
		t.Fatal(err)
	}
	if len(devs) != 1 || devs[0].State != "fastbootd" || devs[0].Product != "tulip" || devs[0].Slot != "a" {
		t.Errorf("Devices() = %+v, want one fastbootd tulip slot a", devs)
	}
	if st := e.GetState("FAST123"); st != "fastbootd" {
		t.Errorf("GetState(FAST123) = %q, want fastbootd", st)
	}
}

// A stale adb entry from before the reboot (offline) must not mask
// a phone that is answering fastboot right now.
func TestDevicesStaleAdbEntryYieldsToFastboot(t *testing.T) {
	fakeTools(t,
		"printf 'List of devices attached\\nABC123\\toffline\\n\\n'\n",
		"if [ \"$1\" = \"devices\" ]; then printf 'ABC123\\tfastboot\\n'; exit 0; fi\n"+
			"printf '(bootloader) is-userspace: no\\nall: Done\\n'\n")
	e := New()
	devs, err := e.Devices()
	if err != nil {
		t.Fatal(err)
	}
	if len(devs) != 1 || devs[0].State != "bootloader" || !devs[0].Fastboot {
		t.Errorf("Devices() = %+v, want one bootloader device", devs)
	}
}

// A phone in fastboot mode is invisible to adb; if the adb list
// itself fails (daemon wedged), the fastboot device must still be
// listed instead of an error hiding it.
func TestDevicesAdbFailureStillListsFastboot(t *testing.T) {
	fakeTools(t,
		"echo 'adb server is out of date' >&2\nexit 1\n",
		"if [ \"$1\" = \"devices\" ]; then printf 'FAST123\\tfastboot\\n'; exit 0; fi\n"+
			"printf '(bootloader) is-userspace: no\\nall: Done\\n'\n")
	e := New()
	devs, err := e.Devices()
	if err != nil {
		t.Fatalf("Devices() err = %v, want the fastboot device listed", err)
	}
	if len(devs) != 1 || devs[0].Serial != "FAST123" || devs[0].State != "bootloader" {
		t.Errorf("Devices() = %+v, want one bootloader device FAST123", devs)
	}
}

// When `adb devices` succeeds it lists every transport adb can
// reach, so a missing serial is gone — get-state must not be
// consulted (it lagged behind the list on a real PC, and asking
// only added seconds to every reboot poll).
func TestGetStateListIsAuthoritative(t *testing.T) {
	fakeAdbState(t,
		"List of devices attached\n\n",
		"device\n",
		"")
	e := New()
	if st := e.GetState("ABC123"); st != "unknown" {
		t.Errorf("GetState(ABC123) = %q, want unknown (list succeeded, serial absent)", st)
	}
}

// get-state remains the fallback for when the devices list itself
// fails, e.g. the daemon is mid-restart.
func TestGetStateFallsBackWhenListFails(t *testing.T) {
	fakeTools(t,
		"if [ \"$1\" = \"devices\" ]; then exit 1; fi\n"+
			"if [ \"$3\" = \"get-state\" ]; then echo recovery; exit 0; fi\n",
		"exit 0\n")
	e := New()
	if st := e.GetState("ABC123"); st != "recovery" {
		t.Errorf("GetState(ABC123) = %q, want recovery", st)
	}
	if !strings.Contains(connectionHint("unauthorized"), "Allow") {
		t.Error("unauthorized hint must name the Allow prompt")
	}
}
