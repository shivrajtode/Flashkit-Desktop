package ui

import (
	"image"
	"image/color"
	"math"
	"time"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/input"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
)

// ---------------------------------------------------------------------
// Solid controls — flat fills, hairline borders, one amber accent.
// No glass, no glow, no gradients, no shadows. Hierarchy comes from
// borders and contrast; only raised things (buttons, fields) have a
// border, and only the primary action gets the accent fill. Corner
// radii vary by element: buttons and fields 6dp, panels 8dp,
// dialogs 12dp. Press feedback is a simple darkening, never a
// colour flash or scale animation.
//
// Click rule (Gio): widget.Clickable.Layout drains pending click
// events, so every Clicked() check runs BEFORE the matching
// Layout() call in the same frame — see GlassButton.Clicked,
// GlassSegmentedControl, GlassTabBar and the row clickables in
// Files / Storage / picker.
// ---------------------------------------------------------------------

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// ---------------------------------------------------------------------
// Thin monochrome LINE glyphs, drawn as vector strokes. No emoji, no
// filled blobs. Glyphs are drawn inside the given square rect.
// ---------------------------------------------------------------------

// GlyphKind selects a vector line glyph.
type GlyphKind int

const (
	GlyphNone GlyphKind = iota
	GlyphHome
	GlyphFiles
	GlyphStorage
	GlyphConsole
	GlyphSettings
	GlyphBack
	GlyphRefresh
	GlyphPlus
	GlyphDownload
	GlyphUpload
	GlyphTrash
	GlyphEdit
	GlyphFolder
	GlyphFile
	GlyphPlay
	GlyphClose
	GlyphCheck
	GlyphWarning
	GlyphDevice
	GlyphChevronRight
	GlyphSearch
	GlyphInfo
	GlyphFolderUp
	GlyphBolt
)

