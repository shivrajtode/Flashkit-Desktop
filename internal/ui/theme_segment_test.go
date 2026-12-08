package ui

import (
	"testing"
)

// The theme segmented control in Settings > Appearance must switch the
// theme when a segment is clicked and persist it. (Regression: the
// control was once suspected dead — the cause was a mis-aimed click
// about 20px above the control. The Light segment centre in the
// 1100x750 test layout is (985, 267); verify against the rendered
// layout if this test starts failing.)
func TestThemeSegmentSwitchesTheme(t *testing.T) {
	h := newTestHarness(t)
	h.app.tabBar.Selected = int(TabSettings)
	h.frame()
	s := &h.app.settings
	if s.themeSeg.Selected != 1 {
		t.Fatalf("initial Selected = %d, want 1 (Dark)", s.themeSeg.Selected)
	}
	h.clickAt(985, 267) // Light segment centre.
	if s.themeSeg.Selected != 0 {
		t.Fatalf("after Light click Selected = %d, want 0", s.themeSeg.Selected)
	}
	h.frame()
	if h.app.Settings.Theme != "light" {
		t.Fatalf("theme = %q, want %q", h.app.Settings.Theme, "light")
	}
	h.clickAt(1050, 267) // Dark segment centre.
	if s.themeSeg.Selected != 1 {
		t.Fatalf("after Dark click Selected = %d, want 1", s.themeSeg.Selected)
	}
	h.frame()
	if h.app.Settings.Theme != "dark" {
		t.Fatalf("theme = %q, want %q", h.app.Settings.Theme, "dark")
	}
}
