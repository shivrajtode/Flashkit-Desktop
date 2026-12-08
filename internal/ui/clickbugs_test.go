package ui

import (
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/pointer"

	"flashkit-desktop/internal/engine"
)

// pressAt injects only a press at (x, y) and lays out one frame;
// releaseAt injects only a release. The live window delivers press
// and release in separate frames, unlike clickAt which queues both.
func (h *testHarness) pressAt(x, y int) {
	h.t.Helper()
	h.now += time.Second
	pos := f32.Pt(float32(x), float32(y))
	h.router.Queue(
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, PointerID: 1, Buttons: pointer.ButtonPrimary, Position: pos, Time: h.now},
	)
	h.frame()
}

func (h *testHarness) releaseAt(x, y int) {
	h.t.Helper()
	h.now += 10 * time.Millisecond
	pos := f32.Pt(float32(x), float32(y))
	h.router.Queue(
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, PointerID: 1, Position: pos, Time: h.now},
	)
	h.frame()
}

// Regression tests for the three click bugs reported live 2026-12-07
// (screenshot round on the Linux twin under Xvfb): the job-panel Done
// button and the dialog Close button did not dismiss, and the Buy Me
// a Coffee button did not open its dialog when the Settings list was
// scrolled far. Under controlled conditions (adequate frame time) all
// three work — the live failures were the slow llvmpipe frames in
// this VM (seconds per frame, so clicks issued in bursts were
// processed late and screenshots taken too early showed no change).
// These tests pin the correct behaviour in the harness, and the
// dismissal-guard test pins the real burst bug found while
// investigating: extra clicks in a burst fell through a just-dismissed
// panel onto the row behind it and ran it.

// firstDialogButtonCenter returns the window position of the first
// dialog button (Cancel on a Confirm dialog, Close on the coffee
// dialog). The sheet is centred in the 1100x750 test window; the
// button row packs at the row's start (left) inside a 14dp inset.
func firstDialogButtonCenter(t *testing.T, dlg *Dialog) (int, int) {
	t.Helper()
	if dlg == nil || len(dlg.btns) < 1 || dlg.height <= 0 {
		t.Fatalf("dialog not laid out: %+v", dlg)
	}
	width := 440
	sheetMinX := (1100 - width) / 2
	sheetMaxY := (750-dlg.height)/2 + dlg.height
	btnW := dlg.btns[0].Rect().Dx()
	return sheetMinX + 14 + btnW/2, sheetMaxY - 14 - 15
}

// TestDialogCloseDismisses: clicking Close on the Buy Me a Coffee
// dialog dismisses it.
func TestDialogCloseDismisses(t *testing.T) {
	h := newTestHarness(t)
	h.app.openCoffeeDialog()
	h.frame()
	if h.app.dialog == nil {
		t.Fatal("coffee dialog did not open")
	}
	if h.app.dialog.Title != CoffeeDialogTitle {
		t.Fatalf("wrong dialog open: %q", h.app.dialog.Title)
	}
	x, y := firstDialogButtonCenter(t, h.app.dialog)
	h.clickAt(x, y)
	h.frame()
	if h.app.dialog != nil {
		t.Errorf("clicking Close at its drawn position (%d,%d) did not close the coffee dialog", x, y)
	}
}

// TestDialogSplitClickDismisses: press and release in separate frames
// (as the live window delivers them) still dismiss the dialog. The
// live window never delivers press+release in one frame, so a
// same-frame-only click would be a harness-only artefact.
func TestDialogSplitClickDismisses(t *testing.T) {
	h := newTestHarness(t)
	h.app.Confirm("Run \"test\"?", "Test dialog.", "Run it", func(a *App) bool {
		t.Error("primary button must not run when Cancel is clicked")
		return false
	})
	h.frame()
	if h.app.dialog == nil {
		t.Fatal("dialog did not open")
	}
	x, y := firstDialogButtonCenter(t, h.app.dialog)
	h.pressAt(x, y)
	if h.app.dialog == nil {
		t.Fatal("dialog vanished on press alone")
	}
	h.releaseAt(x, y)
	h.frame()
	if h.app.dialog != nil {
		t.Errorf("split press+release at (%d,%d) did not close the dialog", x, y)
	}
}

// TestJobDoneDismisses: clicking Done on a finished job dismisses
// the panel, with press and release in separate frames.
func TestJobDoneDismisses(t *testing.T) {
	h := newTestHarnessWithFakeTools(t)
	waitForDevice(t, h)
	job := h.app.Engine.RunConsole("ABC123", "devices", engine.ToolADB)
	h.app.StartJob(job)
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
	// Done button is at the bottom of the panel (same coordinates
	// the panel-guard test uses).
	h.pressAt(890, 649)
	if h.app.activeJob == nil {
		t.Fatal("panel dismissed on press alone")
	}
	h.releaseAt(890, 649)
	h.frame()
	if h.app.activeJob != nil {
		t.Error("split press+release on Done did not dismiss the job panel")
	}
}

// TestCoffeeScrolledOpensDialog: with the Settings list scrolled so
// the About card sits low on screen, the Buy Me a Coffee button still
// opens its dialog at its drawn position.
func TestCoffeeScrolledOpensDialog(t *testing.T) {
	h := newTestHarness(t)
	h.app.tabBar.Selected = int(TabSettings)
	h.frame()
	// Scroll so the About card is the first visible item, flush
	// with the top: the coffee button then sits at y≈590-620.
	h.app.settings.list.Position.First = 2
	h.app.settings.list.Position.Offset = 0
	h.frame()
	h.clickAt(550, 605)
	if h.app.dialog == nil {
		t.Fatal("clicking the coffee button at (550,605) with the Settings list scrolled did not open the dialog")
	}
	if h.app.dialog.Title != CoffeeDialogTitle {
		t.Fatalf("wrong dialog opened: %q", h.app.dialog.Title)
	}
}

// TestDismissalGuardBlocksFallThrough: extra clicks in a rapid burst
// after Done dismisses the panel must not fall through onto the row
// behind it and run it.
func TestDismissalGuardBlocksFallThrough(t *testing.T) {
	h := newTestHarnessWithFakeTools(t)
	waitForDevice(t, h)
	job := h.app.Engine.RunConsole("ABC123", "devices", engine.ToolADB)
	h.app.StartJob(job)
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
	// Dismiss with Done.
	h.clickAt(890, 649)
	h.frame()
	if h.app.activeJob != nil {
		t.Fatal("Done did not dismiss the job panel")
	}
	// Immediately click the same spot again: the panel is gone, so
	// (890,649) is now over a Home action row. With no guard the
	// click would open that row's dialog or start its job.
	h.clickAt(890, 649)
	h.frame()
	if h.app.dialog != nil {
		t.Errorf("click after Done dismissal opened a dialog behind the panel: %+v", h.app.dialog)
	}
	if h.app.activeJob != nil {
		t.Error("click after Done dismissal started a job behind the panel")
	}
	// The guard must expire: after a few more frames AND past the
	// 1s wall-clock part of the guard, the same spot works again
	// (here it opens the Erase action's dialog). The sleep is
	// needed because the harness runs frames in milliseconds, so
	// the wall-clock guard would otherwise still be armed.
	h.frame()
	h.frame()
	h.frame()
	time.Sleep(1100 * time.Millisecond)
	h.clickAt(890, 649)
	h.frame()
	if h.app.dialog == nil {
		t.Error("row click after the dismissal guard expired did nothing; the guard must not block clicks forever")
	}
}
