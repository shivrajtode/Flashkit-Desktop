package driverfix

import (
	"strings"
	"testing"
	"time"
)

func TestClassifyAndroidUSB(t *testing.T) {
	cases := []struct {
		desc, hwid, compat, want string
		ok                       bool
	}{
		{"Android", `USB\VID_2717&PID_FF40`, `USB\Class_FF&SubClass_42&Prot_03`, "fastboot", true},
		{"", `USB\VID_2717&PID_FF48&MI_01`, `USB\Class_FF&SubClass_42&Prot_01`, "adb", true},
		{"Android Bootloader Interface", `USB\VID_18D1&PID_4EE0`, "", "fastboot", true},
		{"Kedacom USB Device", `USB\VID_2DCC&PID_6074`, "", "android", true},
		{"MTK USB Port", `USB\VID_0E8D&PID_2000`, "", "mtk-preloader", true},
		{"USB Input Device", `USB\VID_046D&PID_C52B`, `USB\Class_03&SubClass_01&Prot_02`, "", false},
		{"USB Mass Storage", `USB\VID_0781&PID_5567`, `USB\Class_08&SubClass_06&Prot_50`, "", false},
	}
	for _, c := range cases {
		kind, ok := classifyAndroidUSB(c.desc, c.hwid, c.compat)
		if kind != c.want || ok != c.ok {
			t.Errorf("classify(%q,%q,%q) = %q,%v want %q,%v",
				c.desc, c.hwid, c.compat, kind, ok, c.want, c.ok)
		}
	}
}

func TestIsMissingDriver(t *testing.T) {
	if !isMissingDriver("fastboot", 28, "") {
		t.Error("code 28 fastboot must be missing")
	}
	if !isMissingDriver("adb", 0, "") {
		t.Error("adb with no service must be missing")
	}
	if isMissingDriver("fastboot", 0, "WinUSB") {
		t.Error("bound WinUSB must not be missing")
	}
	if isMissingDriver("android", 0, "") {
		t.Error("keyword-only match with no problem code must not be missing")
	}
	if isMissingDriver("mtk-preloader", 28, "") {
		// classify reports preloader separately and the scan
		// skips it; isMissingDriver itself stays code-based.
		t.Log("preloader code 28 reports missing at this layer; scan filters it")
	}
}

func TestPnputilArgsAndExit(t *testing.T) {
	args := pnputilAddDriverArgs(`C:\x\android_winusb.inf`)
	want := []string{"/add-driver", `C:\x\android_winusb.inf`, "/install"}
	if len(args) != len(want) {
		t.Fatalf("args = %v", args)
	}
	for i := range want {
		if args[i] != want[i] {
			t.Fatalf("args = %v want %v", args, want)
		}
	}
	for code, ok := range map[int]bool{0: true, 259: true, 3010: true, 1: false, -1: false} {
		got, msg := interpretPnputilExit(code)
		if got != ok || msg == "" {
			t.Errorf("exit %d = %v,%q want ok=%v", code, got, msg, ok)
		}
	}
}

func TestPickDriverModel(t *testing.T) {
	models := []driverModel{
		{Description: "Android Composite ADB Interface", Provider: "Google, Inc."},
		{Description: "Android Bootloader Interface", Provider: "Google, Inc."},
		{Description: "Android Bootloader Interface", Provider: "Some OEM"},
		{Description: "Android ADB Interface", Provider: "Google, Inc."},
	}
	if got := pickDriverModel(models, "fastboot"); got != 1 {
		t.Errorf("fastboot pick = %d want 1 (signed package model)", got)
	}
	if got := pickDriverModel(models, "adb"); got != 0 {
		t.Errorf("adb pick = %d want 0 (composite first)", got)
	}
	if got := pickDriverModel(nil, "fastboot"); got != -1 {
		t.Errorf("empty pick = %d want -1", got)
	}
	if got := pickDriverModel([]driverModel{{Description: "USB Input Device"}}, "adb"); got != -1 {
		t.Errorf("unrelated pick = %d want -1", got)
	}
}

