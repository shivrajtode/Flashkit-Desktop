package ui

import (
	"bytes"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"gioui.org/gpu/headless"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"flashkit-desktop/internal/engine"
	"flashkit-desktop/internal/settings"
)

// The About / Buy Me a Coffee feature carries NO payment number,
// UPI ID or payment link: Shiva sends his payment QR image
// separately and it is embedded then. These tests pin that down.

func TestAvatarURL(t *testing.T) {
	if AvatarURL != "https://avatars.githubusercontent.com/shivrajtode" {
		t.Fatalf("AvatarURL = %q, want the live GitHub avatar URL", AvatarURL)
	}
}

func TestAvatarFallbackDecodes(t *testing.T) {
	img, _ := avatarImage()
	if img == nil {
		t.Fatal("no avatar image loaded (embedded fallback missing?)")
	}
	b := img.Bounds()
	if b.Dx() < 100 || b.Dy() < 100 {
		t.Fatalf("avatar too small: %dx%d", b.Dx(), b.Dy())
	}
	// The embedded fallback is Shiva's real 460x460 GitHub photo.
	if b.Dx() != 460 || b.Dy() != 460 {
		t.Fatalf("avatar size = %dx%d, want 460x460", b.Dx(), b.Dy())
	}
}

func TestFetchCoffeeQR(t *testing.T) {
	// A tiny valid PNG served by a local test server.
	pngData := func() []byte {
		img := image.NewRGBA(image.Rect(0, 0, 20, 20))
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatalf("encode test PNG: %v", err)
		}
		return buf.Bytes()
	}()
	mux := http.NewServeMux()
	mux.HandleFunc("/qr.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngData)
	})
	mux.HandleFunc("/missing.png", func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	})
	mux.HandleFunc("/broken.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("not an image"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	// Live QR served: ready with the image.
	if img, st := fetchCoffeeQR(srv.URL + "/qr.png"); st != qrReady || img == nil {
		t.Fatalf("live QR: state=%v img nil=%v, want ready with image", st, img == nil)
	}
	// 404: QR not published yet — placeholder, not the offline message.
	if _, st := fetchCoffeeQR(srv.URL + "/missing.png"); st != qrNotPublished {
		t.Fatalf("404: state=%v, want qrNotPublished", st)
	}
	// 200 but not an image: failed fetch — offline message, never a broken image.
	if _, st := fetchCoffeeQR(srv.URL + "/broken.png"); st != qrOffline {
		t.Fatalf("broken image: state=%v, want qrOffline", st)
	}
	// Unreachable host: offline.
	if _, st := fetchCoffeeQR("http://127.0.0.1:1/qr.png"); st != qrOffline {
		t.Fatalf("unreachable: state=%v, want qrOffline", st)
	}
	// Forced-offline hook: offline even though the server is up.
	t.Setenv("FLASHKIT_COFFEE_OFFLINE", "1")
	if _, st := fetchCoffeeQR(srv.URL + "/qr.png"); st != qrOffline {
		t.Fatalf("forced offline: state=%v, want qrOffline", st)
	}
}

// TestCoffeeDialogOffline pins the rule Shiva asked for: when
// offline the dialog shows the connect-to-internet message and
// NO QR image — not embedded, not cached, not stale. The fetch
// that produced the offline state must leave the image nil.
func TestCoffeeDialogOffline(t *testing.T) {
	if CoffeeOfflineMessage != "Please connect to the internet to view the QR code." {
		t.Fatalf("offline message = %q, want the exact connect message", CoffeeOfflineMessage)
	}
	t.Setenv("FLASHKIT_COFFEE_OFFLINE", "1")
	img, st := fetchCoffeeQR("https://example.invalid/qr.png")
	if st != qrOffline || img != nil {
		t.Fatalf("offline fetch: state=%v img nil=%v, want qrOffline with no image", st, img == nil)
	}
	// Simulate the dialog state after an offline fetch and check
	// the dialog still builds with a single Close button.
	coffeeMu.Lock()
	coffeeState = qrOffline
	coffeeImg = nil
	coffeeMu.Unlock()
	a := NewApp(engine.New(), settings.Defaults())
	d := a.coffeeDialog()
	if d.Title != CoffeeDialogTitle || len(d.Buttons) != 1 || d.Buttons[0].Label != "Close" {
		t.Fatalf("offline dialog = %+v, want the coffee dialog with one Close button", d)
	}
	// The QR slot must never fall back to a cached file: there is
	// no QR cache on disk by design.
	if _, err := os.Stat("coffee-qr.png"); err == nil {
		t.Fatal("unexpected coffee-qr.png cache file next to the tests")
	}
}