// drawGlyph strokes a thin line glyph in rect, in colour col.
// filled, when true, draws the active variant: a thicker stroke.
func drawGlyph(gtx layout.Context, kind GlyphKind, rect image.Rectangle, col color.NRGBA, filled bool) {
	if kind == GlyphNone || rect.Dx() <= 0 || rect.Dy() <= 0 {
		return
	}
	w := float32(1.5)
	if filled {
		w = 2.4
	}
	// Scale stroke with glyph size (designed on a 24x24 grid).
	scale := float32(rect.Dx()) / 24
	w *= scale
	x0, y0 := float32(rect.Min.X), float32(rect.Min.Y)
	pt := func(x, y float32) f32.Point { return f32.Pt(x0+x*scale, y0+y*scale) }

	stroke := func(build func(p *clip.Path)) {
		p := clip.Path{}
		p.Begin(gtx.Ops)
		build(&p)
		spec := p.End()
		paint.FillShape(gtx.Ops, col, clip.Stroke{Path: spec, Width: w}.Op())
	}
	fill := func(build func(p *clip.Path)) {
		p := clip.Path{}
		p.Begin(gtx.Ops)
		build(&p)
		spec := p.End()
		paint.FillShape(gtx.Ops, col, clip.Outline{Path: spec}.Op())
	}
	ellipseStroke := func(r image.Rectangle) {
		spec := clip.Ellipse(r).Path(gtx.Ops)
		paint.FillShape(gtx.Ops, col, clip.Stroke{Path: spec, Width: w}.Op())
	}

	switch kind {
	case GlyphHome:
		stroke(func(p *clip.Path) {
			p.MoveTo(pt(3, 11))
			p.LineTo(pt(12, 4))
			p.LineTo(pt(21, 11))
			p.LineTo(pt(21, 20))
			p.LineTo(pt(3, 20))
			p.Close()
		})
	case GlyphFiles, GlyphFolder:
		stroke(func(p *clip.Path) {
			p.MoveTo(pt(3, 7))
			p.LineTo(pt(3, 20))
			p.LineTo(pt(21, 20))
			p.LineTo(pt(21, 9))
			p.LineTo(pt(13, 9))
			p.LineTo(pt(11, 5))
			p.LineTo(pt(5, 5))
			p.LineTo(pt(3, 7))
			p.Close()
		})
	case GlyphFolderUp:
		stroke(func(p *clip.Path) {
			p.MoveTo(pt(3, 9))
			p.LineTo(pt(3, 20))
			p.LineTo(pt(21, 20))
			p.LineTo(pt(21, 11))
			p.LineTo(pt(13, 11))
			p.LineTo(pt(11, 7))
			p.LineTo(pt(5, 7))
			p.LineTo(pt(3, 9))
			p.Close()
		})
		stroke(func(p *clip.Path) {
			p.MoveTo(pt(12, 17))
			p.LineTo(pt(12, 11))
			p.MoveTo(pt(9, 13.5))
			p.LineTo(pt(12, 11))
			p.LineTo(pt(15, 13.5))
		})
	case GlyphBolt:
		// Lightning bolt, filled.
		fill(func(p *clip.Path) {
			p.MoveTo(pt(13, 2))
			p.LineTo(pt(5, 14))
			p.LineTo(pt(10.5, 14))
			p.LineTo(pt(8.5, 22))
			p.LineTo(pt(18, 9))
			p.LineTo(pt(12.5, 9))
			p.Close()
		})
	case GlyphStorage:
		// Hard-drive: rounded rect + platter line + dot.
		stroke(func(p *clip.Path) {
			p.MoveTo(pt(4, 6))
			p.LineTo(pt(20, 6))
			p.LineTo(pt(20, 18))
			p.LineTo(pt(4, 18))
			p.Close()
		})
		stroke(func(p *clip.Path) {
			p.MoveTo(pt(4, 10))
			p.LineTo(pt(20, 10))
		})
		fill(func(p *clip.Path) {
			p.MoveTo(pt(7, 14))
			p.LineTo(pt(9, 14))
			p.LineTo(pt(9, 16))
			p.LineTo(pt(7, 16))
			p.Close()
		})
	case GlyphConsole:
		stroke(func(p *clip.Path) {
			p.MoveTo(pt(3, 5))
			p.LineTo(pt(21, 5))
			p.LineTo(pt(21, 19))
			p.LineTo(pt(3, 19))
			p.Close()
		})
		stroke(func(p *clip.Path) {
			p.MoveTo(pt(6, 9))
			p.LineTo(pt(10, 12))
			p.LineTo(pt(6, 15))
			p.MoveTo(pt(12, 15))
			p.LineTo(pt(17, 15))
		})
	case GlyphSettings:
		ellipseStroke(image.Rectangle{
			Min: image.Pt(int(x0+8*scale), int(y0+8*scale)),
			Max: image.Pt(int(x0+16*scale), int(y0+16*scale)),
		})
		for i := 0; i < 8; i++ {
			ang := float64(i) * math.Pi / 4
			cx, cy := 12.0, 12.0
			r1, r2 := 8.2, 10.6
			x1 := float32(cx + r1*math.Cos(ang))
			y1 := float32(cy + r1*math.Sin(ang))
			x2 := float32(cx + r2*math.Cos(ang))
			y2 := float32(cy + r2*math.Sin(ang))
			stroke(func(p *clip.Path) {
				p.MoveTo(pt(x1, y1))
				p.LineTo(pt(x2, y2))
			})
		}
	case GlyphBack:
		stroke(func(p *clip.Path) {
			p.MoveTo(pt(15, 5))
			p.LineTo(pt(8, 12))
			p.LineTo(pt(15, 19))
		})
	case GlyphChevronRight:
		stroke(func(p *clip.Path) {
			p.MoveTo(pt(9, 5))
			p.LineTo(pt(16, 12))
			p.LineTo(pt(9, 19))
		})
	case GlyphRefresh:
		ellipseStroke(image.Rectangle{
			Min: image.Pt(int(x0+4*scale), int(y0+4*scale)),
			Max: image.Pt(int(x0+20*scale), int(y0+20*scale)),
		})
		fill(func(p *clip.Path) {
			p.MoveTo(pt(20, 3))
			p.LineTo(pt(20, 8))
			p.LineTo(pt(15.5, 5.5))
			p.Close()
		})
	case GlyphPlus:
		stroke(func(p *clip.Path) {
			p.MoveTo(pt(12, 5))
			p.LineTo(pt(12, 19))
			p.MoveTo(pt(5, 12))
			p.LineTo(pt(19, 12))
		})
	case GlyphDownload:
		stroke(func(p *clip.Path) {
			p.MoveTo(pt(12, 4))
			p.LineTo(pt(12, 15))
			p.MoveTo(pt(7, 11))
			p.LineTo(pt(12, 16))
			p.LineTo(pt(17, 11))
			p.MoveTo(pt(4, 19))
			p.LineTo(pt(20, 19))
		})
	case GlyphUpload:
		stroke(func(p *clip.Path) {
			p.MoveTo(pt(12, 16))
			p.LineTo(pt(12, 5))
			p.MoveTo(pt(7, 9))
			p.LineTo(pt(12, 4))
			p.LineTo(pt(17, 9))
			p.MoveTo(pt(4, 19))
			p.LineTo(pt(20, 19))
		})
	case GlyphTrash:
		stroke(func(p *clip.Path) {
			p.MoveTo(pt(5, 7))
			p.LineTo(pt(19, 7))
			p.LineTo(pt(18, 20))
			p.LineTo(pt(6, 20))
			p.Close()
			p.MoveTo(pt(9, 7))
			p.LineTo(pt(9, 4))
			p.LineTo(pt(15, 4))
			p.LineTo(pt(15, 7))
		})
		stroke(func(p *clip.Path) {
			p.MoveTo(pt(10, 11))
			p.LineTo(pt(10, 16))
			p.MoveTo(pt(14, 11))
			p.LineTo(pt(14, 16))
		})
	case GlyphEdit:
		stroke(func(p *clip.Path) {
			p.MoveTo(pt(5, 19))
			p.LineTo(pt(6, 14))
			p.LineTo(pt(16, 4))
			p.LineTo(pt(20, 8))
			p.LineTo(pt(10, 18))
			p.Close()
		})
		stroke(func(p *clip.Path) {
			p.MoveTo(pt(14, 6))
			p.LineTo(pt(18, 10))
		})
	case GlyphFile:
		stroke(func(p *clip.Path) {
			p.MoveTo(pt(6, 3))
			p.LineTo(pt(14, 3))
			p.LineTo(pt(18, 7))
			p.LineTo(pt(18, 21))
			p.LineTo(pt(6, 21))
			p.Close()
			p.MoveTo(pt(14, 3))
			p.LineTo(pt(14, 7))
			p.LineTo(pt(18, 7))
		})
	case GlyphPlay:
		stroke(func(p *clip.Path) {
			p.MoveTo(pt(8, 5))
			p.LineTo(pt(18, 12))
			p.LineTo(pt(8, 19))
			p.Close()
		})
	case GlyphClose:
		stroke(func(p *clip.Path) {
			p.MoveTo(pt(6, 6))
			p.LineTo(pt(18, 18))
			p.MoveTo(pt(18, 6))
			p.LineTo(pt(6, 18))
		})
	case GlyphCheck:
		stroke(func(p *clip.Path) {
			p.MoveTo(pt(4, 12.5))
			p.LineTo(pt(9.5, 18))
			p.LineTo(pt(20, 6.5))
		})
	case GlyphWarning:
		stroke(func(p *clip.Path) {
			p.MoveTo(pt(12, 4))
			p.LineTo(pt(21, 20))
			p.LineTo(pt(3, 20))
			p.Close()
		})
		stroke(func(p *clip.Path) {
			p.MoveTo(pt(12, 10))
			p.LineTo(pt(12, 15))
		})
		fill(func(p *clip.Path) {
			p.MoveTo(pt(11, 17))
			p.LineTo(pt(13, 17))
			p.LineTo(pt(13, 19))
			p.LineTo(pt(11, 19))
			p.Close()
		})
	case GlyphDevice:
		stroke(func(p *clip.Path) {
			p.MoveTo(pt(8, 3))
			p.LineTo(pt(16, 3))
			p.LineTo(pt(16, 21))
			p.LineTo(pt(8, 21))
			p.Close()
		})
		stroke(func(p *clip.Path) {
			p.MoveTo(pt(10.5, 18.5))
			p.LineTo(pt(13.5, 18.5))
		})
	case GlyphSearch:
		ellipseStroke(image.Rectangle{
			Min: image.Pt(int(x0+4*scale), int(y0+4*scale)),
			Max: image.Pt(int(x0+16*scale), int(y0+16*scale)),
		})
		stroke(func(p *clip.Path) {
			p.MoveTo(pt(14.5, 14.5))
			p.LineTo(pt(20, 20))
		})
	case GlyphInfo:
		ellipseStroke(image.Rectangle{
			Min: image.Pt(int(x0+3*scale), int(y0+3*scale)),
			Max: image.Pt(int(x0+21*scale), int(y0+21*scale)),
		})
		stroke(func(p *clip.Path) {
			p.MoveTo(pt(12, 11))
			p.LineTo(pt(12, 17))
		})
		fill(func(p *clip.Path) {
			p.MoveTo(pt(11, 7))
			p.LineTo(pt(13, 7))
			p.LineTo(pt(13, 9))
			p.LineTo(pt(11, 9))
			p.Close()
		})
	}
}

