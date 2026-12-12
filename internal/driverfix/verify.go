package driverfix

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

// Verification after a driver repair. A clean PnP scan only
// proves a driver is bound; it does not prove the phone
// answers. Real-PC evidence: sideload showed adb OFFLINE with
// PnP completely clean. Verification therefore has two parts:
// the PnP settle loop in the elevated install (issues must be
// gone, recognised by VID/PID and interface class so a replug
// with a new instance ID still counts), then a protocol check
// from the app side polling adb/fastboot until the phone
// answers in a live state.

// verifyState is the outcome of post-repair verification.
type verifyState int

const (
	// verifyTalking: PnP clean and the phone answered adb or
	// fastboot in a live state.
	verifyTalking verifyState = iota
	// verifyBoundSilent: driver bound and PnP clean, but the
	// phone did not answer the protocol checks.
	verifyBoundSilent
	// verifyStillDriver: a matching driver issue is still
	// present after the repair.
	verifyStillDriver
	// verifyUnknown: verification itself could not run (scan
	// error), so success must not be claimed.
	verifyUnknown
)

// decideVerification folds the PnP re-scan and the protocol
// check into one state. A scan error is never success, and a
// remaining matching issue is a driver problem even if some
// other device answers.
func decideVerification(scanErr bool, remaining int, talking, protocolChecked bool) verifyState {
	if scanErr {
		return verifyUnknown
	}
	if remaining > 0 {
		return verifyStillDriver
	}
	if talking {
		return verifyTalking
	}
	if protocolChecked {
		return verifyBoundSilent
	}
	return verifyUnknown
}

// verificationMessage is the user-facing result for each
// verification state, with the exact next step when the phone
// is bound but silent.
func verificationMessage(state verifyState, rebootNeeded bool) string {
	switch state {
	case verifyTalking:
		return "Driver installed and verified: the phone is answering. It should show in the device list now."
	case verifyBoundSilent:
		msg := "Driver is bound, but the phone is not answering yet. " +
			"Unplug and replug the cable, and try a USB 2.0 port " +
			"(or a USB 2.0 hub) for older phones, then check the " +
			"device list. If it still does not answer, use Settings \u2192 " +
			"Install USB driver (optional) again while the phone stays plugged in."
		if rebootNeeded {
			msg += " Windows also asked for a restart; restart Windows if replugging does not help."
		}
		return msg
	case verifyStillDriver:
		return "The phone still has a driver problem after the install. Keep it plugged in and use Settings \u2192 Install USB driver (optional) again; if it keeps failing, check the cable and try a USB 2.0 port."
	default:
		return "The driver install finished, but Windows could not be checked again to verify it. Replug the phone and check the device list; use Settings \u2192 Install USB driver (optional) again if it does not appear."
	}
}

// issueMatchesTarget reports whether a freshly scanned issue
// is the same interface a repair targeted. Instance ID alone
// is not enough: a replug can give the same interface a new
// instance ID, so VID/PID plus interface class (or kind when
// class is unknown) also match.
func issueMatchesTarget(target, current DriverIssue) bool {
	if target.InstanceID != "" &&
		instanceIDMatches(target.InstanceID, current.InstanceID) {
		return true
	}
	tVP := vidPIDOf(target.HardwareID)
	if tVP == "" {
		tVP = vidPIDOf(target.InstanceID)
	}
	cVP := vidPIDOf(current.HardwareID)
	if cVP == "" {
		cVP = vidPIDOf(current.InstanceID)
	}
	if tVP == "" || tVP != cVP {
		return false
	}
	tClass := strings.ToLower(target.InterfaceClass)
	if tClass == "" {
		tClass = interfaceClassOf(target.CompatibleIDs)
	}
	cClass := strings.ToLower(current.InterfaceClass)
	if cClass == "" {
		cClass = interfaceClassOf(current.CompatibleIDs)
	}
	if tClass != "" && cClass != "" {
		return tClass == cClass
	}
	return target.Kind == current.Kind || target.Kind == "android" ||
		current.Kind == "android"
}

// remainingIssues returns the scanned issues that still match
// any repair target.
func remainingIssues(targets, current []DriverIssue) []DriverIssue {
	var out []DriverIssue
	for _, cur := range current {
		for _, target := range targets {
			if issueMatchesTarget(target, cur) {
				out = append(out, cur)
				break
			}
		}
	}
	return out
}

