package engine

import (
	"context"
	"fmt"
	"strings"
	"sync"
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
	// StateNoPermissions is a device the host OS will not let adb
	// open (on Linux: missing udev rules / plugdev group). adb
	// reports it as "no permissions" with a "????????????" serial.
	StateNoPermissions DeviceState = "no-permissions"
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
	Slot     string // current slot ("a"/"b") in fastboot mode, when known
	State    string // one of the State* values, as a string
	Fastboot bool   // true when the device also answers fastboot
}

// Detection timeouts. The device list re-reads itself every few
// seconds, so one hung tool must not stall it: a wedged adb server
// or a fastboot binary waiting on a device the OS will not open
// would otherwise freeze the list (and the selection) for the sum
// of both timeouts. Each probe is short and the two run in
// parallel, so a poll settles in a few seconds worst case.
const (
	adbListTimeout      = 6 * time.Second
	fastbootListTimeout = 4 * time.Second
	getStateTimeout     = 4 * time.Second
	getvarTimeout       = 5 * time.Second
)

// Devices lists attached targets by running `adb devices -l` (serial,
// state, model:/product:) and `fastboot devices` in parallel, then
// merging the two lists by serial.
//
// A phone in fastboot mode is invisible to adb, so an adb failure
// must not hide it: when adb is missing or its list fails but
// fastboot sees a device, that device is still returned. The adb
// error is only reported when nothing at all was found. A missing
// fastboot binary likewise only means fastboot-mode devices are
// not listed.
// MissingToolError reports a missing adb/fastboot binary. It is
// a distinct type so the UI can tell "the list is empty because
// a tool is missing" (clear the list, show the fix) apart from
// a transient listing failure (keep the last list).
type MissingToolError struct{ Tool string }

func (e *MissingToolError) Error() string {
	// Name the one-tap fix: "install platform-tools" alone
	// left users hunting the web when Settings can download
	// Google's official package directly.
	return e.Tool + " not found: download platform-tools in Settings (Download platform-tools), or set the tools directory there"
}

func missingToolError(tool string) error {
	return &MissingToolError{Tool: tool}
}

