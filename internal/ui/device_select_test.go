package ui

import (
	"errors"
	"strings"
	"testing"

	"flashkit-desktop/internal/engine"
)

// Selection must follow the serial across polls. It used to follow
// the index, so plugging in a second phone (or unplugging the
// first) silently retargeted Flash/Erase at a different device.
func TestReconcileSelection(t *testing.T) {
	a := engine.Device{Serial: "AAA", State: "device"}
	b := engine.Device{Serial: "BBB", State: "device"}
	cases := []struct {
		prev string
		devs []engine.Device
		want int
	}{
		{"", nil, -1},
		{"", []engine.Device{a, b}, 0},    // first appearance auto-selects
		{"BBB", []engine.Device{a, b}, 1}, // same phone, same place
		{"BBB", []engine.Device{b, a}, 0}, // same phone, moved: follow it
		{"BBB", []engine.Device{a}, -1},   // selected phone gone: never retarget
		{"BBB", nil, -1},                  // nothing attached
	}
	for _, c := range cases {
		if got := reconcileSelection(c.prev, c.devs); got != c.want {
			t.Errorf("reconcileSelection(%q, %v) = %d, want %d", c.prev, c.devs, got, c.want)
		}
	}
}

// A failed listing (adb daemon mid-restart) must not wipe the
// device list or the selection.
func TestPollDevicesKeepsListOnError(t *testing.T) {
	app := &App{
		devCh:          make(chan devResult, 1),
		devices:        []engine.Device{{Serial: "AAA", State: "device"}},
		selected:       0,
		selectedSerial: "AAA",
	}
	app.devCh <- devResult{err: errors.New("adb devices failed")}
	app.pollDevices()
	if len(app.devices) != 1 || app.selected != 0 || app.devErr == "" {
		t.Errorf("after error poll: devices=%v selected=%d devErr=%q", app.devices, app.selected, app.devErr)
	}
}

// While a job runs, the target disappears for a few seconds
// rebooting between modes; the panel holds the last list for a
// few empty polls instead of flashing NO DEVICE, then clears.
func TestPollDevicesGraceWhileJobRuns(t *testing.T) {
	app := &App{
		devCh:          make(chan devResult, 1),
		devices:        []engine.Device{{Serial: "AAA", State: "bootloader", Fastboot: true}},
		selected:       0,
		selectedSerial: "AAA",
		activeJob:      &engine.Job{Done: make(chan struct{})},
	}
	for i := 0; i < 4; i++ {
		app.devCh <- devResult{devs: nil}
		app.pollDevices()
		if len(app.devices) != 1 {
			t.Fatalf("empty poll %d during job cleared the list", i+1)
		}
	}
	app.devCh <- devResult{devs: nil}
	app.pollDevices()
	if len(app.devices) != 0 || app.selected != -1 {
		t.Errorf("after grace: devices=%v selected=%d, want cleared", app.devices, app.selected)
	}
	// The same phone coming back reselects itself.
	app.devCh <- devResult{devs: []engine.Device{{Serial: "AAA", State: "device"}}}
	app.pollDevices()
	if app.selected != 0 {
		t.Errorf("returning phone not reselected: selected=%d", app.selected)
	}
}

func TestDeviceStatusWordAndHints(t *testing.T) {
	pal := Palette{}
	for state, want := range map[string]string{
		"bootloader":     "BOOTLOADER",
		"fastbootd":      "FASTBOOTD",
		"sideload":       "SIDELOAD",
		"recovery":       "RECOVERY",
		"no-permissions": "NO PERMISSIONS",
	} {
		if word, _ := deviceStatusWord(engine.Device{State: state}, pal); word != want {
			t.Errorf("deviceStatusWord(%q) = %q, want %q", state, word, want)
		}
	}
	if !strings.Contains(deviceHint(engine.Device{State: "unauthorized"}), "Allow") {
		t.Error("unauthorized hint must name the Allow prompt")
	}
	win := noDeviceHint("windows")
	for _, want := range []string{"cable", "USB 2.0", "fastboot", "USB debugging", "Install USB driver (optional)"} {
		if !strings.Contains(win, want) {
			t.Errorf("windows no-device hint must mention %q: %q", want, win)
		}
	}
	// Ordered guidance: cable/port before mode before driver.
	if strings.Index(win, "cable") > strings.Index(win, "fastboot") ||
		strings.Index(win, "fastboot") > strings.Index(win, "Install USB driver (optional)") {
		t.Errorf("windows no-device hint out of order: %q", win)
	}
	if !strings.Contains(noDeviceHint("linux"), "udev") {
		t.Error("linux no-device hint must name udev rules")
	}
	// No hint may send the user to unrelated PC-driver screens:
	// they only offer drivers for the PC itself (2026-12-11).
	for _, goos := range []string{"windows", "linux", "darwin"} {
		hint := noDeviceHint(goos)
		for _, banned := range []string{"Optional " + "updates", "Windows " + "Update", "optional " + "drivers"} {
			if strings.Contains(hint, banned) {
				t.Errorf("%s no-device hint must not mention %q: %q", goos, banned, hint)
			}
		}
	}
}

// A missing tool must be named with its fix instead of the
// generic empty-list text: a phone in fastboot on a PC with no
// fastboot binary otherwise looks like a cable problem.
func TestMissingToolsMessage(t *testing.T) {
	if got := missingToolsMessage("/tools/adb", "/tools/fastboot"); got != "" {
		t.Errorf("both tools present: got %q, want empty", got)
	}
	got := missingToolsMessage("/tools/adb", "")
	for _, want := range []string{"fastboot not found", "Download platform-tools", "Settings"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing fastboot message missing %q: %q", want, got)
		}
	}
	if strings.Contains(got, "adb and") {
		t.Errorf("adb is present and must not be named missing: %q", got)
	}
	got = missingToolsMessage("", "")
	if !strings.Contains(got, "adb and fastboot not found") {
		t.Errorf("both missing: got %q", got)
	}
}
