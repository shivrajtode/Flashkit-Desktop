package driverfix

import (
	"fmt"
	"strconv"
	"strings"
)

// Windows USB driver repair.
//
// A phone in fastboot mode is invisible to fastboot.exe when
// Windows has no driver bound to its bootloader interface: the
// device sits in Device Manager with Code 28 (no driver) and
// every fastboot command waits forever. The same happens to the
// ADB interface on PCs that never had an Android driver.
//
// The repair uses only the standard signed Android USB driver
// package (Google's android_winusb.inf, catalog-signed by
// Google LLC) bundled inside the exe. That package's INF lists
// Google hardware IDs only, so staging it with pnputil binds
// Google phones by itself but not other brands. For those, the
// elevated repair additionally assigns the package's Bootloader
// / Composite ADB model to the specific plugged-in interface via
// SetupAPI — the same assignment a user makes by hand in Device
// Manager with "Let me pick from a list". The kernel driver that
// ends up loaded is Microsoft's inbox WinUSB either way; nothing
// unsigned is installed and no signature check is weakened.
//
// Elevation never executes a dropped helper exe: Windows
// Application Control (Smart App Control / WDAC) blocks unsigned
// executables written to AppData, which real-PC testing hit
// head-on. Instead FlashKit relaunches ITSELF — the same exe
// file the user already ran and Windows already allowed — with
// the "runas" verb and a hidden --driver-fix flag; that instance
// does the install work and exits without opening the GUI. When
// FlashKit already runs as administrator, the work happens
// in-process with no child process at all.
//
// Two Windows builds ship side by side because of one
// architecture limit: the SetupAPI driver-assignment calls
// refuse to run from a 32-bit process on 64-bit Windows
// (ERROR_IN_WOW64, documented Microsoft behaviour — driver
// installation must run at native architecture). The universal
// exe is 32-bit and runs on every PC; on 64-bit Windows its
// staging still binds Google phones automatically via the
// native pnputil, and for other brands the staged package is
// then one short Device Manager assignment away, which the
// repair says exactly instead of pretending. On 32-bit Windows
// the assignment runs in-process and the repair is fully
// automatic. The 64-bit exe is a native amd64 process, so on
// 64-bit Windows the assignment also runs in-process and the
// repair is fully automatic for every brand.
//
// A bound driver is not proof the phone talks: bound-but-broken
// nodes (broken problem codes, or a non-WinUSB service on an
// FF/42 interface) and adb-offline phones with a present PnP
// node are fixable states too, and a repair is only called
// verified once the phone answers adb/fastboot in a live state.
// Vendor flashing modes (Samsung download, Qualcomm EDL,
// MediaTek preloader) and USB composite parents are never
// assigned WinUSB; they are reported with guidance instead.

// DriverIssue is one plugged-in Android USB interface that
// Windows cannot open because no driver is bound to it.
type DriverIssue struct {
	InstanceID  string // PnP instance ID, e.g. USB\VID_2717&PID_FF40\123456
	HardwareID  string // first hardware ID reported by Windows
	Name        string // friendly name / description, when known
	Kind        string // "fastboot", "adb", "android", or an informational mode kind
	ProblemCode int    // PnP problem code (28 = no driver installed, 0 = none reported)
	Service     string // bound kernel service, "" when none
	// CompatibleIDs and InterfaceClass carry the USB class codes
	// Windows reported (for example Class_FF&SubClass_42&Prot_01),
	// so verification can recognise the same interface after a
	// replug gives it a new instance ID.
	CompatibleIDs  string
	InterfaceClass string
	// ParentInstanceID is the composite parent node for an MI_xx
	// child interface, when the node is one.
	ParentInstanceID string
	// CompositeParent marks a USB composite parent node. A parent
	// is never assigned the WinUSB model directly; only its MI_xx
	// child interface (or a single-interface node) is.
	CompositeParent bool
	// Informational marks a detection that must not be assigned a
	// WinUSB model: a vendor flashing mode, or a composite parent
	// with a problem. Guidance explains what to do instead.
	Informational bool
	Guidance      string
	// Offline marks a present Android node correlated with an adb
	// "offline" listing: a driver is bound, but the phone is not
	// answering, so rebinding this exact node is offered.
	Offline bool
}

