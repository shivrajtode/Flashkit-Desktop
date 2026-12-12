//go:build windows

package driverfix

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// App side of the driver repair: extract the bundled signed
// package, then get the install work running with administrator
// rights WITHOUT executing any dropped file. Windows
// Application Control blocks unsigned executables written to
// AppData, so the elevated half is FlashKit itself relaunched
// with the "runas" verb and the hidden --driver-fix flag — the
// same exe file the user already ran and Windows already
// allowed. When FlashKit already runs as administrator, the
// work runs in-process and no child process exists at all.

// nativeArch returns the PC's native processor architecture
// (9 = x64, 12 = ARM64, 0 = x86). The universal exe runs as
// 386 everywhere, so runtime.GOARCH alone cannot answer this;
// together they decide which pnputil stages the package and
// whether the SetupAPI assignment can run from this process.
func nativeArch() uint16 {
	// SYSTEM_INFO: first field is wProcessorArchitecture.
	var buf [64]byte
	procGetNativeSystemInfo.Call(uintptr(unsafe.Pointer(&buf[0])))
	return uint16(buf[0]) | uint16(buf[1])<<8
}

// driverFixDir is where the package is extracted: under the
// user's local app data, so the elevated instance can always
// read it (a temp dir of another session could not).
func driverFixDir() (string, error) {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		var err error
		base, err = os.UserCacheDir()
		if err != nil {
			base = os.TempDir()
		}
	}
	dir := filepath.Join(base, "FlashKit", "driverfix")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

// shellExecuteInfo mirrors SHELLEXECUTEINFOW. Pointer-sized
// fields keep the layout correct on both x86 and x64.
type shellExecuteInfo struct {
	cbSize        uint32
	fMask         uint32
	hwnd          uintptr
	verb          *uint16
	file          *uint16
	params        *uint16
	dir           *uint16
	show          int32
	instApp       uintptr
	idList        uintptr
	class         *uint16
	classKey      uintptr
	hotKey        uint32
	iconOrMonitor uintptr
	process       uintptr
}

const (
	seeMaskNoCloseProcess = 0x00000040
	seeMaskFlagNoUI       = 0x00000400
	swHide                = 0
)

// launchSelfElevated relaunches this same FlashKit exe with
// the "runas" verb (one UAC prompt) and the hidden --driver-fix
// arguments, via ShellExecuteEx so a failed launch reports the
// real Windows error code. The foreground window owns the
// prompt so it cannot open behind the app unnoticed. Returns
// the elevated instance's process handle (caller closes it) or
// the Windows error code.
func launchSelfElevated(exePath, params, dir string, log *fixLog) (windows.Handle, int) {
	verb, _ := windows.UTF16PtrFromString("runas")
	file, _ := windows.UTF16PtrFromString(exePath)
	args, _ := windows.UTF16PtrFromString(params)
	cwd, _ := windows.UTF16PtrFromString(dir)
	hwnd, _, _ := procGetForegroundWindow.Call()
	info := shellExecuteInfo{
		cbSize: uint32(unsafe.Sizeof(shellExecuteInfo{})),
		fMask:  seeMaskNoCloseProcess | seeMaskFlagNoUI,
		hwnd:   hwnd,
		verb:   verb,
		file:   file,
		params: args,
		dir:    cwd,
		show:   swHide,
	}
	start := time.Now()
	r, _, callErr := procShellExecuteExW.Call(uintptr(unsafe.Pointer(&info)))
	elapsed := time.Since(start)
	if r == 0 {
		code := 0
		if errno, ok := callErr.(syscall.Errno); ok {
			code = int(errno)
		}
		log.printf("ShellExecuteEx runas self-relaunch failed after %s: "+
			"Windows error %d (%s)",
			elapsed.Round(time.Millisecond), code, win32ErrorText(code))
		if code != 1223 && elapsed < time.Second {
			log.printf("failure was immediate, so no admin prompt was shown")
		}
		return 0, code
	}
	log.printf("elevated FlashKit instance launched after %s "+
		"(admin prompt approved or not required)",
		elapsed.Round(time.Millisecond))
	return windows.Handle(info.process), 0
}

