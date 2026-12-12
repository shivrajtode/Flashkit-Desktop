package ui

import (
	"errors"
	"strings"
	"testing"

	"flashkit-desktop/internal/engine"
)

func TestReconcileSelectionWildcard(t *testing.T) {
	devs := []engine.Device{
		{Serial: "AAA", State: "device"},
		{Serial: "??????", State: "bootloader", Fastboot: true},
	}
	if got := reconcileSelection("????????????", devs); got != 1 {
		t.Errorf("wildcard count change reconcile = %d want 1", got)
	}
	if got := reconcileSelection("BBB", devs); got != -1 {
		t.Errorf("different phone reconcile = %d want -1", got)
	}
}

func TestDriverPanelMessage(t *testing.T) {
	// Multiple issues: count is mentioned.
	msg, show := driverPanelMessage([]engine.DriverIssue{
		{Name: "Android", ProblemCode: 28},
		{Name: "Android", ProblemCode: 43},
	}, nil, "")
	if !show || !strings.Contains(msg, "2 interfaces") ||
		!strings.Contains(msg, "Code 28") {
		t.Errorf("multi-issue panel = %q,%v", msg, show)
	}
	// Offline bound-but-silent wording.
	msg, _ = driverPanelMessage([]engine.DriverIssue{
		{Name: "Android", Offline: true, Service: "WinUSB"},
	}, nil, "")
	if !strings.Contains(msg, "offline") || !strings.Contains(msg, "USB 2.0") {
		t.Errorf("offline panel = %q", msg)
	}
	// Wrong service wording, no fake Code 0.
	msg, _ = driverPanelMessage([]engine.DriverIssue{
		{Name: "Android", Service: "WrongSvc"},
	}, nil, "")
	if !strings.Contains(msg, "wrong driver") || strings.Contains(msg, "Code 0") {
		t.Errorf("wrong-service panel = %q", msg)
	}
	// Vendor mode guidance instead of plain no-device.
	msg, show = driverPanelMessage(nil, []engine.DriverIssue{
		{Kind: "samsung-download", Guidance: "Phone detected in Samsung download mode."},
	}, "")
	if !show || !strings.Contains(msg, "Samsung download") {
		t.Errorf("mode panel = %q,%v", msg, show)
	}
	if title := modePanelTitle(engine.DriverIssue{Kind: "qualcomm-edl"}); !strings.Contains(title, "EDL") {
		t.Errorf("mode title = %q", title)
	}
	if _, show := driverPanelMessage(nil, nil, ""); show {
		t.Error("empty panel must not show")
	}
}

// A failed PnP scan keeps the last known driver issues instead
// of flickering the driver message away.
func TestPollDevicesScanErrorKeepsIssues(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("LOCALAPPDATA", "")
	app := &App{
		devCh:        make(chan devResult, 1),
		Engine:       engine.New(),
		driverIssues: []engine.DriverIssue{{Kind: "fastboot", InstanceID: "X"}},
		driverModes:  []engine.DriverIssue{{Kind: "qualcomm-edl", InstanceID: "Y"}},
	}
	app.devCh <- devResult{scanErr: errors.New("USB device scan failed")}
	app.pollDevices()
	if len(app.driverIssues) != 1 || len(app.driverModes) != 1 {
		t.Errorf("scan error wiped issues: %+v modes %+v", app.driverIssues, app.driverModes)
	}
	if app.driverScanErr == "" {
		t.Error("scan error must be recorded")
	}
	// A later successful scan replaces them and clears the error.
	app.devCh <- devResult{devs: []engine.Device{{Serial: "ABC", State: "offline"}},
		scan: engine.DriverScan{AndroidNodes: []engine.DriverIssue{
			{Kind: "adb", InstanceID: "Z", Service: "WinUSB"},
		}}}
	app.pollDevices()
	if app.driverScanErr != "" || len(app.driverIssues) != 1 ||
		!app.driverIssues[0].Offline {
		t.Errorf("offline correlation after scan = %+v err=%q", app.driverIssues, app.driverScanErr)
	}
}
