package ui

import (
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"
)

// TestPickerDoubleClickKeepsFollowUpDialog is a regression test for a
// live bug found 2026-12-06: double-clicking a file in the picker
// closed the picker but the follow-up dialog its OnPick opened (the
// Sideload confirm) never appeared. The double-click handler called
// pick() — which opens the new dialog, replacing a.dialog — and then
// closed a.dialog, which was now the NEW dialog. The picker must
// close only its own dialog.
func TestPickerDoubleClickKeepsFollowUpDialog(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "test-rom.zip"), []byte("zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := newTestHarness(t)
	opened := false
	OpenPicker(h.app, PickerOptions{
		Title:    "Pick a ROM",
		StartDir: dir,
		Filter:   []string{".zip"},
		OnPick: func(path string) {
			opened = true
			h.app.OpenDialog(NewDialog("Sideload ROM", image.Rectangle{}, unit.Dp(520),
				func(gtx layout.Context, a *App) layout.Dimensions {
					return DrawLabel(gtx, a.Theme, "Confirm sideload.", TypeBody, font.Normal, a.Theme.Palette().Text)
				},
				[]DialogButton{
					{Label: "Cancel"},
					{Label: "Sideload", Primary: true, OnClick: func(a *App) bool { return false }},
				}))
		},
	})
	h.frame()
	dlg := h.app.dialog
	if dlg == nil || dlg.height <= 0 {
		t.Fatal("picker dialog did not open")
	}
	// The picker rows sit inside the dialog: title (53) + content
	// inset (18) + path row (30) + spacer (8) + card inset (6), rows
	// 34 tall. Scan y around the first row's centre; the two rapid
	// clicks must land on the same row within the 400ms double-click
	// window (the harness frames run in a few ms of real time).
	sheetTop := (750 - dlg.height) / 2
	for y := sheetTop + 120; y <= sheetTop+145 && !opened; y += 4 {
		h.clickAt(550, y)
		h.clickAt(550, y)
	}
	h.frame()
	if !opened {
		t.Fatal("double-clicking the zip did not run OnPick (row position not found?)")
	}
	if h.app.dialog == nil || h.app.dialog.Title != "Sideload ROM" {
		t.Fatalf("double-click pick closed the follow-up dialog: dialog=%+v", h.app.dialog)
	}
}

// Regression test: the picker's double-click used to match by ROW
// INDEX. If the listing refreshed between the two clicks (a new
// folder appearing above), the same index was a different entry and
// the second click entered or picked the wrong one. Double-clicks
// now match by entry NAME, so a refreshed row is treated as a
// single click (select), not a double-click (enter/pick).
func TestPickerDoubleClickMatchesByName(t *testing.T) {
	h := newTestHarness(t)
	dir := t.TempDir()
	for _, name := range []string{"aaa", "zzz"} {
		if err := os.MkdirAll(filepath.Join(dir, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	p := &pickerState{path: dir, selected: -1,
		list:  widget.List{List: layout.List{Axis: layout.Vertical}},
		upBtn: GlassButton{Label: "Up", Glyph: GlyphFolderUp, Small: true}}
	p.refresh()
	h.app.OpenDialog(NewDialog("Pick", image.Rectangle{}, unit.Dp(560),
		func(gtx layout.Context, a *App) layout.Dimensions {
			return p.layout(gtx, a)
		},
		[]DialogButton{{Label: "Cancel"}}))
	h.frame()
	if len(p.entries) != 2 || p.entries[0].Name() != "aaa" {
		t.Fatalf("picker entries = %v, want [aaa zzz]", p.entries)
	}

	// Find row 0's y by scanning: click until row 0 selects.
	upX, upY := pickerUpButtonCenter(t, h, p)
	rowY := -1
	for y := upY + 20; y < upY+200; y += 4 {
		h.clickAt(upX, y)
		h.frame()
		if p.selected == 0 {
			rowY = y
			break
		}
	}
	if rowY < 0 {
		t.Fatal("could not find picker row 0 by scanning")
	}
	// Reset the click state left by the scan.
	p.lastClick = time.Time{}
	p.lastClickName = ""
	p.selected = -1

	// First click on row 0 ("aaa") selects it.
	h.clickAt(upX, rowY)
	h.frame()
	if p.selected != 0 || p.lastClickName != "aaa" {
		t.Fatalf("first click: selected=%d lastClickName=%q, want 0/aaa", p.selected, p.lastClickName)
	}

	// A new folder appears above it and the listing refreshes.
	if err := os.MkdirAll(filepath.Join(dir, "000"), 0o755); err != nil {
		t.Fatal(err)
	}
	p.refresh()
	h.frame()
	if len(p.entries) != 3 || p.entries[0].Name() != "000" {
		t.Fatalf("entries after refresh = %v, want [000 aaa zzz]", p.entries)
	}

	// Second click on the same row — now "000" — within 400ms.
	// By name this is a different entry, so it must only select,
	// not enter the folder.
	h.clickAt(upX, rowY)
	h.frame()
	if p.path != dir {
		t.Fatalf("second click entered a folder: path = %s, want %s (unchanged)", p.path, dir)
	}
	if p.selected != 0 {
		t.Fatalf("second click: selected=%d, want 0", p.selected)
	}
}