// DriverScan is one PnP enumeration split by what the UI may do
// with each node: fixable driver issues, informational modes
// that must never be assigned WinUSB, and every present Android
// interface node (healthy ones included, for offline
// correlation).
type DriverScan struct {
	Issues       []DriverIssue
	Modes        []DriverIssue
	AndroidNodes []DriverIssue
}

// DriverFixResult is the outcome of one driver repair run,
// written by the elevated instance and read back by the app.
type DriverFixResult struct {
	OK           bool
	Message      string
	PnputilCode  int      // exit code of pnputil /add-driver, -1 when not run
	Bound        []string // instance IDs the driver was assigned to
	RebootNeeded bool
	// Verified is true only when the phone answered over adb or
	// fastboot after the repair. A clean PnP scan alone does not
	// prove the phone talks.
	Verified bool
	// BoundButSilent is true when the driver is bound and PnP is
	// clean, but the phone did not answer adb/fastboot checks.
	BoundButSilent bool
	// ManualBind is true when the signed package was staged but
	// the automatic assignment to the plugged-in interface did
	// not complete (32-bit app on 64-bit Windows, or the
	// assignment call failed), so the message carries the short
	// Device Manager steps that finish the job.
	ManualBind bool
}

// driverFixFlag is the hidden command-line flag that turns a
// FlashKit launch into the elevated driver-repair instance. It
// is only ever passed by FlashKit itself when relaunching for
// the admin prompt; users never type it.
const driverFixFlag = "--driver-fix"

// driverFixOptions is everything the elevated instance needs,
// passed explicitly as absolute paths so the result and log
// land in the same place regardless of which account approved
// the admin prompt.
type driverFixOptions struct {
	infPath    string
	resultPath string
	logPath    string
	issues     []DriverIssue
	// action selects the elevated work: "" installs the driver
	// package at infPath; "xiaomi-fix" first backs up and
	// applies the Xiaomi fastboot registry fix, then installs
	// the Xiaomi package; "xiaomi-restore" restores the
	// registry backup at backupPath and installs nothing.
	action string
	// backupDir is where the Xiaomi registry backup .reg file
	// is written; backupPath is the file a restore reads.
	backupDir  string
	backupPath string
}

// parseDriverFixArgs recognises the hidden --driver-fix launch:
//
//	--driver-fix --inf <android_winusb.inf> --result <file>
//	[--log <file>] [--issue <kind>|<instanceID>]...
//
// The second return value reports whether the flag was present
// at all; a normal GUI launch returns false.
func parseDriverFixArgs(args []string) (driverFixOptions, bool) {
	var opts driverFixOptions
	found := false
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case driverFixFlag:
			found = true
		case "--inf":
			if i+1 < len(args) {
				i++
				opts.infPath = args[i]
			}
		case "--result":
			if i+1 < len(args) {
				i++
				opts.resultPath = args[i]
			}
		case "--log":
			if i+1 < len(args) {
				i++
				opts.logPath = args[i]
			}
		case "--action":
			if i+1 < len(args) {
				i++
				opts.action = args[i]
			}
		case "--backup-dir":
			if i+1 < len(args) {
				i++
				opts.backupDir = args[i]
			}
		case "--backup":
			if i+1 < len(args) {
				i++
				opts.backupPath = args[i]
			}
		case "--issue":
			if i+1 < len(args) {
				i++
				// kind|instanceID|hardwareID|interfaceClass|service
				// (trailing fields optional, older form accepted).
				parts := strings.Split(args[i], "|")
				if len(parts) >= 2 && parts[1] != "" {
					issue := DriverIssue{Kind: parts[0], InstanceID: parts[1]}
					if len(parts) > 2 {
						issue.HardwareID = parts[2]
					}
					if len(parts) > 3 {
						issue.InterfaceClass = parts[3]
					}
					if len(parts) > 4 {
						issue.Service = parts[4]
					}
					opts.issues = append(opts.issues, issue)
				}
			}
		}
	}
	return opts, found
}

