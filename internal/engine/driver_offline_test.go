package engine

import (
	"strings"
	"testing"
)

func TestDriverIssuesForDevicesOfflineCorrelation(t *testing.T) {
	scan := DriverScan{
		AndroidNodes: []DriverIssue{
			{Kind: "adb", InstanceID: `USB\VID_2717&PID_FF48&MI_01\1`, Service: "WinUSB"},
		},
	}
	// Sideload offline with a clean PnP node: driver-install target.
	devices := []Device{{Serial: "ABC", State: "offline"}}
	issues := DriverIssuesForDevices(devices, scan)
	if len(issues) != 1 || !issues[0].Offline {
		t.Fatalf("offline correlation = %+v", issues)
	}
	// Talking device: no synthetic issue.
	if got := DriverIssuesForDevices(
		[]Device{{Serial: "ABC", State: "sideload"}}, scan); len(got) != 0 {
		t.Errorf("sideload talking must have no issue: %+v", got)
	}
	// Offline without a present node: nothing to rebind.
	if got := DriverIssuesForDevices(devices, DriverScan{}); len(got) != 0 {
		t.Errorf("offline without node = %+v", got)
	}
	// Already a real issue for the same node: no duplicate.
	scan.Issues = []DriverIssue{{Kind: "adb",
		InstanceID: `usb\vid_2717&pid_ff48&mi_01\1`, ProblemCode: 43}}
	if got := DriverIssuesForDevices(devices, scan); len(got) != 1 || got[0].Offline {
		t.Errorf("duplicate offline issue: %+v", got)
	}
}

func TestSideloadWaitDecisionAndHints(t *testing.T) {
	if done, fail := sideloadWaitDecision("sideload", 0); !done || fail {
		t.Error("sideload state must finish the wait")
	}
	// Brief offline blip while rebooting: keep waiting.
	if _, fail := sideloadWaitDecision("offline", 2); fail {
		t.Error("brief offline must not fail fast")
	}
	// Persisting offline/unauthorized: fail fast.
	if _, fail := sideloadWaitDecision("offline", 5); !fail {
		t.Error("persisting offline must fail fast")
	}
	if _, fail := sideloadWaitDecision("unauthorized", 5); !fail {
		t.Error("persisting unauthorized must fail fast")
	}
	// Recovery/sideload unauthorized wording must not say tap Allow.
	for _, mode := range []string{"recovery", "sideload"} {
		hint := connectionHintFor("unauthorized", mode)
		if strings.Contains(hint, "tap Allow") {
			t.Errorf("%s hint must not say tap Allow: %q", mode, hint)
		}
		if !strings.Contains(hint, "no Allow prompt") {
			t.Errorf("%s hint must explain no prompt: %q", mode, hint)
		}
	}
	if hint := connectionHintFor("unauthorized", "booted"); !strings.Contains(hint, "tap Allow") {
		t.Errorf("booted hint must name Allow: %q", hint)
	}
	if hint := connectionHint("offline"); !strings.Contains(hint, "USB 2.0") {
		t.Errorf("offline hint must mention USB 2.0: %q", hint)
	}
}

func TestSerialMatchesWildcard(t *testing.T) {
	if !SerialMatches("????????????", "??????") {
		t.Error("?-serial count change must still match")
	}
	if SerialMatches("ABC", "????") || SerialMatches("ABC", "ABD") {
		t.Error("real serials must match exactly only")
	}
}
