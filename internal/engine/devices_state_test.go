package engine

import (
	"os"
	"path/filepath"
	"testing"
)

// fakeAdbState writes adb/fastboot scripts that answer from canned
// files, so a test can make `adb devices` and `adb get-state`
// disagree, or make a device visible only to fastboot.
func fakeAdbState(t *testing.T, devicesOut, getStateOut, fastbootOut string) {
	t.Helper()
	dir := t.TempDir()
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("devices.txt", devicesOut)
	write("getstate.txt", getStateOut)
	write("fastboot.txt", fastbootOut)
	adb := "#!/bin/sh\n" +
		"if [ \"$1\" = \"devices\" ]; then cat \"$FAKE_ADB_DIR/devices.txt\"; exit 0; fi\n" +
		"if [ \"$1\" = \"-s\" ] && [ \"$3\" = \"get-state\" ]; then cat \"$FAKE_ADB_DIR/getstate.txt\"; exit 0; fi\n" +
		"exit 0\n"
	if err := os.WriteFile(filepath.Join(dir, "adb"), []byte(adb), 0o755); err != nil {
		t.Fatal(err)
	}
	fb := "#!/bin/sh\ncat \"$FAKE_ADB_DIR/fastboot.txt\"\nexit 0\n"
	if err := os.WriteFile(filepath.Join(dir, "fastboot"), []byte(fb), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_ADB_DIR", dir)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// Real-PC bug 2026-12-09: a phone already in OrangeFox sideload
// showed "recovery" in FlashKit, so the sideload flow refused it
// ("Sideload needs a booted device or one already in sideload mode
// (state: recovery)"). `adb devices` reported the true transport
// state ("sideload") while `adb get-state` lagged at "recovery".
// GetState must trust `adb devices` first.
func TestGetStatePrefersAdbDevicesOverGetState(t *testing.T) {
	fakeAdbState(t,
		"List of devices attached\nABC123\tsideload\n\n",
		"recovery\n",
		"")
	e := New()
	if st := e.GetState("ABC123"); st != "sideload" {
		t.Errorf("GetState(ABC123) = %q, want sideload", st)
	}
	devs, err := e.Devices()
	if err != nil {
		t.Fatal(err)
	}
	if len(devs) != 1 || devs[0].Serial != "ABC123" || devs[0].State != "sideload" {
		t.Errorf("Devices() = %+v, want one sideload device ABC123", devs)
	}
}

// When the serial is not in a successful `adb devices` list, the
// device is not reachable over adb: GetState reports unknown and
// does not ask get-state, which lagged behind the list on a real
// PC. get-state is only the fallback when the list itself fails
// (see TestGetStateFallsBackWhenListFails).
func TestGetStateAbsentFromListIsUnknown(t *testing.T) {
	fakeAdbState(t,
		"List of devices attached\n\n",
		"device\n",
		"")
	e := New()
	if st := e.GetState("ABC123"); st != "unknown" {
		t.Errorf("GetState(ABC123) = %q, want unknown", st)
	}
}

// A phone in fastboot mode is invisible to adb but visible to
// `fastboot devices`: it must still be listed, as a bootloader
// device, so the Home tab shows it instead of "No device attached".
func TestDevicesFastbootOnly(t *testing.T) {
	fakeAdbState(t,
		"List of devices attached\n\n",
		"unknown\n",
		"FAST123\tfastboot\n")
	e := New()
	devs, err := e.Devices()
	if err != nil {
		t.Fatal(err)
	}
	if len(devs) != 1 || devs[0].Serial != "FAST123" || devs[0].State != "bootloader" || !devs[0].Fastboot {
		t.Errorf("Devices() = %+v, want one bootloader device FAST123", devs)
	}
	if st := e.GetState("FAST123"); st != "bootloader" {
		t.Errorf("GetState(FAST123) = %q, want bootloader", st)
	}
}

func TestParseAdbDevicesSideload(t *testing.T) {
	devs := parseAdbDevices("List of devices attached\nABC123\tsideload\n")
	if len(devs) != 1 || devs[0].Serial != "ABC123" || devs[0].State != "sideload" {
		t.Errorf("parseAdbDevices(sideload) = %+v, want one sideload device", devs)
	}
}
