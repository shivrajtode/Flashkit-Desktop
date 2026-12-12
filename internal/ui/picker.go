package ui

import (
	"image"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"
)

// PickerOptions configures the in-app file picker dialog (used by the
// sideload / flash / install flows and by the Files screen's push).
type PickerOptions struct {
	Title    string
	StartDir string   // empty = last dir, else home
	Filter   []string // extensions to show, e.g. {".zip"}; nil = any file
	DirMode  bool     // pick a directory instead of a file
	OnPick   func(path string)
}

type pickerState struct {
	opts          PickerOptions
	path          string
	entries       []os.DirEntry
	err           string
	selected      int
	list          widget.List
	rowClicks     []*widget.Clickable
	upBtn         GlassButton
	lastClick     time.Time
	lastClickName string
	loadedPath    string
}

func (p *pickerState) refresh() {
	entries, err := os.ReadDir(p.path)
	if err != nil {
		p.err = err.Error()
		p.entries = nil
		return
	}
	p.err = ""
	// Directories first, then files, each by name.
	sort.Slice(entries, func(i, j int) bool {
		di, dj := entries[i].IsDir(), entries[j].IsDir()
		if di != dj {
			return di
		}
		return strings.ToLower(entries[i].Name()) < strings.ToLower(entries[j].Name())
	})
	// Extension filter (directories always shown).
	if p.opts.Filter != nil && !p.opts.DirMode {
		kept := entries[:0]
		for _, e := range entries {
			if e.IsDir() {
				kept = append(kept, e)
				continue
			}
			ext := strings.ToLower(filepath.Ext(e.Name()))
			for _, want := range p.opts.Filter {
				if ext == strings.ToLower(want) {
					kept = append(kept, e)
					break
				}
			}
		}
		entries = kept
	}
	if p.opts.DirMode {
		kept := entries[:0]
		for _, e := range entries {
			if e.IsDir() {
				kept = append(kept, e)
			}
		}
		entries = kept
	}
	p.entries = entries
	p.selected = -1
	p.loadedPath = p.path
}

// OpenPicker shows the in-app file picker as a morphing dialog.
func OpenPicker(a *App, opts PickerOptions) {
	start := opts.StartDir
	if start == "" {
		start = a.Settings.LastDir
	}
	if start == "" {
		home, err := os.UserHomeDir()
		if err == nil {
			start = home
		} else {
			start = "/"
		}
	}
	p := &pickerState{opts: opts, path: start, selected: -1,
		// NOTE: layout.List's zero Axis is Horizontal — set Vertical.
		list:  widget.List{List: layout.List{Axis: layout.Vertical}},
		upBtn: GlassButton{Label: "Up", Glyph: GlyphFolderUp, Small: true}}
	p.refresh()

	selectLabel := "Select"
	if opts.DirMode {
		selectLabel = "Use this folder"
	}
	a.OpenDialog(NewDialog(opts.Title, image.Rectangle{}, unit.Dp(560),
		func(gtx layout.Context, a *App) layout.Dimensions {
			return p.layout(gtx, a)
		},
		[]DialogButton{
			{Label: "Cancel"},
			{Label: selectLabel, Primary: true, OnClick: func(a *App) bool {
				if opts.DirMode {
					p.pick(a, p.path)
					return false
				}
				if p.selected < 0 || p.selected >= len(p.entries) {
					a.Toast("Select a file first")
					return true
				}
				e := p.entries[p.selected]
				if e.IsDir() {
					a.Toast("Select a file, not a folder")
					return true
				}
				p.pick(a, filepath.Join(p.path, e.Name()))
				return false
			}},
		}))
}

func (p *pickerState) pick(a *App, path string) {
	a.Settings.LastDir = filepath.Dir(path)
	_ = a.Settings.Save()
	if p.opts.OnPick != nil {
		p.opts.OnPick(path)
	}
}

