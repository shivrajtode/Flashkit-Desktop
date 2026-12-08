package ui

import (
	"image"
	"image/png"
	"os"
	"testing"
	"time"

	"gioui.org/gpu/headless"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"flashkit-desktop/internal/engine"
	"flashkit-desktop/internal/settings"
)

// TestHeadlessRender renders one full frame into a headless GPU
// window and checks the pixels. It needs a GPU backend (lavapipe on
// this VM) and is skipped unless FLASHKIT_HEADLESS_TEST=1.
//
// Run with:
//
//	VK_ICD_FILENAMES=/usr/share/vulkan/icd.d/lvp_icd.json \
//	FLASHKIT_HEADLESS_TEST=1 go test ./internal/ui/ -run TestHeadlessRender -v
func TestHeadlessRender(t *testing.T) {
	if os.Getenv("FLASHKIT_HEADLESS_TEST") == "" {
		t.Skip("set FLASHKIT_HEADLESS_TEST=1 to run the GPU render test")
	}
	w, err := headless.NewWindow(1100, 750)
	if err != nil {
		t.Fatalf("headless window: %v", err)
	}
	defer w.Release()

	a := NewApp(engine.New(), settings.Defaults())
	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(1100, 750)),
		Now:         time.Now(),
	}
	a.Layout(gtx)
	if err := w.Frame(&ops); err != nil {
		t.Fatalf("frame: %v", err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 1100, 750))
	if err := w.Screenshot(img); err != nil {
		t.Fatalf("screenshot: %v", err)
	}
	if out := os.Getenv("FLASHKIT_HEADLESS_PNG"); out != "" {
		f, err := os.Create(out)
		if err == nil {
			_ = png.Encode(f, img)
			_ = f.Close()
		}
	}
	at := func(x, y int) [4]uint8 {
		c := img.RGBAAt(x, y)
		return [4]uint8{c.R, c.G, c.B, c.A}
	}
	t.Logf("top-left (30,30): %v", at(30, 30))
	t.Logf("background margin (10,400): %v", at(10, 400))
	t.Logf("tab bar (550,710): %v", at(550, 710))
	// Dark-mode background: flat charcoal #17181A, opaque.
	// (10,400) is in the left margin, outside all content.
	c := img.RGBAAt(10, 400)
	if c.A != 0xFF {
		t.Errorf("background not opaque at (10,400): %v", at(10, 400))
	}
	if c.R != 0x17 || c.G != 0x18 || c.B != 0x1A {
		t.Errorf("background wrong at (10,400): %v (want flat #17181A)", at(10, 400))
	}
	// The device panel (flat steel-grey surface) must be drawn.
	card := img.RGBAAt(1000, 100)
	if card.A != 0xFF {
		t.Errorf("device panel not drawn at (1000,100): %v", at(1000, 100))
	}
	if card.R != 0x1F || card.G != 0x21 || card.B != 0x24 {
		t.Errorf("device panel wrong colour at (1000,100): %v (want flat #1F2124)", at(1000, 100))
	}
}

// TestHeadlessRenderTabs renders every tab once and saves PNGs for
// eyeballing (FLASHKIT_HEADLESS_PNG_DIR, default /tmp). It only
// asserts that each frame draws something non-transparent.
func TestHeadlessRenderTabs(t *testing.T) {
	if os.Getenv("FLASHKIT_HEADLESS_TEST") == "" {
		t.Skip("set FLASHKIT_HEADLESS_TEST=1 to run the GPU render test")
	}
	dir := os.Getenv("FLASHKIT_HEADLESS_PNG_DIR")
	if dir == "" {
		dir = "/tmp"
	}
	names := []string{"home", "files", "storage", "console", "settings"}
	for i, name := range names {
		w, err := headless.NewWindow(1100, 750)
		if err != nil {
			t.Fatalf("headless window: %v", err)
		}
		a := NewApp(engine.New(), settings.Defaults())
		a.tabBar.Selected = i
		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(1100, 750)),
			Now:         time.Now(),
		}
		a.Layout(gtx)
		if err := w.Frame(&ops); err != nil {
			w.Release()
			t.Fatalf("frame %s: %v", name, err)
		}
		img := image.NewRGBA(image.Rect(0, 0, 1100, 750))
		if err := w.Screenshot(img); err != nil {
			w.Release()
			t.Fatalf("screenshot %s: %v", name, err)
		}
		w.Release()
		f, err := os.Create(dir + "/tab_" + name + ".png")
		if err == nil {
			_ = png.Encode(f, img)
			_ = f.Close()
		}
		// Count non-transparent pixels in the content area.
		opaque := 0
		for y := 20; y < 660; y += 7 {
			for x := 20; x < 1080; x += 7 {
				if img.RGBAAt(x, y).A > 0 {
					opaque++
				}
			}
		}
		t.Logf("tab %s: %d opaque samples", name, opaque)
		if opaque < 100 {
			t.Errorf("tab %s looks empty (%d opaque samples)", name, opaque)
		}
	}

	// Light mode: render the home tab once so the pale palette can
	// be eyeballed (saved as tab_light_home.png).
	{
		w, err := headless.NewWindow(1100, 750)
		if err != nil {
			t.Fatalf("headless window (light): %v", err)
		}
		s := settings.Defaults()
		s.Theme = "light"
		a := NewApp(engine.New(), s)
		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(1100, 750)),
			Now:         time.Now(),
		}
		a.Layout(gtx)
		if err := w.Frame(&ops); err != nil {
			w.Release()
			t.Fatalf("frame light home: %v", err)
		}
		img := image.NewRGBA(image.Rect(0, 0, 1100, 750))
		if err := w.Screenshot(img); err != nil {
			w.Release()
			t.Fatalf("screenshot light home: %v", err)
		}
		w.Release()
		f, err := os.Create(dir + "/tab_light_home.png")
		if err == nil {
			_ = png.Encode(f, img)
			_ = f.Close()
		}
		c := img.RGBAAt(10, 400)
		if c.R < 150 || c.G < 150 || c.B < 150 {
			t.Errorf("light background looks dark at (10,400): %v", c)
		}
		if c.R != 0xF4 || c.G != 0xF4 || c.B != 0xF2 {
			t.Errorf("light background wrong at (10,400): %v (want flat #F4F4F2)", c)
		}
	}
}
