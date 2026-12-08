package ui

import (
	"os"
	"path/filepath"
	"testing"
)

// Regression test for a live bug found 2026-12-06: the Storage tab's
// Up button did not navigate on the Linux twin under Xvfb (row
// double-clicks worked, the header Up/Home buttons did nothing).
// The harness injects pointer events exactly as the live window
// does, so a click at the button's drawn position must navigate.
func TestStorageUpButtonNavigates(t *testing.T) {
	h := newTestHarness(t)
	sub := filepath.Join(t.TempDir(), "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	h.app.storage.path = sub
	h.app.storage.loaded = false
	h.app.tabBar.Selected = int(TabStorage)
	h.frame()
	if h.app.storage.path != sub {
		t.Fatalf("storage did not start at %s (at %s)", sub, h.app.storage.path)
	}

	// Programmatic click first: the action itself must work.
	h.app.storage.upBtn.Click.Click()
	h.frame()
	if h.app.storage.path != filepath.Dir(sub) {
		t.Fatalf("programmatic Up click: path = %s, want %s", h.app.storage.path, filepath.Dir(sub))
	}

	// Geometry: go back down with a row double-click, then click
	// the Up button at its drawn position.
	h.app.storage.path = filepath.Dir(sub)
	h.app.storage.loaded = false
	h.frame()
	// Find the "sub" row and double-click it.
	idx := -1
	for i, e := range h.app.storage.entries {
		if e.Name() == "sub" {
			idx = i
			break
		}
	}
	if idx < 0 {
		t.Fatalf("sub folder not listed: %+v", h.app.storage.entries)
	}
	// Rows start below the header; row height is ~40px. Click the
	// row twice (double-click) at x=100. The "sub" folder is EMPTY:
	// double-clicking into it used to panic the app (the row loop
	// read s.entries[i] after the synchronous refresh had replaced
	// the listing with an empty slice), so this step is also the
	// regression test for that crash.
	rowY := storageRowY(t, h, idx)
	h.clickAt(100, rowY)
	h.clickAt(100, rowY)
	h.frame()
	if h.app.storage.path != sub {
		t.Fatalf("row double-click did not enter sub (path %s)", h.app.storage.path)
	}

	// Now click the Up button at its drawn position.
	upX, upY := storageUpButtonCenter(t, h)
	h.clickAt(upX, upY)
	h.frame()
	if h.app.storage.path != filepath.Dir(sub) {
		t.Fatalf("click at Up button (%d,%d) did not navigate: path = %s, want %s", upX, upY, h.app.storage.path, filepath.Dir(sub))
	}
}

// storageUpButtonCenter rebuilds the Up button's drawn centre from
// the layout: content inset Top 16 / Left 20, title row (20sp) then
// a 10dp spacer, then the 30px Small button row. The button width
// comes from its laid-out rect.
func storageUpButtonCenter(t *testing.T, h *testHarness) (int, int) {
	t.Helper()
	w := h.app.storage.upBtn.Rect().Dx()
	if w <= 0 {
		t.Fatalf("Up button has no laid-out size: %+v", h.app.storage.upBtn.Rect())
	}
	// Title row height for 20sp text at PxPerDp=1 is ~26px.
	y := 16 + 26 + 10 + 15
	return 20 + w/2, y
}

// storageRowY returns the y of the i-th storage row: header (title
// + spacer + button row 30 + spacer 12 + push row 30 + spacer 12)
// then the card inset 8 + 10 inset, rows ~40px tall.
func storageRowY(t *testing.T, h *testHarness, i int) int {
	t.Helper()
	header := 16 + 26 + 10 + 30 + 12 + 30 + 12
	return header + 8 + 10 + 20 + i*40
}
