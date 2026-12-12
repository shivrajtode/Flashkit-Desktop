package ui

import (
	"fmt"
	"image"
	"path"
	"path/filepath"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"

	"flashkit-desktop/internal/engine"
)

type filesState struct {
	list          widget.List
	path          string
	entries       []engine.RemoteEntry
	err           string
	note          string // mild hint shown under the header, e.g. why /sdcard fell back to / in recovery
	loading       bool
	loaded        bool   // a listing has returned at least once
	listedSerial  string // serial the current listing belongs to
	selected      int    // -1 = none
	rowClicks     []*widget.Clickable
	refreshAfter  *engine.Job
	ch            chan filesResult
	lastClick     time.Time
	lastClickPath string // path of the row last clicked (not its index)

	upBtn      GlassButton
	refreshBtn GlassButton
	pushBtn    GlassButton
	pullBtn    GlassButton
	deleteBtn  GlassButton
	renameBtn  GlassButton
	mkdirBtn   GlassButton
}

type filesResult struct {
	entries []engine.RemoteEntry
	err     error
}

func newFilesState() filesState {
	return filesState{
		// NOTE: layout.List's zero Axis is Horizontal — set Vertical.
		list:       widget.List{List: layout.List{Axis: layout.Vertical}},
		path:       "/sdcard",
		selected:   -1,
		ch:         make(chan filesResult, 1),
		upBtn:      GlassButton{Label: "Up", Glyph: GlyphFolderUp, Small: true},
		refreshBtn: GlassButton{Label: "Refresh", Glyph: GlyphRefresh, Small: true},
		pushBtn:    GlassButton{Label: "Push a file here", Glyph: GlyphUpload, Small: true},
		pullBtn:    GlassButton{Label: "Pull selected", Glyph: GlyphDownload, Small: true},
		deleteBtn:  GlassButton{Label: "Delete", Glyph: GlyphTrash, Small: true},
		renameBtn:  GlassButton{Label: "Rename", Glyph: GlyphEdit, Small: true},
		mkdirBtn:   GlassButton{Label: "New folder", Glyph: GlyphPlus, Small: true},
	}
}

func (f *filesState) refresh(a *App) {
	if f.loading {
		return
	}
	serial := a.Serial()
	if serial == "" {
		f.entries = nil
		f.err = ""
		return
	}
	f.loading = true
	f.listedSerial = serial
	p := f.path
	go func() {
		entries, err := a.Engine.ListRemote(serial, p)
		f.ch <- filesResult{entries: entries, err: err}
		// Wake the loop (same reason as RefreshDevices): poll()
		// only runs during a frame, so without this the listing
		// would sit on "Listing…" until the next input.
		a.Invalidate()
	}()
}

func (f *filesState) poll(a *App) {
	select {
	case r := <-f.ch:
		f.loading = false
		f.loaded = true
		f.entries = r.entries
		f.selected = -1
		if r.err != nil {
			// In recovery the storage is usually encrypted, so
			// /sdcard does not exist and the listing fails with
			// "not found" — on a real PC (2026-12-09) the Files
			// tab then showed nothing at all in recovery home.
			// Fall back to / once, with a hint, instead of a
			// dead end. The fallback sets path to "/", so this
			// cannot loop.
			if f.path == "/sdcard" || strings.HasPrefix(f.path, "/sdcard/") {
				if d, ok := a.SelectedDevice(); ok && d.State == "recovery" {
					f.err = ""
					f.note = "Showing / — /sdcard is not available in recovery (storage is encrypted there). Browse from / or reboot to system for your files."
					f.path = "/"
					f.refresh(a)
					a.Invalidate()
					return
				}
			}
			f.err = r.err.Error()
		} else {
			f.err = ""
		}
		a.Invalidate()
	default:
	}
	// Refresh the listing once a file job finishes.
	if f.refreshAfter != nil {
		select {
		case <-f.refreshAfter.Done:
			f.refreshAfter = nil
			f.refresh(a)
		default:
		}
	}
}

