package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPresetCounts(t *testing.T) {
	if got := len(FastbootPresets); got != 18 {
		t.Fatalf("fastboot presets: got %d, want 18", got)
	}
	if got := len(AdbPresets); got != 17 {
		t.Fatalf("adb presets: got %d, want 17", got)
	}
	if got := len(AllPresets()); got != 35 {
		t.Fatalf("all presets: got %d, want 35", got)
	}
}

func TestPresetDangerousFlags(t *testing.T) {
	dangerous := map[string]bool{
		"flashing unlock":          true,
		"flashing lock":            true,
		"flashing unlock_critical": true,
		"flashing lock_critical":   true,
		"oem unlock":               true,
		"oem lock":                 true,
		"remount":                  true,
	}
	for _, p := range AllPresets() {
		if want := dangerous[p.Label]; p.Dangerous != want {
			t.Errorf("preset %q: dangerous=%v, want %v", p.Label, p.Dangerous, want)
		}
		if p.Tool != ToolADB && p.Tool != ToolFastboot {
			t.Errorf("preset %q: bad tool %v", p.Label, p.Tool)
		}
		if p.Label == "" || p.Command == "" {
			t.Errorf("preset %+v: empty label/command", p)
		}
	}
	// Spot-check exact commands copied from FlowLogic.kt.
	for _, want := range []Preset{
		{ToolFastboot, "set_active a/b", "set_active a", false},
		{ToolFastboot, "reboot-edl (oem edl)", "oem edl", false},
		{ToolADB, "push / pull", "push", false},
		{ToolADB, "shell ls /sdcard", "shell ls /sdcard", false},
	} {
		found := false
		for _, p := range AllPresets() {
			if p.Label == want.Label && p.Command == want.Command && p.Tool == want.Tool && p.Dangerous == want.Dangerous {
				found = true
			}
		}
		if !found {
			t.Errorf("preset %+v not found exactly", want)
		}
	}
}

func TestToolFromTyped(t *testing.T) {
	cases := []struct {
		in   string
		tool Tool
		ok   bool
	}{
		{"adb reboot", ToolADB, true},
		{"fastboot devices", ToolFastboot, true},
		{"  adb shell ls", ToolADB, true},
		{"ADB reboot", ToolADB, true},
		{"Fastboot getvar all", ToolFastboot, true},
		{"adb", ToolADB, true},
		{"reboot", 0, false},
		{"", 0, false},
		{"   ", 0, false},
		{"adbx reboot", 0, false},
		{"shell ls", 0, false},
	}
	for _, c := range cases {
		tool, ok := ToolFromTyped(c.in)
		if ok != c.ok || (ok && tool != c.tool) {
			t.Errorf("ToolFromTyped(%q) = (%v, %v), want (%v, %v)", c.in, tool, ok, c.tool, c.ok)
		}
	}
}

