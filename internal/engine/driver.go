package engine

import (
	"strings"

	"flashkit-desktop/internal/driverfix"
)

// Windows USB driver repair lives in internal/driverfix so the
// elevated --driver-fix instance stays lean. These aliases keep
// the UI-facing names in one place.

type DriverIssue = driverfix.DriverIssue

type DriverFixResult = driverfix.DriverFixResult

type DriverScan = driverfix.DriverScan

// DriverFixSupported reports whether this OS has a driver
// repair flow (Windows only).
func DriverFixSupported() bool { return driverfix.DriverFixSupported() }

// ScanDriverIssues lists plugged-in Android interfaces that
// Windows cannot open properly.
func ScanDriverIssues() ([]DriverIssue, error) {
	return driverfix.ScanDriverIssues()
}

// ScanDriverState enumerates present USB nodes split into
// fixable issues, informational vendor modes, and present
// Android interface nodes.
func ScanDriverState() (DriverScan, error) {
	return driverfix.ScanDriverState()
}

// InstallDriverFix runs the one-click Windows driver repair,
// passing the adb/fastboot tool paths so the result can be
// verified against the phone actually answering.
func (e *Engine) InstallDriverFix(issues []DriverIssue) (DriverFixResult, error) {
	return driverfix.Install(issues, e.AdbBinary(), e.FastbootBinary())
}

// DriverIssuesForDevices merges PnP driver issues with the
// offline correlation: when adb lists a device offline and a
// present Android PnP node exists, that exact node is offered
// as a fixable rebind target (bound but not talking), even
// though PnP itself is clean. This is the sideload-offline
// case, where no driver guidance used to appear.
func DriverIssuesForDevices(devices []Device, scan DriverScan) []DriverIssue {
	issues := append([]DriverIssue(nil), scan.Issues...)
	offline := false
	for _, d := range devices {
		if d.State == string(StateOffline) {
			offline = true
			break
		}
	}
	if !offline {
		return issues
	}
	issue, ok := driverfix.OfflineDriverIssue(scan.AndroidNodes)
	if !ok {
		return issues
	}
	for _, existing := range issues {
		if strings.EqualFold(existing.InstanceID, issue.InstanceID) {
			return issues
		}
	}
	return append(issues, issue)
}

// SerialMatches reports whether two reported serials name the
// same phone, including '?'-serials whose question-mark count
// changed between listings. Exported for UI selection
// reconciliation, which must use the same semantics as the
// engine merge.
func SerialMatches(a, b string) bool { return serialMatches(a, b) }

// InstallXiaomiFix runs the optional Xiaomi fastboot fix:
// registry backup + USB compatibility values, then the signed
// Xiaomi USB driver package.
func (e *Engine) InstallXiaomiFix(issues []DriverIssue) (DriverFixResult, error) {
	return driverfix.InstallXiaomi(issues, e.AdbBinary(), e.FastbootBinary())
}

// RestoreXiaomiRegistry restores the registry backup taken by
// the Xiaomi fastboot fix.
func RestoreXiaomiRegistry() (DriverFixResult, error) {
	return driverfix.RestoreXiaomiRegistry()
}

// XiaomiRegistryBackupPath is the newest Xiaomi registry
// backup file, or "" when the fix was never applied.
func XiaomiRegistryBackupPath() string {
	return driverfix.LatestRegistryBackupPath()
}