// ---------------------------------------------------------------------
// GlassButton — a solid rectangular button, 6dp radius. Default:
// Surface2 fill with a hairline border. Primary: flat amber fill.
// Pressed: the fill darkens slightly. (The name is legacy; the
// control is no longer glass.)
// ---------------------------------------------------------------------

// GlassButton is a solid button.
type GlassButton struct {
	Click    widget.Clickable
	Label    string
	Glyph    GlyphKind
	Primary  bool
	Disabled bool
	Small    bool
	Round    bool // square icon button (glyph only)

	press    Spring
	lastTime time.Time
	lastRect image.Rectangle
	clicked  bool // captured in Layout before the inner Clickable.Layout drains events
}

// Clicked reports whether the button was clicked this frame. Call
// after Layout, in the same frame. (The value is captured inside
// Layout before the inner Clickable.Layout runs, because Gio's
// Clickable.Layout drains pending click events and discards them —
// checking Clicked after Layout would never see the click.)
func (b *GlassButton) Clicked(gtx layout.Context) bool {
	if b.Disabled {
		return false
	}
	return b.clicked
}

// Rect returns the button's last laid-out rect. It is in the
// button's own layout coordinates (origin at the button's top-left),
// so only Size is meaningful without the caller's offset.
func (b *GlassButton) Rect() image.Rectangle { return b.lastRect }

func (b *GlassButton) ensureInit() {
	if b.press.Stiffness == 0 {
		b.press = NewSpring(0)
		b.press.Stiffness = 900
		b.press.DampingRatio = 1
	}
}