func TestStripToolPrefix(t *testing.T) {
	cases := []struct{ in, want string }{
		{"adb reboot bootloader", "reboot bootloader"},
		{"fastboot getvar all", "getvar all"},
		{"reboot", "reboot"},
		{"adb", ""},
		{"  adb   shell ls ", "shell ls"},
		{"FASTBOOT devices", "devices"},
		{"adbx reboot", "adbx reboot"},
		{"", ""},
	}
	for _, c := range cases {
		if got := StripToolPrefix(c.in); got != c.want {
			t.Errorf("StripToolPrefix(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

const cannedLsLa = `total 48
drwxrwx--x  4 root sdcard_rw 4096 Dec  5 14:00 .
drwxr-xr-x  3 root root      4096 Dec  5 13:00 ..
drwxrwx--x  2 root sdcard_rw 4096 Dec  5 14:00 Download
-rw-rw----  1 root sdcard_rw 123456 Dec  5 12:30 rom.zip
-rw-rw----  1 root sdcard_rw 0 Dec  5 12:31 empty file with spaces.txt
lrwxrwxrwx  1 root root        11 Dec  5 12:00 link -> /sdcard/rom.zip
`

func TestParseLsLa(t *testing.T) {
	entries, err := parseLsLa(cannedLsLa, "/sdcard")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 4 {
		t.Fatalf("got %d entries, want 4: %+v", len(entries), entries)
	}
	byName := map[string]RemoteEntry{}
	for _, en := range entries {
		byName[en.Name] = en
	}
	if d := byName["Download"]; !d.IsDir || d.Path != "/sdcard/Download" {
		t.Errorf("Download: %+v", d)
	}
	if f := byName["rom.zip"]; f.IsDir || f.Size != 123456 || f.Path != "/sdcard/rom.zip" {
		t.Errorf("rom.zip: %+v", f)
	}
	if f := byName["empty file with spaces.txt"]; f.Size != 0 || f.IsDir {
		t.Errorf("spaced name: %+v", f)
	}
	if l := byName["link"]; l.Name != "link" || l.IsDir {
		t.Errorf("symlink: %+v (want name 'link', not a dir)", l)
	}
}

func TestProgressParsing(t *testing.T) {
	cases := []struct {
		in   string
		want float64
		ok   bool
	}{
		{" 47%", 47, true},
		{"sending sparse 'system' 3/5 (47%)", 47, true},
		{"serving: 'rom.zip' (~47%)", 47, true},
		{"100%", 100, true},
		{"[ 12.5% ]", 12.5, true},
		{"no percent here", 0, false},
		{"", 0, false},
		{"OKAY [  0.123s]", 0, false},
	}
	for _, c := range cases {
		got, ok := ProgressFromLine(c.in)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("ProgressFromLine(%q) = (%v, %v), want (%v, %v)", c.in, got, ok, c.want, c.ok)
		}
	}
	// Append() must update Job.Progress from a % line.
	j := newJob("test", time.Second)
	j.Append("writing 'system'...")
	if j.Progress != -1 {
		t.Errorf("Progress after plain line = %v, want -1", j.Progress)
	}
	j.Append(" 47%")
	if j.Progress != 47 {
		t.Errorf("Progress after 47%% line = %v, want 47", j.Progress)
	}
	if len(j.Lines()) != 2 {
		t.Errorf("Lines() = %d, want 2", len(j.Lines()))
	}
}

func TestRiskyPartitions(t *testing.T) {
	// Exact APK list (FlowLogic.RISKY_PARTITIONS, 20 entries).
	for _, p := range []string{"bootloader", "aboot", "abl", "xbl", "xbl_config", "sbl1", "tz", "hyp", "rpm", "pmic", "devcfg", "keymaster", "cmnlib", "cmnlib64", "storsec", "aop", "qupfw", "multiimgoem", "uefisecapp", "splash"} {
		if !IsRiskyPartition(p) {
			t.Errorf("%q should be risky", p)
		}
	}
	for _, p := range []string{"boot", "system", "super", "userdata", "vbmeta", "modem", "dsp", "bluetooth"} {
		if IsRiskyPartition(p) {
			t.Errorf("%q should not be risky", p)
		}
	}
	if len(RiskyPartitions) != 20 {
		t.Errorf("RiskyPartitions = %d, want 20", len(RiskyPartitions))
	}
	if len(FlashPartitions) != 12 {
		t.Errorf("FlashPartitions = %d, want 12", len(FlashPartitions))
	}
	want := []string{"boot", "recovery", "vbmeta", "vbmeta_system", "dtbo", "vendor_boot", "init_boot", "system", "vendor", "product", "super", "userdata"}
	for i, p := range want {
		if FlashPartitions[i] != p {
			t.Errorf("FlashPartitions[%d] = %q, want %q", i, FlashPartitions[i], p)
		}
	}
}

func TestPathValidationRefusals(t *testing.T) {
	e := New()
	missing := filepath.Join(t.TempDir(), "nope.zip")

	// Each of these must return a *Job that is already Failed, with a
	// clear message in its log — never nil, never a panic, never a hang.
	failed := []*Job{
		e.Sideload("ABC123", missing),
		e.Flash("ABC123", "boot", missing, false),
		e.InstallAPK("ABC123", missing, false, false, false),
		e.Push("ABC123", missing, "/sdcard/x"),
		e.RemoteDelete("ABC123", "/"),
		e.RemoteDelete("ABC123", "/sdcard"),
		e.RemoteDelete("ABC123", ""),
		e.Reboot("ABC123", "sideways"),
		e.GSIFlash("ABC123", missing, missing, true, "system"),
	}
	for i, j := range failed {
		if j == nil {
			t.Fatalf("job %d is nil", i)
		}
		select {
		case <-j.Done:
		case <-time.After(5 * time.Second):
			t.Fatalf("job %d (%s) did not finish", i, j.Title)
		}
		if j.Status != JobFailed {
			t.Errorf("job %d (%s): status %v, want Failed", i, j.Title, j.Status)
		}
		if len(j.Lines()) == 0 {
			t.Errorf("job %d (%s): empty log, want a clear error message", i, j.Title)
		}
	}
	// Wrong extension is refused even when the file exists.
	zip := filepath.Join(t.TempDir(), "rom.img")
	if err := os.WriteFile(zip, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	j := e.Sideload("ABC123", zip)
	<-j.Done
	if j.Status != JobFailed || !strings.Contains(strings.Join(j.Lines(), "\n"), "zip") {
		t.Errorf("Sideload non-zip: status %v log %v", j.Status, j.Lines())
	}
}

// fakeAdb writes a small shell script named `adb` (and optionally
// `fastboot`) onto PATH that prints canned output, then returns the
// dir so the caller can t.Setenv PATH. The script understands
// `devices`, `devices -l`, `-s <serial> get-state`, and `shell ls -la`.
func fakeAdb(t *testing.T, withFastboot bool) string {
	t.Helper()
	dir := t.TempDir()
	adb := `#!/bin/sh
if [ "$1" = "devices" ]; then
  if [ "$2" = "-l" ]; then
    printf '* daemon not running; starting now at tcp:5037\n* daemon started successfully\nList of devices attached\nABC123\tdevice product:tulip model:Redmi_Note_6_Pro device:tulip\nXYZ999\toffline\n\n'
  else
    printf 'List of devices attached\nABC123\tdevice\nXYZ999\toffline\n\n'
  fi
  exit 0
fi
if [ "$1" = "-s" ] && [ "$3" = "get-state" ]; then
  if [ "$2" = "ABC123" ]; then echo device; else echo unknown; fi
  exit 0
fi
if [ "$1" = "-s" ] && [ "$3" = "shell" ]; then
  echo "total 8"
  echo "drwxrwx--x  2 root sdcard_rw 4096 Dec  5 14:00 Download"
  echo "-rw-rw----  1 root sdcard_rw 42 Dec  5 12:30 rom.zip"
  exit 0
fi
echo "fake-adb: $*"
exit 0
`
	if err := os.WriteFile(filepath.Join(dir, "adb"), []byte(adb), 0o755); err != nil {
		t.Fatal(err)
	}
	if withFastboot {
		fb := "#!/bin/sh\nprintf 'ABC123\tfastboot\\n'\nexit 0\n"
		if err := os.WriteFile(filepath.Join(dir, "fastboot"), []byte(fb), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return dir
}

func TestDevicesWithFakeAdb(t *testing.T) {
	fakeAdb(t, true)
	e := New()
	devs, err := e.Devices()
	if err != nil {
		t.Fatal(err)
	}
	if len(devs) != 2 {
		t.Fatalf("got %d devices, want 2: %+v", len(devs), devs)
	}
	d := devs[0]
	if d.Serial != "ABC123" || d.State != "device" || d.Model != "Redmi_Note_6_Pro" || d.Product != "tulip" || !d.Fastboot {
		t.Errorf("device[0] = %+v", d)
	}
	if devs[1].Serial != "XYZ999" || devs[1].State != "offline" {
		t.Errorf("device[1] = %+v", devs[1])
	}
	if st := e.GetState("ABC123"); st != "device" {
		t.Errorf("GetState(ABC123) = %q, want device", st)
	}
	if st := e.GetState("NOPE"); st != "unknown" {
		t.Errorf("GetState(NOPE) = %q, want unknown", st)
	}
	// ListRemote parses the fake shell listing.
	entries, err := e.ListRemote("ABC123", "/sdcard")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || entries[0].Name != "Download" || !entries[0].IsDir || entries[1].Size != 42 {
		t.Errorf("ListRemote = %+v", entries)
	}
}

// Daemon chatter and unknown-state lines in `adb devices -l` output
// must not become phantom devices (regression: on a PC where the adb
// daemon was not already running, "* daemon started successfully"
// parsed as a device with serial "*").
func TestParseAdbDevicesSkipsDaemonLines(t *testing.T) {
	out := "* daemon not running; starting now at tcp:5037\n" +
		"* daemon started successfully\n" +
		"List of devices attached\n" +
		"ABC123\tdevice product:tulip model:Redmi_Note_6_Pro device:tulip\n" +
		"WEIRD1\tsomething-else\n" +
		"XYZ999\toffline\n\n"
	devs := parseAdbDevices(out)
	if len(devs) != 2 {
		t.Fatalf("got %d devices, want 2: %+v", len(devs), devs)
	}
	if devs[0].Serial != "ABC123" || devs[0].State != "device" {
		t.Errorf("device[0] = %+v", devs[0])
	}
	if devs[1].Serial != "XYZ999" || devs[1].State != "offline" {
		t.Errorf("device[1] = %+v", devs[1])
	}
	for _, d := range devs {
		if d.Serial == "*" {
			t.Errorf("phantom '*' device present: %+v", devs)
		}
	}
}

func TestDevicesWithoutAdb(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // empty PATH: no adb anywhere
	e := New()
	if _, err := e.Devices(); err == nil || !strings.Contains(err.Error(), "not found") ||
		!strings.Contains(err.Error(), "Download platform-tools") {
		t.Errorf("Devices() without adb: err = %v, want a missing-tool error naming the Settings fix", err)
	}
	if st := e.GetState("ABC123"); st != "unknown" {
		t.Errorf("GetState without adb = %q, want unknown", st)
	}
}

func TestRunWithFakeAdb(t *testing.T) {
	fakeAdb(t, false)
	e := New()
	j := e.Run("adb", "", []string{"devices"}, "List devices", 10*time.Second)
	select {
	case <-j.Done:
	case <-time.After(10 * time.Second):
		t.Fatal("job did not finish")
	}
	if j.Status != JobSuccess {
		t.Fatalf("status %v, log %v", j.Status, j.Lines())
	}
	if !strings.Contains(strings.Join(j.Lines(), "\n"), "ABC123") {
		t.Errorf("job log missing device serial: %v", j.Lines())
	}
	// Cancel is safe on a finished job.
	j.Cancel()
}

func TestJobCancel(t *testing.T) {
	e := New()
	// `sleep` exists on Linux; run it through Run as a stand-in binary.
	j := e.Run("sleep", "", []string{"30"}, "Sleep", 60*time.Second)
	time.Sleep(200 * time.Millisecond)
	j.Cancel()
	select {
	case <-j.Done:
	case <-time.After(10 * time.Second):
		t.Fatal("cancelled job did not finish")
	}
	if j.Status != JobCancelled {
		t.Errorf("status after Cancel = %v, want Cancelled", j.Status)
	}
}

func TestVersion(t *testing.T) {
	if Version != "v1.3.0" {
		t.Errorf("Version = %q, want v1.3.0", Version)
	}
}
