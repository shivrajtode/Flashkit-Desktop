//go:build windows

package driverfix

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Elevated side of the driver repair. This code runs with
// administrator rights — either in-process when FlashKit itself
// was started as administrator, or in the elevated FlashKit
// instance relaunched with --driver-fix. No dropped helper exe
// is involved, so Windows Application Control has nothing
// unsigned to block. It stages the bundled signed package with
// the native pnputil, then assigns the package's Bootloader /
// Composite ADB model to each plugged-in interface that has no
// driver — the automated form of Device Manager's "Let me pick
// from a list" — and asks Windows to rescan. Only Microsoft's
// inbox WinUSB is ever loaded.
//
// The assignment calls refuse to run from a 32-bit process on
// 64-bit Windows (ERROR_IN_WOW64). The universal exe is 32-bit,
// so on 64-bit Windows staging still binds Google phones
// automatically, and for other brands the repair finishes with
// honest Device Manager steps for the already-staged package
// instead of claiming a success that did not happen. The 64-bit
// exe is a native amd64 process, so the assignment runs
// in-process there and the repair is fully automatic.

const (
	spditCompatDriver = 0x00000001
	spditClassDriver  = 0x00000002

	spdrpClassGUID = 0x00000008

	errorNoSuchDevInst = 0xE0000201

	diQuietInstall         = 0x00800000
	diEnumSingleInf        = 0x00010000
	diFlagsexAllowExcluded = 0x00000400
	// errorCompositeParent is a local sentinel code: the target
	// node is a USB composite parent, which must never be
	// assigned WinUSB directly.
	errorCompositeParent = 0xE0000C01
	errorWrongClassMode  = 0xE0000C02
	androidClassGUIDText = "{3F966BD9-FA04-4EC5-991C-D326973B5128}"
	driverFixPnputilWait = 90 * time.Second
)

// androidUsbClassGUID is the device setup class of the Android
// USB driver package.
var androidUsbClassGUID = [16]byte{
	0xD9, 0x6B, 0x96, 0x3F, 0x04, 0xFA, 0xC5, 0x4E,
	0x99, 0x1C, 0xD3, 0x26, 0x97, 0x3B, 0x51, 0x28,
}

var (
	newdevDLL = windows.NewLazySystemDLL("newdev.dll")

	procSetupDiSetDeviceRegistryPropW  = setupapiDLL.NewProc("SetupDiSetDeviceRegistryPropertyW")
	procSetupDiBuildDriverInfoList     = setupapiDLL.NewProc("SetupDiBuildDriverInfoList")
	procSetupDiEnumDriverInfoW         = setupapiDLL.NewProc("SetupDiEnumDriverInfoW")
	procSetupDiGetDriverInfoDetailW    = setupapiDLL.NewProc("SetupDiGetDriverInfoDetailW")
	procSetupDiSetSelectedDriverW      = setupapiDLL.NewProc("SetupDiSetSelectedDriverW")
	procSetupDiGetDeviceInstallParamsW = setupapiDLL.NewProc("SetupDiGetDeviceInstallParamsW")
	procSetupDiSetDeviceInstallParamsW = setupapiDLL.NewProc("SetupDiSetDeviceInstallParamsW")
	procDiInstallDevice                = newdevDLL.NewProc("DiInstallDevice")
)

// drvInfoBufferSize is the allocation size for an
// SP_DRVINFO_DATA_W raw buffer: the larger (x64) struct size.
// The struct is handled with manual field offsets because its
// alignment differs between x86 and x64, and only the three
// name fields are read here. The cbSize field itself is set to
// the calling process architecture's real struct size
// (drvInfoStructSize).
const drvInfoBufferSize = 1568

func drvInfoField(buf []byte, field int) string {
	// Description, MfgName, ProviderName are WCHAR[256] fields
	// after cbSize + DriverType + Reserved.
	off := drvInfoFieldOffset(int(unsafe.Sizeof(uintptr(0))), field)
	if off+512 > len(buf) {
		return ""
	}
	raw := buf[off : off+512]
	u16 := make([]uint16, 256)
	for i := range u16 {
		u16[i] = uint16(raw[i*2]) | uint16(raw[i*2+1])<<8
	}
	return windows.UTF16ToString(u16)
}

