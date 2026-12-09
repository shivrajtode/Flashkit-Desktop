package engine

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// DeviceState is the connection state of one attached device, as
// reported by `adb devices` / `fastboot devices`.
type DeviceState string

const (
	// StateNone means no device was found in this mode.
	StateNone DeviceState = "none"
	// StateDevice is a booted Android device with working adb.
	StateDevice DeviceState = "device"
	// StateOffline is a device adb sees but cannot talk to yet.
	StateOffline DeviceState = "offline"
	// StateUnauthorized is a device waiting for the RSA-auth dialog
	// to be accepted on the target.
	StateUnauthorized DeviceState = "unauthorized"
	// StateRecovery is a device in recovery with adb.
	StateRecovery DeviceState = "recovery"
	// StateSideload is a device in sideload mode.
	StateSideload DeviceState = "sideload"
	// StateBootloader is a device in the bootloader (fastboot mode).
	StateBootloader DeviceState = "bootloader"
	// StateFastbootd is a device in userspace fastboot (fastbootd).
	StateFastbootd DeviceState = "fastbootd"
)

// Device is one attached target, merged across adb and fastboot.
type Device struct {
	Serial   string
	Model    string
	Product  string
	State    string // one of the State* values, as a string
	Fastboot bool   // true when the device also answers fastboot
}

// Devices lists attached targets by running `adb devices -l` (serial,
// state, model:/product:) and `fastboot devices`, then merging the
// two lists by serial. It returns a clear error when adb is missing;
// a missing fastboot binary only means fastboot-mode devices are not
// listed (adb devices are still returned).
func (e *Engine) Devices() ([]Device, error) {
	adb := e.AdbBinary()
	if adb == "" {
		return nil, fmt.Errorf("adb not found: install Android platform-tools or set the tools directory in settings")
	}
	out, err := runOutput(adb, []string{"devices", "-l"}, 15*time.Second)
	if err != nil {
		return nil, fmt.Errorf("adb devices failed: %w", err)
	}
	bySerial := map[string]*Device{}
	var order []string
	for _, d := range parseAdbDevices(out) {
		dd := d
		if _, ok := bySerial[dd.Serial]; !ok {
			order = append(order, dd.Serial)
		}
		bySerial[dd.Serial] = &dd
	}

	// Merge fastboot-mode devices.
	if fb := e.FastbootBinary(); fb != "" {
		if fbOut, err := runOutput(fb, []string{"devices"}, 15*time.Second); err == nil {
			for _, line := range strings.Split(fbOut, "\n") {
				fields := strings.Fields(strings.TrimSpace(line))
				if len(fields) < 2 || fields[1] != "fastboot" {
					continue
				}
				serial := fields[0]
				if d, ok := bySerial[serial]; ok {
					d.Fastboot = true
					if d.State == string(StateNone) || d.State == "" {
						d.State = string(StateBootloader)
					}
				} else {
					bySerial[serial] = &Device{Serial: serial, State: string(StateBootloader), Fastboot: true}
					order = append(order, serial)
				}
			}
		}
	}

	devices := make([]Device, 0, len(order))
	for _, serial := range order {
		devices = append(devices, *bySerial[serial])
	}
	return devices, nil
}

// parseAdbDevices parses `adb devices -l` output into devices in
// order. It skips everything that is not a device line:
//
//   - the "List of devices attached" header and blank lines;
//   - adb daemon chatter, which runOutput captures together with the
//     list when the daemon was not already running
//     ("* daemon not running; starting now at tcp:5037",
//     "* daemon started successfully") — without this filter the "*"
//     lines parse as a phantom device with serial "*";
//   - lines whose state token is not a known adb state.
//
// A real device line always carries a known state token in field 2.
func parseAdbDevices(out string) []Device {
	var devices []Device
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "List of devices") {
			continue
		}
		if strings.HasPrefix(line, "*") {
			continue // adb daemon chatter, not a device
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		serial, rawState := fields[0], fields[1]
		if !isKnownAdbState(rawState) {
			continue
		}
		d := Device{Serial: serial, State: mapAdbState(rawState)}
		for _, f := range fields[2:] {
			k, v, ok := strings.Cut(f, ":")
			if !ok {
				continue
			}
			switch k {
			case "model":
				d.Model = v
			case "product":
				d.Product = v
			}
		}
		devices = append(devices, d)
	}
	return devices
}

