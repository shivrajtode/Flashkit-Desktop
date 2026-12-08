// About section: Shiva's GitHub profile picture (live, with an
// embedded copy as fallback) and the Buy Me a Coffee dialog.
//
// The profile picture is fetched live from GitHub at startup
// (AvatarURL) and refreshed in memory when the download succeeds;
// the embedded copy (avatar.jpg — Shiva's real GitHub avatar,
// downloaded 2026-12-07) is shown from the first frame and whenever
// the machine is offline, so the photo is never a broken image and
// never a placeholder face. A fresh download is also cached in the
// settings folder for the next launch.
//
// Buy Me a Coffee: the QR is LIVE-LOADED from CoffeeQRURL every
// time the dialog opens — it is never embedded in the exe and never
// cached to disk, so Shiva can replace the image at that one URL
// and every user on an old version sees the new QR with no app
// update. When there is no internet the dialog shows NO QR at all
// (not a stale or cached one) and instead says to connect to the
// internet (CoffeeOfflineMessage). There is NO payment number,
// UPI ID or payment link in this code — Shiva sends his payment
// QR image separately and hosts it at CoffeeQRURL. Until that
// image is hosted the dialog shows a clear empty QR placeholder
// and the payment flow is intentionally incomplete.
package ui

import (
	"bytes"
	_ "embed"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"

	"flashkit-desktop/internal/engine"
	"flashkit-desktop/internal/settings"
)

// AvatarURL is Shiva's live GitHub avatar. Verified 2026-12-07:
// it returns his 460x460 JPEG (26,868 bytes).
const AvatarURL = "https://avatars.githubusercontent.com/shivrajtode"

// AboutTagline is the one-line description of the app shown in
// About. Labels only — no chat or conversation content.
const AboutTagline = "Flash ROMs, sideload zips and run adb/fastboot from your PC."

// CoffeeDialogTitle is the Buy Me a Coffee dialog title.
const CoffeeDialogTitle = "Buy me a coffee"

// CoffeeQRPlaceholder is the text inside the empty QR slot. The QR
// image itself arrives later from Shiva; nothing is invented here.
const CoffeeQRPlaceholder = "QR code will appear here"

// CoffeeDialogBody is the text under the QR slot in the dialog.
const CoffeeDialogBody = "Scan the QR code to support FlashKit — any amount you like."

// CoffeeQRURL is the ONE fixed URL the Buy Me a Coffee QR is
// loaded from, live, every time the dialog opens. Shiva hosts his
// payment QR image at this path in his public Flashkit-Desktop repo
// and replaces the file there whenever he wants a new QR — the URL
// never changes, so no app update is needed. Only the repo owner
// can replace that file, so only Shiva can change the QR.
const CoffeeQRURL = "https://raw.githubusercontent.com/shivrajtode/Flashkit-Desktop/main/assets/coffee-qr.png"

// CoffeeOfflineMessage is shown in the QR slot instead of any QR
// whenever the QR cannot be fetched because there is no internet.
// No QR — embedded, cached or stale — is ever shown offline.
const CoffeeOfflineMessage = "Please connect to the internet to view the QR code."

// coffeeQRURL is the URL actually fetched; tests override it with
// a local test server. Production code always uses CoffeeQRURL.
var coffeeQRURL = CoffeeQRURL

// coffeeQRState is what the QR slot shows.
type coffeeQRState int

const (
	qrLoading      coffeeQRState = iota // fetch in progress
	qrReady                             // live QR image downloaded
	qrOffline                           // no internet / fetch failed: show the connect message, no QR
	qrNotPublished                      // online, but no QR hosted at the URL yet: placeholder
)

var (
	coffeeMu    sync.Mutex
	coffeeState coffeeQRState = qrNotPublished
	coffeeImg   image.Image
	coffeeSeq   int // fetch generation; stale fetches are ignored
)

// coffeeQRStatus returns the current QR state and image (nil unless ready).
func coffeeQRStatus() (coffeeQRState, image.Image) {
	coffeeMu.Lock()
	defer coffeeMu.Unlock()
	return coffeeState, coffeeImg
}