// Layout draws the button and returns its dimensions.
func (b *GlassButton) Layout(gtx layout.Context, th *Theme) layout.Dimensions {
	b.ensureInit()
	// Capture the click BEFORE the inner Clickable.Layout runs: that
	// call drains pending click events, so checking after it would
	// never see the click. Clicked() above returns this value.
	// While a dialog is open (th.Modal) the button ignores clicks:
	// dialogs are modal and screen controls must not act behind one.
	if th.Modal {
		b.clicked = false
	} else {
		b.clicked = b.Click.Clicked(gtx)
	}
	pal := th.Palette()

	// Press state drives a small darkening of the fill.
	pressed := b.Click.Pressed() && !b.Disabled
	if pressed {
		b.press.SetTarget(1)
	} else {
		b.press.SetTarget(0)
	}
	if !th.Animations {
		b.press.Set(b.press.Target)
	}
	dt := FrameDelta(gtx.Now, b.lastTime)
	b.lastTime = gtx.Now
	if b.press.Update(dt) {
		InvalidateSoon(gtx, gtx.Now.Add(16*time.Millisecond))
	}

	height := 36
	if b.Small {
		height = 30
	}
	hPx := gtx.Dp(unit.Dp(height))
	radius := gtx.Dp(unit.Dp(6))

	return b.Click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		// Measure the label (and glyph) via a macro so the button
		// sizes to its content. Measure with the minimum cleared:
		// a Flexed parent forces Min.X to the cell width, which
		// would inflate the measured text width.
		mgtx := gtx
		mgtx.Constraints.Min = image.Point{}
		macro := op.Record(gtx.Ops)
		labelDims := layout.Dimensions{}
		if b.Label != "" {
			weight := font.Medium
			if b.Primary {
				weight = font.SemiBold
			}
			col := pal.Text
			if b.Primary {
				col = pal.AccentText
			}
			if b.Disabled {
				col = pal.Muted
			}
			labelDims = DrawLabel(mgtx, th, b.Label, TypeSubheadline, weight, col)
		}
		labelCall := macro.Stop()

		padX := gtx.Dp(unit.Dp(16))
		glyphSize := 0
		if b.Glyph != GlyphNone {
			glyphSize = gtx.Dp(unit.Dp(18))
		}
		gap := 0
		if b.Label != "" && b.Glyph != GlyphNone {
			gap = gtx.Dp(unit.Dp(8))
		}
		width := labelDims.Size.X + glyphSize + gap + 2*padX
		if b.Round {
			width = hPx
		}
		// Fill a Flexed cell (Min.X is the share) but never exceed
		// the available width.
		if width < gtx.Constraints.Min.X {
			width = gtx.Constraints.Min.X
		}
		if width > gtx.Constraints.Max.X {
			width = gtx.Constraints.Max.X
		}
		if width < hPx {
			width = hPx
		}
		size := image.Pt(width, hPx)
		rect := image.Rectangle{Max: size}
		b.lastRect = rect // offset corrected by the caller if needed

		// Fill: primary gets the flat amber accent; everything else
		// is the raised surface with a hairline border. Pressed
		// darkens the fill slightly.
		fill := pal.Surface2
		if b.Primary {
			fill = pal.Accent
		}
		if b.Disabled {
			fill = pal.Surface2
		}
		if p := b.press.Value; p > 0.01 {
			fill = Mix(fill, color.NRGBA{A: 0xFF}, 0.14*p)
		}
		FillRRect(gtx, rect, radius, fill)
		if !b.Primary {
			StrokeRRect(gtx, rect, radius, 1, pal.Border)
		}

		// Content: glyph + label, centred, clipped to the button
		// so a long label in a narrow cell cannot spill out.
		contentW := labelDims.Size.X + glyphSize + gap
		x := (size.X - contentW) / 2
		if x < padX/2 {
			x = padX / 2
		}
		func() {
			defer clip.UniformRRect(rect, radius).Push(gtx.Ops).Pop()
			y := (size.Y - glyphSize) / 2
			if b.Glyph != GlyphNone {
				gcol := pal.Text
				if b.Primary {
					gcol = pal.AccentText
				}
				if b.Disabled {
					gcol = pal.Muted
				}
				drawGlyph(gtx, b.Glyph, image.Rect(x, y, x+glyphSize, y+glyphSize), gcol, false)
				x += glyphSize + gap
			}
			if b.Label != "" {
				// Replay the measured label at its centred position.
				ly := (size.Y - labelDims.Size.Y) / 2
				defer op.Offset(image.Pt(x, ly)).Push(gtx.Ops).Pop()
				labelCall.Add(gtx.Ops)
			}
		}()
		return layout.Dimensions{Size: size}
	})
}

// ---------------------------------------------------------------------
// GlassCard — a flat solid panel for small surfaces (chips, toast).
// (The name is legacy; the panel is no longer glass.)
// ---------------------------------------------------------------------

// GlassCard lays out w inside a flat solid panel with a hairline
// border and the given corner radius.
func GlassCard(gtx layout.Context, th *Theme, radius int, w layout.Widget) layout.Dimensions {
	macro := op.Record(gtx.Ops)
	dims := w(gtx)
	call := macro.Stop()
	pal := th.Palette()
	rect := image.Rectangle{Max: dims.Size}
	FillRRect(gtx, rect, radius, pal.Surface)
	StrokeRRect(gtx, rect, radius, 1, pal.Border)
	call.Add(gtx.Ops)
	return dims
}

// ---------------------------------------------------------------------
// ContentCard — a FLAT solid surface for content (panels, lists, job
// log). Hierarchy comes from the hairline border, not a shadow.
// The card expands to the full available width; callers that want a
// narrower card cap gtx.Constraints.Max.X first.
// ---------------------------------------------------------------------

// ContentCard lays out w on a flat solid surface with a hairline
// border.
func ContentCard(gtx layout.Context, th *Theme, radius int, w layout.Widget) layout.Dimensions {
	if gtx.Constraints.Max.X > 0 && gtx.Constraints.Max.X < 100000 {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
	}
	macro := op.Record(gtx.Ops)
	dims := w(gtx)
	call := macro.Stop()
	pal := th.Palette()
	rect := image.Rectangle{Max: dims.Size}
	FillRRect(gtx, rect, radius, pal.Surface)
	if th.IncreasedContrast {
		StrokeRRect(gtx, rect, radius, 1, WithAlpha(pal.Text, 0.25))
	} else {
		StrokeRRect(gtx, rect, radius, 1, pal.Border)
	}
	call.Add(gtx.Ops)
	return dims
}