func (e *Engine) Devices() ([]Device, error) {
	adb := e.AdbBinary()
	fb := e.FastbootBinary()
	probe := detectProbe{at: time.Now(), adbPath: adb, fastbootPath: fb, adbExit: -1, fbExit: -1}
	if adb == "" && fb == "" {
		e.storeDetectProbe(probe)
		return nil, missingToolError("adb and fastboot")
	}

	var adbOut, fbOut string
	var adbErr error
	var wg sync.WaitGroup
	if adb != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var stdout, stderr string
			stdout, stderr, probe.adbExit, adbErr = runOutputSplit(adb, []string{"devices", "-l"}, adbListTimeout)
			probe.adbStdout, probe.adbStderr = stdout, stderr
			if adbErr != nil {
				probe.adbErr = adbErr.Error()
			}
			adbOut = stdout + stderr
		}()
	}
	if fb != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// A fastboot failure only means "no fastboot list";
			// adb devices are still returned below.
			var stdout, stderr string
			var fbErr error
			stdout, stderr, probe.fbExit, fbErr = runOutputSplit(fb, []string{"devices"}, fastbootListTimeout)
			probe.fbStdout, probe.fbStderr = stdout, stderr
			if fbErr != nil {
				probe.fbErr = fbErr.Error()
			}
			fbOut = stdout + stderr
		}()
	}
	wg.Wait()

	bySerial := map[string]*Device{}
	var order []string
	add := func(d Device) {
		if _, ok := bySerial[d.Serial]; !ok {
			order = append(order, d.Serial)
		}
		dd := d
		bySerial[d.Serial] = &dd
	}
	if adbErr == nil {
		for _, d := range parseAdbDevices(adbOut) {
			add(d)
		}
	}

	// Merge fastboot-mode devices. A device answering fastboot is
	// in the bootloader right now, so a stale adb entry for the
	// same serial (offline / unauthorized / no-permissions, left
	// over from before the reboot) must not keep reporting the old
	// state. A live adb state (device / recovery / sideload) is
	// kept as-is.
	fbSerials := parseFastbootDevices(fbOut)
	for _, serial := range fbSerials {
		d, ok := bySerial[serial]
		if !ok && isWildcardSerial(serial) {
			// The same '?'-serial phone may sit in the adb
			// list under a different question-mark count;
			// merge into that entry instead of listing the
			// phone twice.
			for _, existing := range order {
				if serialMatches(existing, serial) {
					d, ok = bySerial[existing], true
					break
				}
			}
		}
		if ok {
			d.Fastboot = true
			switch d.State {
			case string(StateDevice), string(StateRecovery), string(StateSideload):
				// Live adb transport: leave the state alone.
			default:
				d.State = string(StateBootloader)
			}
		} else {
			add(Device{Serial: serial, State: string(StateBootloader), Fastboot: true})
		}
	}

	probe.deviceCount = len(order)
	e.storeDetectProbe(probe)

	if len(order) == 0 {
		// An empty list must say WHY when a tool is missing: a
		// phone in fastboot with no fastboot binary on the PC
		// otherwise looks exactly like "nothing plugged in",
		// and the user checks cables forever. The missing
		// tool is named with its fix instead.
		if adb == "" {
			return nil, missingToolError("adb")
		}
		if fb == "" {
			return nil, missingToolError("fastboot")
		}
		if adbErr != nil {
			return nil, fmt.Errorf("adb devices failed: %w", adbErr)
		}
		return nil, nil
	}

	devices := make([]Device, 0, len(order))
	for _, serial := range order {
		devices = append(devices, *bySerial[serial])
	}

	// Tell the bootloader apart from fastbootd: `fastboot devices`
	// looks identical for both, only `getvar is-userspace` differs
	// ("yes" in fastbootd). The same probe fills in product and
	// current slot for the panel. It runs only for devices already
	// known to answer fastboot, so an idle poll with no fastboot
	// device pays nothing for it.
	for i := range devices {
		if devices[i].Fastboot && devices[i].State == string(StateBootloader) {
			e.probeFastbootVars(&devices[i], len(fbSerials))
		}
	}
	// Remember this listing for flow preflights (see
	// lastKnownDevice). Only non-empty listings are stored:
	// a transient empty poll must not erase the knowledge
	// that a fastboot phone was just there — the entry
	// expires on age instead.
	e.devicesMu.Lock()
	e.lastDevices = append([]Device(nil), devices...)
	e.lastDevicesAt = time.Now()
	e.devicesMu.Unlock()
	return devices, nil
}

// lastKnownMaxAge bounds how long a Devices() listing may
// stand in for a fresh probe. The UI polls every few
// seconds, so a listing this young is current; older than
// this, the phone may genuinely be gone and preflights must
// say so instead of aiming commands at it.
const lastKnownMaxAge = 20 * time.Second

// lastKnownDevice returns the device as the most recent
// Devices() listing saw it, when that listing is still
// fresh. Serial matching is wildcard-aware (see
// serialMatches).
func (e *Engine) lastKnownDevice(serial string) (Device, bool) {
	e.devicesMu.Lock()
	defer e.devicesMu.Unlock()
	if time.Since(e.lastDevicesAt) > lastKnownMaxAge {
		return Device{}, false
	}
	for _, d := range e.lastDevices {
		if serialMatches(d.Serial, serial) {
			return d, true
		}
	}
	return Device{}, false
}

// serialMatches reports whether two reported serials name
// the same phone. Exact equality, plus: two '?'-serials
// match each other even when the question-mark count
// differs between listings (the count is not a real
// identifier — see fastboot_serial.go).
func serialMatches(a, b string) bool {
	if a == b {
		return true
	}
	return isWildcardSerial(a) && isWildcardSerial(b)
}