// fetchCoffeeQR downloads the QR from url and classifies the
// result. Network errors, timeouts and non-200 responses other
// than 404 mean "offline" (show the connect message, never a
// broken image); 404 means the QR has not been published yet.
// FLASHKIT_COFFEE_OFFLINE=1 forces the offline result — a test
// hook for simulating no internet without touching the network.
func fetchCoffeeQR(url string) (image.Image, coffeeQRState) {
	if os.Getenv("FLASHKIT_COFFEE_OFFLINE") == "1" {
		return nil, qrOffline
	}
	client := &http.Client{Timeout: 8 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return nil, qrOffline
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, qrNotPublished
	}
	if resp.StatusCode != http.StatusOK {
		return nil, qrOffline
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, qrOffline
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, qrOffline
	}
	return img, qrReady
}

// startCoffeeFetch begins a fresh live fetch for the QR. Called
// every time the dialog opens, so a QR changed at the URL is
// picked up and a QR fetched while online is never reused when
// the user is offline later. The image is kept in memory only —
// it is never written to disk, so no stale QR can be shown.
func startCoffeeFetch(a *App) {
	coffeeMu.Lock()
	coffeeSeq++
	seq := coffeeSeq
	coffeeState = qrLoading
	coffeeImg = nil
	coffeeMu.Unlock()
	a.Invalidate()
	go func() {
		img, st := fetchCoffeeQR(coffeeQRURL)
		coffeeMu.Lock()
		if seq == coffeeSeq {
			coffeeState = st
			coffeeImg = img
		}
		coffeeMu.Unlock()
		a.Invalidate()
	}()
}

//go:embed avatar.jpg
var avatarFallback []byte

var (
	avatarMu      sync.Mutex
	avatarImg     image.Image
	avatarLive    bool // true once a live download has replaced the fallback
	avatarFetch   bool // a live fetch has been started this process
	avatarFetched bool // a live fetch has finished (success or fail)
)

// avatarCachePath is where a live download is cached for next launch.
func avatarCachePath() string {
	dir, err := settings.Dir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "avatar.jpg")
}

// decodeAvatar decodes JPEG/PNG avatar bytes.
func decodeAvatar(data []byte) (image.Image, error) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return img, nil
}

// ensureAvatarLoaded loads the avatar once per process: the cached
// live download first, otherwise the embedded fallback (Shiva's real
// photo), and starts one background live fetch to refresh it.
func ensureAvatarLoaded() {
	avatarMu.Lock()
	if avatarImg != nil {
		avatarMu.Unlock()
		return
	}
	// Cached live download wins over the embedded copy.
	if p := avatarCachePath(); p != "" {
		if data, err := os.ReadFile(p); err == nil {
			if img, err := decodeAvatar(data); err == nil {
				avatarImg = img
				avatarLive = true
			}
		}
	}
	if avatarImg == nil {
		if img, err := decodeAvatar(avatarFallback); err == nil {
			avatarImg = img
		}
	}
	started := avatarFetch
	if !started {
		avatarFetch = true
	}
	avatarMu.Unlock()
	if started {
		return
	}
	go fetchAvatarLive()
}

// fetchAvatarLive downloads the avatar from GitHub and, on success,
// replaces the displayed image and caches it for next launch. Any
// failure is silent: the embedded photo stays on screen.
func fetchAvatarLive() {
	defer func() {
		avatarMu.Lock()
		avatarFetched = true
		avatarMu.Unlock()
	}()
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get(AvatarURL)
	if err != nil || resp.StatusCode != http.StatusOK {
		if resp != nil {
			_ = resp.Body.Close()
		}
		return
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	_ = resp.Body.Close()
	if err != nil {
		return
	}
	img, err := decodeAvatar(data)
	if err != nil {
		return
	}
	avatarMu.Lock()
	avatarImg = img
	avatarLive = true
	avatarMu.Unlock()
	if p := avatarCachePath(); p != "" {
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, data, 0o644)
	}
}

// avatarImage returns the current avatar and whether it came from a
// live download (false = embedded fallback photo).
func avatarImage() (image.Image, bool) {
	ensureAvatarLoaded()
	avatarMu.Lock()
	defer avatarMu.Unlock()
	return avatarImg, avatarLive
}

