package engine

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDetectLogPathFor(t *testing.T) {
	win := detectLogPathFor("windows", `C:\Users\x\AppData\Local`, `C:\Users\x\AppData\Roaming`)
	if want := filepath.Join(`C:\Users\x\AppData\Local`, "FlashKit", "detect.log"); win != want {
		t.Errorf("windows detect log = %q, want %q", win, want)
	}
	linux := detectLogPathFor("linux", "", "/home/x/.config")
	if want := filepath.Join("/home/x/.config", "flashkit", "detect.log"); linux != want {
		t.Errorf("linux detect log = %q, want %q", linux, want)
	}
	if got := detectLogPathFor("linux", "", ""); got != "" {
		t.Errorf("no config dir: got %q, want empty", got)
	}
}

func TestFormatDetectLog(t *testing.T) {
	now := time.Date(2026, 12, 11, 23, 30, 0, 0, time.Local)
	probe := detectProbe{
		at:           now,
		adbPath:      `C:\tools\adb.exe`,
		fastbootPath: "",
		adbStdout:    "List of devices attached\n\n",
		adbStderr:    "* daemon started successfully\n",
		adbExit:      0,
		fbExit:       -1,
		deviceCount:  0,
	}
	issues := []DriverIssue{
		{Kind: "fastboot", ProblemCode: 28, HardwareID: `USB\VID_18D1&PID_D00D`,
			InstanceID: `USB\VID_18D1&PID_D00D\ABC`, InterfaceClass: "class_ff&subclass_42&prot_03"},
		{Kind: "adb", ProblemCode: 0, Service: "WrongSvc", HardwareID: `USB\VID_2717&PID_FF48&MI_01`,
			InstanceID: `USB\VID_2717&PID_FF48&MI_01\ABC`},
	}
	modes := []DriverIssue{{Kind: "samsung-download", HardwareID: `USB\VID_04E8&PID_685D`,
		InstanceID: `USB\VID_04E8&PID_685D\ABC`}}
	out := formatDetectLog(now, "manual refresh", issues, modes, nil, probe)
	for _, want := range []string{
		"=== detection 2026-12-11 23:30:00 (manual refresh)",
		"devices listed: 0, driver issues (PnP scan): 2",
		`driver issue: kind=fastboot code=28 service="" hwid=USB\VID_18D1&PID_D00D`,
		`driver issue: kind=adb code=0 service="WrongSvc"`,
		`detected mode: kind=samsung-download`,
		`adb: C:\tools\adb.exe devices -l (exit 0)`,
		"    List of devices attached",
		"    * daemon started successfully",
		"fastboot: not found",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("detect log missing %q:\n%s", want, out)
		}
	}
}

func TestFormatDetectLogCapsOutput(t *testing.T) {
	probe := detectProbe{adbPath: "adb", adbStdout: strings.Repeat("x", 10000), adbExit: 1, fbExit: -1}
	out := formatDetectLog(time.Now(), "device list empty", nil, nil, nil, probe)
	if !strings.Contains(out, "[truncated]") {
		t.Error("oversized tool output must be truncated in detect log")
	}
	if len(out) > 6000 {
		t.Errorf("detect log entry too large: %d bytes", len(out))
	}
}

// A missing fastboot binary with an empty list must be named
// with its fix, not reported as a plain empty list — otherwise
// a phone in fastboot looks like a cable problem.
func TestDevicesMissingFastbootNamed(t *testing.T) {
	dir := t.TempDir()
	adb := filepath.Join(dir, "adb")
	body := "#!/bin/sh\nprintf 'List of devices attached\\n\\n'\n"
	if err := os.WriteFile(adb, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	// PATH holds only the fake adb, so the fastboot PATH
	// fallback in FastbootBinary finds nothing.
	t.Setenv("PATH", dir)
	e := &Engine{AdbPath: adb}
	if e.FastbootBinary() != "" {
		t.Fatalf("fastboot unexpectedly resolved: %q", e.FastbootBinary())
	}
	devs, err := e.Devices()
	if len(devs) != 0 {
		t.Fatalf("devs = %v, want empty", devs)
	}
	var missing *MissingToolError
	if !errors.As(err, &missing) || missing.Tool != "fastboot" {
		t.Fatalf("err = %v, want MissingToolError{fastboot}", err)
	}
	if !strings.Contains(err.Error(), "Download platform-tools") {
		t.Errorf("missing-tool error must name the Settings fix: %q", err)
	}
	// The probe behind the error is kept for detect.log.
	e.detectMu.Lock()
	probe := e.lastDetect
	e.detectMu.Unlock()
	if probe == nil || probe.adbPath != adb || probe.fastbootPath != "" {
		t.Errorf("lastDetect = %+v, want adb path set, fastboot empty", probe)
	}
}