// installPackage is one bundled signed driver package plus
// the elevated action to run with it.
type installPackage struct {
	zip        []byte // nil when the action installs no package
	zipName    string
	infRel     string // INF path inside the extracted zip
	action     string
	backupDir  string
	backupPath string
	label      string
}

// Install runs the optional USB driver install: extract the
// bundled signed package, then run the install work elevated —
// in-process when FlashKit already runs as administrator, else
// by relaunching this same exe elevated with --driver-fix and
// waiting for its result file. issues may be empty for a manual
// run from Settings — the package is still staged and Windows
// rescans, which binds Google phones and any interface the
// package matches directly. Every step is written to
// driverfix.log next to the extracted files, and failure
// messages name that log.
func Install(issues []DriverIssue, adbPath, fastbootPath string) (DriverFixResult, error) {
	return installFromPackage(installPackage{
		zip:     bundledDriverZip,
		zipName: "android_usb_driver.zip",
		infRel:  filepath.Join("usb_driver", "android_winusb.inf"),
		label:   "driver repair",
	}, issues, adbPath, fastbootPath)
}

func installFromPackage(pkg installPackage, issues []DriverIssue, adbPath, fastbootPath string) (DriverFixResult, error) {
	result := DriverFixResult{PnputilCode: -1}
	dir, err := driverFixDir()
	if err != nil {
		return result, fmt.Errorf("cannot prepare driver files: %w", err)
	}
	logPath := filepath.Join(dir, "driverfix.log")
	log := openFixLog(logPath)
	log.printf("=== %s started: %d issue(s), dir %s", pkg.label, len(issues), dir)
	for _, issue := range issues {
		log.printf("issue: kind=%s code=%d id=%s hwid=%s",
			issue.Kind, issue.ProblemCode, issue.InstanceID, issue.HardwareID)
	}
	fail := func(format string, args ...any) (DriverFixResult, error) {
		msg := fmt.Sprintf(format, args...)
		log.printf("FAILED: %s", msg)
		return result, fmt.Errorf("%s. Details saved to %s", msg, logPath)
	}

	infPath := ""
	if pkg.zip != nil {
		zipPath := filepath.Join(dir, pkg.zipName)
		if err := os.WriteFile(zipPath, pkg.zip, 0o644); err != nil {
			return fail("cannot write driver package: %v", err)
		}
		log.printf("driver package written: %s (%d bytes)", zipPath, len(pkg.zip))
		if err := unzip(zipPath, dir); err != nil {
			return fail("cannot unpack driver package: %v", err)
		}
		infPath = filepath.Join(dir, pkg.infRel)
		infStat, err := os.Stat(infPath)
		if err != nil {
			return fail("bundled driver package is incomplete")
		}
		log.printf("driver INF ready: %s (%d bytes)", infPath, infStat.Size())
	}
	log.printf("native architecture code %d, process arch %s",
		nativeArch(), runtime.GOARCH)

	resultPath := filepath.Join(dir, "driver_result.txt")
	_ = os.Remove(resultPath)

	opts := driverFixOptions{
		infPath:    infPath,
		resultPath: resultPath,
		logPath:    logPath,
		issues:     issues,
		action:     pkg.action,
		backupDir:  pkg.backupDir,
		backupPath: pkg.backupPath,
	}

	elevated := windows.GetCurrentProcessToken().IsElevated()
	log.printf("app already elevated: %v", elevated)

	switch decideDriverLaunch(elevated) {
	case launchInProcess:
		// Already administrator: install here, no prompt and
		// no child process for Application Control to block.
		log.printf("running driver install in-process (already admin)")
		return verifyInstallResult(runElevatedAction(opts, log), issues, adbPath, fastbootPath, log), nil
	}

	exePath, err := os.Executable()
	if err != nil || exePath == "" {
		return fail("cannot find the FlashKit exe to relaunch it "+
			"as administrator: %v", err)
	}
	log.printf("relaunching self elevated: %s", exePath)

	var quoted []string
	for _, a := range driverFixArgList(opts) {
		quoted = append(quoted, quoteWindowsArg(a))
	}
	log.printf("relaunch arguments: %s", strings.Join(quoted, " "))
	procHandle, code := launchSelfElevated(
		exePath, strings.Join(quoted, " "), dir, log)
	if code != 0 || procHandle == 0 {
		msg := launchFailureMessageFor(code, logPath, pkg.action)
		log.printf("FAILED: %s", msg)
		return result, fmt.Errorf("%s", msg)
	}
	defer windows.CloseHandle(procHandle)

	// Wait for the elevated instance's result file. Also watch
	// the process itself: if it exits without writing a result
	// (killed, crash), report that at once instead of sitting
	// out the full timeout.
	deadline := time.Now().Add(120 * time.Second)
	goneAt := time.Time{}
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(resultPath); err == nil && len(data) > 0 {
			parsed, perr := parseDriverResult(string(data))
			if perr == nil {
				log.printf("result received: ok=%v pnputil=%d bound=%v "+
					"manual=%v message=%q",
					parsed.OK, parsed.PnputilCode, parsed.Bound,
					parsed.ManualBind, parsed.Message)
				return verifyInstallResult(parsed, issues, adbPath, fastbootPath, log), nil
			}
			log.printf("result file unreadable (%v), waiting for rewrite", perr)
		}
		if goneAt.IsZero() {
			if ev, _ := windows.WaitForSingleObject(procHandle, 0); ev == windows.WAIT_OBJECT_0 {
				goneAt = time.Now()
				var exitCode uint32
				_ = windows.GetExitCodeProcess(procHandle, &exitCode)
				log.printf("elevated instance exited (code %d) with no result file yet",
					exitCode)
			}
		} else if time.Since(goneAt) > 3*time.Second {
			return fail("the driver installer stopped without reporting " +
				"a result — antivirus software may have blocked it")
		}
		time.Sleep(300 * time.Millisecond)
	}
	return fail("driver install timed out; check Device Manager, then replug the phone")
}

