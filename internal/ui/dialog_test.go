package ui

import (
	"image"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"flashkit-desktop/internal/engine"
	"flashkit-desktop/internal/settings"
)

// testFrame lays one frame out through a Router so pointer events can
// be injected and routed exactly as the live window does.
type testHarness struct {
	t      *testing.T
	router input.Router
	app    *App
	now    time.Duration
}

func newTestHarness(t *testing.T) *testHarness {
	t.Helper()
	h := &testHarness{t: t, app: NewApp(engine.New(), settings.Defaults())}
	h.frame()
	return h
}

func (h *testHarness) frame() {
	h.t.Helper()
	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Source:      h.router.Source(),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(1100, 750)),
		Now:         time.Now(),
	}
	h.app.Layout(gtx)
	h.router.Frame(&ops)
}

// clickAt injects a press + release at window coordinates (x, y) and
// lays out the frame that processes them.
func (h *testHarness) clickAt(x, y int) {
	h.t.Helper()
	h.now += time.Second
	pos := f32.Pt(float32(x), float32(y))
	h.router.Queue(
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, PointerID: 1, Buttons: pointer.ButtonPrimary, Position: pos, Time: h.now},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, PointerID: 1, Position: pos, Time: h.now + 10*time.Millisecond},
	)
	h.frame()
}

func cancelButtonCenter(t *testing.T, dlg *Dialog) (int, int) {
	t.Helper()
	if dlg == nil || len(dlg.btns) < 2 || dlg.height <= 0 {
		t.Fatalf("dialog not laid out: %+v", dlg)
	}
	// The sheet is centred in the 1100x750 test window; the button
	// row uses SpaceEnd, so the buttons pack at the row's start
	// (left) inside a 14dp inset, with an 8dp spacer after each
	// button. Button Rect() gives the local size only, so the window
	// position is rebuilt from the sheet geometry and the button sizes.
	width := 440
	sheetMinX := (1100 - width) / 2
	sheetMaxY := (750-dlg.height)/2 + dlg.height
	cancelW := dlg.btns[0].Rect().Dx()
	return sheetMinX + 14 + cancelW/2, sheetMaxY - 14 - 15
}

// TestDialogButtonsReceiveClicks is a regression test for a live bug
// (2026-12-06): dialog buttons never received clicks at their drawn
// position, because the dialog laid its content out inside a replayed
// macro and the buttons' hit areas stayed at the macro's un-offset
// position. Clicking Cancel did nothing; clicking where a preset row
// lay behind the dialog ran the preset instead. The dialog now lays
// its content out directly at its centred position.
func TestDialogButtonsReceiveClicks(t *testing.T) {
	h := newTestHarness(t)
	h.app.Confirm("Run \"test\"?", "Test dialog.", "Run it", func(a *App) bool {
		t.Error("primary button must not run when Cancel is clicked")
		return false
	})
	h.frame()
	if h.app.dialog == nil {
		t.Fatal("dialog did not open")
	}
	// Cancel is the first dialog button.
	x, y := cancelButtonCenter(t, h.app.dialog)
	h.clickAt(x, y)
	// Close() only marks the dialog closed; App.Layout clears it on
	// the next frame, so lay one more frame out before asserting.
	h.frame()
	if h.app.dialog != nil {
		t.Errorf("clicking Cancel at its drawn position (%d,%d) did not close the dialog", x, y)
	}
}

// TestDialogIsModal is a regression test for the same live bug: while
// a dialog was open, clicks passed through to the screen behind it —
// a click outside the dialog acted on the control beneath it. While a
// dialog is open, screen controls must ignore clicks.
func TestDialogIsModal(t *testing.T) {
	h := newTestHarness(t)
	h.app.tabBar.Selected = int(TabConsole)
	h.frame()
	h.app.Confirm("Run \"flashing unlock\"?", "Dangerous preset.", "Run it", func(a *App) bool {
		t.Error("primary button must not run from a click behind the dialog")
		return false
	})
	h.frame()
	dlg := h.app.dialog
	if dlg == nil {
		t.Fatal("dialog did not open")
	}
	// (100, 400) is on a console preset row, left of the centred
	// dialog sheet: with no dialog it would run a preset.
	h.clickAt(100, 400)
	if h.app.dialog != dlg {
		t.Errorf("a click on the screen behind the dialog changed it (was %p, now %p)", dlg, h.app.dialog)
	}
	if h.app.activeJob != nil {
		t.Errorf("a click behind the dialog started a job")
	}
	// The dialog's own Cancel button still works while modal.
	x, y := cancelButtonCenter(t, dlg)
	h.clickAt(x, y)
	h.frame()
	if h.app.dialog != nil {
		t.Errorf("clicking Cancel at (%d,%d) did not close the dialog", x, y)
	}
}