// OfflineDriverIssue correlates an adb "offline" listing with
// a present Android PnP node: the driver is bound but the
// phone is not talking, so rebinding that exact node while it
// stays plugged in (for example in sideload) is offered as a
// fixable state. Composite parents and informational modes are
// never chosen. The ADB child interface is preferred.
func OfflineDriverIssue(nodes []DriverIssue) (DriverIssue, bool) {
	best := -1
	bestScore := -1
	for i, n := range nodes {
		if n.CompositeParent || n.Informational || isWrongClassKind(n.Kind) {
			continue
		}
		if n.InstanceID == "" {
			continue
		}
		score := 0
		switch n.Kind {
		case "adb":
			score = 30
		case "android":
			score = 20
		case "fastboot":
			score = 10
		default:
			continue
		}
		if n.ParentInstanceID != "" {
			score += 5 // MI_xx child: the exact interface node
		}
		if score > bestScore {
			best, bestScore = i, score
		}
	}
	if best < 0 {
		return DriverIssue{}, false
	}
	issue := nodes[best]
	issue.Offline = true
	issue.Guidance = offlineGuidance(true)
	return issue, true
}

// offlineGuidance is the next-step text for an adb offline
// device, with or without a present PnP node to rebind.
func offlineGuidance(hasNode bool) string {
	msg := "Phone is plugged in but not answering (adb offline). " +
		"Unplug and replug the cable, and try a USB 2.0 port or " +
		"hub for older phones."
	if hasNode {
		msg += " If it stays offline, use Settings \u2192 Install USB driver (optional) to rebind " +
			"the present interface while the phone stays in this mode."
	}
	return msg
}

// adbTalkingState parses `adb devices` output and returns the
// first live state (device, recovery, sideload, bootloader or
// fastbootd). Offline and unauthorized are not talking.
func adbTalkingState(out string) (string, bool) {
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 2 || fields[0] == "*" ||
			strings.HasPrefix(line, "List of devices") {
			continue
		}
		switch strings.ToLower(fields[1]) {
		case "device", "recovery", "sideload", "bootloader", "fastbootd":
			return strings.ToLower(fields[1]), true
		}
	}
	return "", false
}

// fastbootTalkingSerial parses `fastboot devices` output and
// returns the first serial answering in fastboot mode.
func fastbootTalkingSerial(out string) (string, bool) {
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) >= 2 &&
			strings.Contains(strings.ToLower(fields[1]), "fastboot") {
			return fields[0], true
		}
	}
	return "", false
}

// getvarProduct parses `fastboot getvar product` output; a
// product answer proves the bootloader protocol is talking,
// not just enumerated.
func getvarProduct(out string) (string, bool) {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(
			strings.TrimSpace(line), "(bootloader)"))
		if k, v, ok := strings.Cut(line, ":"); ok &&
			strings.EqualFold(strings.TrimSpace(k), "product") &&
			strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v), true
		}
	}
	return "", false
}

// runToolCheck runs one short adb/fastboot probe for protocol
// verification. It never blocks long: a wedged tool must not
// stall the repair result.
func runToolCheck(path string, args ...string) string {
	if path == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	hideChildConsole(cmd)
	out, _ := cmd.CombinedOutput()
	return string(out)
}

// protocolCheck polls adb and fastboot for the phone answering
// in a live state. It returns the state that answered
// ("device", "sideload", "bootloader", ...) and whether any
// tool was available to check with. Every step is logged.
func protocolCheck(adbPath, fastbootPath string, log *fixLog) (string, bool) {
	checked := adbPath != "" || fastbootPath != ""
	if !checked {
		log.printf("verify: no adb/fastboot tool path given, protocol check skipped")
		return "", false
	}
	deadline := time.Now().Add(10 * time.Second)
	for attempt := 1; ; attempt++ {
		if adbPath != "" {
			out := runToolCheck(adbPath, "devices")
			if state, ok := adbTalkingState(out); ok {
				log.printf("verify: attempt %d adb answered in state %s", attempt, state)
				return state, true
			}
			log.printf("verify: attempt %d adb not answering yet: %q",
				attempt, strings.TrimSpace(out))
		}
		if fastbootPath != "" {
			out := runToolCheck(fastbootPath, "devices")
			if serial, ok := fastbootTalkingSerial(out); ok {
				// Confirm the protocol itself answers, not
				// just enumeration.
				args := []string{"getvar", "product"}
				if !strings.Contains(serial, "?") {
					args = []string{"-s", serial, "getvar", "product"}
				}
				gv := runToolCheck(fastbootPath, args...)
				if product, ok := getvarProduct(gv); ok {
					log.printf("verify: attempt %d fastboot answered, product %s",
						attempt, product)
					return "bootloader", true
				}
				log.printf("verify: attempt %d fastboot lists %s but getvar product did not answer: %q",
					attempt, serial, strings.TrimSpace(gv))
				// Enumeration in fastboot mode is still a
				// live bootloader state.
				return "bootloader", true
			}
			log.printf("verify: attempt %d fastboot not answering yet: %q",
				attempt, strings.TrimSpace(out))
		}
		if time.Now().After(deadline) {
			log.printf("verify: protocol check gave up after 10s")
			return "", true
		}
		time.Sleep(500 * time.Millisecond)
	}
}