func TestDriverResultRoundtrip(t *testing.T) {
	in := DriverFixResult{
		OK: true, PnputilCode: 0, RebootNeeded: true, ManualBind: true,
		Bound:   []string{`USB\VID_2717&PID_FF40\123`},
		Message: "Driver installed.",
	}
	out, err := parseDriverResult(formatDriverResult(in))
	if err != nil {
		t.Fatal(err)
	}
	if !out.OK || out.PnputilCode != 0 || !out.RebootNeeded ||
		!out.ManualBind ||
		len(out.Bound) != 1 || out.Bound[0] != in.Bound[0] ||
		out.Message != in.Message {
		t.Errorf("roundtrip = %+v want %+v", out, in)
	}
	if _, err := parseDriverResult(""); err == nil {
		t.Error("empty result must error")
	}
}

func TestParseDriverFixArgs(t *testing.T) {
	// A normal GUI launch must not be treated as the elevated
	// driver-repair instance.
	if _, found := parseDriverFixArgs(nil); found {
		t.Error("empty args must not be driver-fix")
	}
	if _, found := parseDriverFixArgs([]string{"--inf", "x"}); found {
		t.Error("args without --driver-fix must not be driver-fix")
	}

	opts := driverFixOptions{
		infPath:    `C:\Users\A B\AppData\Local\FlashKit\driverfix\usb_driver\android_winusb.inf`,
		resultPath: `C:\Users\A B\AppData\Local\FlashKit\driverfix\driver_result.txt`,
		logPath:    `C:\Users\A B\AppData\Local\FlashKit\driverfix\driverfix.log`,
		issues: []DriverIssue{
			{Kind: "fastboot", InstanceID: `USB\VID_2717&PID_FF40\123456`},
			{Kind: "adb", InstanceID: `USB\VID_2717&PID_FF48&MI_01\123456`},
			{Kind: "android", InstanceID: ""}, // dropped: no instance
		},
	}
	parsed, found := parseDriverFixArgs(driverFixArgList(opts))
	if !found {
		t.Fatal("driver-fix args not recognised")
	}
	if parsed.infPath != opts.infPath || parsed.resultPath != opts.resultPath ||
		parsed.logPath != opts.logPath {
		t.Errorf("paths = %+v want %+v", parsed, opts)
	}
	if len(parsed.issues) != 2 ||
		parsed.issues[0] != opts.issues[0] ||
		parsed.issues[1] != opts.issues[1] {
		t.Errorf("issues = %+v want first two of %+v", parsed.issues, opts.issues)
	}

	// Malformed issue values are ignored, not fatal.
	parsed, found = parseDriverFixArgs([]string{
		"--driver-fix", "--issue", "nonsense", "--issue", "fastboot|",
	})
	if !found || len(parsed.issues) != 0 {
		t.Errorf("malformed issues = %+v found=%v", parsed.issues, found)
	}
}

func TestDecideDriverLaunch(t *testing.T) {
	// Already administrator: install in-process, no child exe
	// for Application Control to block and no prompt.
	if got := decideDriverLaunch(true); got != launchInProcess {
		t.Errorf("elevated = %v want in-process", got)
	}
	// Otherwise relaunch the same exe elevated (one prompt).
	if got := decideDriverLaunch(false); got != launchRelaunchElevated {
		t.Errorf("not elevated = %v want relaunch", got)
	}
}

func TestPnputilPathFor(t *testing.T) {
	yes := func(string) bool { return true }
	no := func(string) bool { return false }
	cases := []struct {
		root   string
		arch   uint16
		is32   bool
		exists func(string) bool
		want   string
	}{
		// 32-bit app on 64-bit Windows: native pnputil via
		// the Sysnative alias, or staging targets SysWOW64.
		{`C:\Windows`, 9, true, yes, `C:\Windows\Sysnative\pnputil.exe`},
		{`C:\Windows`, 12, true, yes, `C:\Windows\Sysnative\pnputil.exe`},
		// Sysnative missing (should not happen): fall back.
		{`C:\Windows`, 9, true, no, `C:\Windows\System32\pnputil.exe`},
		// 32-bit Windows: plain System32.
		{`C:\Windows`, 0, true, yes, `C:\Windows\System32\pnputil.exe`},
		// Native 64-bit process: plain System32.
		{`C:\Windows`, 9, false, yes, `C:\Windows\System32\pnputil.exe`},
		// Missing SystemRoot falls back to C:\Windows.
		{"", 9, true, yes, `C:\Windows\Sysnative\pnputil.exe`},
	}
	for _, c := range cases {
		if got := pnputilPathFor(c.root, c.arch, c.is32, c.exists); got != c.want {
			t.Errorf("pnputilPathFor(%q,%d,%v) = %q want %q",
				c.root, c.arch, c.is32, got, c.want)
		}
	}
}

