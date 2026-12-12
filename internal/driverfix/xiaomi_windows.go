//go:build windows

package driverfix

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Windows side of the Xiaomi fastboot fix. Registry work uses
// the registry APIs directly (no reg.exe, no terminal): read
// the current usbflags values, write the timestamped .reg
// backup, then set the three fix values. Restore reverses it
// from that backup. Both run inside the same elevated
// self-relaunch as the driver install, so the user sees one
// administrator prompt and never opens regedit.

// registryBackupDir is where Xiaomi registry backups live:
// %LOCALAPPDATA%\FlashKit\registry-backup.
func registryBackupDir() (string, error) {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		var err error
		base, err = os.UserCacheDir()
		if err != nil {
			base = os.TempDir()
		}
	}
	dir := filepath.Join(base, "FlashKit", "registry-backup")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

// LatestRegistryBackupPath returns the newest Xiaomi registry
// backup file, or "" when the fix was never applied.
func LatestRegistryBackupPath() string {
	dir, err := registryBackupDir()
	if err != nil {
		return ""
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	if latest := latestRegistryBackup(names); latest != "" {
		return filepath.Join(dir, latest)
	}
	return ""
}

// InstallXiaomi runs the optional Xiaomi fastboot fix:
// registry backup + USB compatibility values, then staging
// the bundled signed Xiaomi USB driver package (its INF lists
// the Xiaomi fastboot/adb hardware IDs, so Windows binds it
// directly) and assigning it to any plugged-in interface that
// still has no driver.
func InstallXiaomi(issues []DriverIssue, adbPath, fastbootPath string) (DriverFixResult, error) {
	backupDir, err := registryBackupDir()
	if err != nil {
		return DriverFixResult{PnputilCode: -1},
			fmt.Errorf("cannot prepare registry backup folder: %w", err)
	}
	return installFromPackage(installPackage{
		zip:       bundledXiaomiDriverZip,
		zipName:   "xiaomi_usb_driver.zip",
		infRel:    filepath.Join("xiaomi_driver", "android_winusb.inf"),
		action:    "xiaomi-fix",
		backupDir: backupDir,
		label:     "Xiaomi fastboot fix",
	}, issues, adbPath, fastbootPath)
}

// RestoreXiaomiRegistry restores the newest registry backup,
// returning the usbflags key to its pre-fix state. The Xiaomi
// driver package stays installed (removable in Device
// Manager); only the registry values are reverted.
func RestoreXiaomiRegistry() (DriverFixResult, error) {
	backupPath := LatestRegistryBackupPath()
	if backupPath == "" {
		return DriverFixResult{PnputilCode: -1},
			fmt.Errorf("no registry backup found — the Xiaomi fastboot fix has not been applied from this PC account")
	}
	return installFromPackage(installPackage{
		action:     "xiaomi-restore",
		backupPath: backupPath,
		label:      "Xiaomi registry restore",
	}, nil, "", "")
}

// runElevatedAction is the elevated work dispatch shared by
// the in-process (already admin) and relaunched-instance
// paths.
func runElevatedAction(opts driverFixOptions, log *fixLog) DriverFixResult {
	switch opts.action {
	case "xiaomi-fix":
		return runXiaomiFix(opts, log)
	case "xiaomi-restore":
		return runXiaomiRestore(opts, log)
	default:
		return runDriverBind(opts, log)
	}
}

// runXiaomiFix applies the registry fix (backup first), then
// the driver install, and merges both outcomes into one
// honest message. A registry failure does not stop the driver
// install, and vice versa.
func runXiaomiFix(opts driverFixOptions, log *fixLog) DriverFixResult {
	backupPath, already, regErr := applyXiaomiRegistryFix(opts.backupDir, log)
	if regErr != nil {
		log.printf("xiaomi registry fix failed: %v", regErr)
	} else if already {
		log.printf("xiaomi registry fix already applied; backup kept at %s", backupPath)
	} else {
		log.printf("xiaomi registry fix applied; backup at %s", backupPath)
	}

	result := runDriverBind(opts, log)

	var regMsg string
	switch {
	case regErr != nil:
		regMsg = fmt.Sprintf("The registry part of the Xiaomi fix could not be applied (%v).", regErr)
	case already:
		regMsg = "Xiaomi USB compatibility fix was already applied."
	default:
		regMsg = fmt.Sprintf("Xiaomi USB compatibility fix applied. Registry backup saved to %s — use Restore registry backup in Settings to undo.", backupPath)
	}
	if result.Message != "" {
		result.Message = regMsg + " " + result.Message
	} else {
		result.Message = regMsg
	}
	if regErr != nil {
		result.OK = false
	}
	if result.OK {
		result.Message += " Unplug and replug the phone in fastboot mode; if it still does not appear, restart the PC and try again."
	}
	log.printf("xiaomi fix finished: ok=%v message=%q", result.OK, result.Message)
	return result
}

// runXiaomiRestore restores the registry backup and reports.
func runXiaomiRestore(opts driverFixOptions, log *fixLog) DriverFixResult {
	result := DriverFixResult{PnputilCode: -1}
	if err := restoreXiaomiRegistry(opts.backupPath, log); err != nil {
		log.printf("xiaomi registry restore failed: %v", err)
		result.Message = fmt.Sprintf("Could not restore the registry backup (%v). The backup file is %s.", err, opts.backupPath)
		return result
	}
	log.printf("xiaomi registry restored from %s", opts.backupPath)
	result.OK = true
	result.Message = fmt.Sprintf("Registry restored from %s. The Xiaomi USB driver stays installed; remove it in Device Manager if you no longer want it. Restart the PC if a phone stops appearing.", opts.backupPath)
	return result
}

// usbflagsAccess is the registry access mask for the usbflags
// key. The 64-bit view is requested explicitly on 64-bit
// Windows so the universal (32-bit) exe writes the same key
// the USB stack reads.
func usbflagsAccess(write bool) uint32 {
	access := uint32(registry.QUERY_VALUE)
	if write {
		access |= registry.SET_VALUE
	}
	if nativeArch() == 9 || nativeArch() == 12 {
		access |= registry.WOW64_64KEY
	}
	return access
}

// readXiaomiUsbflags reads the three fix values as they are
// now. keyExists=false means the key is absent entirely.
func readXiaomiUsbflags() (keyExists bool, values []regValue, err error) {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE,
		xiaomiUsbflagsKey, usbflagsAccess(false))
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return false, nil, nil
		}
		return false, nil, err
	}
	defer key.Close()
	for _, fix := range xiaomiFixValues() {
		v, found, err := readRawRegValue(key, fix.Name)
		if err != nil {
			return true, nil, err
		}
		if found {
			values = append(values, v)
		}
	}
	return true, values, nil
}