// verifyInstallResult runs the protocol half of verification
// from the app side (never elevated, so no admin-owned adb
// server is started): after the driver is bound and PnP is
// clean, poll adb/fastboot until the phone answers in a live
// state. The result distinguishes verified talking, bound but
// not answering yet, and still a driver problem.
func verifyInstallResult(result DriverFixResult, issues []DriverIssue, adbPath, fastbootPath string, log *fixLog) DriverFixResult {
	if len(issues) == 0 || !result.OK {
		return result
	}
	state, checked := protocolCheck(adbPath, fastbootPath, log)
	talking := state != ""
	verdict := decideVerification(false, 0, talking, checked)
	log.printf("verify: protocol state=%q checked=%v verdict=%d", state, checked, verdict)
	switch verdict {
	case verifyTalking:
		result.Verified = true
		result.BoundButSilent = false
		result.OK = true
		result.Message = verificationMessage(verifyTalking, result.RebootNeeded)
	case verifyBoundSilent:
		result.Verified = false
		result.BoundButSilent = true
		result.OK = false
		result.Message = verificationMessage(verifyBoundSilent, result.RebootNeeded)
	default:
		// No tools to check with: bound, but not verified.
		result.Verified = false
		result.Message = "Driver bound, but FlashKit could not check whether the phone answers because platform-tools was not found. " +
			"Download platform-tools in Settings, replug the phone, and check the device list."
	}
	log.printf("verify: final ok=%v verified=%v boundButSilent=%v message=%q",
		result.OK, result.Verified, result.BoundButSilent, result.Message)
	return result
}