func (p *pickerState) layout(gtx layout.Context, a *App) layout.Dimensions {
	pal := a.Theme.Palette()
	if p.loadedPath != p.path {
		p.refresh()
	}
	// Height cap: the dialog measures content; keep the list bounded.
	gtx.Constraints.Max.Y = gtx.Dp(unit.Dp(320))

	// Row clicks BEFORE layout: Clickable.Layout drains pending click
	// events, so a check after layout would never see them. Single
	// click selects, double-click on a folder enters it, double-click
	// on a file picks it. The picker runs inside a dialog, and the
	// dialog clears the modal flag for its own content, so this loop
	// runs for the picker itself but not for a dialog opened above it.
	for i := range p.entries {
		if a.Theme.Modal {
			break
		}
		if i < len(p.rowClicks) && p.rowClicks[i].Clicked(gtx) {
			now := time.Now()
			// Capture the entry before acting: refresh() below
			// replaces p.entries, so any later read would see the
			// new folder's rows. The double-click match is by
			// entry NAME, not row index — after a refresh the same
			// index can be a different entry, and matching by
			// index would enter or pick the wrong one.
			e := p.entries[i]
			if !p.lastClick.IsZero() && p.lastClickName == e.Name() && now.Sub(p.lastClick) < 400*time.Millisecond {
				if e.IsDir() {
					p.path = filepath.Join(p.path, e.Name())
					// Refresh now: the list below is laid out in this
					// same frame, and no later frame is guaranteed
					// (Gio only draws on input), so a deferred refresh
					// would show the previous folder's entries.
					p.refresh()
					p.selected = -1
				} else if !p.opts.DirMode {
					// Close the PICKER dialog, not whatever dialog
					// OnPick may have opened: pick() can open a new
					// dialog (Sideload/Install confirm) by replacing
					// a.dialog, and closing that one instead swallows
					// the confirm the user just asked for (live bug
					// 2026-12-06: double-clicking a zip closed the
					// picker but no Sideload dialog appeared).
					dlg := a.dialog
					p.pick(a, filepath.Join(p.path, e.Name()))
					if dlg != nil {
						dlg.Close()
					}
				}
			} else {
				p.selected = i
			}
			p.lastClick = now
			p.lastClickName = e.Name()
		}
	}

	dims := layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return DrawLabel(gtx, a.Theme, p.path, TypeFootnote, font.Normal, pal.Muted)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					d := p.upBtn.Layout(gtx, a.Theme)
					if p.upBtn.Clicked(gtx) {
						parent := filepath.Dir(p.path)
						if parent != p.path {
							p.path = parent
							// Refresh now, same reason as the
							// double-click enter above.
							p.refresh()
							// The path label in this row was already
							// drawn with the old path; ask for one
							// more frame so it shows the new path.
							InvalidateSoon(gtx, gtx.Now)
						}
					}
					return d
				}),
			)
		}),
		layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if p.err != "" {
				return DrawLabel(gtx, a.Theme, p.err, TypeBody, font.Normal, pal.Danger)
			}
			if len(p.entries) == 0 {
				return DrawLabel(gtx, a.Theme, "Empty folder.", TypeBody, font.Normal, pal.Muted)
			}
			if len(p.rowClicks) != len(p.entries) {
				p.rowClicks = make([]*widget.Clickable, len(p.entries))
				for i := range p.rowClicks {
					p.rowClicks[i] = new(widget.Clickable)
				}
			}
			return ContentCard(gtx, a.Theme, gtx.Dp(unit.Dp(8)), func(gtx layout.Context) layout.Dimensions {
				return layout.UniformInset(unit.Dp(6)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return p.list.Layout(gtx, len(p.entries), func(gtx layout.Context, i int) layout.Dimensions {
						e := p.entries[i]
						sel := i == p.selected
						return p.rowClicks[i].Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							bg := pal.Surface
							if sel {
								bg = a.Theme.SelectionTint()
							}
							macro := op.Record(gtx.Ops)
							d := layout.UniformInset(unit.Dp(8)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										g := GlyphFile
										if e.IsDir() {
											g = GlyphFolder
										}
										sz := gtx.Dp(unit.Dp(18))
										drawGlyph(gtx, g, image.Rect(0, 0, sz, sz), pal.Muted, false)
										return layout.Dimensions{Size: image.Pt(sz, sz)}
									}),
									layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
									layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
										return DrawLabel(gtx, a.Theme, e.Name(), TypeBody, font.Normal, pal.Text)
									}),
								)
							})
							call := macro.Stop()
							FillRRect(gtx, image.Rect(0, 0, d.Size.X, d.Size.Y), gtx.Dp(unit.Dp(8)), bg)
							call.Add(gtx.Ops)
							return d
						})
					})
				})
			})
		}),
	)

	// NOTE: the row-click check used to live here, after layout — but
	// Clickable.Layout drains pending click events, so it never saw
	// them. The check now runs before layout (top of p.layout).
	return dims
}