// bindError carries the real Windows error code from a failed
// assignment step, so ERROR_IN_WOW64 can be recognised and
// turned into the manual-finish guidance instead of a generic
// failure.
type bindError struct {
	code uint32
	msg  string
}

func (e *bindError) Error() string {
	if e.code != 0 {
		return fmt.Sprintf("%s (Windows error %d / 0x%08X)",
			e.msg, e.code, e.code)
	}
	return e.msg
}

func errnoOf(callErr error) uint32 {
	if errno, ok := callErr.(syscall.Errno); ok {
		return uint32(errno)
	}
	return 0
}

// formatGUID renders a raw GUID (little-endian fields, as
// SetupAPI stores it) for the diagnostic log.
func formatGUID(g [16]byte) string {
	return fmt.Sprintf("{%08X-%04X-%04X-%02X%02X-%02X%02X%02X%02X%02X%02X}",
		uint32(g[0])|uint32(g[1])<<8|uint32(g[2])<<16|uint32(g[3])<<24,
		uint16(g[4])|uint16(g[5])<<8,
		uint16(g[6])|uint16(g[7])<<8,
		g[8], g[9], g[10], g[11], g[12], g[13], g[14], g[15])
}

// findPresentDevice enumerates every present device (all setup
// classes) and returns the device info set plus the element
// whose instance ID matches. The caller destroys the set.
//
// Enumeration is deliberate: opening the device by instance ID
// inside a list restricted to the Android setup class fails
// with ERROR_NO_SUCH_DEVINST for exactly the devices this
// repair exists for — a Code 28 interface has no driver, so it
// belongs to no Android class yet. Real-PC evidence: our scan
// enumerated USB\VID_18D1&PID_D00D\... as a Code 28 issue while
// the class-restricted open reported it "not found".
// presentDevice is a located device node plus the IDs needed
// for the composite-parent and wrong-class guards.
type presentDevice struct {
	info   spDevInfoData
	hwid   string
	compat string
	desc   string
	allIDs []string
}

func findPresentDevice(instanceID string, log *fixLog) (uintptr, presentDevice, error) {
	hdev, _, callErr := procSetupDiGetClassDevsW.Call(
		0, 0, 0, uintptr(digcfPresent|digcfAllClasses))
	if hdev == 0 || hdev == ^uintptr(0) {
		return 0, presentDevice{}, &bindError{errnoOf(callErr),
			"cannot enumerate present devices"}
	}
	count := 0
	var found *presentDevice
	var allIDs []string
	for idx := uint32(0); ; idx++ {
		devInfo := spDevInfoData{cbSize: uint32(unsafe.Sizeof(spDevInfoData{}))}
		r, _, _ := procSetupDiEnumDeviceInfo.Call(
			hdev, uintptr(idx), uintptr(unsafe.Pointer(&devInfo)))
		if r == 0 {
			break
		}
		count++
		id := deviceInstanceID(hdev, &devInfo)
		allIDs = append(allIDs, id)
		if found == nil && instanceIDMatches(id, instanceID) {
			found = &presentDevice{
				info:   devInfo,
				hwid:   readDeviceProp(hdev, &devInfo, spdrpHardwareID),
				compat: readDeviceProp(hdev, &devInfo, spdrpCompatibleIDs),
				desc:   readDeviceProp(hdev, &devInfo, spdrpDeviceDesc),
			}
		}
	}
	if found != nil {
		found.allIDs = allIDs
		log.printf("bind: enumerated %d present device(s), "+
			"target %s found, device class %s",
			count, instanceID, formatGUID(found.info.classGUID))
		return hdev, *found, nil
	}
	log.printf("bind: enumerated %d present device(s), target %s NOT found",
		count, instanceID)
	procSetupDiDestroyDeviceInfoList.Call(hdev)
	return 0, presentDevice{}, &bindError{errorNoSuchDevInst,
		fmt.Sprintf("device %s not found among %d present devices",
			instanceID, count)}
}

