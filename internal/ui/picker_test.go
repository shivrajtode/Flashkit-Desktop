package ui

import (
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"
)

// pickerRowCenter returns the centre of picker row i when the picker
// content is laid out directly in a full 1100x750 context (no dialog
// around it): path row, 8dp spacer, card with 6dp inset, rows of
// 8dp inset + 18dp content = 34dp each.
func pickerRowCenter(i int) (int, int) {
	return 550, 15 + 8 + 6 + 8 + 9 + i*34
}

func newPickerHarness(t *testing.T, root string) (*testHarness, *pickerState) {
	t.Helper()
	h := newTestHarness(t)
	p := &pickerState{
		opts:     PickerOptions{Title: "test", StartDir: root},
		path:     root,
		selected: -1,
		list:     widget.List{List: layout.List{Axis: layout.Vertical}},
		upBtn:    GlassButton{Label: "Up", Glyph: GlyphFolderUp, Small: true},
	}
	p.refresh()
	return h, p
}

// layoutPicker lays the picker content out directly (not inside a
// dialog) in the harness context, so clicks route to its rows.
func layoutPicker(h *testHarness, p *pickerState) {
	h.t.Helper()
	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Source:      h.router.Source(),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(1100, 750)),
		Now:         time.Now(),
	}
	p.layout(gtx, h.app)
	h.router.Frame(&ops)
}

// TestPickerDoubleClickRefreshesEntries is a regression test for a
// live bug (2026-12-06): double-clicking a folder entered it (the
// path bar updated) but the entry list still showed the previous
// folder's entries, because refresh() ran at the start of layout,
// before the click handler changed the path, and no later frame was
// guaranteed. Entering a folder must refresh the list in the same
// frame.
func TestPickerDoubleClickRefreshesEntries(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "inner.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "top.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	h, p := newPickerHarness(t, root)
	layoutPicker(h, p) // frame 1: builds row clickables
	if len(p.entries) != 2 {
		t.Fatalf("root entries = %d, want 2 (sub + top.txt)", len(p.entries))
	}
	// "sub" sorts before "top.txt" (directories first).
	x, y := pickerRowCenter(0)
	h.now += 100 * time.Millisecond
	pos := f32.Pt(float32(x), float32(y))
	h.router.Queue(
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, PointerID: 1, Buttons: pointer.ButtonPrimary, Position: pos, Time: h.now},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, PointerID: 1, Position: pos, Time: h.now + 10*time.Millisecond},
	)
	layoutPicker(h, p) // frame 2: single click selects row 0
	if p.selected != 0 {
		t.Fatalf("single click selected %d, want 0", p.selected)
	}
	h.now += 100 * time.Millisecond
	pos = f32.Pt(float32(x), float32(y))
	h.router.Queue(
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, PointerID: 1, Buttons: pointer.ButtonPrimary, Position: pos, Time: h.now},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, PointerID: 1, Position: pos, Time: h.now + 10*time.Millisecond},
	)
	layoutPicker(h, p) // frame 3: double-click enters sub
	if p.path != sub {
		t.Fatalf("path = %q, want %q", p.path, sub)
	}
	// The entries must already be the subfolder's, in this same
	// frame — no later frame is guaranteed.
	if len(p.entries) != 1 || p.entries[0].Name() != "inner.txt" {
		names := make([]string, len(p.entries))
		for i, e := range p.entries {
			names[i] = e.Name()
		}
		t.Fatalf("entries after entering sub = %v, want [inner.txt]", names)
	}

	// Up returns to the root folder and refreshes its entries in
	// the same frame. The Up button is the Rigid child at the right
	// end of the path row (30dp tall).
	h.now += 100 * time.Millisecond
	pos = f32.Pt(1063, 15)
	h.router.Queue(
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, PointerID: 1, Buttons: pointer.ButtonPrimary, Position: pos, Time: h.now},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, PointerID: 1, Position: pos, Time: h.now + 10*time.Millisecond},
	)
	layoutPicker(h, p)
	if p.path != root {
		t.Fatalf("path after Up = %q, want %q", p.path, root)
	}
	if len(p.entries) != 2 {
		t.Fatalf("entries after Up = %d, want 2 (sub + top.txt)", len(p.entries))
	}
}