// parseFastbootDevices parses `fastboot devices` output into the
// serials that are in fastboot mode, in order, without duplicates.
// A real line is "<serial>\tfastboot"; anything else (banners,
// "< waiting for any device >", blank lines) is not a device.
func parseFastbootDevices(out string) []string {
	var serials []string
	seen := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 2 || !strings.Contains(strings.ToLower(fields[1]), "fastboot") {
			continue
		}
		if !seen[fields[0]] {
			seen[fields[0]] = true
			serials = append(serials, fields[0])
		}
	}
	return serials
}

// probeFastbootVars asks a fastboot-mode device for its variables
// (`fastboot getvar all`) and records what the panel needs:
// fastbootd vs bootloader (is-userspace), product and current
// slot. Any failure leaves the device as a plain bootloader entry.
// fastbootDeviceCount is how many fastboot devices the listing
// just saw: a '?'-serial device is probed without -s only when
// it is the only one (see fastboot_serial.go), otherwise the
// probe is skipped rather than asking the wrong phone.
func (e *Engine) probeFastbootVars(d *Device, fastbootDeviceCount int) {
	fb := e.FastbootBinary()
	if fb == "" {
		return
	}
	prefix, err := fastbootSerialArgs(d.Serial, fastbootDeviceCount)
	if err != nil {
		return
	}
	out, err := runOutput(fb, append(prefix, "getvar", "all"), getvarTimeout)
	if err != nil && out == "" {
		return
	}
	vars := parseGetvarAll(out)
	if strings.EqualFold(vars["is-userspace"], "yes") {
		d.State = string(StateFastbootd)
	}
	if d.Product == "" {
		d.Product = vars["product"]
	}
	d.Slot = strings.TrimPrefix(strings.ToLower(vars["current-slot"]), "_")
}

// parseGetvarAll parses `fastboot getvar all` output into a
// key/value map. Lines look like "(bootloader) product: tulip";
// the "(bootloader)" prefix and the trailing
// "all: Done / Finished. Total time" lines are not variables.
func parseGetvarAll(out string) map[string]string {
	vars := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		line = strings.TrimSpace(strings.TrimPrefix(line, "(bootloader)"))
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k = strings.ToLower(strings.TrimSpace(k))
		v = strings.TrimSpace(v)
		switch k {
		case "", "all", "finished. total time", "getvar":
			continue
		}
		if _, dup := vars[k]; !dup {
			vars[k] = v
		}
	}
	return vars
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
// The one two-word state, "no permissions" (Linux without udev
// rules), is recognised before the single-token check so the
// device is listed with its real problem instead of vanishing
// from the list as if nothing were plugged in.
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
		rest := fields[2:]
		if strings.EqualFold(rawState, "no") && len(fields) >= 3 &&
			strings.EqualFold(fields[2], "permissions") {
			rawState = "no permissions"
			rest = fields[3:]
		}
		if !isKnownAdbState(rawState) {
			continue
		}
		d := Device{Serial: serial, State: mapAdbState(rawState)}
		for _, f := range rest {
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
		"bootloader", "fastboot", "fastbootd",
		"rescue", "authorizing", "connecting", "no permissions":
		return true
	}
	return false
}

