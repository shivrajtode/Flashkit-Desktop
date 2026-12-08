package ui

import (
	"testing"
	"time"

	"flashkit-desktop/internal/engine"
)

// TestJobPanelBlocksClicksToRowsBelow is a regression test for a
// live bug found 2026-12-06: the floating job panel draws no input
// area of its own, so a click on its background fell through to the
// Home row underneath and opened that row's dialog — a missed Done
// click opened the GSI dialog, then the Recovery dialog. Clicks on
// the panel (except its own buttons) must be swallowed.
func TestJobPanelBlocksClicksToRowsBelow(t *testing.T) {
	h := newTestHarnessWithFakeTools(t)
	waitForDevice(t, h)
	// Start a short job: the fake adb answers `devices` at once.
	job := h.app.Engine.RunConsole("ABC123", "devices", engine.ToolADB)
	h.app.StartJob(job)
	// Wait for it to finish, driving frames.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-job.Done:
			goto done
		default:
			h.frame()
			time.Sleep(20 * time.Millisecond)
		}
	}
	t.Fatal("console job did not finish")
done:
	h.frame()
	if h.app.activeJob == nil {
		t.Fatal("job panel did not appear")
	}
	// Panel geometry in the 1100x750 harness window: the card is
	// 388 wide (360 content + 28 inset) at the south-east corner
	// with 16 right / 72 bottom insets, ~125 tall. (700, 560) is
	// on the panel's title row — over the Erase action row behind
	// it — and not on the Done button (bottom of the panel).
	h.clickAt(700, 560)
	h.frame()
	if h.app.dialog != nil {
		t.Fatalf("click on the job panel background opened a dialog: %+v", h.app.dialog)
	}
	if h.app.activeJob == nil {
		t.Fatal("click on the job panel background dismissed the panel")
	}
	// The panel's own Done button must still work: bottom of the
	// panel, centred on the 360-wide content.
	h.clickAt(890, 649)
	h.frame()
	if h.app.activeJob != nil {
		t.Error("clicking Done at its drawn position did not dismiss the job panel")
	}
}
