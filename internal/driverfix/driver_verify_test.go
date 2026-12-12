package driverfix

import (
	"strings"
	"testing"
)

func TestClassifyVIDPIDDirectionTable(t *testing.T) {
	adb := []string{
		`USB\VID_2717&PID_FF08`, `USB\VID_2717&PID_FF18`,
		`USB\VID_2717&PID_FF48`, `USB\VID_2717&PID_FF88`,
		`USB\VID_18D1&PID_D001`, `USB\VID_18D1&PID_D002`,
		`USB\VID_18D1&PID_4EE2`, `USB\VID_18D1&PID_4EE4`,
		`USB\VID_18D1&PID_4EE6`, `USB\VID_18D1&PID_4EE7`,
		`USB\VID_18D1&PID_4EE9`, `USB\VID_2A70&PID_4EE7`,
		`USB\VID_22B8&PID_2E76`,
	}
	for _, hwid := range adb {
		if kind, ok := classifyAndroidUSB("", hwid, ""); !ok || kind != "adb" {
			t.Errorf("classify %s = %q,%v want adb", hwid, kind, ok)
		}
	}
	fastboot := []string{
		`USB\VID_18D1&PID_D00D`, `USB\VID_18D1&PID_4EE0`,
		`USB\VID_22B8&PID_2E80`, `USB\VID_0BB4&PID_0FFF`,
		`USB\VID_0B05&PID_4DAF`, `USB\VID_2E04&PID_C009`,
		`USB\VID_0FCE&PID_B00B`,
	}
	for _, hwid := range fastboot {
		if kind, ok := classifyAndroidUSB("", hwid, ""); !ok || kind != "fastboot" {
			t.Errorf("classify %s = %q,%v want fastboot", hwid, kind, ok)
		}
	}
	// Class codes outrank the table.
	if kind, _ := classifyAndroidUSB("", `USB\VID_18D1&PID_4EE7`,
		`USB\Class_FF&SubClass_42&Prot_03`); kind != "fastboot" {
		t.Errorf("class code must win, got %q", kind)
	}
}

func TestWrongClassModes(t *testing.T) {
	cases := map[string]string{
		`USB\VID_04E8&PID_685D`: "samsung-download",
		`USB\VID_04E8&PID_685E`: "samsung-download",
		`USB\VID_05C6&PID_9008`: "qualcomm-edl",
		`USB\VID_0E8D&PID_0003`: "mtk-preloader",
		`USB\VID_0E8D&PID_2000`: "mtk-preloader",
		`USB\VID_0E8D&PID_2001`: "mtk-preloader",
	}
	for hwid, want := range cases {
		kind, ok := classifyAndroidUSB("", hwid, `USB\Class_FF&SubClass_42&Prot_01`)
		if !ok || kind != want {
			t.Errorf("classify %s = %q,%v want %s", hwid, kind, ok, want)
		}
		if isDriverIssue(kind, 28, "", `USB\Class_FF&SubClass_42&Prot_01`) {
			t.Errorf("%s must never be a fixable driver issue", kind)
		}
		msg := wrongClassMessage(kind)
		for _, wantText := range []string{"adb/fastboot", "fastboot", "vendor driver"} {
			if !strings.Contains(msg, wantText) {
				t.Errorf("wrong-class message for %s missing %q: %q", kind, wantText, msg)
			}
		}
	}
	if kind, _ := classifyAndroidUSB("MTK USB Preloader", `USB\VID_0E8D&PID_9999`, ""); kind != "mtk-preloader" {
		t.Errorf("preloader name = %q", kind)
	}
	// 900E is not EDL and keeps its previous generic handling.
	if kind, _ := classifyAndroidUSB("", `USB\VID_05C6&PID_900E`, ""); kind == "qualcomm-edl" {
		t.Error("05C6:900E must not be classified as EDL")
	}
}

func TestBoundButBrokenIsIssue(t *testing.T) {
	adbCompat := `USB\Class_FF&SubClass_42&Prot_01`
	fbCompat := `USB\Class_FF&SubClass_42&Prot_03`
	for _, code := range []int{28, 1, 18, 10, 31, 37, 38, 39, 43, 52} {
		if !isDriverIssue("adb", code, "WinUSB", adbCompat) {
			t.Errorf("code %d bound node must be an issue", code)
		}
		if !isMissingDriver("fastboot", code, "WinUSB") {
			t.Errorf("code %d must be missing/broken", code)
		}
	}
	// Wrong service on an FF/42 node, no problem code.
	if !isDriverIssue("adb", 0, "SomeOemDriver", adbCompat) {
		t.Error("wrong service on FF/42/01 must be an issue")
	}
	if !isDriverIssue("fastboot", 0, "usbccgp", fbCompat) {
		t.Error("wrong service on FF/42/03 must be an issue")
	}
	// Healthy WinUSB nodes are never issues.
	if isDriverIssue("adb", 0, "WinUSB", adbCompat) ||
		isDriverIssue("fastboot", 0, "winusb", fbCompat) {
		t.Error("healthy WinUSB node must not be an issue")
	}
	// Wrong service without FF/42 class codes is not enough.
	if isDriverIssue("android", 0, "SomeOemDriver", `USB\Class_FF&SubClass_00&Prot_00`) {
		t.Error("generic node with a service and no problem must not be an issue")
	}
}