// ---------------------------------------------------------------------
// GlassSegmentedControl — a solid segmented control: one bordered
// strip, the selected segment marked with an amber wash and amber
// text. (The name is legacy; the control is no longer glass.)
// ---------------------------------------------------------------------

// GlassSegmentedControl is a solid strip of options.
type GlassSegmentedControl struct {
	Options  []string
	Selected int
	clicks   []widget.Clickable
}

// Layout draws the control; the caller reads Selected afterwards.
func (s *GlassSegmentedControl) Layout(gtx layout.Context, th *Theme) layout.Dimensions {
	if len(s.clicks) != len(s.Options) {
		s.clicks = make([]widget.Clickable, len(s.Options))
	}
	// Check clicks FIRST, before the Flex: Clickable.Layout drains
	// pending click events, so a check after the Flex would never
	// see them. A selection change schedules another frame: the
	// caller reads Selected at the top of its Layout, i.e. next
	// frame — without this invalidate the new selection would show
	// in the control but the screen behind it would never switch.
	// While a dialog is open the control ignores clicks (modal).
	for i := range s.Options {
		if !th.Modal && s.clicks[i].Clicked(gtx) {
			if s.Selected != i {
				s.Selected = i
				InvalidateSoon(gtx, gtx.Now)
			}
		}
	}
	pal := th.Palette()
	height := gtx.Dp(unit.Dp(32))
	padX := gtx.Dp(unit.Dp(14))
	radius := gtx.Dp(unit.Dp(6))

	// Measure each option label (minimum cleared, so a forced Min
	// cannot inflate the measured text width).
	type opt struct {
		w    int
		call op.CallOp
	}
	opts := make([]opt, len(s.Options))
	total := 0
	for i, label := range s.Options {
		mgtx := gtx
		mgtx.Constraints.Min = image.Point{}
		macro := op.Record(gtx.Ops)
		col := pal.Muted
		if i == s.Selected {
			col = pal.Accent
		}
		d := DrawLabel(mgtx, th, label, TypeFootnote, font.Medium, col)
		opts[i] = opt{w: d.Size.X, call: macro.Stop()}
		total += d.Size.X + 2*padX
	}
	width := total
	if width > gtx.Constraints.Max.X {
		width = gtx.Constraints.Max.X
	}
	if width < gtx.Constraints.Min.X {
		width = gtx.Constraints.Min.X
	}
	segW := width / max(1, len(s.Options))
	rect := image.Rectangle{Max: image.Pt(width, height)}
	FillRRect(gtx, rect, radius, pal.Surface2)
	StrokeRRect(gtx, rect, radius, 1, pal.Border)

	// Selected segment: amber wash.
	selRect := image.Rectangle{
		Min: image.Pt(s.Selected*segW, 0),
		Max: image.Pt((s.Selected+1)*segW, height),
	}
	FillRRect(gtx, selRect, radius, WithAlpha(pal.Accent, 0.16))

	// Dividers between options.
	for i := 1; i < len(s.Options); i++ {
		x := i * segW
		FillRect(gtx, image.Rect(x, height/4, x+1, 3*height/4), pal.Border)
	}

	// Options, each in its own Flex cell so the click area sits over
	// the right segment.
	children := make([]layout.FlexChild, len(s.Options))
	for i := range s.Options {
		i := i
		children[i] = layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.clicks[i].Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				lx := (segW - opts[i].w) / 2
				ly := (height - gtx.Dp(unit.Dp(12))) / 2
				defer op.Offset(image.Pt(lx, ly)).Push(gtx.Ops).Pop()
				opts[i].call.Add(gtx.Ops)
				return layout.Dimensions{Size: image.Pt(segW, height)}
			})
		})
	}
	layout.Flex{Axis: layout.Horizontal}.Layout(gtx, children...)
	return layout.Dimensions{Size: image.Pt(width, height)}
}

// ---------------------------------------------------------------------
// GlassTabBar — a docked solid bar at the bottom of the window, full
// width, flat surface with a top hairline border. Thin monochrome
// line glyphs; the active tab is amber with a 2px amber bar at the
// top edge of its cell. (The name is legacy; the bar is no longer a
// floating glass pill.)
// ---------------------------------------------------------------------

// TabDef is one tab-bar tab.
type TabDef struct {
	Label string
	Glyph GlyphKind
}

// GlassTabBar is the docked bottom navigation bar.
type GlassTabBar struct {
	Tabs     []TabDef
	Selected int
	clicks   []widget.Clickable
}