func TestCoffeeDialogPlaceholder(t *testing.T) {
	a := NewApp(engine.New(), settings.Defaults())
	d := a.coffeeDialog()
	if d.Title != CoffeeDialogTitle {
		t.Fatalf("dialog title = %q, want %q", d.Title, CoffeeDialogTitle)
	}
	if len(d.Buttons) != 1 || d.Buttons[0].Label != "Close" {
		t.Fatalf("dialog buttons = %+v, want a single Close button", d.Buttons)
	}
	if !strings.Contains(CoffeeQRPlaceholder, "QR code") {
		t.Fatalf("QR placeholder text = %q, want it to name the QR slot", CoffeeQRPlaceholder)
	}
	if !strings.Contains(CoffeeDialogBody, "any amount") {
		t.Fatalf("dialog body = %q, want it to say any amount", CoffeeDialogBody)
	}
	// No payment number anywhere in the feature: not in the
	// constants, not in the dialog, not in the source files.
	// (Checked with a phone-number pattern, not by writing the
	// number itself anywhere in this codebase.)
	phoneLike := regexp.MustCompile(`\+[0-9][0-9 ]{7,}`)
	for _, s := range []string{CoffeeQRPlaceholder, CoffeeDialogBody, CoffeeDialogTitle, AboutTagline} {
		if phoneLike.MatchString(s) {
			t.Fatalf("phone-like text leaked into About text: %q", s)
		}
	}
	for _, f := range []string{"about.go", "settings.go"} {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("read %s: %v", f, err)
		}
		if phoneLike.MatchString(string(data)) {
			t.Fatalf("phone-like text found in %s", f)
		}
	}
}

// TestHeadlessAbout renders the About card alone (dark + light) and
// the Buy Me a Coffee dialog, saving PNGs for eyeballing. Gated on
// FLASHKIT_HEADLESS_TEST=1 like the other render tests; the PNG
// directory comes from FLASHKIT_HEADLESS_PNG_DIR (default /tmp).
func TestHeadlessAbout(t *testing.T) {
	if os.Getenv("FLASHKIT_HEADLESS_TEST") == "" {
		t.Skip("set FLASHKIT_HEADLESS_TEST=1 to run the GPU render test")
	}
	dir := os.Getenv("FLASHKIT_HEADLESS_PNG_DIR")
	if dir == "" {
		dir = "/tmp"
	}
	renderAbout := func(theme string, out string) *image.RGBA {
		w, err := headless.NewWindow(1000, 520)
		if err != nil {
			t.Fatalf("headless window: %v", err)
		}
		defer w.Release()
		s := settings.Defaults()
		s.Theme = theme
		a := NewApp(engine.New(), s)
		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(1000, 520)),
			Now:         time.Now(),
		}
		layoutAboutCard(gtx, a)
		if err := w.Frame(&ops); err != nil {
			t.Fatalf("frame %s: %v", theme, err)
		}
		img := image.NewRGBA(image.Rect(0, 0, 1000, 520))
		if err := w.Screenshot(img); err != nil {
			t.Fatalf("screenshot %s: %v", theme, err)
		}
		f, err := os.Create(dir + "/" + out)
		if err == nil {
			_ = png.Encode(f, img)
			_ = f.Close()
		}
		return img
	}
	for _, tc := range []struct{ theme, out string }{
		{"dark", "about_dark.png"},
		{"light", "about_light.png"},
	} {
		img := renderAbout(tc.theme, tc.out)
		// Avatar circle: centred at x=500, top inset 24 + 52.
		// Its centre pixel must be a photo pixel — not the flat
		// background and not the amber ring.
		c := img.RGBAAt(500, 76)
		bg := DarkPalette.Bg
		if tc.theme == "light" {
			bg = LightPalette.Bg
		}
		if c.R == bg.R && c.G == bg.G && c.B == bg.B {
			t.Errorf("%s: avatar centre is background colour %v — photo not drawn", tc.theme, c)
		}
		// The one ring: top of the circle (y≈25) must be amber.
		ring := img.RGBAAt(500, 25)
		if !(ring.R > 150 && ring.G > 60 && ring.G < 200 && ring.B < 80) {
			t.Errorf("%s: ring pixel at (500,25) = %v, want amber", tc.theme, ring)
		}
		// The photo must vary across the circle (a real photo,
		// not a flat fill): sample a few points inside it.
		seen := map[[3]uint8]bool{}
		for _, p := range [][2]int{{470, 60}, {500, 76}, {530, 90}, {490, 100}, {515, 60}} {
			px := img.RGBAAt(p[0], p[1])
			seen[[3]uint8{px.R, px.G, px.B}] = true
		}
		if len(seen) < 3 {
			t.Errorf("%s: avatar circle looks flat (%d distinct colours), want a photo", tc.theme, len(seen))
		}
	}

	// Buy Me a Coffee dialog, dark.
	{
		w, err := headless.NewWindow(1000, 680)
		if err != nil {
			t.Fatalf("headless window (dialog): %v", err)
		}
		defer w.Release()
		a := NewApp(engine.New(), settings.Defaults())
		a.OpenDialog(a.coffeeDialog())
		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(1000, 680)),
			Now:         time.Now(),
		}
		a.Layout(gtx)
		if err := w.Frame(&ops); err != nil {
			t.Fatalf("frame (dialog): %v", err)
		}
		img := image.NewRGBA(image.Rect(0, 0, 1000, 680))
		if err := w.Screenshot(img); err != nil {
			t.Fatalf("screenshot (dialog): %v", err)
		}
		f, err := os.Create(dir + "/about_coffee_dialog.png")
		if err == nil {
			_ = png.Encode(f, img)
			_ = f.Close()
		}
		// The dialog sheet is centred: its middle must not be the
		// flat window background.
		c := img.RGBAAt(500, 340)
		if c.R == 0x17 && c.G == 0x18 && c.B == 0x1A {
			t.Errorf("dialog centre is window background — dialog not drawn")
		}
	}
}