// bindDriverToDevice assigns the staged package's model for the
// interface kind to one device node. Returns whether Windows
// wants a restart.
func bindDriverToDevice(instanceID, kind, infPath string, log *fixLog) (bool, error) {
	// The assignment calls refuse to run from a 32-bit process
	// on 64-bit Windows. Report that up front — before touching
	// the device — so the universal exe keeps its honest
	// manual-finish behaviour there.
	if runtime.GOARCH == "386" {
		if arch := nativeArch(); arch == 9 || arch == 12 {
			return false, &bindError{errorInWow64,
				"driver assignment cannot run from this 32-bit " +
					"app on 64-bit Windows"}
		}
	}

	hdev, present, err := findPresentDevice(instanceID, log)
	if err != nil {
		return false, err
	}
	defer procSetupDiDestroyDeviceInfoList.Call(hdev)
	devInfo := present.info

	// Guards: never assign WinUSB to a composite parent node or
	// to a vendor flashing mode. Only an MI_xx child interface
	// or a single-interface node may be bound.
	if isCompositeParentNode(instanceID, present.hwid, present.compat, present.allIDs) {
		log.printf("bind: %s is a composite parent node; refusing to bind WinUSB to the parent", instanceID)
		return false, &bindError{errorCompositeParent, compositeParentGuidance}
	}
	if foundKind, ok := classifyAndroidUSB(present.desc, present.hwid, present.compat); ok && isWrongClassKind(foundKind) {
		log.printf("bind: %s is %s; refusing to bind WinUSB to a vendor mode", instanceID, foundKind)
		return false, &bindError{errorWrongClassMode, wrongClassMessage(foundKind)}
	}
	if isWrongClassKind(kind) {
		return false, &bindError{errorWrongClassMode, wrongClassMessage(kind)}
	}

	// Remember the original class GUID so a failed assignment
	// can put it back instead of leaving the node reclassed.
	originalClassGUID := readDeviceProp(hdev, &devInfo, spdrpClassGUID)
	classSet := false
	bindOK := false
	defer func() {
		if bindOK || !classSet {
			return
		}
		if originalClassGUID == "" {
			log.printf("bind: assignment failed after class GUID was set; no original class GUID to restore")
			return
		}
		origText, err := windows.UTF16FromString(originalClassGUID)
		if err != nil {
			log.printf("bind: class GUID rollback skipped: %v", err)
			return
		}
		r, _, callErr := procSetupDiSetDeviceRegistryPropW.Call(
			hdev,
			uintptr(unsafe.Pointer(&devInfo)),
			uintptr(spdrpClassGUID),
			uintptr(unsafe.Pointer(&origText[0])),
			uintptr(len(origText)*2),
		)
		if r == 0 {
			log.printf("bind: class GUID rollback to %s failed: Windows error %d / 0x%08X",
				originalClassGUID, errnoOf(callErr), errnoOf(callErr))
		} else {
			log.printf("bind: class GUID rolled back to %s after failed assignment", originalClassGUID)
		}
	}()

	// Move the device into the Android setup class first, the
	// same thing Device Manager does when a model from another
	// class is picked from the list. Without a class, the class
	// driver list has no Android models to offer. Non-fatal if
	// Windows refuses: the DriverPath fallback below can still
	// build the list from the package INF directly.
	guidText, _ := windows.UTF16FromString(androidClassGUIDText)
	r, _, callErr := procSetupDiSetDeviceRegistryPropW.Call(
		hdev,
		uintptr(unsafe.Pointer(&devInfo)),
		uintptr(spdrpClassGUID),
		uintptr(unsafe.Pointer(&guidText[0])),
		uintptr(len(guidText)*2),
	)
	if r == 0 {
		log.printf("bind: set device class GUID failed: Windows error %d / 0x%08X",
			errnoOf(callErr), errnoOf(callErr))
	} else {
		log.printf("bind: device class set to %s (was %q)", androidClassGUIDText, originalClassGUID)
		devInfo.classGUID = androidUsbClassGUID
		classSet = true
	}

	// Install parameters from the start: quiet install, build
	// the driver list from the bundled package INF only
	// (DriverPath + DI_ENUMSINGLEINF), and allow the explicitly
	// picked model even though the hardware ID is not listed in
	// its INF — that mismatch is the whole point of the manual
	// assignment (the package lists Google IDs only; e.g.
	// VID_18D1&PID_D00D is not in it).
	paramsSize := 556
	if unsafe.Sizeof(uintptr(0)) == 8 {
		paramsSize = 584
	}
	params := make([]byte, paramsSize)
	*(*uint32)(unsafe.Pointer(&params[0])) = uint32(paramsSize)
	setParams := func(driverPath string, singleInf bool) {
		if r, _, _ := procSetupDiGetDeviceInstallParamsW.Call(
			hdev,
			uintptr(unsafe.Pointer(&devInfo)),
			uintptr(unsafe.Pointer(&params[0])),
		); r == 0 {
			return
		}
		flags := *(*uint32)(unsafe.Pointer(&params[4]))
		flagsEx := *(*uint32)(unsafe.Pointer(&params[8]))
		flags |= diQuietInstall
		if singleInf {
			flags |= diEnumSingleInf
		} else {
			flags &^= diEnumSingleInf
		}
		*(*uint32)(unsafe.Pointer(&params[4])) = flags
		*(*uint32)(unsafe.Pointer(&params[8])) = flagsEx | diFlagsexAllowExcluded
		{
			// DriverPath is the trailing WCHAR[MAX_PATH] field.
			off := paramsSize - 520
			for i := 0; i < 260; i++ {
				*(*uint16)(unsafe.Pointer(&params[off+i*2])) = 0
			}
			u16, _ := windows.UTF16FromString(driverPath)
			if len(u16) > 259 {
				u16 = u16[:259]
			}
			for i, c := range u16 {
				*(*uint16)(unsafe.Pointer(&params[off+i*2])) = c
			}
			*(*uint16)(unsafe.Pointer(&params[off+len(u16)*2])) = 0
		}
		procSetupDiSetDeviceInstallParamsW.Call(
			hdev,
			uintptr(unsafe.Pointer(&devInfo)),
			uintptr(unsafe.Pointer(&params[0])),
		)
	}
	setParams(infPath, true)

	// Class drivers first (models of the Android class from the
	// bundled INF); compatible drivers as a fallback if the
	// class list comes back empty.
	var models []driverModel
	var buffers [][]byte
	buildList := func(listType uintptr) {
		models, buffers = nil, nil
		r, _, callErr := procSetupDiBuildDriverInfoList.Call(
			hdev, uintptr(unsafe.Pointer(&devInfo)), listType)
		if r == 0 {
			log.printf("bind: build driver list type %d failed: "+
				"Windows error %d / 0x%08X",
				listType, errnoOf(callErr), errnoOf(callErr))
			return
		}
		for idx := uint32(0); ; idx++ {
			buf := make([]byte, drvInfoBufferSize)
			*(*uint32)(unsafe.Pointer(&buf[0])) =
				drvInfoStructSize(int(unsafe.Sizeof(uintptr(0))))
			r, _, _ := procSetupDiEnumDriverInfoW.Call(
				hdev,
				uintptr(unsafe.Pointer(&devInfo)),
				listType,
				uintptr(idx),
				uintptr(unsafe.Pointer(&buf[0])),
			)
			if r == 0 {
				break
			}
			model := driverModel{
				Description: drvInfoField(buf, 0),
				Provider:    drvInfoField(buf, 2),
			}
			// Detail gives the INF path and install section,
			// so model selection can prefer the bundled
			// package and its USB_Install section.
			cbSize, sectionOff, infOff := drvInfoDetailLayout(int(unsafe.Sizeof(uintptr(0))))
			detail := make([]byte, 8192)
			*(*uint32)(unsafe.Pointer(&detail[0])) = cbSize
			var required uint32
			dr, _, derr := procSetupDiGetDriverInfoDetailW.Call(
				hdev,
				uintptr(unsafe.Pointer(&devInfo)),
				uintptr(unsafe.Pointer(&buf[0])),
				uintptr(unsafe.Pointer(&detail[0])),
				uintptr(len(detail)),
				uintptr(unsafe.Pointer(&required)),
			)
			if dr != 0 {
				model.Section = utf16FieldAt(detail, sectionOff, 256)
				model.InfName = utf16FieldAt(detail, infOff, 260)
			} else {
				log.printf("bind: driver detail for %q unavailable: Windows error %d / 0x%08X (required %d)",
					model.Description, errnoOf(derr), errnoOf(derr), required)
			}
			models = append(models, model)
			buffers = append(buffers, buf)
		}
		log.printf("bind: driver list type %d has %d model(s)",
			listType, len(models))
	}
	buildList(spditClassDriver)
	if len(models) == 0 {
		buildList(spditCompatDriver)
	}
	if len(models) == 0 {
		// The INF-restricted list came back empty; fall back
		// to the unrestricted Android class list (the staged
		// package is in the driver store either way).
		log.printf("bind: INF-restricted driver list empty; retrying unrestricted class list")
		setParams("", false)
		buildList(spditClassDriver)
	}
	pick := pickDriverModel(models, kind)
	if pick < 0 {
		return false, fmt.Errorf("no Android %s driver model is available on this PC (%d model(s) listed)", kind, len(models))
	}
	drvBuf := buffers[pick]
	log.printf("bind: chosen model %q (provider %q, inf %q, section %q) for %s",
		models[pick].Description, models[pick].Provider,
		models[pick].InfName, models[pick].Section, kind)

	r, _, callErr = procSetupDiSetSelectedDriverW.Call(
		hdev,
		uintptr(unsafe.Pointer(&devInfo)),
		uintptr(unsafe.Pointer(&drvBuf[0])),
	)
	if r == 0 {
		return false, &bindError{errnoOf(callErr),
			"cannot select driver model"}
	}

	var reboot int32
	r, _, callErr = procDiInstallDevice.Call(
		0,
		hdev,
		uintptr(unsafe.Pointer(&devInfo)),
		uintptr(unsafe.Pointer(&drvBuf[0])),
		0,
		uintptr(unsafe.Pointer(&reboot)),
	)
	if r == 0 {
		log.printf("bind: DiInstallDevice failed: Windows error %d / 0x%08X",
			errnoOf(callErr), errnoOf(callErr))
		return false, &bindError{errnoOf(callErr),
			"Windows could not assign the driver"}
	}
	bindOK = true
	needReboot := reboot != 0
	log.printf("bind: DiInstallDevice ok, reboot=%v", needReboot)
	service := readDeviceProp(hdev, &devInfo, spdrpService)
	log.printf("bind: bound model %q provider %q inf %q section %q service %q",
		models[pick].Description, models[pick].Provider,
		models[pick].InfName, models[pick].Section, service)
	logInterfaceGUIDs(instanceID, log)
	// Restart the devnode so the new driver starts without a
	// replug. pnputil exit 3010 means a restart is needed.
	if restartReboot := restartDevice(instanceID, log); restartReboot {
		needReboot = true
	}
	return needReboot, nil
}