// Layout draws the bar full-width; the caller reads Selected
// afterwards. The parent docks it at the bottom of the window.
func (t *GlassTabBar) Layout(gtx layout.Context, th *Theme) layout.Dimensions {
	if len(t.clicks) != len(t.Tabs) {
		t.clicks = make([]widget.Clickable, len(t.Tabs))
	}
	// Check clicks FIRST, before the Flex: Clickable.Layout drains
	// pending click events, so a check after the Flex would never
	// see them. A selection change schedules another frame: the
	// router reads Selected at the top of App.Layout, i.e. next
	// frame — without this invalidate the tab would highlight but
	// the screen behind it would never switch.
	// While a dialog is open the bar ignores clicks (modal).
	for i := range t.Tabs {
		if !th.Modal && t.clicks[i].Clicked(gtx) {
			if t.Selected != i {
				t.Selected = i
				InvalidateSoon(gtx, gtx.Now)
			}
		}
	}
	pal := th.Palette()
	height := gtx.Dp(unit.Dp(56))
	width := gtx.Constraints.Max.X
	if width <= 0 {
		width = gtx.Dp(unit.Dp(400))
	}
	tabW := width / max(1, len(t.Tabs))
	rect := image.Rectangle{Max: image.Pt(width, height)}
	FillRect(gtx, rect, pal.Surface)
	// Top hairline border.
	FillRect(gtx, image.Rect(0, 0, width, 1), pal.Border)

	// Active tab: 2px amber bar at the top edge of its cell.
	if t.Selected >= 0 && t.Selected < len(t.Tabs) {
		FillRect(gtx, image.Rect(t.Selected*tabW, 0, (t.Selected+1)*tabW, gtx.Dp(unit.Dp(2))), pal.Accent)
	}

	glyphSize := gtx.Dp(unit.Dp(20))
	children := make([]layout.FlexChild, len(t.Tabs))
	for i, tab := range t.Tabs {
		i, tab := i, tab
		children[i] = layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return t.clicks[i].Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				active := i == t.Selected
				gcol := pal.Muted
				if active {
					gcol = pal.Accent
				}
				gx := (tabW - glyphSize) / 2
				gy := gtx.Dp(unit.Dp(8))
				drawGlyph(gtx, tab.Glyph, image.Rect(gx, gy, gx+glyphSize, gy+glyphSize), gcol, active)
				// Label under the glyph.
				macro := op.Record(gtx.Ops)
				ld := DrawLabel(gtx, th, tab.Label, TypeCaption, font.Medium, gcol)
				call := macro.Stop()
				lx := (tabW - ld.Size.X) / 2
				ly := gy + glyphSize + gtx.Dp(unit.Dp(2))
				func() {
					defer op.Offset(image.Pt(lx, ly)).Push(gtx.Ops).Pop()
					call.Add(gtx.Ops)
				}()
				return layout.Dimensions{Size: image.Pt(tabW, height)}
			})
		})
	}
	layout.Flex{Axis: layout.Horizontal}.Layout(gtx, children...)
	return layout.Dimensions{Size: image.Pt(width, height)}
}

// ---------------------------------------------------------------------
// GlassDialog — a plain centred dialog: solid surface, 12dp radius,
// hairline border, dark scrim. No morph, no fade, no glass. The
// From rect in NewDialog is kept for call-site compatibility and
// ignored.
// ---------------------------------------------------------------------

// DialogButton is one action button in a dialog.
type DialogButton struct {
	Label   string
	Primary bool
	// OnClick runs when the button is tapped; return false to keep
	// the dialog open.
	OnClick func(a *App) bool
}

// Dialog is a centred solid sheet. Content is laid out once per
// frame into a macro at its full size, then drawn at the centred
// target rect.
type Dialog struct {
	Title   string
	From    image.Rectangle // ignored; kept for call-site compatibility
	Width   unit.Dp
	Content func(gtx layout.Context, a *App) layout.Dimensions
	Buttons []DialogButton
	OnClose func(a *App)

	closed bool
	btns   []GlassButton
	// height is the last measured content height, kept so callers
	// (and tests) can work out where the sheet sits on screen.
	height int
}

// NewDialog creates a dialog. from is ignored (dialogs are centred).
func NewDialog(title string, from image.Rectangle, width unit.Dp, content func(gtx layout.Context, a *App) layout.Dimensions, buttons []DialogButton) *Dialog {
	d := &Dialog{Title: title, From: from, Width: width, Content: content, Buttons: buttons}
	d.btns = make([]GlassButton, len(buttons))
	for i, b := range buttons {
		d.btns[i] = GlassButton{Label: b.Label, Primary: b.Primary, Small: true}
	}
	return d
}

// Close dismisses the dialog immediately.
func (d *Dialog) Close() {
	if d.closed {
		return
	}
	d.closed = true
}

// IsClosed reports whether the dialog was dismissed.
func (d *Dialog) IsClosed() bool { return d.closed }

