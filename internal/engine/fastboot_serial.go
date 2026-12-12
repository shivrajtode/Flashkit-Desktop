package engine

import (
	"fmt"
	"strings"
	"time"
)

// Some bootloaders (seen on a Xiaomi tulip, 2026-12-11) report
// their fastboot serial as "????????????" — twelve question
// marks instead of a real serial. The device list shows that
// serial as reported, but it must never be passed back to
// fastboot as "-s ????????????": fastboot cannot match it to
// the phone and sits at "< waiting for ???????????? >" forever.
//
// The fix is to omit -s entirely for such a serial, which is
// only safe when that phone is the ONLY fastboot device
// attached. With another fastboot phone connected, omitting -s
// could send the command (flash, erase, reboot…) to the wrong
// phone, so the action is blocked with a clear message instead
// of guessing. adb serials are real and are never treated this
// way.

// isWildcardSerial reports whether a fastboot serial contains
// '?' characters and so cannot be used with -s.
func isWildcardSerial(serial string) bool {
	return strings.Contains(serial, "?")
}

// fastbootSerialArgs returns the "-s <serial>" prefix for a
// fastboot command, given how many fastboot devices are
// currently listed. A real serial is always passed through. A
// '?'-serial yields no prefix when it is the only fastboot
// device, and an error when other fastboot devices are also
// attached (the command could not be aimed safely).
func fastbootSerialArgs(serial string, fastbootDeviceCount int) ([]string, error) {
	if serial == "" {
		return nil, nil
	}
	if !isWildcardSerial(serial) {
		return []string{"-s", serial}, nil
	}
	if fastbootDeviceCount > 1 {
		return nil, fmt.Errorf("this phone reports its serial as %s, so FlashKit cannot tell it apart from the other fastboot phone(s) connected: disconnect the other phone(s), leaving only this one plugged in, then try again", serial)
	}
	return nil, nil
}

// fastbootSerials lists the serials currently answering
// `fastboot devices`, or nil when fastboot is missing or no
// device answers.
//
// The probe is deliberately forgiving, because flow
// preflights gate on it: output is parsed even when the
// command exits non-zero (a listing printed before an error
// is still a listing), and a fast empty answer is retried
// twice — on a real PC a click-time probe came back empty
// for a phone the panel was showing as BOOTLOADER, and
// Reboot then failed blaming adb (2026-12-12). A slow
// attempt (near the timeout, e.g. a wedged binary) is not
// retried, so worst-case latency stays one timeout.
func (e *Engine) fastbootSerials() []string {
	fb := e.FastbootBinary()
	if fb == "" {
		return nil
	}
	for attempt := 0; attempt < 3; attempt++ {
		start := time.Now()
		out, _ := runOutput(fb, []string{"devices"}, fastbootListTimeout)
		if serials := parseFastbootDevices(out); len(serials) > 0 {
			return serials
		}
		if time.Since(start) > 1500*time.Millisecond {
			return nil
		}
		if attempt < 2 {
			time.Sleep(250 * time.Millisecond)
		}
	}
	return nil
}

// fastbootCommandArgs builds the full argv for one fastboot
// command aimed at serial: the -s prefix (when the serial is
// usable) followed by args. For a '?'-serial it re-checks how
// many fastboot devices are attached right now, so a second
// phone plugged in after selection still blocks the command
// instead of receiving it. A '?'-serial with no fastboot
// device attached at all also blocks (except for commands
// like `devices` that never wait), because fastboot without
// -s would otherwise wait for any device forever. A '-s
// <wildcard>' pair typed by hand in the console is stripped
// for the same reason; an explicit real serial is left alone.
func (e *Engine) fastbootCommandArgs(serial string, args ...string) ([]string, error) {
	if !isWildcardSerial(serial) {
		prefix, err := fastbootSerialArgs(serial, 0)
		if err != nil {
			return nil, err
		}
		return append(prefix, args...), nil
	}
	serials := e.fastbootSerials()
	count := len(serials)
	if _, err := fastbootSerialArgs(serial, count); err != nil {
		return nil, err
	}
	if count >= 1 {
		// Omitting -s aims at whatever fastboot device is
		// attached. If the attached phone is not the
		// '?'-serial one (it was swapped after selection),
		// running would send the command to the wrong
		// phone — block instead.
		present := false
		for _, s := range serials {
			if serialMatches(s, serial) {
				present = true
				break
			}
		}
		if !present {
			return nil, fmt.Errorf("phone %s is not in fastboot mode right now: plug it in, boot it to fastboot, then try again", serial)
		}
	}
	if count == 0 && !fastbootCommandNeverWaits(args) {
		// A fresh probe listing nothing can be transient
		// (real PC, 2026-12-12). When the device list the
		// user is looking at still shows this phone in the
		// bootloader, run the command: if the phone really
		// is gone, fastboot waits and the job timeout /
		// Cancel ends it, same as a real-serial command
		// after an unplug. With no fresh listing either,
		// block instead of waiting forever.
		if d, ok := e.lastKnownDevice(serial); !ok || !d.Fastboot ||
			(d.State != string(StateBootloader) && d.State != string(StateFastbootd)) {
			return nil, fmt.Errorf("phone %s is not in fastboot mode right now: plug it in, boot it to fastboot, then try again", serial)
		}
	}
	return stripWildcardSerialFlag(args), nil
}

// fastbootCommandNeverWaits reports whether a fastboot command
// returns immediately even with no device attached, so it is
// safe to run without -s and without a device present.
func fastbootCommandNeverWaits(args []string) bool {
	if len(args) == 0 {
		return true
	}
	switch strings.ToLower(args[0]) {
	case "devices", "help", "--help", "-h", "version", "--version":
		return true
	}
	return false
}

// stripWildcardSerialFlag removes any "-s <wildcard-serial>"
// pair from args (a console user typing the reported serial
// by hand hits the same forever-wait as the app passing it).
func stripWildcardSerialFlag(args []string) []string {
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		if args[i] == "-s" && i+1 < len(args) && isWildcardSerial(args[i+1]) {
			i++ // skip the wildcard serial too
			continue
		}
		out = append(out, args[i])
	}
	return out
}
