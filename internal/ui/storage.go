package ui

import (
	"image"
	"os"
	"path"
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

type storageState struct {
	list          widget.List
	path          string
	entries       []os.DirEntry
	err           string
	loaded        bool // a listing has returned at least once
	selected      int
	rowClicks     []*widget.Clickable
	lastClick     time.Time
	lastClickPath string // name of the row last clicked (not its index)
	upBtn         GlassButton
	homeBtn       GlassButton
	refreshBtn    GlassButton
	pushBtn       GlassButton
}

func newStorageState(lastDir string) storageState {
	start := lastDir
	if start == "" {
		home, err := os.UserHomeDir()
		if err == nil {
			start = home
		} else {
			start = "/"
		}
	}
	return storageState{
		// NOTE: layout.List's zero Axis is Horizontal — set Vertical.
		list:       widget.List{List: layout.List{Axis: layout.Vertical}},
		path:       start,
		selected:   -1,
		upBtn:      GlassButton{Label: "Up", Glyph: GlyphFolderUp, Small: true},
		homeBtn:    GlassButton{Label: "Home", Glyph: GlyphHome, Small: true},
		refreshBtn: GlassButton{Label: "Refresh", Glyph: GlyphRefresh, Small: true},
		pushBtn:    GlassButton{Label: "Push selected to device", Glyph: GlyphUpload, Small: true, Primary: true},
	}
}

func (s *storageState) refresh() {
	entries, err := os.ReadDir(s.path)
	if err != nil {
		s.err = err.Error()
		s.entries = nil
		s.loaded = true
		return
	}
	s.err = ""
	s.loaded = true
	sort.Slice(entries, func(i, j int) bool {
		di, dj := entries[i].IsDir(), entries[j].IsDir()
		if di != dj {
			return di
		}
		return strings.ToLower(entries[i].Name()) < strings.ToLower(entries[j].Name())
	})
	s.entries = entries
	s.selected = -1
}

// layoutStorage draws the LOCAL file browser for this PC, with folder
// navigation. The in-app file picker used by the flows is picker.go.
func layoutStorage(gtx layout.Context, a *App) layout.Dimensions {
	s := &a.storage
	pal := a.Theme.Palette()
	// Load once: the old condition re-read the folder on every frame
	// when it was empty (ReadDir returns a nil slice for an empty
	// folder), resetting the selection each frame.
	if !s.loaded {
		s.refresh()
	}

	// Row clicks BEFORE layout: Clickable.Layout drains pending click
	// events, so a check after layout would never see them. Single
	// click selects; double-click on a folder enters it, double-click
	// on a file pushes it to the device. While a dialog is open
	// (modal) rows ignore clicks. Double-click matches by the entry
	// name, not its row index: after a refresh the same index can be
	// a different entry.
	for i := range s.entries {
		if a.Theme.Modal {
			break
		}
		if i < len(s.rowClicks) && s.rowClicks[i].Clicked(gtx) && !a.clicksSuppressed() {
			now := time.Now()
			// Capture the entry first: a double-click into a
			// folder refreshes the listing synchronously, so
			// s.entries may be a different (possibly empty)
			// slice by the time this iteration ends. Reading
			// s.entries[i] again after the refresh panicked the
			// app when the new folder was empty (live bug
			// 2026-12-06). One pointer event can only click one
			// row, so stop the loop after handling it.
			name := s.entries[i].Name()
			isDir := s.entries[i].IsDir()
			if !s.lastClick.IsZero() && s.lastClickPath == name && now.Sub(s.lastClick) < 400*time.Millisecond {
				if isDir {
					s.path = filepath.Join(s.path, name)
					s.selected = -1
					s.refresh()
				} else {
					s.selected = i
					openStoragePush(a)
				}
			} else {
				s.selected = i
			}
			s.lastClick = now
			s.lastClickPath = name
			break
		}
	}

	header := func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return sectionLabel(gtx, a.Theme, "Storage — this PC", TypeTitle)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return DrawLabelMono(gtx, a.Theme, s.path, TypeFootnote, font.Normal, pal.Muted)
					}),
				)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						d := s.upBtn.Layout(gtx, a.Theme)
						if s.upBtn.Clicked(gtx) {
							parent := filepath.Dir(s.path)
							if parent != s.path {
								s.path = parent
								s.refresh()
								// The path label above was already
								// drawn this frame with the old
								// path; ask for one more frame so
								// it shows the new path at once.
								InvalidateSoon(gtx, gtx.Now)
							}
						}
						return d
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						d := s.homeBtn.Layout(gtx, a.Theme)
						if s.homeBtn.Clicked(gtx) {
							if home, err := os.UserHomeDir(); err == nil {
								s.path = home
								s.refresh()
								// Same one-frame label staleness as Up.
								InvalidateSoon(gtx, gtx.Now)
							}
						}
						return d
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						d := s.refreshBtn.Layout(gtx, a.Theme)
						if s.refreshBtn.Clicked(gtx) {
							s.refresh()
						}
						return d
					}),
				)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						// Push is only usable with a file selected
						// and a device attached; otherwise it is
						// dimmed and does nothing on click.
						s.pushBtn.Disabled = s.selected < 0 || s.selected >= len(s.entries) || s.entries[s.selected].IsDir() || !a.HasDevice()
						d := s.pushBtn.Layout(gtx, a.Theme)
						if s.pushBtn.Clicked(gtx) {
							openStoragePush(a)
						}
						return d
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(12)}.Layout),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return DrawLabel(gtx, a.Theme, storageHint(a), TypeFootnote, font.Normal, pal.Muted)
					}),
				)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
		)
	}

	body := func(gtx layout.Context) layout.Dimensions {
		if s.err != "" {
			return ContentCard(gtx, a.Theme, gtx.Dp(unit.Dp(8)), func(gtx layout.Context) layout.Dimensions {
				return layout.UniformInset(unit.Dp(20)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return DrawLabel(gtx, a.Theme, s.err, TypeBody, font.Normal, pal.Danger)
				})
			})
		}
		if len(s.entries) == 0 {
			return DrawLabel(gtx, a.Theme, "Empty folder.", TypeBody, font.Normal, pal.Muted)
		}
		if len(s.rowClicks) != len(s.entries) {
			s.rowClicks = make([]*widget.Clickable, len(s.entries))
			for i := range s.rowClicks {
				s.rowClicks[i] = new(widget.Clickable)
			}
		}
		return ContentCard(gtx, a.Theme, gtx.Dp(unit.Dp(8)), func(gtx layout.Context) layout.Dimensions {
			return layout.UniformInset(unit.Dp(8)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return s.list.Layout(gtx, len(s.entries), func(gtx layout.Context, i int) layout.Dimensions {
					e := s.entries[i]
					sel := i == s.selected
					return s.rowClicks[i].Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						bg := pal.Surface
						if sel {
							bg = a.Theme.SelectionTint()
						}
						macro := op.Record(gtx.Ops)
						dims := layout.UniformInset(unit.Dp(10)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									g := GlyphFile
									if e.IsDir() {
										g = GlyphFolder
									}
									sz := gtx.Dp(unit.Dp(20))
									drawGlyph(gtx, g, image.Rect(0, 0, sz, sz), pal.Muted, false)
									return layout.Dimensions{Size: image.Pt(sz, sz)}
								}),
								layout.Rigid(layout.Spacer{Width: unit.Dp(10)}.Layout),
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									return DrawLabel(gtx, a.Theme, e.Name(), TypeBody, font.Normal, pal.Text)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									if e.IsDir() {
										return DrawLabel(gtx, a.Theme, "folder", TypeFootnote, font.Normal, pal.Muted)
									}
									if info, err := e.Info(); err == nil {
										return DrawLabel(gtx, a.Theme, formatSize(info.Size()), TypeFootnote, font.Normal, pal.Muted)
									}
									return layout.Dimensions{}
								}),
							)
						})
						call := macro.Stop()
						FillRRect(gtx, image.Rect(0, 0, dims.Size.X, dims.Size.Y), gtx.Dp(unit.Dp(10)), bg)
						call.Add(gtx.Ops)
						return dims
					})
				})
			})
		})
	}

	dims := layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(header),
		layout.Flexed(1, body),
	)

	// NOTE: the row-click check used to live here, after layout — but
	// Clickable.Layout drains pending click events, so it never saw
	// them. The check now runs before layout (top of layoutStorage).
	return dims
}