// layoutFiles draws the target file browser over adb, rooted at
// /sdcard. Shows a clear "An ADB device is required" state with no
// device.
func layoutFiles(gtx layout.Context, a *App) layout.Dimensions {
	f := &a.files
	pal := a.Theme.Palette()
	f.poll(a)

	if !a.HasDevice() {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return sectionLabel(gtx, a.Theme, "Files on target", TypeTitle)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(16)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return ContentCard(gtx, a.Theme, gtx.Dp(unit.Dp(8)), func(gtx layout.Context) layout.Dimensions {
					return layout.UniformInset(unit.Dp(20)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return DrawLabel(gtx, a.Theme, "An ADB device is required — connect a device over USB with USB debugging on, then refresh on the Home tab.", TypeBody, font.Medium, pal.Danger)
					})
				})
			}),
		)
	}
	// First frame with a device: load the listing once. (The old
	// condition re-loaded whenever entries was nil — an empty folder
	// parses to a nil slice, so the listing re-ran `adb shell ls`
	// on every frame forever. The loaded flag stops that.)
	// A different device than the listing belongs to also reloads.
	if (!f.loaded || f.listedSerial != a.Serial()) && !f.loading {
		f.refresh(a)
	}

	// Row clicks: single click selects; double-click on a folder
	// enters it. Checked BEFORE layout: Clickable.Layout drains
	// pending click events, so a check after layout would never see
	// them. Events read here were tagged using last frame's area
	// registration. While a dialog is open (modal) rows ignore
	// clicks. Double-click matches by the entry's path, not its row
	// index: after a refresh the same index can be a different
	// entry, and the old index match could enter the wrong folder.
	for i := range f.entries {
		if a.Theme.Modal {
			break
		}
		if i < len(f.rowClicks) && f.rowClicks[i].Clicked(gtx) && !a.clicksSuppressed() {
			now := time.Now()
			// Capture the entry first: a double-click into a
			// folder refreshes the listing, so f.entries may be
			// a different (possibly empty) slice by the time
			// this iteration ends — reading f.entries[i] again
			// after the refresh would panic (same class of bug
			// as the Storage empty-folder crash, 2026-12-06).
			// One pointer event can only click one row, so stop
			// the loop after handling it.
			entry := f.entries[i]
			if entry.IsDir && f.lastClickPath == entry.Path && now.Sub(f.lastClick) < 400*time.Millisecond {
				f.path = entry.Path
				f.selected = -1
				f.note = ""
				f.refresh(a)
			} else {
				f.selected = i
			}
			f.lastClick = now
			f.lastClickPath = entry.Path
			break
		}
	}

	header := func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return sectionLabel(gtx, a.Theme, "Files on target", TypeTitle)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return DrawLabelMono(gtx, a.Theme, f.path, TypeFootnote, font.Normal, pal.Muted)
					}),
				)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						d := f.upBtn.Layout(gtx, a.Theme)
						if f.upBtn.Clicked(gtx) {
							if f.path != "/sdcard" {
								f.path = path.Dir(f.path)
								f.note = ""
								f.refresh(a)
							}
						}
						return d
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						d := f.refreshBtn.Layout(gtx, a.Theme)
						if f.refreshBtn.Clicked(gtx) {
							f.note = ""
							f.refresh(a)
						}
						return d
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						d := f.pushBtn.Layout(gtx, a.Theme)
						if f.pushBtn.Clicked(gtx) {
							openPushPicker(a)
						}
						return d
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						f.pullBtn.Disabled = f.selected < 0
						d := f.pullBtn.Layout(gtx, a.Theme)
						if f.pullBtn.Clicked(gtx) && f.selected >= 0 {
							openPullPicker(a)
						}
						return d
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						f.deleteBtn.Disabled = f.selected < 0
						d := f.deleteBtn.Layout(gtx, a.Theme)
						if f.deleteBtn.Clicked(gtx) && f.selected >= 0 {
							openRemoteDelete(a)
						}
						return d
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						f.renameBtn.Disabled = f.selected < 0
						d := f.renameBtn.Layout(gtx, a.Theme)
						if f.renameBtn.Clicked(gtx) && f.selected >= 0 {
							openRemoteRename(a)
						}
						return d
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						d := f.mkdirBtn.Layout(gtx, a.Theme)
						if f.mkdirBtn.Clicked(gtx) {
							openRemoteMkdir(a)
						}
						return d
					}),
				)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if f.note == "" {
					return layout.Dimensions{}
				}
				return DrawLabel(gtx, a.Theme, f.note, TypeFootnote, font.Normal, pal.Muted)
			}),
		)
	}

	body := func(gtx layout.Context) layout.Dimensions {
		if f.loading {
			return DrawLabel(gtx, a.Theme, "Listing…", TypeBody, font.Normal, pal.Muted)
		}
		if f.err != "" {
			return ContentCard(gtx, a.Theme, gtx.Dp(unit.Dp(8)), func(gtx layout.Context) layout.Dimensions {
				return layout.UniformInset(unit.Dp(20)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return DrawLabel(gtx, a.Theme, f.err, TypeBody, font.Normal, pal.Danger)
				})
			})
		}
		if len(f.entries) == 0 {
			return DrawLabel(gtx, a.Theme, "Empty folder.", TypeBody, font.Normal, pal.Muted)
		}
		if len(f.rowClicks) != len(f.entries) {
			f.rowClicks = make([]*widget.Clickable, len(f.entries))
			for i := range f.rowClicks {
				f.rowClicks[i] = new(widget.Clickable)
			}
		}
		return ContentCard(gtx, a.Theme, gtx.Dp(unit.Dp(8)), func(gtx layout.Context) layout.Dimensions {
			return layout.UniformInset(unit.Dp(8)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return f.list.Layout(gtx, len(f.entries), func(gtx layout.Context, i int) layout.Dimensions {
					e := f.entries[i]
					sel := i == f.selected
					return f.rowClicks[i].Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						bg := pal.Surface
						if sel {
							bg = a.Theme.SelectionTint()
						}
						macro := op.Record(gtx.Ops)
						dims := layout.UniformInset(unit.Dp(10)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									g := GlyphFile
									if e.IsDir {
										g = GlyphFolder
									}
									sz := gtx.Dp(unit.Dp(20))
									drawGlyph(gtx, g, image.Rect(0, 0, sz, sz), pal.Muted, false)
									return layout.Dimensions{Size: image.Pt(sz, sz)}
								}),
								layout.Rigid(layout.Spacer{Width: unit.Dp(10)}.Layout),
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									label := e.Name
									if e.IsSymlink && e.LinkTarget != "" {
										label += " -> " + e.LinkTarget
									}
									return DrawLabel(gtx, a.Theme, label, TypeBody, font.Normal, pal.Text)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									if e.IsDir {
										return DrawLabel(gtx, a.Theme, "folder", TypeFootnote, font.Normal, pal.Muted)
									}
									return DrawLabel(gtx, a.Theme, formatSize(e.Size), TypeFootnote, font.Normal, pal.Muted)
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
	// them. The check now runs before layout (top of layoutFiles).
	return dims
}

func formatSize(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	case n < 1024*1024*1024:
		return fmt.Sprintf("%.1f MB", float64(n)/1024/1024)
	default:
		return fmt.Sprintf("%.1f GB", float64(n)/1024/1024/1024)
	}
}

// openPushPicker asks for a local file to push into the current
// remote folder.
func openPushPicker(a *App) {
	OpenPicker(a, PickerOptions{
		Title:  "Push a file to " + a.files.path,
		Filter: nil, // any file
		OnPick: func(local string) {
			remote := path.Join(a.files.path, filepath.Base(local))
			job := a.Engine.Push(a.Serial(), local, remote)
			a.StartJob(job)
			a.files.refreshAfter = job
		},
	})
}

// openPullPicker asks for a local folder to pull the selected entry
// into.
func openPullPicker(a *App) {
	if a.files.selected < 0 {
		return
	}
	e := a.files.entries[a.files.selected]
	OpenPicker(a, PickerOptions{
		Title:   "Pull " + e.Name + " to…",
		DirMode: true,
		OnPick: func(localDir string) {
			local := filepath.Join(localDir, e.Name)
			job := a.Engine.Pull(a.Serial(), e.Path, local)
			a.StartJob(job)
		},
	})
}

// openRemoteDelete confirms, then deletes the selected entry.
func openRemoteDelete(a *App) {
	if a.files.selected < 0 {
		return
	}
	e := a.files.entries[a.files.selected]
	detail := "This deletes " + e.Path + " from the target. This cannot be undone."
	if e.IsSymlink {
		detail = "This deletes the link " + e.Path + " (not its target). This cannot be undone."
	}
	a.Confirm("Delete "+e.Name+"?", detail,
		"Delete", func(a *App) bool {
			job := a.Engine.RemoteDelete(a.Serial(), e.Path)
			a.StartJob(job)
			a.files.refreshAfter = job
			return false
		})
}

// openRemoteRename asks for the new name, then renames.
func openRemoteRename(a *App) {
	if a.files.selected < 0 {
		return
	}
	e := a.files.entries[a.files.selected]
	field := &TextField{Hint: "New name"}
	field.Editor.SingleLine = true
	field.SetText(e.Name)
	a.OpenDialog(NewDialog("Rename "+e.Name, image.Rectangle{}, unit.Dp(420),
		func(gtx layout.Context, a *App) layout.Dimensions {
			return field.Layout(gtx, a.Theme)
		},
		[]DialogButton{
			{Label: "Cancel"},
			{Label: "Rename", Primary: true, OnClick: func(a *App) bool {
				name := field.Text()
				if name == "" || name == e.Name {
					return true // keep open on empty input
				}
				if strings.ContainsAny(name, "/\\") || name == "." || name == ".." {
					a.Toast("Use a plain name — no / or \\, not . or ..")
					return true
				}
				job := a.Engine.RemoteRename(a.Serial(), e.Path, path.Join(a.files.path, name))
				a.StartJob(job)
				a.files.refreshAfter = job
				return false
			}},
		}))
}

// openRemoteMkdir asks for the folder name, then creates it.
func openRemoteMkdir(a *App) {
	field := &TextField{Hint: "Folder name"}
	field.Editor.SingleLine = true
	a.OpenDialog(NewDialog("New folder in "+a.files.path, image.Rectangle{}, unit.Dp(420),
		func(gtx layout.Context, a *App) layout.Dimensions {
			return field.Layout(gtx, a.Theme)
		},
		[]DialogButton{
			{Label: "Cancel"},
			{Label: "Create", Primary: true, OnClick: func(a *App) bool {
				name := field.Text()
				if name == "" {
					return true
				}
				if strings.ContainsAny(name, "/\\") || name == "." || name == ".." {
					a.Toast("Use a plain name — no / or \\, not . or ..")
					return true
				}
				job := a.Engine.RemoteMkdir(a.Serial(), path.Join(a.files.path, name))
				a.StartJob(job)
				a.files.refreshAfter = job
				return false
			}},
		}))
}
