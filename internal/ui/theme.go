// Package ui is the Gio interface for FlashKit Desktop.
//
// The look is a professional engineering tool, not a consumer
// showcase: a flat neutral background, solid surfaces, one flat
// amber signal accent, and a real type hierarchy. No gradients, no
// decorative wallpaper, no glass, no glow. Colours come from the
// product — steel grey, ink, fastboot amber — and every visual
// element has to earn its place: if it does not help the user
// understand state or take an action, it is not drawn.
//
// See DESIGN.md §3 for the full spec.
package ui

import (
	"image"
	"image/color"
	"math"
	"time"

	"gioui.org/font"
	"gioui.org/font/gofont"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"

	"flashkit-desktop/internal/settings"
)

// ---------------------------------------------------------------------
// Type scale — a dense tool scale. Screen titles are 20sp semibold;
// section labels 14sp semibold; body 14sp; small labels 12–13sp.
// Console output, serials and paths use Go Mono (DrawLabelMono).
// ---------------------------------------------------------------------

const (
	// TypeTitle is the screen title size.
	TypeTitle unit.Sp = 20
	// TypeHeadline is a 14sp semibold section label.
	TypeHeadline unit.Sp = 14
	// TypeBody is the standard body size.
	TypeBody unit.Sp = 14
	// TypeSubheadline is 13sp.
	TypeSubheadline unit.Sp = 13
	// TypeFootnote is 12sp.
	TypeFootnote unit.Sp = 12
	// TypeCaption is 11sp.
	TypeCaption unit.Sp = 11
)

// ---------------------------------------------------------------------
// Palettes — flat, neutral, product-derived.
//
// Dark: charcoal ink background, steel-grey surfaces, one flat amber
// accent (fastboot orange). Light: flat warm-grey background, white
// surfaces, a darker amber that still reads on white. No purple, no
// blue-violet, no gradients anywhere.
// ---------------------------------------------------------------------

// Palette is the flat colour set for one mode.
type Palette struct {
	Bg         color.NRGBA // flat window background
	Surface    color.NRGBA // flat content surface (panels, lists)
	Surface2   color.NRGBA // raised flat surface (fields, tracks)
	Text       color.NRGBA
	Muted      color.NRGBA // secondary text
	Accent     color.NRGBA // amber signal accent, flat, sparing use
	AccentText color.NRGBA // text drawn on a solid accent fill
	Danger     color.NRGBA
	Success    color.NRGBA
	Border     color.NRGBA // hairline on flat surfaces
}

// LightPalette is the light-mode palette.
var LightPalette = Palette{
	Bg:         color.NRGBA{R: 0xF4, G: 0xF4, B: 0xF2, A: 0xFF},
	Surface:    color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF},
	Surface2:   color.NRGBA{R: 0xED, G: 0xED, B: 0xEA, A: 0xFF},
	Text:       color.NRGBA{R: 0x1A, G: 0x1C, B: 0x1E, A: 0xFF},
	Muted:      color.NRGBA{R: 0x5F, G: 0x63, B: 0x68, A: 0xFF},
	Accent:     color.NRGBA{R: 0xB4, G: 0x53, B: 0x09, A: 0xFF},
	AccentText: color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF},
	Danger:     color.NRGBA{R: 0xC5, G: 0x22, B: 0x1F, A: 0xFF},
	Success:    color.NRGBA{R: 0x13, G: 0x73, B: 0x33, A: 0xFF},
	Border:     color.NRGBA{R: 0x00, G: 0x00, B: 0x00, A: 0x1F},
}

// DarkPalette is the dark-mode palette.
var DarkPalette = Palette{
	Bg:         color.NRGBA{R: 0x17, G: 0x18, B: 0x1A, A: 0xFF},
	Surface:    color.NRGBA{R: 0x1F, G: 0x21, B: 0x24, A: 0xFF},
	Surface2:   color.NRGBA{R: 0x26, G: 0x29, B: 0x2D, A: 0xFF},
	Text:       color.NRGBA{R: 0xE8, G: 0xE9, B: 0xEA, A: 0xFF},
	Muted:      color.NRGBA{R: 0x9A, G: 0xA0, B: 0xA6, A: 0xFF},
	Accent:     color.NRGBA{R: 0xF5, G: 0x9E, B: 0x0B, A: 0xFF},
	AccentText: color.NRGBA{R: 0x22, G: 0x1A, B: 0x00, A: 0xFF},
	Danger:     color.NRGBA{R: 0xE5, G: 0x48, B: 0x4D, A: 0xFF},
	Success:    color.NRGBA{R: 0x34, G: 0xA8, B: 0x53, A: 0xFF},
	Border:     color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0x1A},
}