// isKnownAdbState reports whether raw is a state token `adb devices`
// can report for a real device.
func isKnownAdbState(raw string) bool {
	switch strings.ToLower(raw) {
	case "device", "offline", "unauthorized", "recovery", "sideload",
		"bootloader", "fastboot", "fastbootd":
		return true
	}
	return false
}

// mapAdbState normalises an `adb devices` state token to a State*
// value; unknown tokens pass through unchanged.
func mapAdbState(raw string) string {
	switch strings.ToLower(raw) {
	case "device":
		return string(StateDevice)
	case "offline":
		return string(StateOffline)
	case "unauthorized":
		return string(StateUnauthorized)
	case "recovery":
		return string(StateRecovery)
	case "sideload":
		return string(StateSideload)
	case "bootloader", "fastboot":
		return string(StateBootloader)
	case "fastbootd":
		return string(StateFastbootd)
	default:
		return raw
	}
}

// GetState returns the adb state of one device:
// "device", "recovery", "sideload", "bootloader", "offline",
// "unauthorized", or "unknown" when the device cannot be reached at
// all. It never blocks long and never panics.
//
// `adb devices` is the authority here, not `adb get-state`: the
// devices list reports the transport state ("sideload" for a device
// in sideload mode), while get-state has been seen to lag behind —
// on a real PC (2026-12-09) a phone already in OrangeFox sideload
// still answered "recovery" to get-state, so the sideload flow
// refused it. get-state stays only as a fallback for a serial the
// devices list does not show.
func (e *Engine) GetState(serial string) string {
	if serial == "" {
		return "unknown"
	}
	if adb := e.AdbBinary(); adb != "" {
		if out, err := runOutput(adb, []string{"devices"}, 10*time.Second); err == nil {
			for _, d := range parseAdbDevices(out) {
				if d.Serial == serial {
					return d.State
				}
			}
		}
		if out, err := runOutput(adb, []string{"-s", serial, "get-state"}, 10*time.Second); err == nil {
			switch strings.ToLower(strings.TrimSpace(out)) {
			case "device", "recovery", "sideload", "bootloader", "offline", "unauthorized":
				return strings.ToLower(strings.TrimSpace(out))
			}
		}
	}
	// Fallback: a device answering fastboot is in the bootloader.
	if e.isFastbootDevice(serial) {
		return "bootloader"
	}
	return "unknown"
}

// isFastbootDevice reports whether serial appears in `fastboot devices`.
func (e *Engine) isFastbootDevice(serial string) bool {
	fb := e.FastbootBinary()
	if fb == "" || serial == "" {
		return false
	}
	out, err := runOutput(fb, []string{"devices"}, 10*time.Second)
	if err != nil {
		return false
	}
	for _, line := range strings.Split(out, "\n") {
		if fields := strings.Fields(strings.TrimSpace(line)); len(fields) >= 1 && fields[0] == serial {
			return true
		}
	}
	return false
}

// isFastbootd reports whether a fastboot-mode device is in userspace
// fastboot (fastbootd): `fastboot getvar is-userspace` answers "yes".
func (e *Engine) isFastbootd(serial string) bool {
	fb := e.FastbootBinary()
	if fb == "" || serial == "" {
		return false
	}
	out, err := runOutput(fb, []string{"-s", serial, "getvar", "is-userspace"}, 10*time.Second)
	if err != nil {
		return false
	}
	return strings.Contains(strings.ToLower(out), "is-userspace: yes")
}

// waitForAdbState polls GetState until it reports want, or timeout
// elapses, or ctx is cancelled. Poll interval is 2s. The context
// matters: a job Cancel during a long wait (sideload waits up to
// 120s) must return promptly instead of running the wait out.
func (e *Engine) waitForAdbState(ctx context.Context, serial, want string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if e.GetState(serial) == want {
			return true
		}
		if !sleepOrDone(ctx, 2*time.Second) {
			return false
		}
	}
	return e.GetState(serial) == want
}

// waitForFastbootd polls until the device answers fastbootd, or
// timeout elapses, or ctx is cancelled.
func (e *Engine) waitForFastbootd(ctx context.Context, serial string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if e.isFastbootd(serial) {
			return true
		}
		if !sleepOrDone(ctx, 2*time.Second) {
			return false
		}
	}
	return e.isFastbootd(serial)
}

// sleepOrDone waits for d or until ctx is done. It reports false
// when the context was cancelled.
func sleepOrDone(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