func TestWow64BindFallback(t *testing.T) {
	if !isWow64BindError(0xE0000235) {
		t.Error("ERROR_IN_WOW64 must be recognised")
	}
	for _, code := range []uint32{0, 5, 1223, 0xE000022F} {
		if isWow64BindError(code) {
			t.Errorf("code 0x%08X must not be WOW64", code)
		}
	}
	fastboot := manualBindMessage("fastboot")
	for _, want := range []string{
		"Device Manager", "Let me pick from a list",
		"Android Bootloader Interface",
	} {
		if !strings.Contains(fastboot, want) {
			t.Errorf("fastboot manual message missing %q: %q", want, fastboot)
		}
	}
	if got := manualBindMessage("adb"); !strings.Contains(got,
		"Android Composite ADB Interface") {
		t.Errorf("adb manual message = %q", got)
	}
}

func TestDrvInfoStructLayout(t *testing.T) {
	// sizeof(SP_DRVINFO_DATA_W): x86 1564, x64 1568. SetupAPI
	// wants cbSize set to the calling process architecture's
	// real size, while the buffer is allocated at the larger.
	if got := drvInfoStructSize(4); got != 1564 {
		t.Errorf("drvInfoStructSize(4) = %d want 1564", got)
	}
	if got := drvInfoStructSize(8); got != 1568 {
		t.Errorf("drvInfoStructSize(8) = %d want 1568", got)
	}
	// Name fields (Description/MfgName/ProviderName, WCHAR[256]
	// each) follow cbSize + DriverType + Reserved.
	for _, c := range []struct{ ptrSize, field, want int }{
		{4, 0, 12}, {4, 1, 524}, {4, 2, 1036},
		{8, 0, 16}, {8, 1, 528}, {8, 2, 1040},
	} {
		if got := drvInfoFieldOffset(c.ptrSize, c.field); got != c.want {
			t.Errorf("drvInfoFieldOffset(%d,%d) = %d want %d",
				c.ptrSize, c.field, got, c.want)
		}
		// Every name field must fit inside the struct.
		if end := c.want + 512; end > int(drvInfoStructSize(c.ptrSize)) {
			t.Errorf("field %d at ptrSize %d ends at %d, past struct size %d",
				c.field, c.ptrSize, end, drvInfoStructSize(c.ptrSize))
		}
	}
}

func TestLaunchFailureMessage(t *testing.T) {
	logPath := `C:\Users\x\AppData\Local\FlashKit\driverfix\driverfix.log`
	// Only a genuine prompt decline may say "declined".
	if got := launchFailureMessage(1223, logPath); !strings.Contains(got, "declined") {
		t.Errorf("1223 = %q, want declined message", got)
	}
	for _, code := range []int{2, 3, 5, 87, 126, 193, 740, 1260, 4551, 9999} {
		got := launchFailureMessage(code, logPath)
		if strings.Contains(got, "declined") {
			t.Errorf("code %d = %q, must not blame a decline", code, got)
		}
		if !strings.Contains(got, "Windows error") || !strings.Contains(got, logPath) {
			t.Errorf("code %d = %q, want error code and log path", code, got)
		}
	}
	if got := launchFailureMessage(0, logPath); strings.Contains(got, "declined") ||
		!strings.Contains(got, logPath) {
		t.Errorf("code 0 = %q, want honest unknown with log path", got)
	}
	// Smart App Control blocking the unsigned relaunch needs the
	// Explorer Run as administrator workaround, not a suggestion to
	// weaken Windows security.
	got4551 := launchFailureMessage(4551, logPath)
	for _, want := range []string{
		"Windows Smart App Control blocked FlashKit",
		"not code-signed yet",
		"Windows error 4551",
		"Close FlashKit",
		"right-click the FlashKit exe",
		"Run as administrator",
		"Install USB driver (optional) again",
		logPath,
	} {
		if !strings.Contains(got4551, want) {
			t.Errorf("4551 = %q, want it to contain %q", got4551, want)
		}
	}
	if strings.Contains(strings.ToLower(got4551), "disable") {
		t.Errorf("4551 = %q, must not suggest disabling Smart App Control", got4551)
	}
	// A policy block is not evidence of Smart App Control or an
	// unsigned-build problem, so keep that mapping generic.
	got1260 := launchFailureMessage(1260, logPath)
	if !strings.Contains(got1260, "blocked by a Windows policy") ||
		strings.Contains(got1260, "Smart App Control") {
		t.Errorf("1260 = %q, want generic Windows-policy wording", got1260)
	}
	if win32ErrorText(2) == win32ErrorText(5) {
		t.Error("file-not-found and access-denied must read differently")
	}
}

