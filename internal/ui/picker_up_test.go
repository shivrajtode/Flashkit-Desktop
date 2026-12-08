package ui

import (
	"image"
	"os"
	"path/filepath"
	"testing"

	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"
)

// Regression test for a live bug found 2026-12-06: the file picker's
// Up button did not navigate on the Linux twin under Xvfb. The
// picker is laid out twice per frame inside the dialog (measure
// pass with a zero input source, then the real pass at the centred
// offset), so the test clicks at the button's drawn position in the
// harness, where pointer events are routed exactly as live.
func TestPickerUpButtonNavigates(t *testing.T) {
	h := newTestHarness(t)
	sub := filepath.Join(t.TempDir(), "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	// Build the picker exactly as OpenPicker does, rooted at sub.
	p := &pickerState{path: sub, selected: -1,
		list:  widget.List{List: layout.List{Axis: layout.Vertical}},
		upBtn: GlassButton{Label: "Up", Glyph: GlyphFolderUp, Small: true}}
	p.refresh()
	h.app.OpenDialog(NewDialog("Pick", image.Rectangle{}, unit.Dp(560),
		func(gtx layout.Context, a *App) layout.Dimensions {
			return p.layout(gtx, a)
		},
		[]DialogButton{{Label: "Cancel"}}))
	h.frame()
	if p.path != sub {
		t.Fatalf("picker did not start at %s (at %s)", sub, p.path)
	}

	// Click Up at its drawn position. (A programmatic Click()
	// request cannot be used here: the dialog's measure pass runs
	// the content with a zero input source and consumes the
	// request before the real pass sees it. Real pointer events
	// are not affected — the zero source delivers none.)
	upX, upY := pickerUpButtonCenter(t, h, p)
	h.clickAt(upX, upY)
	h.frame()
	if p.path != filepath.Dir(sub) {
		t.Fatalf("click at picker Up button (%d,%d) did not navigate: path = %s, want %s", upX, upY, p.path, filepath.Dir(sub))
	}
}

// pickerUpButtonCenter rebuilds the picker's Up button centre from
// the dialog geometry: the dialog is centred in the 1100x750 test
// window, its width is 560, the dialog content has an 18dp inset,
// the title row is ~35px tall, then the picker's path row holds the
// Up button (30px tall). The button's right edge sits at the
// content's right edge (sheet right minus the 18dp inset).
func pickerUpButtonCenter(t *testing.T, h *testHarness, p *pickerState) (int, int) {
	t.Helper()
	dlg := h.app.dialog
	if dlg == nil {
		t.Fatal("no dialog open")
	}
	btnW := p.upBtn.Rect().Dx()
	btnH := p.upBtn.Rect().Dy()
	if btnW <= 0 || btnH <= 0 {
		t.Fatalf("picker Up button has no laid-out size: %+v", p.upBtn.Rect())
	}
	width := int(dlg.Width)
	sheetMinX := (1100 - width) / 2
	sheetMinY := (750 - int(dlg.height)) / 2
	x := sheetMinX + width - 18 - btnW/2
	y := sheetMinY + 18 + 35 + 18 + btnH/2
	return x, y
}
