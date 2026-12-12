//go:build !windows

package driverfix

import "fmt"

// Driver repair is a Windows-only concern: Linux binds Android
// interfaces through the kernel/udev and macOS needs no driver.
// These stubs keep the UI code platform-neutral.

// DriverFixSupported reports whether this OS has a driver
// repair flow.
func DriverFixSupported() bool { return false }

// ScanDriverIssues always reports no issues off Windows.
func ScanDriverIssues() ([]DriverIssue, error) { return nil, nil }

// ScanDriverState always reports an empty scan off Windows.
func ScanDriverState() (DriverScan, error) { return DriverScan{}, nil }

// Install is unavailable off Windows.
func Install(issues []DriverIssue, adbPath, fastbootPath string) (DriverFixResult, error) {
	return DriverFixResult{PnputilCode: -1},
		fmt.Errorf("driver repair is only needed on Windows")
}

// MaybeRunDriverFix never handles a launch off Windows; the
// hidden --driver-fix flag is only passed on Windows.
func MaybeRunDriverFix(args []string) (bool, int) { return false, 0 }

// InstallXiaomi is unavailable off Windows.
func InstallXiaomi(issues []DriverIssue, adbPath, fastbootPath string) (DriverFixResult, error) {
	return DriverFixResult{PnputilCode: -1},
		fmt.Errorf("the Xiaomi fastboot fix is only needed on Windows")
}

// RestoreXiaomiRegistry is unavailable off Windows.
func RestoreXiaomiRegistry() (DriverFixResult, error) {
	return DriverFixResult{PnputilCode: -1},
		fmt.Errorf("the Xiaomi fastboot fix is only needed on Windows")
}

// LatestRegistryBackupPath always reports no backup off Windows.
func LatestRegistryBackupPath() string { return "" }