func TestPickDriverModelFallbackAndGeneric(t *testing.T) {
	google := []driverModel{
		{Description: "Android Bootloader Interface", Provider: "Google, Inc.",
			InfName: `C:\Windows\INF\oem1.inf`, Section: "USB_Install"},
	}
	// Preferred ADB name absent: any bundled-package model is
	// the fallback (same WinUSB install section).
	if got := pickDriverModel(google, "adb"); got != 0 {
		t.Errorf("adb fallback pick = %d want 0", got)
	}
	// Generic android kind picks Composite ADB, not Bootloader.
	models := []driverModel{
		{Description: "Android Bootloader Interface", Provider: "Google, Inc."},
		{Description: "Android Composite ADB Interface", Provider: "Google, Inc."},
	}
	if got := pickDriverModel(models, "android"); got != 1 {
		t.Errorf("android pick = %d want 1 (composite)", got)
	}
	// INF name populates the bonus even without provider text,
	// and USB_Install section breaks ties.
	models = []driverModel{
		{Description: "Android Composite ADB Interface", Provider: "OEM"},
		{Description: "Android Composite ADB Interface",
			InfName: `C:\driver\android_winusb.inf`, Section: "USB_Install"},
	}
	if got := pickDriverModel(models, "adb"); got != 1 {
		t.Errorf("INF/section bonus pick = %d want 1", got)
	}
	// An unrelated non-Google model is still no pick.
	if got := pickDriverModel([]driverModel{{Description: "USB Input Device"}}, "adb"); got != -1 {
		t.Errorf("unrelated pick = %d want -1", got)
	}
}

func TestCompositeParentGuard(t *testing.T) {
	parent := `USB\VID_2717&PID_FF48\123456`
	child := `USB\VID_2717&PID_FF48&MI_01\123456`
	all := []string{parent, child}
	if got := parentInstanceID(child); got != parent {
		t.Errorf("parentInstanceID = %q want %q", got, parent)
	}
	if !isCompositeParentNode(parent, `USB\VID_2717&PID_FF48`, `USB\COMPOSITE`, all) {
		t.Error("USB\\COMPOSITE parent must be recognised")
	}
	if !isCompositeParentNode(parent, `USB\VID_2717&PID_FF48`, "", all) {
		t.Error("parent of present MI_xx child must be recognised")
	}
	if isCompositeParentNode(child, `USB\VID_2717&PID_FF48&MI_01`,
		`USB\Class_FF&SubClass_42&Prot_01`, all) {
		t.Error("MI_xx child must be bindable")
	}
	if isCompositeParentNode(`USB\VID_18D1&PID_D00D\ABC`,
		`USB\VID_18D1&PID_D00D`, "", []string{`USB\VID_18D1&PID_D00D\ABC`}) {
		t.Error("single-interface node must be bindable")
	}
	for _, want := range []string{"replu", "Device Manager", "Scan for hardware changes"} {
		if !strings.Contains(compositeParentGuidance, want) {
			t.Errorf("composite guidance missing %q", want)
		}
	}
}