// driverFixArgList renders options back into the argument list
// for the elevated relaunch.
func driverFixArgList(opts driverFixOptions) []string {
	args := []string{driverFixFlag, "--inf", opts.infPath,
		"--result", opts.resultPath, "--log", opts.logPath}
	if opts.action != "" {
		args = append(args, "--action", opts.action)
	}
	if opts.backupDir != "" {
		args = append(args, "--backup-dir", opts.backupDir)
	}
	if opts.backupPath != "" {
		args = append(args, "--backup", opts.backupPath)
	}
	for _, issue := range opts.issues {
		if issue.InstanceID == "" {
			continue
		}
		args = append(args, "--issue", strings.Join([]string{
			issue.Kind, issue.InstanceID, issue.HardwareID,
			issue.InterfaceClass, issue.Service,
		}, "|"))
	}
	return args
}

// driverLaunch is how the install work gets administrator
// rights without executing any dropped file.
type driverLaunch int

const (
	// launchInProcess: FlashKit already runs as administrator,
	// so the install runs here — no prompt, no child process.
	launchInProcess driverLaunch = iota
	// launchRelaunchElevated: relaunch the same FlashKit exe
	// with the runas verb and --driver-fix (one admin prompt).
	launchRelaunchElevated
)

func decideDriverLaunch(elevated bool) driverLaunch {
	if elevated {
		return launchInProcess
	}
	return launchRelaunchElevated
}

// pnputilPathFor picks the pnputil.exe that matches the PC's
// native architecture. A 32-bit process on 64-bit Windows sees
// System32 redirected to SysWOW64, whose 32-bit pnputil cannot
// stage a 64-bit driver package correctly; the Sysnative alias
// reaches the real native System32. exists is injected for
// tests.
func pnputilPathFor(systemRoot string, nativeArch uint16, processIs32 bool, exists func(string) bool) string {
	if systemRoot == "" {
		systemRoot = `C:\Windows`
	}
	if processIs32 && (nativeArch == 9 || nativeArch == 12) {
		sysnative := systemRoot + `\Sysnative\pnputil.exe`
		if exists == nil || exists(sysnative) {
			return sysnative
		}
	}
	return systemRoot + `\System32\pnputil.exe`
}

// errorInWow64 is ERROR_IN_WOW64 from setupapi.h: the driver
// assignment calls refuse to run from a 32-bit process on
// 64-bit Windows.
const errorInWow64 = 0xE0000235

func isWow64BindError(code uint32) bool {
	return code == errorInWow64
}

// drvInfoStructSize is sizeof(SP_DRVINFO_DATA_W) for a process
// with the given pointer size: the struct carries a ULONG_PTR
// Reserved field and a DWORDLONG DriverVersion, so x86 is 1564
// bytes and x64 is 1568. SetupAPI wants cbSize set to the real
// struct size for the calling process architecture; the buffer
// itself is always allocated at the larger size.
func drvInfoStructSize(ptrSize int) uint32 {
	if ptrSize == 8 {
		return 1568
	}
	return 1564
}

// drvInfoFieldOffset is the byte offset of the field-th
// WCHAR[256] name field (0=Description, 1=MfgName,
// 2=ProviderName) inside SP_DRVINFO_DATA_W: cbSize +
// DriverType + Reserved precede them.
func drvInfoFieldOffset(ptrSize, field int) int {
	return 8 + ptrSize + field*512
}

// manualBindSteps is the short Device Manager assignment that
// finishes the repair once the signed package is in the driver
// store: pick-from-list, no downloads, no unsigned files.
func manualBindSteps(kind string) string {
	model := "Android Bootloader Interface"
	if kind == "adb" || kind == "android" {
		model = "Android Composite ADB Interface"
	}
	return "Finish in Device Manager: right-click the phone " +
		"(Android / unknown device) > Update driver > Browse my " +
		"computer for drivers > Let me pick from a list > " +
		model + " > Next. The phone should then appear in FlashKit."
}

// manualBindMessage is the honest finish when the signed
// package is staged but the automatic assignment cannot run
// from this 32-bit app on 64-bit Windows.
func manualBindMessage(kind string) string {
	return "Driver package installed, but Windows will not let this " +
		"32-bit app assign it to the phone automatically. " +
		manualBindSteps(kind)
}

// manualBindStepsForIssues renders the Device Manager finish
// for every issue kind present, so a fastboot interface and an
// ADB interface in the same run each get their own model name.
func manualBindStepsForIssues(issues []DriverIssue) string {
	if len(issues) <= 1 {
		kind := "fastboot"
		if len(issues) == 1 {
			kind = issues[0].Kind
		}
		return manualBindSteps(kind)
	}
	seen := map[string]bool{}
	var steps []string
	for _, issue := range issues {
		if seen[issue.Kind] {
			continue
		}
		seen[issue.Kind] = true
		steps = append(steps, manualBindSteps(issue.Kind))
	}
	return fmt.Sprintf("%d interfaces need this finish. ", len(issues)) +
		strings.Join(steps, " ")
}