// Theme is the live theme: palette + accessibility flags + shaper.
// It is rebuilt from settings whenever the user changes theme options.
//
// Modal is set by App.Layout while a dialog is open: while it is true,
// screen controls ignore clicks, so a dialog is truly modal and clicks
// cannot leak through to the screen behind it. Dialog.Layout clears it
// for its own content and restores it afterwards.
type Theme struct {
	Dark               bool
	Shaper             *text.Shaper
	ReduceTransparency bool
	IncreasedContrast  bool
	Animations         bool
	// LowEnd slows live updates (job log, indeterminate bar) for
	// old / low-RAM PCs. Animations is forced off while it is on.
	LowEnd bool
	Modal  bool
}

// NewTheme builds a Theme from the persisted settings. The Go font
// collection is registered with the shaper (gioui.org/font/gofont);
// it includes the Go Mono family used for console output, serials
// and paths.
func NewTheme(s *settings.Settings) *Theme {
	return &Theme{
		Dark:               s.Theme != "light",
		Shaper:             text.NewShaper(text.NoSystemFonts(), text.WithCollection(gofont.Collection())),
		ReduceTransparency: s.ReduceTransparency,
		IncreasedContrast:  s.IncreasedContrast,
		// Low-end mode snaps springs instantly: Animations is
		// honoured only when LowEnd is off, so every existing
		// `if !th.Animations` snap path covers low-end PCs too.
		Animations:         s.Animations && !s.LowEnd,
		LowEnd:             s.LowEnd,
	}
}

// Palette returns the active palette.
func (t *Theme) Palette() Palette {
	if t.Dark {
		return DarkPalette
	}
	return LightPalette
}

// SelectionTint is the fill for a selected row: a light amber wash.
// With Reduce Transparency on, the wash is stronger (solid enough to
// read without translucency).
func (t *Theme) SelectionTint() color.NRGBA {
	a := 0.14
	if t.ReduceTransparency {
		a = 0.30
	}
	return WithAlpha(t.Palette().Accent, a)
}

// ---------------------------------------------------------------------
// Spring integrator — drives the toggle knob and dialog settle.
// DampingRatio 0.825, stiffness ~400, ~400–500 ms settle.
// Re-targetable from the current value and interruptible: SetTarget
// never restarts the motion, it just moves the goal.
// ---------------------------------------------------------------------

// Spring is a 1-D damped spring (mass = 1).
type Spring struct {
	Value        float64
	Target       float64
	Velocity     float64
	Stiffness    float64 // ~400
	DampingRatio float64 // 0.825
}

// NewSpring returns a spring at rest at v.
func NewSpring(v float64) Spring {
	return Spring{Value: v, Target: v, Stiffness: 400, DampingRatio: 0.825}
}

// SetTarget re-targets the spring without restarting it.
func (s *Spring) SetTarget(t float64) { s.Target = t }

// Set snaps value and target, killing velocity.
func (s *Spring) Set(v float64) {
	s.Value, s.Target, s.Velocity = v, v, 0
}

// Settled reports whether the spring is at rest on its target.
func (s *Spring) Settled() bool {
	return math.Abs(s.Value-s.Target) < 0.001 && math.Abs(s.Velocity) < 0.01
}

// Update advances the spring by dt (clamped, sub-stepped for
// stability) and reports whether it is still moving.
func (s *Spring) Update(dt float64) bool {
	if dt <= 0 {
		return !s.Settled()
	}
	if dt > 1.0/30 {
		dt = 1.0 / 30
	}
	k := s.Stiffness
	c := 2 * s.DampingRatio * math.Sqrt(k)
	// Sub-step at 240 Hz so the stiff spring stays stable.
	const step = 1.0 / 240
	for remaining := dt; remaining > 0; {
		h := math.Min(step, remaining)
		remaining -= h
		acc := -k*(s.Value-s.Target) - c*s.Velocity
		s.Velocity += acc * h
		s.Value += s.Velocity * h
	}
	if s.Settled() {
		s.Value = s.Target
		s.Velocity = 0
		return false
	}
	return true
}

// ---------------------------------------------------------------------
// Colour helpers.
// ---------------------------------------------------------------------

// WithAlpha returns c with its alpha scaled by a (0..1).
func WithAlpha(c color.NRGBA, a float64) color.NRGBA {
	if a < 0 {
		a = 0
	}
	if a > 1 {
		a = 1
	}
	c.A = uint8(float64(c.A) * a)
	return c
}

