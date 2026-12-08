package ui

import (
	"testing"
)

// TestHomeDevicePanelButtons is a regression test for a live bug
// found 2026-12-06: the three buttons in the Home device panel
// ("Refresh status", "Fix connection now", "Repair adb/fastboot")
// do not respond to clicks at their drawn positions, while the same
// GlassButton works on other screens (Storage Up, dialog buttons,
// job panel). Clicking "Fix connection now" must start a repair job.
func TestHomeDevicePanelButtons(t *testing.T) {
	h := newTestHarness(t)
	h.app.tabBar.Selected = int(TabHome)
	h.frame()
	if h.app.dialog != nil {
		t.Fatal("unexpected dialog on Home")
	}
	// Scan the device-panel area for a click that starts a job.
	// The amber "Fix connection now" button is the middle of the
	// three panel buttons.
	hitX, hitY := -1, -1
	for y := 120; y <= 260 && hitX < 0; y += 6 {
		for x := 40; x <= 620 && hitX < 0; x += 10 {
			h.clickAt(x, y)
			if h.app.activeJob != nil {
				hitX, hitY = x, y
			}
		}
	}
	if hitX < 0 {
		t.Errorf("no click in the Home device-panel area (x 40-620, y 120-260) started a job; activeJob=%v", h.app.activeJob)
	} else {
		t.Logf("Fix/Repair job started by click at (%d,%d)", hitX, hitY)
	}
}
