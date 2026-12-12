package driverfix

import (
	"strings"
	"testing"
	"time"
)

func TestXiaomiFixValuesExact(t *testing.T) {
	values := xiaomiFixValues()
	want := []regValue{
		{Name: "osvc", Type: 3, Data: []byte{0x00, 0x00}},
		{Name: "SkipContainerIdQuery", Type: 3, Data: []byte{0x01, 0x00, 0x00, 0x00}},
		{Name: "SkipBOSDescriptorQuery", Type: 3, Data: []byte{0x01, 0x00, 0x00, 0x00}},
	}
	if len(values) != len(want) {
		t.Fatalf("got %d values, want %d", len(values), len(want))
	}
	for i := range want {
		if values[i].Name != want[i].Name || values[i].Type != want[i].Type ||
			string(values[i].Data) != string(want[i].Data) {
			t.Errorf("value %d = %+v, want %+v", i, values[i], want[i])
		}
	}
}

func TestRegistryBackupName(t *testing.T) {
	name := registryBackupName(time.Date(2026, 12, 12, 16, 45, 30, 0, time.UTC))
	if name != "usbflags-18D1D00D0100-20261212-164530.reg" {
		t.Errorf("backup name = %q", name)
	}
	if got := latestRegistryBackup([]string{
		"usbflags-18D1D00D0100-20261212-164530.reg",
		"usbflags-18D1D00D0100-20261213-090000.reg",
		"unrelated.reg",
	}); got != "usbflags-18D1D00D0100-20261213-090000.reg" {
		t.Errorf("latest = %q", got)
	}
	if got := latestRegistryBackup(nil); got != "" {
		t.Errorf("latest of none = %q", got)
	}
}

func TestRegBackupRoundTripKeyAbsent(t *testing.T) {
	text := formatRegBackup(false, nil)
	if !strings.Contains(text, "Windows Registry Editor Version 5.00") ||
		!strings.Contains(text, xiaomiUsbflagsDisplay) {
		t.Fatalf("backup missing header/key:\n%s", text)
	}
	backup, err := parseRegBackup(text)
	if err != nil {
		t.Fatal(err)
	}
	if backup.KeyExisted {
		t.Error("key should be recorded as absent")
	}
	plan := planRestore(backup)
	if len(plan.Write) != 0 || len(plan.Delete) != 3 {
		t.Errorf("restore plan = %+v, want delete all 3", plan)
	}
}

func TestRegBackupRoundTripExistingValues(t *testing.T) {
	existing := []regValue{
		{Name: "osvc", Type: 3, Data: []byte{0x01, 0x02}},
		{Name: "SkipBOSDescriptorQuery", Type: 4, Data: []byte{0x05, 0, 0, 0}},
		// SkipContainerIdQuery absent before the fix.
	}
	text := formatRegBackup(true, existing)
	if !strings.Contains(text, `"osvc"=hex:01,02`) {
		t.Errorf("backup missing osvc hex:\n%s", text)
	}
	if !strings.Contains(text, `"SkipContainerIdQuery"=-`) {
		t.Errorf("backup missing deletion form:\n%s", text)
	}
	if !strings.Contains(text, `"SkipBOSDescriptorQuery"=dword:00000005`) {
		t.Errorf("backup missing dword:\n%s", text)
	}
	backup, err := parseRegBackup(text)
	if err != nil {
		t.Fatal(err)
	}
	if !backup.KeyExisted {
		t.Fatal("key should be recorded as existing")
	}
	plan := planRestore(backup)
	if len(plan.Delete) != 1 || plan.Delete[0] != "SkipContainerIdQuery" {
		t.Errorf("delete plan = %v", plan.Delete)
	}
	if len(plan.Write) != 2 {
		t.Fatalf("write plan = %+v", plan.Write)
	}
	byName := map[string]regValue{}
	for _, v := range plan.Write {
		byName[v.Name] = v
	}
	if got := byName["osvc"]; got.Type != 3 || string(got.Data) != "\x01\x02" {
		t.Errorf("osvc restored = %+v", got)
	}
	if got := byName["SkipBOSDescriptorQuery"]; got.Type != 4 ||
		string(got.Data) != "\x05\x00\x00\x00" {
		t.Errorf("SkipBOSDescriptorQuery restored = %+v", got)
	}
}

func TestParseRegBackupRejectsForeignFile(t *testing.T) {
	if _, err := parseRegBackup("Windows Registry Editor Version 5.00\r\n\r\n[HKEY_LOCAL_MACHINE\\SOFTWARE\\Other]\r\n\"x\"=hex:00\r\n"); err == nil {
		t.Error("foreign .reg file should be rejected")
	}
}

func TestXiaomiFixApplied(t *testing.T) {
	if !xiaomiFixApplied(xiaomiFixValues()) {
		t.Error("exact fix values should read as applied")
	}
	if xiaomiFixApplied(nil) {
		t.Error("no values should not read as applied")
	}
	partial := xiaomiFixValues()[:2]
	if xiaomiFixApplied(partial) {
		t.Error("partial values should not read as applied")
	}
	wrong := xiaomiFixValues()
	wrong[0].Data = []byte{0x01, 0x00}
	if xiaomiFixApplied(wrong) {
		t.Error("wrong osvc should not read as applied")
	}
}

func TestDriverFixArgsXiaomiRoundTrip(t *testing.T) {
	opts := driverFixOptions{
		infPath:    `C:\Users\a\AppData\Local\FlashKit\driverfix\xiaomi_driver\android_winusb.inf`,
		resultPath: `C:\Users\a\AppData\Local\FlashKit\driverfix\driver_result.txt`,
		logPath:    `C:\Users\a\AppData\Local\FlashKit\driverfix\driverfix.log`,
		action:     "xiaomi-fix",
		backupDir:  `C:\Users\a\AppData\Local\FlashKit\registry-backup`,
		issues: []DriverIssue{
			{Kind: "fastboot", InstanceID: `USB\VID_18D1&PID_D00D\1234`},
		},
	}
	parsed, found := parseDriverFixArgs(driverFixArgList(opts))
	if !found {
		t.Fatal("--driver-fix not recognised")
	}
	if parsed.action != opts.action || parsed.backupDir != opts.backupDir ||
		parsed.infPath != opts.infPath || len(parsed.issues) != 1 {
		t.Errorf("round trip = %+v", parsed)
	}

	restore := driverFixOptions{
		resultPath: opts.resultPath,
		logPath:    opts.logPath,
		action:     "xiaomi-restore",
		backupPath: `C:\Users\a\AppData\Local\FlashKit\registry-backup\usbflags-18D1D00D0100-20261212-164530.reg`,
	}
	parsed, found = parseDriverFixArgs(driverFixArgList(restore))
	if !found || parsed.action != "xiaomi-restore" ||
		parsed.backupPath != restore.backupPath {
		t.Errorf("restore round trip = %+v found=%v", parsed, found)
	}
}

func TestLaunchFailureMessageXiaomi(t *testing.T) {
	msg := launchFailureMessageFor(4551, `C:\log\driverfix.log`, "xiaomi-fix")
	if !strings.Contains(msg, "Xiaomi fastboot fix (optional)") ||
		!strings.Contains(msg, "Run as administrator") {
		t.Errorf("4551 xiaomi message = %q", msg)
	}
	msg = launchFailureMessageFor(1223, "", "xiaomi-restore")
	if !strings.Contains(msg, "not restored") {
		t.Errorf("1223 restore message = %q", msg)
	}
}