// storageHint is the one-line hint next to the Push button: what the
// selected file is and where it will go, or why pushing is not
// available right now. It never stays silent — a disabled button
// without a reason looks broken.
func storageHint(a *App) string {
	s := &a.storage
	if !a.HasDevice() {
		return "Connect a device to push files to it."
	}
	if s.selected < 0 || s.selected >= len(s.entries) {
		return "Select a file, then push it to the device."
	}
	e := s.entries[s.selected]
	if e.IsDir() {
		return "Folders cannot be pushed — select a file."
	}
	size := ""
	if info, err := e.Info(); err == nil {
		size = formatSize(info.Size()) + " · "
	}
	return e.Name() + " · " + size + "→ " + path.Join(a.files.path, e.Name())
}

// openStoragePush confirms, then pushes the selected local file to
// the target's current Files folder (default /sdcard). The Files
// listing refreshes once the push job finishes.
func openStoragePush(a *App) {
	s := &a.storage
	if s.selected < 0 || s.selected >= len(s.entries) {
		a.Toast("Select a file first")
		return
	}
	e := s.entries[s.selected]
	if e.IsDir() {
		a.Toast("Folders cannot be pushed — select a file")
		return
	}
	if !a.HasDevice() {
		a.Toast("No device attached — connect a device first")
		return
	}
	local := filepath.Join(s.path, e.Name())
	remote := path.Join(a.files.path, e.Name())
	a.Confirm("Push "+e.Name()+" to the device?",
		local+"\n→ "+remote,
		"Push", func(a *App) bool {
			job := a.Engine.Push(a.Serial(), local, remote)
			a.StartJob(job)
			a.files.refreshAfter = job
			return false
		})
}