func TestFormatLogLine(t *testing.T) {
	ts := time.Date(2026, 12, 11, 22, 8, 10, 0, time.Local)
	got := formatLogLine(ts, "elevated instance launched")
	if got != "2026-12-11 22:08:10 elevated instance launched\n" {
		t.Errorf("formatLogLine = %q", got)
	}
}

func TestQuoteWindowsArg(t *testing.T) {
	cases := map[string]string{
		`--inf`:                                 `--inf`,
		`C:\Users\A B\driverfix\android.inf`:    `"C:\Users\A B\driverfix\android.inf"`,
		`fastboot|USB\VID_2717&PID_FF40\123456`: `fastboot|USB\VID_2717&PID_FF40\123456`,
		`C:\trailing\`:                          `C:\trailing\`,
		`say "hi"`:                              `"say \"hi\""`,
		``:                                      `""`,
	}
	for in, want := range cases {
		if got := quoteWindowsArg(in); got != want {
			t.Errorf("quoteWindowsArg(%q) = %q want %q", in, got, want)
		}
	}
}

func TestInstanceIDMatches(t *testing.T) {
	// Windows casing differs between enumeration sources; the
	// bind must still find the device the scan reported.
	if !instanceIDMatches(`USB\VID_18D1&PID_D00D\4F90E433`,
		`usb\vid_18d1&pid_d00d\4f90e433`) {
		t.Error("case-insensitive instance ID match failed")
	}
	if instanceIDMatches(`USB\VID_18D1&PID_D00D\4F90E433`,
		`USB\VID_18D1&PID_D00D\OTHER`) {
		t.Error("different instance IDs must not match")
	}
}

func TestPnputilTrustRefusal(t *testing.T) {
	// Real-PC evidence: exit 3758096963 with the catalog
	// publisher trust refusal, then a retry succeeded.
	code := pnputilTrustRefusalCode
	if !pnputilTrustRefusal(int(int32(code)), "") {
		t.Error("trust refusal exit code must trigger one retry")
	}
	if !pnputilTrustRefusal(1,
		"the publisher of an Authenticode signed catalog was "+
			"not established as trusted") {
		t.Error("trust refusal text must trigger one retry")
	}
	for _, code := range []int{0, 259, 3010, 5} {
		if pnputilTrustRefusal(code, "Driver package added successfully.") {
			t.Errorf("exit %d must not be treated as trust refusal", code)
		}
	}
}

func TestStagedBindFailureMessage(t *testing.T) {
	msg := stagedBindFailureMessage("fastboot",
		"device not found (Windows error 3758096897 / 0xE0000201)")
	for _, want := range []string{
		"Driver package installed",
		"could not assign it to the phone automatically",
		"0xE0000201",
		"Device Manager", "Let me pick from a list",
		"Android Bootloader Interface",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("staged bind failure message missing %q: %q", want, msg)
		}
	}
	// Never send the user to unrelated PC-driver screens for
	// a phone driver — they only offer drivers for the PC.
	for _, banned := range []string{"Optional " + "updates", "Windows " + "Update"} {
		if strings.Contains(msg, banned) {
			t.Errorf("message must not mention %q: %q", banned, msg)
		}
	}
	if got := stagedBindFailureMessage("adb", ""); !strings.Contains(got,
		"Android Composite ADB Interface") {
		t.Errorf("adb staged message = %q", got)
	}
}