// Layout draws the dialog; returns false when it is closed and
// should be removed.
//
// The dialog is laid out in two passes. The first pass measures the
// content into a discarded macro with input disabled, so measuring
// cannot consume a click or run an action. The second pass lays the
// content out directly at its centred target position, so every
// button and row registers its hit area where it is actually drawn.
// (Laying interactive content out inside a replayed macro left its
// hit areas at the macro's un-offset position, so dialog buttons
// never received clicks — found live 2026-12-06.)
func (d *Dialog) Layout(gtx layout.Context, th *Theme, a *App) bool {
	if d.closed {
		if d.OnClose != nil {
			d.OnClose(a)
			d.OnClose = nil
		}
		return false
	}
	win := gtx.Constraints.Max
	width := gtx.Dp(d.Width)
	if width > win.X-gtx.Dp(unit.Dp(48)) {
		width = win.X - gtx.Dp(unit.Dp(48))
	}

	// Pass 1 — measure only. Input is disabled (a zero input.Source
	// delivers no events), so measuring cannot consume a click or
	// run an action; the recorded ops are discarded, only the size
	// is kept.
	mgtx := gtx
	mgtx.Source = input.Source{}
	mgtx.Constraints = layout.Constraints{
		Min: image.Pt(width, 0),
		Max: image.Pt(width, win.Y),
	}
	macro := op.Record(gtx.Ops)
	contentDims := d.layoutContent(mgtx, th, a)
	_ = macro.Stop() // discarded; only contentDims.Size is used.
	height := contentDims.Size.Y
	d.height = height

	// Target rect, centred.
	target := image.Rectangle{
		Min: image.Pt((win.X-width)/2, (win.Y-height)/2),
		Max: image.Pt((win.X+width)/2, (win.Y+height)/2),
	}
	radius := gtx.Dp(unit.Dp(12))

	// Scrim.
	FillRect(gtx, image.Rectangle{Max: win}, WithAlpha(color.NRGBA{A: 0xFF}, 0.45))

	// Solid sheet.
	FillRRect(gtx, target, radius, th.Palette().Surface)
	StrokeRRect(gtx, target, radius, 1, th.Palette().Border)

	// Pass 2 — draw for real, directly at the target position. The
	// dialog's own controls are interactive, so clear the modal flag
	// while laying them out and restore it afterwards; the screen
	// behind was already laid out with the flag set.
	prevModal := th.Modal
	th.Modal = false
	func() {
		defer clip.UniformRRect(target, radius).Push(gtx.Ops).Pop()
		defer op.Offset(target.Min).Push(gtx.Ops).Pop()
		gtx2 := gtx
		gtx2.Constraints = layout.Constraints{
			Min: image.Pt(width, 0),
			Max: image.Pt(width, win.Y),
		}
		d.layoutContent(gtx2, th, a)
	}()
	th.Modal = prevModal

	// Button clicks (captured during the direct layout above).
	for i, b := range d.Buttons {
		if d.btns[i].Clicked(gtx) {
			keep := false
			if b.OnClick != nil {
				keep = b.OnClick(a)
			}
			if !keep {
				d.Close()
				// Suppress row clicks briefly: without this, extra
				// clicks in a burst fall through the just-closed
				// dialog onto the row behind it.
				a.armDismissGuard(gtx.Now)
				// Ask for one more frame: Gio only draws on input,
				// so without this the closed dialog stays painted
				// until the next mouse move.
				InvalidateSoon(gtx, gtx.Now)
			}
		}
	}
	return true
}

// layoutContent draws the dialog body once: title, content, buttons.
// Layout calls it twice per frame (measure, then draw), so it must
// not assume it runs only once.
func (d *Dialog) layoutContent(gtx layout.Context, th *Theme, a *App) layout.Dimensions {
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.UniformInset(unit.Dp(18)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return DrawLabel(gtx, th, d.Title, TypeHeadline, font.SemiBold, th.Palette().Text)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if d.Content == nil {
				return layout.Dimensions{}
			}
			return layout.UniformInset(unit.Dp(18)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return d.Content(gtx, a)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if len(d.Buttons) == 0 {
				return layout.Dimensions{}
			}
			return layout.UniformInset(unit.Dp(14)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				children := make([]layout.FlexChild, 0, len(d.Buttons)*2)
				for i := range d.Buttons {
					i := i
					children = append(children,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return d.btns[i].Layout(gtx, th)
						}),
						layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
					)
				}
				return layout.Flex{Axis: layout.Horizontal, Spacing: layout.SpaceEnd}.Layout(gtx, children...)
			})
		}),
	)
}

// ---------------------------------------------------------------------
// TextField — widget.Editor in a flat field: Surface2 fill, hairline
// border, 6dp radius.
// ---------------------------------------------------------------------

// TextField is a single-line flat text field.
type TextField struct {
	Editor    widget.Editor
	Hint      string
	Mask      rune // non-zero masks input (password-style)
	submitted bool
	lastEvent widget.EditorEvent
}

// Text returns the field's contents.
func (f *TextField) Text() string { return f.Editor.Text() }

// SetText replaces the field's contents.
func (f *TextField) SetText(s string) { f.Editor.SetText(s) }

// Submitted reports whether Enter was pressed since the last check.
func (f *TextField) Submitted() bool {
	s := f.submitted
	f.submitted = false
	return s
}

// Layout draws the field. The editor must have SingleLine set by the
// caller for one-line fields.
func (f *TextField) Layout(gtx layout.Context, th *Theme) layout.Dimensions {
	// While a dialog is open the field takes no input: typing or
	// focusing behind a modal dialog is not allowed.
	if !th.Modal {
		if ev, ok := f.Editor.Update(gtx); ok {
			f.lastEvent = ev
			if _, isSubmit := ev.(widget.SubmitEvent); isSubmit {
				f.submitted = true
			}
		}
	}
	pal := th.Palette()
	height := gtx.Dp(unit.Dp(36))
	macro := op.Record(gtx.Ops)
	edDims := f.Editor.Layout(gtx, th.Shaper,
		font.Font{Typeface: "Go", Weight: font.Normal}, TypeBody,
		ColorCall(gtx, pal.Text),
		ColorCall(gtx, WithAlpha(pal.Accent, 0.25)))
	call := macro.Stop()
	_ = edDims
	width := gtx.Constraints.Max.X
	if width <= 0 {
		width = gtx.Dp(unit.Dp(200))
	}
	rect := image.Rectangle{Max: image.Pt(width, height)}
	// Flat field: raised-surface fill + hairline border.
	FillRRect(gtx, rect, gtx.Dp(unit.Dp(6)), pal.Surface2)
	StrokeRRect(gtx, rect, gtx.Dp(unit.Dp(6)), 1, pal.Border)
	// Editor text, inset; hint when empty.
	func() {
		defer op.Offset(image.Pt(gtx.Dp(unit.Dp(12)), (height-edDims.Size.Y)/2)).Push(gtx.Ops).Pop()
		// Constrain the editor to the field width.
		gtx2 := gtx
		gtx2.Constraints = layout.Constraints{
			Max: image.Pt(width-2*gtx.Dp(unit.Dp(12)), height),
		}
		_ = gtx2
		call.Add(gtx.Ops)
	}()
	if f.Editor.Text() == "" && f.Hint != "" {
		func() {
			defer op.Offset(image.Pt(gtx.Dp(unit.Dp(12)), (height-gtx.Dp(unit.Dp(14)))/2)).Push(gtx.Ops).Pop()
			DrawLabel(gtx, th, f.Hint, TypeBody, font.Normal, WithAlpha(pal.Muted, 0.8))
		}()
	}
	return layout.Dimensions{Size: image.Pt(width, height)}
}