func TestVerificationDecision(t *testing.T) {
	if got := decideVerification(true, 0, true, true); got != verifyUnknown {
		t.Errorf("scan error = %v want unknown (never success)", got)
	}
	if got := decideVerification(false, 1, true, true); got != verifyStillDriver {
		t.Errorf("remaining issue = %v want still-driver", got)
	}
	if got := decideVerification(false, 0, true, true); got != verifyTalking {
		t.Errorf("talking = %v", got)
	}
	if got := decideVerification(false, 0, false, true); got != verifyBoundSilent {
		t.Errorf("silent = %v", got)
	}
	silent := verificationMessage(verifyBoundSilent, false)
	for _, want := range []string{"not answering", "replu", "USB 2.0"} {
		if !strings.Contains(silent, want) {
			t.Errorf("bound-silent message missing %q: %q", want, silent)
		}
	}
	// Remaining matching by VID/PID + class across a replug
	// (new instance ID), and not matching a different interface.
	target := DriverIssue{Kind: "adb", InstanceID: `USB\VID_2717&PID_FF48&MI_01\OLD`,
		HardwareID: `USB\VID_2717&PID_FF48&MI_01`, InterfaceClass: "class_ff&subclass_42&prot_01"}
	replugged := DriverIssue{Kind: "adb", InstanceID: `USB\VID_2717&PID_FF48&MI_01\NEW`,
		HardwareID: `USB\VID_2717&PID_FF48&MI_01`, InterfaceClass: "class_ff&subclass_42&prot_01"}
	other := DriverIssue{Kind: "fastboot", InstanceID: `USB\VID_2717&PID_FF48&MI_02\NEW`,
		HardwareID: `USB\VID_2717&PID_FF48&MI_02`, InterfaceClass: "class_ff&subclass_42&prot_03"}
	if !issueMatchesTarget(target, replugged) {
		t.Error("replugged same interface must still match")
	}
	if issueMatchesTarget(target, other) {
		t.Error("different interface class must not match")
	}
	if got := remainingIssues([]DriverIssue{target}, []DriverIssue{other, replugged}); len(got) != 1 {
		t.Errorf("remaining = %v want 1", got)
	}
}

func TestProtocolParsing(t *testing.T) {
	if state, ok := adbTalkingState("List of devices attached\nABC\tsideload\n"); !ok || state != "sideload" {
		t.Errorf("sideload parse = %q,%v", state, ok)
	}
	if _, ok := adbTalkingState("List of devices attached\nABC\toffline\n"); ok {
		t.Error("offline must not count as talking")
	}
	if _, ok := adbTalkingState("ABC\tunauthorized\n"); ok {
		t.Error("unauthorized must not count as talking")
	}
	if serial, ok := fastbootTalkingSerial("ABC\tfastboot\n"); !ok || serial != "ABC" {
		t.Errorf("fastboot parse = %q,%v", serial, ok)
	}
	if product, ok := getvarProduct("(bootloader) product: tulip\n"); !ok || product != "tulip" {
		t.Errorf("getvar parse = %q,%v", product, ok)
	}
}

func TestOfflineCorrelationPick(t *testing.T) {
	nodes := []DriverIssue{
		{Kind: "samsung-download", InstanceID: `USB\VID_04E8&PID_685D\1`, Informational: true},
		{Kind: "android", InstanceID: `USB\VID_2717&PID_FF48\1`, CompositeParent: true},
		{Kind: "adb", InstanceID: `USB\VID_2717&PID_FF48&MI_01\1`,
			ParentInstanceID: `USB\VID_2717&PID_FF48\1`, Service: "WinUSB"},
	}
	issue, ok := OfflineDriverIssue(nodes)
	if !ok || !issue.Offline || issue.Kind != "adb" {
		t.Fatalf("offline issue = %+v,%v", issue, ok)
	}
	for _, want := range []string{"offline", "USB 2.0", "Install USB driver (optional)"} {
		if !strings.Contains(issue.Guidance, want) {
			t.Errorf("offline guidance missing %q: %q", want, issue.Guidance)
		}
	}
	if _, ok := OfflineDriverIssue(nil); ok {
		t.Error("no nodes must mean no offline issue")
	}
	if msg := offlineGuidance(false); strings.Contains(msg, "Install USB driver") {
		t.Errorf("no-node guidance must not promise driver install: %q", msg)
	}
}

func TestManualStepsMultipleIssuesAndARM64(t *testing.T) {
	issues := []DriverIssue{{Kind: "fastboot"}, {Kind: "adb"}}
	msg := manualBindMessageForIssues(issues)
	for _, want := range []string{"2 interfaces", "Android Bootloader Interface",
		"Android Composite ADB Interface"} {
		if !strings.Contains(msg, want) {
			t.Errorf("multi-issue manual message missing %q: %q", want, msg)
		}
	}
	if got := manualBindSteps("android"); !strings.Contains(got, "Composite ADB") {
		t.Errorf("generic android manual steps = %q", got)
	}
	if msg := arm64DriverMessage(); !strings.Contains(msg, "ARM64") ||
		!strings.Contains(msg, "x86") {
		t.Errorf("arm64 message = %q", msg)
	}
	if cb, sec, inf := drvInfoDetailLayout(8); cb != 1584 || sec != 32 || inf != 544 {
		t.Errorf("x64 detail layout = %d,%d,%d", cb, sec, inf)
	}
	if cb, sec, inf := drvInfoDetailLayout(4); cb != 1572 || sec != 24 || inf != 536 {
		t.Errorf("x86 detail layout = %d,%d,%d", cb, sec, inf)
	}
}