// readRawRegValue reads one value with its real type and raw
// bytes, whatever type it currently has.
func readRawRegValue(key registry.Key, name string) (regValue, bool, error) {
	namePtr, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return regValue{}, false, err
	}
	var typ, size uint32
	err = windows.RegQueryValueEx(windows.Handle(key), namePtr,
		nil, &typ, nil, &size)
	if err != nil {
		if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
			return regValue{}, false, nil
		}
		return regValue{}, false, err
	}
	buf := make([]byte, size)
	if size > 0 {
		err = windows.RegQueryValueEx(windows.Handle(key), namePtr,
			nil, &typ, &buf[0], &size)
		if err != nil {
			return regValue{}, false, err
		}
		buf = buf[:size]
	}
	return regValue{Name: name, Type: typ, Data: buf}, true, nil
}

// writeRawRegValue writes one value with its recorded type.
func writeRawRegValue(key registry.Key, v regValue) error {
	switch v.Type {
	case registry.SZ:
		return key.SetStringValue(v.Name, utf16ZToString(v.Data))
	case registry.EXPAND_SZ:
		return key.SetExpandStringValue(v.Name, utf16ZToString(v.Data))
	case registry.DWORD:
		var n uint32
		for i := 0; i < 4 && i < len(v.Data); i++ {
			n |= uint32(v.Data[i]) << (8 * i)
		}
		return key.SetDWordValue(v.Name, n)
	case registry.QWORD:
		var n uint64
		for i := 0; i < 8 && i < len(v.Data); i++ {
			n |= uint64(v.Data[i]) << (8 * i)
		}
		return key.SetQWordValue(v.Name, n)
	default:
		// REG_BINARY and anything else: raw bytes. The fix
		// values themselves are REG_BINARY.
		return key.SetBinaryValue(v.Name, v.Data)
	}
}

