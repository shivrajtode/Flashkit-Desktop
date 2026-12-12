//go:build windows

package driverfix

import (
	"fmt"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows side of the driver repair: a SetupAPI scan for
// plugged-in Android interfaces with no driver bound. The
// one-click install lives in driver_fix_windows.go (extract the
// bundled signed package, relaunch FlashKit itself elevated,
// wait for its result). No subprocess text is parsed for
// detection — PnP problem codes come straight from CfgMgr32,
// so Windows display language cannot break it.

const (
	digcfPresent    = 0x00000002
	digcfAllClasses = 0x00000004

	spdrpDeviceDesc    = 0x00000000
	spdrpHardwareID    = 0x00000001
	spdrpCompatibleIDs = 0x00000002
	spdrpService       = 0x00000004
	spdrpFriendlyName  = 0x0000000C

	dnHasProblem = 0x00000400
)

// spDevInfoData mirrors SP_DEVINFO_DATA.
type spDevInfoData struct {
	cbSize    uint32
	classGUID [16]byte
	devInst   uint32
	reserved  uintptr
}

var (
	setupapiDLL = windows.NewLazySystemDLL("setupapi.dll")
	cfgmgr32DLL = windows.NewLazySystemDLL("cfgmgr32.dll")
	shell32DLL  = windows.NewLazySystemDLL("shell32.dll")
	kernel32DLL = windows.NewLazySystemDLL("kernel32.dll")
	user32DLL   = windows.NewLazySystemDLL("user32.dll")

	procSetupDiGetClassDevsW              = setupapiDLL.NewProc("SetupDiGetClassDevsW")
	procSetupDiEnumDeviceInfo             = setupapiDLL.NewProc("SetupDiEnumDeviceInfo")
	procSetupDiGetDeviceRegistryPropertyW = setupapiDLL.NewProc("SetupDiGetDeviceRegistryPropertyW")
	procSetupDiGetDeviceInstanceIdW       = setupapiDLL.NewProc("SetupDiGetDeviceInstanceIdW")
	procSetupDiDestroyDeviceInfoList      = setupapiDLL.NewProc("SetupDiDestroyDeviceInfoList")
	procCMGetDevNodeStatus                = cfgmgr32DLL.NewProc("CM_Get_DevNode_Status")
	procShellExecuteExW                   = shell32DLL.NewProc("ShellExecuteExW")
	procGetNativeSystemInfo               = kernel32DLL.NewProc("GetNativeSystemInfo")
	procGetForegroundWindow               = user32DLL.NewProc("GetForegroundWindow")
)

// DriverFixSupported reports whether this OS has a driver
// repair flow.
func DriverFixSupported() bool { return true }

// readDeviceProp reads one SPDRP_* registry property of a device
// node as text. Multi-string properties come back joined with
// " | ".
func readDeviceProp(hdev uintptr, devInfo *spDevInfoData, prop uint32) string {
	buf := make([]uint16, 2048)
	var req uint32
	r, _, _ := procSetupDiGetDeviceRegistryPropertyW.Call(
		hdev,
		uintptr(unsafe.Pointer(devInfo)),
		uintptr(prop),
		0,
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)*2),
		uintptr(unsafe.Pointer(&req)),
	)
	if r == 0 {
		return ""
	}
	n := int(req/2) - 1 // drop the final NUL
	if n < 0 {
		n = 0
	}
	if n > len(buf) {
		n = len(buf)
	}
	var parts []string
	start := 0
	for i := 0; i < n; i++ {
		if buf[i] == 0 {
			if i > start {
				parts = append(parts, windows.UTF16ToString(buf[start:i]))
			}
			start = i + 1
		}
	}
	if start < n {
		parts = append(parts, windows.UTF16ToString(buf[start:n]))
	}
	return strings.Join(parts, " | ")
}

func deviceInstanceID(hdev uintptr, devInfo *spDevInfoData) string {
	buf := make([]uint16, 512)
	var req uint32
	r, _, _ := procSetupDiGetDeviceInstanceIdW.Call(
		hdev,
		uintptr(unsafe.Pointer(devInfo)),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
		uintptr(unsafe.Pointer(&req)),
	)
	if r == 0 {
		return ""
	}
	return windows.UTF16ToString(buf)
}

// pnpNode is one present USB device node as enumerated.
type pnpNode struct {
	instanceID string
	desc       string
	hwid       string
	compat     string
	service    string
	problem    int
}

// ScanDriverIssues lists plugged-in Android USB interfaces
// that Windows cannot open properly. It is cheap (one PnP
// enumeration, no subprocess) and safe to run on every device
// poll.
func ScanDriverIssues() ([]DriverIssue, error) {
	scan, err := ScanDriverState()
	return scan.Issues, err
}

