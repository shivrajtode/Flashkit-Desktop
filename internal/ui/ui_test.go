package ui

import (
	"encoding/json"
	"math"
	"testing"

	"flashkit-desktop/internal/settings"
)

// Smoke checks for the pure-logic parts of the UI package (no window
// needed): springs, theme construction, settings round-trip.

func TestSpringSettles(t *testing.T) {
	s := NewSpring(0)
	s.SetTarget(1)
	moving := true
	for i := 0; i < 600 && moving; i++ {
		moving = s.Update(1.0 / 60)
	}
	if math.Abs(s.Value-1) > 0.001 {
		t.Fatalf("spring did not settle at target: got %v", s.Value)
	}
	// Re-targetable from the current value (interruptible).
	s.SetTarget(0)
	s.Update(1.0 / 60)
	if s.Value >= 1 {
		t.Fatalf("spring did not move toward new target: %v", s.Value)
	}
}

func TestSpringSnap(t *testing.T) {
	s := NewSpring(0.5)
	s.SetTarget(1)
	s.Set(0.25)
	if s.Value != 0.25 || s.Target != 0.25 || s.Velocity != 0 {
		t.Fatalf("Set did not snap: %+v", s)
	}
}

func TestThemePalettes(t *testing.T) {
	s := settings.Defaults()
	s.Theme = "dark"
	dark := NewTheme(s)
	if dark.Palette().Text.A == 0 {
		t.Fatal("dark palette text is transparent")
	}
	s.Theme = "light"
	light := NewTheme(s)
	if light.Palette().Text == dark.Palette().Text {
		t.Fatal("light and dark palettes have the same text colour")
	}
	// Flat neutral backgrounds: dark charcoal, light warm grey.
	dbg := dark.Palette().Bg
	if dbg.R != 0x17 || dbg.G != 0x18 || dbg.B != 0x1A {
		t.Fatalf("dark background wrong: %+v (want #17181A)", dbg)
	}
	lbg := light.Palette().Bg
	if lbg.R != 0xF4 || lbg.G != 0xF4 || lbg.B != 0xF2 {
		t.Fatalf("light background wrong: %+v (want #F4F4F2)", lbg)
	}
	// The accent is amber, never purple/blue: R > G > B in both modes.
	for name, p := range map[string]Palette{"dark": dark.Palette(), "light": light.Palette()} {
		a := p.Accent
		if !(a.R > a.G && a.G > a.B) {
			t.Fatalf("%s accent is not amber: %+v", name, a)
		}
		if a.B > 0x40 {
			t.Fatalf("%s accent has too much blue: %+v", name, a)
		}
	}
	// Reduce Transparency makes selection highlights stronger
	// (default tint alpha is ~0.14*255 ≈ 35; reduced-transparency
	// tint is ~0.30*255 ≈ 76).
	light.ReduceTransparency = true
	if got := light.SelectionTint().A; got <= 60 {
		t.Fatalf("reduced transparency selection tint too weak: %v", got)
	}
}

func TestLowEndThemeDisablesAnimations(t *testing.T) {
	s := settings.Defaults()
	s.Animations = true
	s.LowEnd = true
	th := NewTheme(s)
	if th.Animations {
		t.Fatal("low-end theme still has animations on")
	}
	if !th.LowEnd {
		t.Fatal("low-end theme lost the LowEnd flag")
	}
	s.LowEnd = false
	if th := NewTheme(s); !th.Animations {
		t.Fatal("animations off even though LowEnd is off")
	}
	// JSON round-trip keeps LowEnd.
	s.LowEnd = true
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var back settings.Settings
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if !back.LowEnd {
		t.Fatal("LowEnd lost in JSON round-trip")
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	s := settings.Defaults()
	s.Theme = "light"
	s.GlassOpaque = true
	s.LastDir = "/tmp"
	if err := s.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	loaded := settings.Load()
	if loaded.Theme != "light" || !loaded.GlassOpaque || loaded.LastDir != "/tmp" {
		t.Fatalf("round trip lost values: %+v", loaded)
	}
	if !loaded.Animations {
		t.Fatal("defaults for missing fields were lost")
	}
}