// applyXiaomiRegistryFix backs up the current usbflags state
// to a timestamped .reg file, then writes the three fix
// values. When the fix is already applied exactly, no new
// backup is taken (it would record the fixed state and lose
// the original), and the existing backup path is returned.
func applyXiaomiRegistryFix(backupDir string, log *fixLog) (backupPath string, already bool, err error) {
	if backupDir == "" {
		backupDir, err = registryBackupDir()
		if err != nil {
			return "", false, err
		}
	}
	keyExists, existing, err := readXiaomiUsbflags()
	if err != nil {
		return "", false, fmt.Errorf("cannot read %s: %w", xiaomiUsbflagsDisplay, err)
	}
	log.printf("xiaomi registry: key exists=%v, %d of 3 values present",
		keyExists, len(existing))
	if keyExists && xiaomiFixApplied(existing) {
		return LatestRegistryBackupPath(), true, nil
	}

	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		return "", false, err
	}
	backupPath = filepath.Join(backupDir, registryBackupName(time.Now()))
	backup := formatRegBackup(keyExists, existing)
	if err := os.WriteFile(backupPath, []byte(backup), 0o644); err != nil {
		return "", false, fmt.Errorf("cannot write registry backup: %w", err)
	}
	log.printf("xiaomi registry backup written: %s", backupPath)

	key, _, err := registry.CreateKey(registry.LOCAL_MACHINE,
		xiaomiUsbflagsKey, usbflagsAccess(true))
	if err != nil {
		return backupPath, false,
			fmt.Errorf("cannot open %s for writing (administrator permission needed): %w",
				xiaomiUsbflagsDisplay, err)
	}
	defer key.Close()
	for _, fix := range xiaomiFixValues() {
		if err := key.SetBinaryValue(fix.Name, fix.Data); err != nil {
			return backupPath, false,
				fmt.Errorf("cannot write %s value %s: %w",
					xiaomiUsbflagsDisplay, fix.Name, err)
		}
		log.printf("xiaomi registry: set %s = %s", fix.Name, hexBytes(fix.Data))
	}
	return backupPath, false, nil
}

// restoreXiaomiRegistry returns the usbflags key to the state
// recorded in the backup file: values that existed are
// written back with their original type and bytes, values
// that were absent are deleted.
func restoreXiaomiRegistry(backupPath string, log *fixLog) error {
	data, err := os.ReadFile(backupPath)
	if err != nil {
		return err
	}
	backup, err := parseRegBackup(string(data))
	if err != nil {
		return err
	}
	plan := planRestore(backup)
	log.printf("xiaomi registry restore: key existed=%v, write %d, delete %v",
		backup.KeyExisted, len(plan.Write), plan.Delete)

	key, err := registry.OpenKey(registry.LOCAL_MACHINE,
		xiaomiUsbflagsKey, usbflagsAccess(true))
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) && len(plan.Write) == 0 {
			return nil // nothing to delete; already restored
		}
		if errors.Is(err, registry.ErrNotExist) {
			key, _, err = registry.CreateKey(registry.LOCAL_MACHINE,
				xiaomiUsbflagsKey, usbflagsAccess(true))
		}
		if err != nil {
			return fmt.Errorf("cannot open %s for writing (administrator permission needed): %w",
				xiaomiUsbflagsDisplay, err)
		}
	}
	defer key.Close()
	for _, v := range plan.Write {
		if err := writeRawRegValue(key, v); err != nil {
			return fmt.Errorf("cannot restore value %s: %w", v.Name, err)
		}
		log.printf("xiaomi registry restore: wrote %s (type %d)", v.Name, v.Type)
	}
	for _, name := range plan.Delete {
		if err := key.DeleteValue(name); err != nil &&
			!errors.Is(err, registry.ErrNotExist) {
			return fmt.Errorf("cannot delete value %s: %w", name, err)
		}
		log.printf("xiaomi registry restore: deleted %s", name)
	}
	if !backup.KeyExisted {
		// The key itself was created by the fix. Remove it if
		// it is now empty; leave it if anything else uses it.
		if names, err := key.ReadValueNames(-1); err == nil && len(names) == 0 {
			key.Close()
			if err := deleteUsbflagsKey(); err != nil {
				log.printf("xiaomi registry restore: empty key left in place: %v", err)
			} else {
				log.printf("xiaomi registry restore: removed empty key")
			}
		}
	}
	return nil
}

func deleteUsbflagsKey() error {
	// registry.DeleteKey has no WOW64 view flag; the SYSTEM
	// hive is shared between views, so the plain call targets
	// the same key.
	err := registry.DeleteKey(registry.LOCAL_MACHINE, xiaomiUsbflagsKey)
	if err != nil && strings.Contains(err.Error(), "not exist") {
		return nil
	}
	return err
}