// utf16FieldAt reads a fixed-size WCHAR field from a raw
// SetupAPI struct buffer.
func utf16FieldAt(buf []byte, off, chars int) string {
	if off < 0 || off+chars*2 > len(buf) {
		return ""
	}
	u16 := make([]uint16, chars)
	for i := range u16 {
		u16[i] = uint16(buf[off+i*2]) | uint16(buf[off+i*2+1])<<8
	}
	return windows.UTF16ToString(u16)
}

// restartDevice asks Windows to restart one devnode with the
// native pnputil (Sysnative-aware for the 32-bit universal exe
// on 64-bit Windows). It reports whether Windows wants a full
// restart (exit 3010). Only call it when a bind actually
// happened or the package was staged for that instance.
func restartDevice(instanceID string, log *fixLog) bool {
	code, out := runPnputil([]string{"/restart-device", instanceID}, log)
	log.printf("pnputil /restart-device %s exit %d: %s",
		instanceID, code, strings.TrimSpace(out))
	return code == 3010
}

// logInterfaceGUIDs records whether the bound node exposes a
// device interface GUID (the WinUSB interface adb/fastboot
// open) in its Device Parameters registry key. Best effort:
// logging only, never fails the repair.
func logInterfaceGUIDs(instanceID string, log *fixLog) {
	keyPath := `SYSTEM\CurrentControlSet\Enum\` + instanceID + `\Device Parameters`
	key, err := windows.UTF16PtrFromString(keyPath)
	if err != nil {
		return
	}
	var handle windows.Handle
	if err := windows.RegOpenKeyEx(windows.HKEY_LOCAL_MACHINE, key, 0,
		windows.KEY_QUERY_VALUE, &handle); err != nil {
		log.printf("bind: interface GUID check: cannot open %s: %v", keyPath, err)
		return
	}
	defer windows.RegCloseKey(handle)
	name, err := windows.UTF16PtrFromString("DeviceInterfaceGUIDs")
	if err != nil {
		return
	}
	buf := make([]byte, 4096)
	size := uint32(len(buf))
	var valueType uint32
	if err := windows.RegQueryValueEx(handle, name, nil, &valueType,
		&buf[0], &size); err != nil {
		log.printf("bind: interface GUID check: DeviceInterfaceGUIDs not readable: %v", err)
		return
	}
	u16 := make([]uint16, size/2)
	for i := range u16 {
		u16[i] = uint16(buf[i*2]) | uint16(buf[i*2+1])<<8
	}
	var guids []string
	start := 0
	for i, c := range u16 {
		if c == 0 {
			if i > start {
				guids = append(guids, windows.UTF16ToString(u16[start:i]))
			}
			start = i + 1
		}
	}
	log.printf("bind: interface GUIDs present: %v", guids)
}

// runPnputil runs the native-architecture pnputil (via the
// Sysnative alias when this is the 32-bit universal exe on
// 64-bit Windows, plain System32 from the native 64-bit exe)
// and returns its exit code and output.
func runPnputil(args []string, log *fixLog) (int, string) {
	pnputil := pnputilPathFor(os.Getenv("SystemRoot"), nativeArch(),
		runtime.GOARCH == "386", fileExists)
	log.printf("pnputil: %s %s", pnputil, strings.Join(args, " "))
	ctx, cancel := context.WithTimeout(context.Background(), driverFixPnputilWait)
	defer cancel()
	cmd := exec.CommandContext(ctx, pnputil, args...)
	hideChildConsole(cmd)
	out, err := cmd.CombinedOutput()
	if err == nil {
		return 0, string(out)
	}
	if exitErr, ok := err.(*exec.ExitError); ok {
		return exitErr.ExitCode(), string(out)
	}
	return -1, string(out) + err.Error()
}

// MaybeRunDriverFix is the hidden elevated-instance entry
// point, checked by main before the GUI starts. When args carry
// --driver-fix it runs the install work, writes the result
// file, and reports handled=true with the process exit code; a
// normal launch returns handled=false.
func MaybeRunDriverFix(args []string) (bool, int) {
	opts, found := parseDriverFixArgs(args)
	if !found {
		return false, 0
	}
	if opts.logPath == "" && opts.resultPath != "" {
		opts.logPath = filepath.Join(filepath.Dir(opts.resultPath), "driverfix.log")
	}
	log := openFixLog(opts.logPath)
	log.printf("elevated instance started: action=%q inf=%s issues=%d",
		opts.action, opts.infPath, len(opts.issues))
	result := runElevatedAction(opts, log)
	if opts.resultPath != "" {
		_ = os.WriteFile(opts.resultPath,
			[]byte(formatDriverResult(result)), 0o644)
	}
	if result.OK {
		return true, 0
	}
	return true, 1
}

// infListsIssue reports whether the package INF text lists the
// issue's VID/PID, meaning staging alone can bind it.
func infListsIssue(infPath string, issue DriverIssue, log *fixLog) bool {
	vp := vidPIDOf(issue.HardwareID)
	if vp == "" {
		vp = vidPIDOf(issue.InstanceID)
	}
	if vp == "" {
		return false
	}
	data, err := os.ReadFile(infPath)
	if err != nil {
		log.printf("cannot read INF to check listed IDs: %v", err)
		return false
	}
	parts := strings.Split(vp, ":")
	needle := "vid_" + parts[0] + "&pid_" + parts[1]
	return strings.Contains(strings.ToLower(string(data)), needle)
}

// runDriverBind is the elevated install work shared by the
// in-process (already admin) and relaunched-instance paths:
// stage the signed package, assign its model to each plugged-in
// interface that has no driver, rescan, then verify against a
// fresh PnP scan before claiming success. Progress is appended
// to the same diagnostic log the app started.
func runDriverBind(opts driverFixOptions, log *fixLog) DriverFixResult {
	result := DriverFixResult{PnputilCode: -1}
	finish := func() DriverFixResult {
		log.printf("driver install finished: ok=%v pnputil=%d bound=%v "+
			"manual=%v message=%q",
			result.OK, result.PnputilCode, result.Bound,
			result.ManualBind, result.Message)
		return result
	}

	if opts.infPath == "" {
		result.Message = "Driver package path was not given."
		return finish()
	}
	if nativeArch() == 12 {
		// ARM64 Windows: the bundled package has no ARM64
		// driver, so say so plainly instead of failing staging
		// with a cryptic pnputil code.
		log.printf("native architecture is ARM64 (12); bundled package covers x86/x64 only")
		result.Message = arm64DriverMessage()
		return finish()
	}

	code, pnputilOut := runPnputil(pnputilAddDriverArgs(opts.infPath), log)
	log.printf("pnputil /add-driver exit %d: %s", code,
		strings.TrimSpace(pnputilOut))
	if pnputilTrustRefusal(code, pnputilOut) {
		// Seen on a real PC: first staging refused over catalog
		// publisher trust, immediate retry succeeded. Retry
		// once after a short delay; never loop.
		log.printf("pnputil staging refused over publisher trust; retrying once")
		time.Sleep(2 * time.Second)
		code, pnputilOut = runPnputil(pnputilAddDriverArgs(opts.infPath), log)
		log.printf("pnputil /add-driver retry exit %d: %s", code,
			strings.TrimSpace(pnputilOut))
	}
	result.PnputilCode = code
	staged, stageMsg := interpretPnputilExit(code)
	if code == 3010 {
		result.RebootNeeded = true
	}

	var bindErrs []string
	var guidanceMsgs []string
	wow64Blocked := false
	for _, issue := range opts.issues {
		reboot, err := bindDriverToDevice(issue.InstanceID, issue.Kind,
			opts.infPath, log)
		if err != nil {
			log.printf("bind %s (%s) failed: %v", issue.InstanceID, issue.Kind, err)
			if be, ok := err.(*bindError); ok && isWow64BindError(be.code) {
				wow64Blocked = true
				continue
			}
			if be, ok := err.(*bindError); ok &&
				(be.code == errorCompositeParent || be.code == errorWrongClassMode) {
				// Guidance-only detections: no manual WinUSB
				// assignment steps for these.
				guidanceMsgs = append(guidanceMsgs, be.msg)
				continue
			}
			bindErrs = append(bindErrs, err.Error())
			continue
		}
		log.printf("bind %s (%s) ok, reboot=%v", issue.InstanceID, issue.Kind, reboot)
		result.Bound = append(result.Bound, issue.InstanceID)
		if reboot {
			result.RebootNeeded = true
		}
	}
	if wow64Blocked && staged {
		// The assignment cannot run from this 32-bit app, but
		// staging plus a devnode restart binds interfaces whose
		// hardware ID the package INF lists. Restart only those
		// instances; others still need the manual finish.
		for _, issue := range opts.issues {
			if infListsIssue(opts.infPath, issue, log) {
				log.printf("wow64 staged case: restarting %s (hardware ID listed in INF)", issue.InstanceID)
				if restartDevice(issue.InstanceID, log) {
					result.RebootNeeded = true
				}
			}
		}
	}
	scanCode, scanOut := runPnputil(pnputilScanArgs(), log)
	log.printf("pnputil /scan-devices exit %d: %s", scanCode,
		strings.TrimSpace(scanOut))
	if scanCode == 3010 {
		result.RebootNeeded = true
	}

	// Verify against reality with a settle loop: re-scan PnP
	// every 500ms for up to 10s. A matching issue is recognised
	// by VID/PID and interface class, not only by the snapshot
	// instance ID, so a replug with a new instance ID still
	// counts. A scan error is not verified, never success.
	remaining := []DriverIssue{}
	scanFailed := false
	if len(opts.issues) > 0 {
		settle := staged || len(result.Bound) > 0
		deadline := time.Now().Add(10 * time.Second)
		for attempt := 1; ; attempt++ {
			scan, scanErr := ScanDriverState()
			if scanErr != nil {
				scanFailed = true
				log.printf("verify: PnP re-scan attempt %d failed: %v", attempt, scanErr)
			} else {
				scanFailed = false
				remaining = remainingIssues(opts.issues, scan.Issues)
				log.printf("verify: PnP re-scan attempt %d: %d issue(s) total, %d still matching target(s)",
					attempt, len(scan.Issues), len(remaining))
				for _, issue := range remaining {
					log.printf("verify: still present: kind=%s code=%d service=%q hwid=%s id=%s",
						issue.Kind, issue.ProblemCode, issue.Service,
						issue.HardwareID, issue.InstanceID)
				}
				if len(remaining) == 0 {
					log.printf("verify: PnP clean for target interface(s)")
					break
				}
			}
			if !settle || time.Now().After(deadline) {
				break
			}
			time.Sleep(500 * time.Millisecond)
		}
	}

	switch {
	case len(opts.issues) == 0:
		result.OK = staged
		result.Message = stageMsg
		if staged {
			result.Message += " Plug in the phone (fastboot or USB debugging) and it should appear."
		}
	case len(guidanceMsgs) > 0 && len(result.Bound) == 0 && len(bindErrs) == 0 && !wow64Blocked:
		result.OK = false
		result.Message = strings.Join(guidanceMsgs, " ")
	case scanFailed:
		// Verification could not run: do not claim success.
		result.OK = false
		result.Message = verificationMessage(verifyUnknown, result.RebootNeeded)
		if opts.logPath != "" {
			result.Message += " Details saved to " + opts.logPath
		}
	case len(remaining) == 0 && (staged || len(result.Bound) > 0):
		// PnP is clean. The app side still runs the protocol
		// check (adb/fastboot answering) before calling this
		// verified; this message is the bound state.
		result.OK = true
		result.Message = "Driver bound. Checking whether the phone answers…"
		if result.RebootNeeded {
			result.Message = "Driver bound. Restart Windows if the phone does not appear."
		}
	case staged && wow64Blocked:
		// The package is in the driver store; only the
		// automatic assignment is impossible from this 32-bit
		// app on 64-bit Windows. Give the exact short finish.
		result.OK = false
		result.ManualBind = true
		result.Message = manualBindMessageForIssues(opts.issues)
	case staged && len(bindErrs) > 0:
		// The package is in the driver store but the automatic
		// assignment failed. The manual pick-from-list finish
		// is short from here; unrelated PC-driver screens only
		// offer drivers for the PC itself, so never send the
		// user there for a phone driver.
		result.OK = false
		result.ManualBind = true
		result.Message = stagedBindFailureMessageForIssues(opts.issues, bindErrs[0])
		if opts.logPath != "" {
			result.Message += " Details saved to " + opts.logPath
		}
	default:
		result.OK = false
		parts := []string{}
		if !staged {
			parts = append(parts, stageMsg)
		}
		parts = append(parts, bindErrs...)
		parts = append(parts, guidanceMsgs...)
		if len(parts) == 0 {
			parts = append(parts, verificationMessage(verifyStillDriver, result.RebootNeeded))
		}
		result.Message = strings.Join(parts, " ")
		if opts.logPath != "" {
			result.Message += " Details saved to " + opts.logPath
		}
	}
	return finish()
}