// manualBindMessageForIssues is manualBindMessage for a run
// with possibly several issues.
func manualBindMessageForIssues(issues []DriverIssue) string {
	return "Driver package installed, but Windows will not let this " +
		"32-bit app assign it to the phone automatically. " +
		manualBindStepsForIssues(issues)
}

// stagedBindFailureMessageForIssues is stagedBindFailureMessage
// for a run with possibly several issues.
func stagedBindFailureMessageForIssues(issues []DriverIssue, detail string) string {
	msg := "Driver package installed, but Windows could not " +
		"assign it to the phone automatically"
	if detail != "" {
		msg += " (" + detail + ")"
	}
	return msg + ". " + manualBindStepsForIssues(issues)
}

// stagedBindFailureMessage is the finish when the signed
// package staged into the driver store but the automatic
// assignment to the plugged-in interface still failed. The
// package being staged makes the manual assignment short, so
// the message gives those steps instead of sending the user
// hunting through unrelated PC-driver screens, which only
// offer drivers for the PC itself here.
func stagedBindFailureMessage(kind, detail string) string {
	msg := "Driver package installed, but Windows could not " +
		"assign it to the phone automatically"
	if detail != "" {
		msg += " (" + detail + ")"
	}
	return msg + ". " + manualBindSteps(kind)
}

