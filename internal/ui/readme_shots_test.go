package ui

// Screenshot generator for the public README.
// Renders every tab fresh at 1600x1000 (dark), the About card and
// the Buy Me a Coffee dialog with the real live QR (served from the
// repo's assets/coffee-qr.png over a local test server), then saves
// PNGs under docs/screenshots/. Gated on FLASHKIT_HEADLESS_TEST=1
// like the other render tests, so normal `go test` skips it.
// Regenerate after any UI change:
//   VK_ICD_FILENAMES=/usr/share/vulkan/icd.d/lvp_icd.json \
//   FLASHKIT_HEADLESS_TEST=1 go test ./internal/ui/ -run TestReadmeShots -v
// then sharpen: python3 -c (UnsharpMask, see DESIGN.md §10).

import (
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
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

func TestReadmeShots(t *testing.T) {
	if os.Getenv("FLASHKIT_HEADLESS_TEST") == "" {
		t.Skip("set FLASHKIT_HEADLESS_TEST=1 to run the screenshot generator")
	}
	dir := "../../docs/screenshots"
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir screenshots: %v", err)
	}
	shot := func(w, h int, out string, layoutFn func(a *App, gtx layout.Context)) {
		win, err := headless.NewWindow(w, h)
		if err != nil {
			t.Fatalf("headless window %s: %v", out, err)
		}
		defer win.Release()
		a := NewApp(engine.New(), settings.Defaults())
		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(w, h)),
			Now:         time.Now(),
		}
		layoutFn(a, gtx)
		if err := win.Frame(&ops); err != nil {
			t.Fatalf("frame %s: %v", out, err)
		}
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		if err := win.Screenshot(img); err != nil {
			t.Fatalf("screenshot %s: %v", out, err)
		}
		f, err := os.Create(dir + "/" + out)
		if err != nil {
			t.Fatalf("create %s: %v", out, err)
		}
		_ = png.Encode(f, img)
		_ = f.Close()
		t.Logf("wrote %s (%dx%d)", out, w, h)
	}

	// All five tabs, dark, 1600x1000.
	tabs := []struct {
		name string
		idx  int
		out  string
	}{
		{"home", 0, "home.png"},
		{"files", 1, "files.png"},
		{"storage", 2, "storage.png"},
		{"console", 3, "console.png"},
		{"settings", 4, "settings.png"},
	}
	for _, tc := range tabs {
		tc := tc
		shot(1600, 1000, tc.out, func(a *App, gtx layout.Context) {
			a.tabBar.Selected = tc.idx
			a.Layout(gtx)
		})
	}

	// About card alone, 1280x520 (tight frame, no empty card).
	shot(1280, 520, "about.png", func(a *App, gtx layout.Context) {
		layoutAboutCard(gtx, a)
	})

	// Coffee dialog with the REAL QR, served locally.
	qrData, err := os.ReadFile("../../assets/coffee-qr.png")
	if err != nil {
		t.Fatalf("read coffee-qr.png: %v", err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(qrData)
	}))
	defer srv.Close()
	oldURL := coffeeQRURL
	coffeeQRURL = srv.URL + "/coffee-qr.png"
	defer func() { coffeeQRURL = oldURL }()
	shot(1280, 800, "coffee.png", func(a *App, gtx layout.Context) {
		a.openCoffeeDialog()
		// Wait for the live fetch to land before framing.
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if st, _ := coffeeQRStatus(); st == qrReady {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		if st, _ := coffeeQRStatus(); st != qrReady {
			t.Fatalf("coffee QR never became ready (state=%v)", st)
		}
		a.Layout(gtx)
	})
}