// drawAvatar draws the profile picture as a circle of sizeDp with
// exactly ONE ring around it: a single bold amber stroke. No second
// ring, no glow, no gradient. With no image at all it draws the
// initials "ST" in the same circle.
func drawAvatar(gtx layout.Context, th *Theme, sizeDp unit.Dp) layout.Dimensions {
	pal := th.Palette()
	size := gtx.Dp(sizeDp)
	ringW := gtx.Dp(unit.Dp(3))
	gap := gtx.Dp(unit.Dp(4))
	inner := size - 2*gap
	innerRect := image.Rectangle{
		Min: image.Pt(gap, gap),
		Max: image.Pt(gap+inner, gap+inner),
	}
	// The one ring: a single amber ellipse stroke.
	spec := clip.Ellipse(image.Rectangle{
		Min: image.Pt(ringW/2, ringW/2),
		Max: image.Pt(size-ringW/2, size-ringW/2),
	}).Path(gtx.Ops)
	paint.FillShape(gtx.Ops, pal.Accent, clip.Stroke{Path: spec, Width: float32(ringW)}.Op())
	img, _ := avatarImage()
	if img != nil {
		// Circular picture: clip to the inner ellipse, then draw
		// the image scaled to fit the inner square.
		defer clip.Ellipse(innerRect).Push(gtx.Ops).Pop()
		defer op.Offset(image.Pt(gap, gap)).Push(gtx.Ops).Pop()
		gtx2 := gtx
		gtx2.Constraints = layout.Constraints{
			Min: image.Pt(inner, inner),
			Max: image.Pt(inner, inner),
		}
		widget.Image{
			Src:      paint.NewImageOp(img),
			Fit:      widget.Contain,
			Position: layout.Center,
		}.Layout(gtx2)
	} else {
		// No image: amber disc with initials, centred.
		defer clip.Ellipse(innerRect).Push(gtx.Ops).Pop()
		FillRect(gtx, innerRect, pal.Accent)
		defer op.Offset(image.Pt(gap, gap)).Push(gtx.Ops).Pop()
		gtx2 := gtx
		gtx2.Constraints = layout.Exact(image.Pt(inner, inner))
		layout.Center.Layout(gtx2, func(gtx layout.Context) layout.Dimensions {
			return DrawLabel(gtx, th, "ST", unit.Sp(28), font.SemiBold, pal.AccentText)
		})
	}
	return layout.Dimensions{Size: image.Pt(size, size)}
}

// drawQRSlot draws the QR area for the current state:
//   - ready: the live QR image, scaled to the slot.
//   - offline: NO QR — the connect-to-internet message, wrapped
//     into centred lines inside the bordered slot.
//   - loading / not published: the bordered placeholder box with
//     "QR code will appear here".
//
// The QR image is drawn only from a live fetch; nothing embedded
// or cached is ever drawn here.
func drawQRSlot(gtx layout.Context, th *Theme, sizeDp unit.Dp) layout.Dimensions {
	pal := th.Palette()
	size := gtx.Dp(sizeDp)
	rect := image.Rectangle{Max: image.Pt(size, size)}
	FillRRect(gtx, rect, gtx.Dp(unit.Dp(12)), pal.Surface2)
	StrokeRRect(gtx, rect, gtx.Dp(unit.Dp(12)), 1, pal.Border)
	st, img := coffeeQRStatus()
	if st == qrReady && img != nil {
		gtx2 := gtx
		gtx2.Constraints = layout.Exact(image.Pt(size, size))
		// Pad the image slightly inside the bordered box.
		pad := gtx.Dp(unit.Dp(10))
		inner := image.Rectangle{
			Min: image.Pt(pad, pad),
			Max: image.Pt(size-pad, size-pad),
		}
		defer clip.UniformRRect(inner, gtx.Dp(unit.Dp(8))).Push(gtx.Ops).Pop()
		defer op.Offset(image.Pt(pad, pad)).Push(gtx.Ops).Pop()
		gtx3 := gtx
		gtx3.Constraints = layout.Exact(image.Pt(size-2*pad, size-2*pad))
		widget.Image{
			Src:      paint.NewImageOp(img),
			Fit:      widget.Contain,
			Position: layout.Center,
		}.Layout(gtx3)
		return layout.Dimensions{Size: image.Pt(size, size)}
	}
	// Text content, centred and wrapped to the slot width:
	// the offline message when offline, the placeholder otherwise.
	txt := CoffeeQRPlaceholder
	if st == qrOffline {
		txt = CoffeeOfflineMessage
	} else if st == qrLoading {
		txt = "Loading…"
	}
	lines := wrapText(txt, size-gtx.Dp(unit.Dp(24)))
	gtx2 := gtx
	gtx2.Constraints = layout.Exact(image.Pt(size, size))
	layout.Center.Layout(gtx2, func(gtx layout.Context) layout.Dimensions {
		children := make([]layout.FlexChild, 0, len(lines))
		for _, ln := range lines {
			ln := ln
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return DrawLabelCentered(gtx, th, ln, TypeFootnote, font.Normal, pal.Muted)
			}))
		}
		return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx, children...)
	})
	return layout.Dimensions{Size: image.Pt(size, size)}
}