// mapAdbState normalises an `adb devices` state token to a State*
// value; unknown tokens pass through unchanged. The transient
// tokens adb reports while a transport is still coming up fold
// into the state the user has to act on: "authorizing" is waiting
// for the same RSA prompt as "unauthorized", "connecting" is not
// talkable yet like "offline", and "rescue" is a recovery variant.
func mapAdbState(raw string) string {
	switch strings.ToLower(raw) {
	case "device":
		return string(StateDevice)
	case "offline", "connecting":
		return string(StateOffline)
	case "unauthorized", "authorizing":
		return string(StateUnauthorized)
	case "no permissions":
		return string(StateNoPermissions)
	case "recovery", "rescue":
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

// connectionHint is the one-line fix for a state the user has to
// clear by hand, or "" when the state needs no such hint. Flow
// errors and the device panel share it so the advice never drifts.
func connectionHint(state string) string {
	return connectionHintFor(state, "")
}

// connectionHintFor is connectionHint with the phone's mode
// when known ("booted", "recovery", "sideload"). Recovery and
// sideload have no RSA Allow prompt, so unauthorized guidance
// there must not tell the user to tap Allow.
func connectionHintFor(state, mode string) string {
	switch state {
	case string(StateUnauthorized):
		if mode == "recovery" || mode == "sideload" {
			return "the phone is in " + mode + ", where there is no Allow prompt: " +
				"unplug and replug the cable, try a USB 2.0 port for older phones, " +
				"and use Settings \u2192 Install USB driver (optional) if it still does not show"
		}
		return "unlock the phone and tap Allow on the USB debugging prompt; " +
			"if the phone is already in recovery/sideload there is no Allow " +
			"prompt there, so replug, try a USB 2.0 port, and use Settings \u2192 Install USB driver (optional)"
	case string(StateOffline):
		return "unplug and replug the cable, try a USB 2.0 port or hub for older phones, " +
			"use Settings \u2192 Install USB driver (optional), or use Fix connection to restart the adb server"
	case string(StateNoPermissions):
		return "this PC cannot open the device: on Linux install Android udev rules (and join the plugdev group), then replug"
	}
	return ""
}

// sideloadWaitDecision folds one observed state during the
// wait for sideload mode. Offline/unauthorized persisting for
// several consecutive polls means the sideload interface is
// bound but not talking (or not authorised in a mode with no
// prompt), so the wait fails fast with specific guidance
// instead of running out the full timeout. A brief offline
// blip while the phone reboots does not fail the wait.
func sideloadWaitDecision(state string, consecutiveBad int) (done, failFast bool) {
	if state == string(StateSideload) {
		return true, false
	}
	if (state == string(StateOffline) || state == string(StateUnauthorized)) &&
		consecutiveBad >= 5 {
		return false, true
	}
	return false, false
}

// waitForSideloadState polls for sideload mode, failing fast
// when the device settles into offline/unauthorized. It
// returns the last observed state for the error message.
func (e *Engine) waitForSideloadState(ctx context.Context, serial string, timeout time.Duration) (bool, string) {
	deadline := time.Now().Add(timeout)
	bad := 0
	state := ""
	for time.Now().Before(deadline) {
		state = e.GetState(serial)
		if state == string(StateOffline) || state == string(StateUnauthorized) {
			bad++
		} else {
			bad = 0
		}
		done, failFast := sideloadWaitDecision(state, bad)
		if done {
			return true, state
		}
		if failFast {
			return false, state
		}
		if !sleepOrDone(ctx, time.Second) {
			return false, state
		}
	}
	return e.GetState(serial) == string(StateSideload), state
}

// GetState returns the adb state of one device:
// "device", "recovery", "sideload", "bootloader", "fastbootd",
// "offline", "unauthorized", "no-permissions", or "unknown" when
// the device cannot be reached at all. It never blocks long and
// never panics.
//
// `adb devices` is the authority here, not `adb get-state`: the
// devices list reports the transport state ("sideload" for a device
// in sideload mode), while get-state has been seen to lag behind —
// on a real PC (2026-12-09) a phone already in OrangeFox sideload
// still answered "recovery" to get-state, so the sideload flow
// refused it. When the devices list itself succeeds it is also
// complete — every transport adb can reach is in it — so a serial
// missing from a successful list is not asked about again with
// get-state; that only added seconds of waiting to every poll of
// a rebooting phone. get-state stays as a fallback for when the
// devices list itself fails (daemon wedged mid-restart).
func (e *Engine) GetState(serial string) string {
	if serial == "" {
		return "unknown"
	}
	if adb := e.AdbBinary(); adb != "" {
		out, err := runOutput(adb, []string{"devices"}, adbListTimeout)
		if err == nil {
			for _, d := range parseAdbDevices(out) {
				if serialMatches(d.Serial, serial) {
					// A stale adb entry (offline / unauthorized /
					// no-permissions, left over from before a
					// reboot) must not mask a phone that is
					// answering fastboot right now — the same
					// merge Devices() does. A '?'-serial phone
					// in the bootloader is exactly this case:
					// adb cannot name it, fastboot can.
					switch d.State {
					case string(StateOffline), string(StateUnauthorized), string(StateNoPermissions):
						if e.isFastbootDevice(serial) {
							if e.isFastbootd(serial) {
								return string(StateFastbootd)
							}
							return string(StateBootloader)
						}
					}
					if d.State == string(StateBootloader) && e.isFastbootd(serial) {
						return string(StateFastbootd)
					}
					return d.State
				}
			}
		} else if !isWildcardSerial(serial) {
			// get-state needs a real serial; a '?'-serial
			// would only ever answer unknown here.
			if out, err := runOutput(adb, []string{"-s", serial, "get-state"}, getStateTimeout); err == nil {
				switch st := strings.ToLower(strings.TrimSpace(out)); st {
				case "device", "recovery", "sideload", "bootloader", "offline", "unauthorized":
					return st
				}
			}
		}
	}
	// Fallback: a device answering fastboot is in the bootloader
	// (or fastbootd — the variable probe tells them apart).
	if e.isFastbootDevice(serial) {
		if e.isFastbootd(serial) {
			return string(StateFastbootd)
		}
		return string(StateBootloader)
	}
	return "unknown"
}

// isFastbootDevice reports whether serial is in fastboot
// mode right now: it appears in a fresh `fastboot devices`
// listing (wildcard-aware match), or — for a '?'-serial
// only — the most recent Devices() listing, still fresh,
// had it in the bootloader. The cache fallback exists
// because a click-time probe on a real PC came back empty
// for a phone the panel was showing as BOOTLOADER, and the
// reboot flow then blamed adb (2026-12-12). It is limited
// to '?'-serials: a real serial can always be re-probed
// exactly, and fastbootCommandArgs still refuses to aim a
// command when no fastboot device answers at all and the
// cache has expired.
func (e *Engine) isFastbootDevice(serial string) bool {
	if serial == "" {
		return false
	}
	for _, s := range e.fastbootSerials() {
		if serialMatches(s, serial) {
			return true
		}
	}
	if isWildcardSerial(serial) {
		if d, ok := e.lastKnownDevice(serial); ok && d.Fastboot &&
			(d.State == string(StateBootloader) || d.State == string(StateFastbootd)) {
			return true
		}
	}
	return false
}

// isFastbootd reports whether a fastboot-mode device is in userspace
// fastboot (fastbootd): `fastboot getvar is-userspace` answers "yes".
// The devices list is checked first: getvar against a serial that
// is not in fastboot mode makes the fastboot binary sit at
// "< waiting for any device >" until the timeout, which used to
// stretch every fastbootd poll of a still-rebooting phone to the
// full timeout.
func (e *Engine) isFastbootd(serial string) bool {
	fb := e.FastbootBinary()
	if fb == "" || serial == "" {
		return false
	}
	serials := e.fastbootSerials()
	present := false
	for _, s := range serials {
		if serialMatches(s, serial) {
			present = true
			break
		}
	}
	if !present {
		return false
	}
	// A '?'-serial is asked without -s, and only when it is the
	// only fastboot device; with another phone attached the
	// probe is skipped (false) rather than asking the wrong one.
	prefix, err := fastbootSerialArgs(serial, len(serials))
	if err != nil {
		return false
	}
	out, err := runOutput(fb, append(prefix, "getvar", "is-userspace"), getvarTimeout)
	if err != nil && out == "" {
		return false
	}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "(bootloader)"))
		if k, v, ok := strings.Cut(line, ":"); ok &&
			strings.EqualFold(strings.TrimSpace(k), "is-userspace") {
			return strings.EqualFold(strings.TrimSpace(v), "yes")
		}
	}
	return false
}

// waitForAdbState polls GetState until it reports want, or timeout
// elapses, or ctx is cancelled. The context matters: a job Cancel
// during a long wait (sideload waits up to 120s) must return
// promptly instead of running the wait out.
func (e *Engine) waitForAdbState(ctx context.Context, serial, want string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if e.GetState(serial) == want {
			return true
		}
		if !sleepOrDone(ctx, time.Second) {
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
		if !sleepOrDone(ctx, time.Second) {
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