// instanceIDMatches compares two PnP instance IDs. Windows is
// not consistent about casing between enumeration sources, so
// the comparison is case-insensitive.
func instanceIDMatches(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

// pnputilTrustRefusalCode is the pnputil exit code seen on a
// real PC when staging was refused because "the publisher of
// an Authenticode signed catalog was not established as
// trusted" — and an immediate retry then succeeded. The code
// is the language-independent signal; the English text is a
// secondary check.
const pnputilTrustRefusalCode uint32 = 0xE0000243

func pnputilTrustRefusal(code int, output string) bool {
	// Compare as uint32: the exit code does not fit a signed
	// 32-bit int, so the universal build sees it wrapped.
	if uint32(code) == pnputilTrustRefusalCode {
		return true
	}
	return strings.Contains(strings.ToLower(output),
		"not established as trusted")
}

// wrongClassKinds are USB modes that are not adb/fastboot
// interfaces. Binding the WinUSB model to them is never the
// fix; they are reported so the user is told which mode the
// phone is in instead of seeing a plain "no device".
func isWrongClassKind(kind string) bool {
	switch kind {
	case "samsung-download", "qualcomm-edl", "mtk-preloader":
		return true
	}
	return false
}

// wrongClassMessage explains an informational mode detection:
// what mode the phone is in, that FlashKit works over
// adb/fastboot, and the two ways forward (reboot to fastboot,
// or install the vendor driver for that mode).
func wrongClassMessage(kind string) string {
	mode := "a vendor flashing mode"
	switch kind {
	case "samsung-download":
		mode = "Samsung download mode"
	case "qualcomm-edl":
		mode = "Qualcomm EDL mode"
	case "mtk-preloader":
		mode = "MediaTek preloader mode"
	}
	return "Phone detected in " + mode + ". FlashKit works over " +
		"adb/fastboot, so it cannot use the phone in this mode. " +
		"Reboot the phone to fastboot (bootloader) mode, or " +
		"install the vendor driver for " + mode + " if you need " +
		"that mode with another tool."
}

// compositeParentGuidance is shown when a USB composite parent
// node itself has a problem. The parent must not be assigned
// WinUSB; only its child interface may be.
const compositeParentGuidance = "The phone's USB composite parent " +
	"device has a Windows problem, so its interfaces cannot be " +
	"repaired directly. Unplug and replug the cable. If it " +
	"persists, in Device Manager uninstall the parent device " +
	"(the phone entry without an interface number), then use " +
	"Action > Scan for hardware changes and replug."

// Fallback VID/PID direction tables for interfaces whose class
// codes do not identify them. Direction matters: an ADB-mode
// product ID must pick the Composite ADB model and a
// fastboot-mode product ID the Bootloader model.
var adbVIDPIDs = []string{
	"2717:ff08", "2717:ff18", "2717:ff48", "2717:ff88",
	"18d1:d001", "18d1:d002",
	"18d1:4ee2", "18d1:4ee4", "18d1:4ee6", "18d1:4ee7", "18d1:4ee9",
	"2a70:4ee7", "22b8:2e76",
}

var fastbootVIDPIDs = []string{
	"18d1:d00d", "18d1:4ee0", "22b8:2e80", "0bb4:0fff",
	"0b05:4daf", "2e04:c009", "0fce:b00b",
}

// vidPIDOf extracts "vvvv:pppp" (lowercase) from a hardware or
// instance ID, or "" when none is present.
func vidPIDOf(id string) string {
	low := strings.ToLower(id)
	i := strings.Index(low, "vid_")
	if i < 0 || i+8 > len(low) {
		return ""
	}
	vid := low[i+4 : i+8]
	rest := low[i+8:]
	j := strings.Index(rest, "pid_")
	if j < 0 || j+8 > len(rest) {
		return ""
	}
	return vid + ":" + rest[j+4:j+8]
}

func vidPIDIn(vp string, table []string) bool {
	for _, t := range table {
		if vp == t {
			return true
		}
	}
	return false
}

// classifyAndroidUSB decides whether a USB device node is an
// Android flashing interface, from its description, hardware IDs
// and compatible IDs (all as reported by Windows). The class
// codes are the reliable signal: FF/42/03 is the fastboot
// interface, FF/42/01 is ADB (including recovery/sideload).
// Known VID/PID pairs give the direction when class codes are
// absent, and keyword matches cover bootloaders that report a
// vendor-specific class. Vendor flashing modes (Samsung
// download, Qualcomm EDL, MediaTek preloader) are reported as
// informational kinds: they are not adb/fastboot interfaces
// and binding WinUSB to them is not the fix.
func classifyAndroidUSB(desc, hwid, compat string) (kind string, ok bool) {
	combined := strings.ToLower(desc + " " + hwid + " " + compat)
	vp := vidPIDOf(hwid)
	if vp == "" {
		vp = vidPIDOf(compat)
	}
	switch vp {
	case "04e8:685d", "04e8:685e":
		return "samsung-download", true
	case "05c6:9008":
		return "qualcomm-edl", true
	case "0e8d:0003", "0e8d:2000", "0e8d:2001":
		return "mtk-preloader", true
	}
	if strings.Contains(combined, "preloader") {
		return "mtk-preloader", true
	}
	if strings.Contains(combined, "class_ff&subclass_42&prot_03") {
		return "fastboot", true
	}
	if strings.Contains(combined, "class_ff&subclass_42&prot_01") {
		return "adb", true
	}
	if vidPIDIn(vp, fastbootVIDPIDs) {
		return "fastboot", true
	}
	if vidPIDIn(vp, adbVIDPIDs) {
		return "adb", true
	}
	for _, kw := range []string{
		"fastboot", "android bootloader", "adb interface",
		"android composite", "kedacom", "lephone",
		"vid_2717&pid_ff40",
		"vid_2a70&pid_9011", "vid_2b0e&pid_1700",
		"vid_05c6&pid_900e", "vid_0e8d&pid_201c",
	} {
		if strings.Contains(combined, kw) {
			return "android", true
		}
	}
	return "", false
}

// interfaceClassOf extracts the USB class triple Windows
// reported (for example "class_ff&subclass_42&prot_01") from
// compatible IDs, or "" when absent.
func interfaceClassOf(compat string) string {
	low := strings.ToLower(compat)
	i := strings.Index(low, "class_")
	if i < 0 {
		return ""
	}
	rest := low[i:]
	for _, sep := range []string{" ", "|", "\\"} {
		if j := strings.Index(rest, sep); j >= 0 {
			rest = rest[:j]
		}
	}
	return rest
}

// isFF42Interface reports whether compatible IDs name an
// FF/42/01 (ADB) or FF/42/03 (fastboot) interface.
func isFF42Interface(compat string) bool {
	low := strings.ToLower(compat)
	return strings.Contains(low, "class_ff&subclass_42&prot_01") ||
		strings.Contains(low, "class_ff&subclass_42&prot_03")
}

// brokenProblemCodes are PnP problem codes that mean a bound
// driver is not usable, beyond the no-driver codes 28/1/18:
// 10 cannot start, 31 not working properly, 37 driver failed
// initialisation, 38 previous instance still loaded, 39 driver
// corrupt or missing, 43 device reported problems, 52 driver
// signature could not be verified.
func isBrokenProblemCode(code int) bool {
	switch code {
	case 28, 1, 18, 10, 31, 37, 38, 39, 43, 52:
		return true
	}
	return false
}

// isMissingDriver reports whether an Android interface has no
// usable driver bound. Code 28 is "drivers not installed", 1 is
// "not configured correctly" and 18 is "reinstall the drivers";
// the other broken codes (see isBrokenProblemCode) are bound
// but not working. A fastboot/ADB interface with no bound
// service at all is the same problem even when Windows reports
// no problem code. Informational modes are never driver issues.
func isMissingDriver(kind string, problemCode int, service string) bool {
	if isWrongClassKind(kind) {
		return false
	}
	if isBrokenProblemCode(problemCode) {
		return true
	}
	return service == "" && (kind == "fastboot" || kind == "adb")
}

// isDriverIssue is isMissingDriver plus the wrong-driver case:
// an FF/42/01 or FF/42/03 node bound to a service that is not
// WinUSB cannot be opened by adb/fastboot even with no problem
// code, and rebinding it is the fix. A healthy WinUSB node is
// never an issue.
func isDriverIssue(kind string, problemCode int, service, compat string) bool {
	if isWrongClassKind(kind) {
		return false
	}
	if isMissingDriver(kind, problemCode, service) {
		return true
	}
	if service != "" && !strings.EqualFold(service, "WinUSB") &&
		isFF42Interface(compat) {
		return true
	}
	return false
}

// parentInstanceID returns the composite parent instance ID of
// an MI_xx child (USB\VID_x&PID_y&MI_01\serial ->
// USB\VID_x&PID_y\serial), or "" for a non-child node.
func parentInstanceID(instanceID string) string {
	upper := strings.ToUpper(instanceID)
	i := strings.Index(upper, "&MI_")
	if i < 0 {
		return ""
	}
	rest := instanceID[i+4:]
	j := strings.Index(rest, `\`)
	if j < 0 {
		return ""
	}
	return instanceID[:i] + rest[j:]
}

// isCompositeParentNode reports whether a node is a USB
// composite parent: its IDs name USB\COMPOSITE, or present
// MI_xx children point back at it. Such a node must never be
// assigned the WinUSB model directly.
func isCompositeParentNode(instanceID, hwid, compat string, allInstanceIDs []string) bool {
	combined := strings.ToUpper(hwid + " " + compat)
	if strings.Contains(combined, `USB\COMPOSITE`) {
		return true
	}
	for _, other := range allInstanceIDs {
		if instanceIDMatches(parentInstanceID(other), instanceID) &&
			!instanceIDMatches(other, instanceID) {
			return true
		}
	}
	return false
}

// pnputilAddDriverArgs is the argument list that stages the
// bundled driver package into the Windows driver store and
// installs it on every device whose hardware ID it matches.
func pnputilAddDriverArgs(infPath string) []string {
	return []string{"/add-driver", infPath, "/install"}
}

// pnputilScanArgs asks Windows to re-enumerate devices so a
// freshly bound interface appears without replugging.
func pnputilScanArgs() []string {
	return []string{"/scan-devices"}
}

// interpretPnputilExit maps a pnputil exit code to success and a
// plain-language message. 0 is success, 259 means the package
// was already in the store / nothing left to do, and 3010 is
// success with a restart requested.
func interpretPnputilExit(code int) (bool, string) {
	switch code {
	case 0:
		return true, "Driver package installed."
	case 259:
		return true, "Driver package was already installed."
	case 3010:
		return true, "Driver installed. Restart Windows if the phone does not appear."
	default:
		return false, fmt.Sprintf("Windows refused the driver package (pnputil exit code %d).", code)
	}
}

// driverModel is one installable model from a driver package, as
// enumerated by SetupAPI: the name shown in Device Manager, who
// published it, and which INF it came from.
type driverModel struct {
	Description string
	Provider    string
	InfName     string // full path of the INF in the driver store
	Section     string // INF install section, when detail was read
}

// pickDriverModel chooses which model of the staged Android
// package to assign to an interface of the given kind: the
// Bootloader model for fastboot, the Composite ADB model for
// ADB and for the generic "android" kind. Models from the
// bundled package (android_winusb.inf) win over any other
// Android-class package already on the PC, so the assignment
// is the standard signed one, and a model whose install
// section is USB_Install is preferred when section detail is
// available. When the preferred model name is absent, any
// model from the bundled package is an acceptable fallback:
// its models share the same WinUSB install section, so the
// model name is cosmetic. Returns -1 when no suitable model
// exists.
func pickDriverModel(models []driverModel, kind string) int {
	want := []string{"bootloader"}
	if kind == "adb" || kind == "android" {
		want = []string{"composite adb", "adb interface", "adb"}
	}
	best, bestScore := -1, -1
	for i, m := range models {
		desc := strings.ToLower(m.Description)
		google := strings.Contains(strings.ToLower(m.InfName), "android_winusb.inf") ||
			strings.Contains(strings.ToLower(m.Provider), "google")
		score := -1
		for rank, w := range want {
			if strings.Contains(desc, w) {
				score = 100 + (len(want)-rank)*10
				break
			}
		}
		if score < 0 && google {
			// Fallback: any bundled-package model binds the
			// same WinUSB section.
			score = 10
		}
		if score < 0 {
			continue
		}
		if google {
			score += 5
		}
		if strings.EqualFold(m.Section, "USB_Install") {
			score += 3
		}
		if score > bestScore {
			best, bestScore = i, score
		}
	}
	return best
}

// drvInfoDetailLayout returns the cbSize and the SectionName /
// InfFileName field offsets of SP_DRVINFO_DETAIL_DATA_W for a
// process with the given pointer size. The struct is
// cbSize + InfDate(FILETIME) + CompatIDsOffset +
// CompatIDsLength + Reserved(ULONG_PTR) + SectionName[256] +
// InfFileName[MAX_PATH] + DrvDescription[256] + HardwareID[1].
func drvInfoDetailLayout(ptrSize int) (cbSize uint32, sectionOff, infOff int) {
	if ptrSize == 8 {
		return 1584, 32, 544
	}
	return 1572, 24, 536
}

// arm64DriverMessage is the honest result on ARM64 Windows:
// the bundled signed package carries x86 and 64-bit x86
// drivers only, so staging it there cannot bind the phone.
func arm64DriverMessage() string {
	return "This PC runs ARM64 Windows. The Android USB driver " +
		"package included with FlashKit covers x86 and 64-bit x86 " +
		"PCs only, so it cannot be installed here. Install an " +
		"ARM64 Android USB driver from the phone maker, or use an " +
		"x86/x64 PC for flashing."
}

// win32ErrorText gives a plain-language meaning for the
// Windows error codes the elevated relaunch can fail with.
// The numeric code always stays in the message: it is the one
// piece of evidence that separates "user said No" from "Windows
// never even showed a prompt".
func win32ErrorText(code int) string {
	switch code {
	case 2:
		return "file not found — the FlashKit exe could not be found " +
			"to relaunch it as administrator"
	case 3:
		return "path not found"
	case 5:
		return "access denied — antivirus software or a Windows policy " +
			"may have blocked the administrator relaunch, or this " +
			"account cannot approve administrator prompts"
	case 87:
		return "invalid parameter"
	case 126, 127:
		return "a Windows component the driver installer needs was not found"
	case 193:
		return "the FlashKit exe is not a valid program for this PC"
	case 740:
		return "administrator permission is required, but Windows " +
			"could not show the prompt"
	case 1223:
		return "cancelled at the administrator prompt"
	case 1260:
		return "blocked by a Windows policy"
	case 4551:
		return "an Application Control policy blocked this file"
	default:
		return "unknown Windows error"
	}
}

// launchFailureMessage is what the user sees when the elevated
// relaunch could not even start. Only ERROR_CANCELLED (1223) is
// a genuine decline at the admin prompt; every other code means
// Windows never asked, and the message must say what actually
// happened instead of blaming the user. logPath points at the
// diagnostic log the user can send for support.
func launchFailureMessage(code int, logPath string) string {
	return launchFailureMessageFor(code, logPath, "")
}

// launchFailureMessageFor is launchFailureMessage with the
// retry instruction naming the Settings card the user came
// from.
func launchFailureMessageFor(code int, logPath, action string) string {
	retry := "Settings \u2192 Install USB driver (optional)"
	if action == "xiaomi-fix" || action == "xiaomi-restore" {
		retry = "Settings \u2192 Xiaomi fastboot fix (optional)"
	}
	if code == 1223 {
		if action == "xiaomi-restore" {
			return "admin permission was declined, so the registry backup was not restored"
		}
		return "admin permission was declined, so no driver was installed"
	}
	if code == 4551 {
		return fmt.Sprintf("Windows Smart App Control blocked FlashKit "+
			"from restarting as administrator because this build is "+
			"not code-signed yet (Windows error %d). Close FlashKit, "+
			"right-click the FlashKit exe, choose Run as administrator, "+
			"then use %s again. Details saved to %s",
			code, retry, logPath)
	}
	if code == 0 {
		return fmt.Sprintf("could not start the driver installer "+
			"(Windows gave no error code). Details saved to %s", logPath)
	}
	return fmt.Sprintf("could not start the driver installer "+
		"(Windows error %d: %s). Details saved to %s",
		code, win32ErrorText(code), logPath)
}

// quoteWindowsArg quotes one argument for a Windows command
// line (CommandLineToArgvW rules): wrap in quotes, escape
// embedded quotes, and double backslashes only where they
// precede a quote or the closing quote. Go's %q is wrong here —
// it doubles every backslash, so paths and PnP instance IDs
// arrive mangled.
func quoteWindowsArg(arg string) string {
	if arg != "" && !strings.ContainsAny(arg, " \t\"") {
		return arg
	}
	var b strings.Builder
	b.WriteByte('"')
	backslashes := 0
	for _, r := range arg {
		switch r {
		case '\\':
			backslashes++
		case '"':
			b.WriteString(strings.Repeat(`\`, backslashes*2+1))
			b.WriteByte('"')
			backslashes = 0
		default:
			b.WriteString(strings.Repeat(`\`, backslashes))
			backslashes = 0
			b.WriteRune(r)
		}
	}
	b.WriteString(strings.Repeat(`\`, backslashes*2))
	b.WriteByte('"')
	return b.String()
}

// formatDriverResult serialises a result for the
// elevated-instance-to-app handoff file: simple key=value
// lines, no quoting surprises.
func formatDriverResult(r DriverFixResult) string {
	var b strings.Builder
	fmt.Fprintf(&b, "ok=%v\n", r.OK)
	fmt.Fprintf(&b, "pnputil=%d\n", r.PnputilCode)
	fmt.Fprintf(&b, "reboot=%v\n", r.RebootNeeded)
	fmt.Fprintf(&b, "manual=%v\n", r.ManualBind)
	fmt.Fprintf(&b, "verified=%v\n", r.Verified)
	fmt.Fprintf(&b, "silent=%v\n", r.BoundButSilent)
	for _, id := range r.Bound {
		fmt.Fprintf(&b, "bound=%s\n", id)
	}
	fmt.Fprintf(&b, "message=%s\n", strings.ReplaceAll(r.Message, "\n", " "))
	return b.String()
}

// parseDriverResult reads back formatDriverResult output.
func parseDriverResult(data string) (DriverFixResult, error) {
	r := DriverFixResult{PnputilCode: -1}
	seen := false
	for _, line := range strings.Split(data, "\n") {
		line = strings.TrimRight(line, "\r")
		key, value, found := strings.Cut(line, "=")
		if !found {
			continue
		}
		seen = true
		switch key {
		case "ok":
			r.OK = value == "true"
		case "pnputil":
			if n, err := strconv.Atoi(value); err == nil {
				r.PnputilCode = n
			}
		case "reboot":
			r.RebootNeeded = value == "true"
		case "manual":
			r.ManualBind = value == "true"
		case "verified":
			r.Verified = value == "true"
		case "silent":
			r.BoundButSilent = value == "true"
		case "bound":
			if value != "" {
				r.Bound = append(r.Bound, value)
			}
		case "message":
			r.Message = value
		}
	}
	if !seen {
		return r, fmt.Errorf("empty driver result")
	}
	return r, nil
}