// ScanDriverState enumerates present USB nodes once and splits
// them into fixable driver issues, informational vendor modes
// (never assigned WinUSB), and every present Android interface
// node. Bound-but-broken nodes count as issues: a broken
// problem code, or an FF/42 interface bound to a service that
// is not WinUSB. Healthy WinUSB nodes are listed as Android
// nodes only, so an adb-offline phone can be correlated with
// its exact present node. A composite parent is never an
// issue to bind; a parent with a problem is reported as
// informational guidance instead.
func ScanDriverState() (DriverScan, error) {
	var scan DriverScan
	enumerator, err := windows.UTF16PtrFromString("USB")
	if err != nil {
		return scan, err
	}
	hdev, _, callErr := procSetupDiGetClassDevsW.Call(
		0,
		uintptr(unsafe.Pointer(enumerator)),
		0,
		uintptr(digcfPresent|digcfAllClasses),
	)
	if hdev == 0 || hdev == ^uintptr(0) {
		return scan, fmt.Errorf("USB device scan failed: %v", callErr)
	}
	defer procSetupDiDestroyDeviceInfoList.Call(hdev)

	var nodes []pnpNode
	var allIDs []string
	for idx := uint32(0); ; idx++ {
		devInfo := spDevInfoData{cbSize: uint32(unsafe.Sizeof(spDevInfoData{}))}
		r, _, _ := procSetupDiEnumDeviceInfo.Call(
			hdev, uintptr(idx), uintptr(unsafe.Pointer(&devInfo)))
		if r == 0 {
			break
		}
		desc := readDeviceProp(hdev, &devInfo, spdrpFriendlyName)
		if desc == "" {
			desc = readDeviceProp(hdev, &devInfo, spdrpDeviceDesc)
		}
		var status, prob uint32
		cmRC, _, _ := procCMGetDevNodeStatus.Call(
			uintptr(unsafe.Pointer(&status)),
			uintptr(unsafe.Pointer(&prob)),
			uintptr(devInfo.devInst),
			0,
		)
		problemCode := 0
		if cmRC == 0 && status&dnHasProblem != 0 {
			problemCode = int(prob)
		}
		node := pnpNode{
			instanceID: deviceInstanceID(hdev, &devInfo),
			desc:       desc,
			hwid:       readDeviceProp(hdev, &devInfo, spdrpHardwareID),
			compat:     readDeviceProp(hdev, &devInfo, spdrpCompatibleIDs),
			service:    readDeviceProp(hdev, &devInfo, spdrpService),
			problem:    problemCode,
		}
		nodes = append(nodes, node)
		allIDs = append(allIDs, node.instanceID)
	}

	primaryID := func(node pnpNode) string {
		primary := node.hwid
		if i := strings.Index(primary, " | "); i >= 0 {
			primary = primary[:i]
		}
		if primary == "" {
			primary = node.compat
			if i := strings.Index(primary, " | "); i >= 0 {
				primary = primary[:i]
			}
		}
		return primary
	}

	for _, node := range nodes {
		kind, ok := classifyAndroidUSB(node.desc, node.hwid, node.compat)
		composite := isCompositeParentNode(node.instanceID, node.hwid, node.compat, allIDs)
		name := node.desc
		if name == "" {
			switch kind {
			case "fastboot":
				name = "Android Bootloader Interface"
			case "adb", "android":
				name = "Android Device"
			default:
				name = "USB Device"
			}
		}
		issue := DriverIssue{
			InstanceID:       node.instanceID,
			HardwareID:       primaryID(node),
			Name:             name,
			Kind:             kind,
			ProblemCode:      node.problem,
			Service:          node.service,
			CompatibleIDs:    node.compat,
			InterfaceClass:   interfaceClassOf(node.compat),
			ParentInstanceID: parentInstanceID(node.instanceID),
			CompositeParent:  composite,
		}
		if ok && isWrongClassKind(kind) {
			// Vendor modes are informational even when the
			// node is a composite parent.
			issue.Informational = true
			issue.Guidance = wrongClassMessage(kind)
			scan.Modes = append(scan.Modes, issue)
			continue
		}
		if composite {
			// Never bind WinUSB to the parent. A parent with
			// a problem blocks its children, so surface the
			// guidance when it is relevant: the parent or
			// one of its children looks like an Android
			// interface.
			if node.problem != 0 && (ok || hasAndroidChild(node, nodes)) {
				issue.Informational = true
				if issue.Kind == "" {
					issue.Kind = "composite-parent"
				}
				issue.Guidance = compositeParentGuidance
				scan.Modes = append(scan.Modes, issue)
			}
			continue
		}
		if !ok {
			continue
		}
		scan.AndroidNodes = append(scan.AndroidNodes, issue)
		if isDriverIssue(kind, node.problem, node.service, node.compat) {
			scan.Issues = append(scan.Issues, issue)
		}
	}
	return scan, nil
}

// hasAndroidChild reports whether any present MI_xx child of
// the parent node classifies as an Android interface or mode.
func hasAndroidChild(parent pnpNode, nodes []pnpNode) bool {
	for _, node := range nodes {
		if !instanceIDMatches(parentInstanceID(node.instanceID), parent.instanceID) {
			continue
		}
		if _, ok := classifyAndroidUSB(node.desc, node.hwid, node.compat); ok {
			return true
		}
	}
	return false
}