// ---------------------------------------------------------------------
// Toggle — pill switch with a sliding knob (spring). Track: amber
// when on, raised surface with a border when off.
// ---------------------------------------------------------------------

// Toggle is a solid pill switch.
type Toggle struct {
	Bool     widget.Bool
	knob     Spring
	lastTime time.Time
}

// Value returns the toggle state.
func (t *Toggle) Value() bool { return t.Bool.Value }

// Set sets the toggle state.
func (t *Toggle) Set(v bool) { t.Bool.Value = v }

// Layout draws the toggle; returns true when the value changed.
func (t *Toggle) Layout(gtx layout.Context, th *Theme) (layout.Dimensions, bool) {
	if t.knob.Stiffness == 0 {
		t.knob = NewSpring(0)
		if t.Bool.Value {
			t.knob.Set(1)
		}
	}
	before := t.Bool.Value
	pal := th.Palette()
	w := gtx.Dp(unit.Dp(52))
	h := gtx.Dp(unit.Dp(32))
	knobD := h - gtx.Dp(unit.Dp(6))

	dims := t.Bool.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		t.knob.SetTarget(boolToFloat(t.Bool.Value))
		if !th.Animations {
			t.knob.Set(t.knob.Target)
		}
		dt := FrameDelta(gtx.Now, t.lastTime)
		t.lastTime = gtx.Now
		if t.knob.Update(dt) {
			InvalidateSoon(gtx, gtx.Now.Add(16*time.Millisecond))
		}
		rect := image.Rectangle{Max: image.Pt(w, h)}
		// Track: amber when on, raised surface + border when off.
		if t.Bool.Value {
			FillRRect(gtx, rect, h/2, pal.Accent)
		} else {
			FillRRect(gtx, rect, h/2, pal.Surface2)
			StrokeRRect(gtx, rect, h/2, 1, pal.Border)
		}
		// Knob slides on the spring.
		kx := gtx.Dp(unit.Dp(3)) + int(float64(w-2*gtx.Dp(unit.Dp(3))-knobD)*t.knob.Value)
		ky := (h - knobD) / 2
		knobRect := image.Rect(kx, ky, kx+knobD, ky+knobD)
		if t.Bool.Value {
			FillRRect(gtx, knobRect, knobD/2, pal.AccentText)
		} else {
			FillRRect(gtx, knobRect, knobD/2, pal.Text)
		}
		return layout.Dimensions{Size: image.Pt(w, h)}
	})
	if th.Modal {
		// A click behind a modal dialog must not flip the toggle:
		// restore the value and report no change.
		t.Bool.Value = before
		return dims, false
	}
	return dims, t.Bool.Value != before
}

func boolToFloat(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

// ---------------------------------------------------------------------
// ProgressBar — thin flat track with an amber fill; -1 =
// indeterminate (animated sliding segment).
// ---------------------------------------------------------------------

// ProgressBar is a thin progress indicator.
type ProgressBar struct {
	Value float64 // 0..100, or -1 for indeterminate
}

// Layout draws the bar (full available width, 6dp tall).
func (p *ProgressBar) Layout(gtx layout.Context, th *Theme) layout.Dimensions {
	pal := th.Palette()
	width := gtx.Constraints.Max.X
	if width <= 0 {
		width = gtx.Dp(unit.Dp(200))
	}
	h := gtx.Dp(unit.Dp(6))
	rect := image.Rectangle{Max: image.Pt(width, h)}
	FillRRect(gtx, rect, h/2, pal.Surface2)
	if p.Value < 0 {
		// Indeterminate: a segment sliding back and forth.
		// Low-end mode steps it at 100 ms instead of 16 ms
		// (10 fps instead of 60 fps) to save CPU on old PCs.
		step := 16 * time.Millisecond
		nowMs := gtx.Now.UnixMilli()
		if th.LowEnd {
			step = 100 * time.Millisecond
			nowMs = nowMs / 100 * 100
		}
		segW := width / 3
		phase := float64(nowMs%1600) / 1600
		tri := math.Sin(phase * 2 * math.Pi)
		x := int(float64(width-segW) * (0.5 + 0.5*tri))
		FillRRect(gtx, image.Rect(x, 0, x+segW, h), h/2, pal.Accent)
		InvalidateSoon(gtx, gtx.Now.Add(step))
	} else {
		v := p.Value
		if v < 0 {
			v = 0
		}
		if v > 100 {
			v = 100
		}
		fw := int(float64(width) * v / 100)
		if fw > 0 {
			FillRRect(gtx, image.Rect(0, 0, fw, h), h/2, pal.Accent)
		}
	}
	return layout.Dimensions{Size: image.Pt(width, h)}
}