// wrapText splits txt into lines of at most maxPx wide (measured
// roughly: ~7px per char at footnote size), breaking on spaces.
func wrapText(txt string, maxPx int) []string {
	maxChars := maxPx / 7
	if maxChars < 8 {
		maxChars = 8
	}
	var lines []string
	for len(txt) > maxChars {
		cut := maxChars
		for cut > 0 && txt[cut] != ' ' {
			cut--
		}
		if cut == 0 {
			cut = maxChars
		}
		lines = append(lines, strings.TrimSpace(txt[:cut]))
		txt = strings.TrimSpace(txt[cut:])
	}
	if txt != "" {
		lines = append(lines, txt)
	}
	if len(lines) == 0 {
		lines = []string{""}
	}
	return lines
}

// coffeeDialog builds the Buy Me a Coffee dialog: a live QR slot
// and the support line. One button: Close. There is no number,
// UPI ID or payment link in this dialog. When offline the slot
// shows the connect-to-internet message and the "Scan the QR
// code" line is hidden — there is no QR to scan.
func (a *App) coffeeDialog() *Dialog {
	return NewDialog(CoffeeDialogTitle, image.Rectangle{}, unit.Dp(440),
		func(gtx layout.Context, a *App) layout.Dimensions {
			st, _ := coffeeQRStatus()
			children := []layout.FlexChild{
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return drawQRSlot(gtx, a.Theme, unit.Dp(180))
					})
				}),
			}
			if st != qrOffline {
				children = append(children,
					layout.Rigid(layout.Spacer{Height: unit.Dp(14)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return DrawLabelCentered(gtx, a.Theme, CoffeeDialogBody, TypeBody, font.Normal, a.Theme.Palette().Text)
					}),
				)
			}
			return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx, children...)
		},
		[]DialogButton{{Label: "Close"}})
}

// openCoffeeDialog shows the Buy Me a Coffee dialog and starts a
// fresh live fetch of the QR, so the dialog never shows a QR
// fetched in an earlier (online) session when offline now.
func (a *App) openCoffeeDialog() {
	startCoffeeFetch(a)
	a.OpenDialog(a.coffeeDialog())
}

// layoutAboutCard draws the About section (Material 3 Expressive
// styling, inside the otherwise flat professional app): a large
// rounded card, the circular avatar with its one amber ring, the
// developer name in large type, the GitHub handle, the one-line
// description, the version, and the Buy Me a Coffee button. The
// Credits card below it keeps the existing links.
func layoutAboutCard(gtx layout.Context, a *App) layout.Dimensions {
	s := &a.settings
	pal := a.Theme.Palette()
	return ContentCard(gtx, a.Theme, gtx.Dp(unit.Dp(24)), func(gtx layout.Context) layout.Dimensions {
		return layout.UniformInset(unit.Dp(24)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return drawAvatar(gtx, a.Theme, unit.Dp(104))
					})
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(14)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return DrawLabelCentered(gtx, a.Theme, "Shivraj Tode", unit.Sp(22), font.SemiBold, pal.Text)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return DrawLabelMono(gtx, a.Theme, "@shivrajtode", TypeBody, font.Normal, pal.Muted)
					})
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return DrawLabelCentered(gtx, a.Theme, AboutTagline, TypeBody, font.Normal, pal.Text)
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return DrawLabelCentered(gtx, a.Theme, "FlashKit Desktop · version "+engine.Version, TypeFootnote, font.Normal, pal.Muted)
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(18)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						btn := &s.coffeeBtn
						d := btn.Layout(gtx, a.Theme)
						if btn.Clicked(gtx) {
							a.openCoffeeDialog()
						}
						return d
					})
				}),
			)
		})
	})
}