// Mix blends a and b; t=0 gives a, t=1 gives b.
func Mix(a, b color.NRGBA, t float64) color.NRGBA {
	if t < 0 {
		t = 0
	}
	if t > 1 {
		t = 1
	}
	return color.NRGBA{
		R: uint8(float64(a.R)*(1-t) + float64(b.R)*t),
		G: uint8(float64(a.G)*(1-t) + float64(b.G)*t),
		B: uint8(float64(a.B)*(1-t) + float64(b.B)*t),
		A: uint8(float64(a.A)*(1-t) + float64(b.A)*t),
	}
}

// Lerp is a float32 linear interpolation.
func Lerp(a, b float32, t float64) float32 {
	return a + (b-a)*float32(t)
}

// ---------------------------------------------------------------------
// Drawing helpers.
// ---------------------------------------------------------------------

// ColorCall records a solid-colour paint op usable as a text material.
func ColorCall(gtx layout.Context, c color.NRGBA) op.CallOp {
	macro := op.Record(gtx.Ops)
	paint.ColorOp{Color: c}.Add(gtx.Ops)
	return macro.Stop()
}

// DrawLabel draws one line of text in the Go font.
func DrawLabel(gtx layout.Context, th *Theme, txt string, size unit.Sp, weight font.Weight, col color.NRGBA) layout.Dimensions {
	return drawLabel(gtx, th, txt, size, weight, col, text.Start, "Go")
}

// DrawLabelCentered draws one centred line of text.
func DrawLabelCentered(gtx layout.Context, th *Theme, txt string, size unit.Sp, weight font.Weight, col color.NRGBA) layout.Dimensions {
	return drawLabel(gtx, th, txt, size, weight, col, text.Middle, "Go")
}

// DrawLabelMono draws one line of text in Go Mono — console output,
// device serials, paths and file sizes.
func DrawLabelMono(gtx layout.Context, th *Theme, txt string, size unit.Sp, weight font.Weight, col color.NRGBA) layout.Dimensions {
	return drawLabel(gtx, th, txt, size, weight, col, text.Start, "Go Mono")
}

func drawLabel(gtx layout.Context, th *Theme, txt string, size unit.Sp, weight font.Weight, col color.NRGBA, align text.Alignment, typeface font.Typeface) layout.Dimensions {
	return widget.Label{Alignment: align}.Layout(gtx, th.Shaper,
		font.Font{Typeface: typeface, Weight: weight}, size, txt, ColorCall(gtx, col))
}

// sectionLabel draws a section heading with the FlashKit mark: a
// small amber tick followed by the label. Screen titles and group
// headings use it, so every screen carries the same rhythm.
func sectionLabel(gtx layout.Context, th *Theme, title string, size unit.Sp) layout.Dimensions {
	pal := th.Palette()
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			sz := gtx.Dp(unit.Dp(6))
			FillRect(gtx, image.Rectangle{Max: image.Pt(sz, sz)}, pal.Accent)
			return layout.Dimensions{Size: image.Pt(sz, sz)}
		}),
		layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return DrawLabel(gtx, th, title, size, font.SemiBold, pal.Text)
		}),
	)
}

// FillRRect fills a rounded rect with a solid colour.
func FillRRect(gtx layout.Context, rect image.Rectangle, radius int, c color.NRGBA) {
	defer clip.UniformRRect(rect, radius).Push(gtx.Ops).Pop()
	paint.Fill(gtx.Ops, c)
}

// FillRect fills a plain rectangle with a solid colour.
func FillRect(gtx layout.Context, rect image.Rectangle, c color.NRGBA) {
	defer clip.Rect(rect).Push(gtx.Ops).Pop()
	paint.Fill(gtx.Ops, c)
}

// StrokeRRect strokes a rounded-rect path with a solid colour.
func StrokeRRect(gtx layout.Context, rect image.Rectangle, radius int, width float32, c color.NRGBA) {
	spec := clip.UniformRRect(rect, radius).Path(gtx.Ops)
	paint.FillShape(gtx.Ops, c, clip.Stroke{Path: spec, Width: width}.Op())
}

// InvalidateSoon asks Gio for another frame at t (drives springs).
func InvalidateSoon(gtx layout.Context, t time.Time) {
	gtx.Execute(op.InvalidateCmd{At: t})
}

// FrameDelta returns the seconds since the previous frame, for spring
// updates. The caller keeps the last time.
func FrameDelta(now, last time.Time) float64 {
	if last.IsZero() {
		return 1.0 / 60
	}
	d := now.Sub(last).Seconds()
	if d <= 0 || d > 0.25 {
		return 1.0 / 60
	}
	return d
}
