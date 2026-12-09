package ui

import (
	"image"
	"path/filepath"
	"sync/atomic"
	"time"

	"gioui.org/app"
	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/input"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"

	"flashkit-desktop/internal/engine"
	"flashkit-desktop/internal/settings"
)

// Drag-and-drop (Windows): files dropped from Explorer arrive as
// app.FileDropEvent (WM_DROPFILES — FlashKit Patch 4 in the vendored
// Gio, see third_party/gioui.org/PATCHES.md) and are routed by
// App.HandleDrop (ui/drop.go). Gio upstream has no OS file-drop
// event; its io/transfer protocol only brokers pointer-guided drags
// inside the app. On Linux the event never fires and the file
// picker is the way in. There is no drag-over highlight with
// WM_DROPFILES — Windows only notifies on the drop itself — so the
// Home screen shows a static drop hint instead.

// TabID selects one of the five screens.
type TabID int

const (
	// TabHome is the device + actions screen.
	TabHome TabID = iota
	// TabFiles is the target file browser.
	TabFiles
	// TabStorage is the local file browser / picker.
	TabStorage
	// TabConsole is the adb/fastboot console.
	TabConsole
	// TabSettings is the settings screen.
	TabSettings
)

// App is the whole application state: engine, settings, theme,
// navigation, devices, jobs, dialogs and per-screen state.
type App struct {
	Engine   *engine.Engine
	Settings *settings.Settings
	Theme    *Theme

	win *app.Window
	tab TabID

	tabBar GlassTabBar

	// Devices.
	devices    []engine.Device
	devErr     string
	devCh      chan devResult
	refreshing atomic.Bool // set while a Devices() call is in flight; atomic because the auto-poll ticker (loop) and the UI goroutine both touch it
	selected   int         // index into devices, -1 = none

	// Tools.
	toolsAdb, toolsFastboot string
	toolsErr                error

	// Toast (errors and short notices).
	toast      string
	toastUntil time.Time

	// Job-log floating panel.
	activeJob    *engine.Job
	jobDismissed bool
	jobCancel    GlassButton
	jobDone      GlassButton
	panelTag     struct{} // hit-test tag for the panel click guard
	// guardFramesLeft / guardSince / guardUntil / suppressClicks
	// suppress row clicks briefly after the job panel or a dialog
	// is dismissed by a click. Without them, extra clicks in a
	// rapid burst fall through the just-gone panel/dialog onto the
	// row underneath and run it — a Done double-click ran the
	// preset row behind the panel (2026-12-07). Two components,
	// because two frame regimes exist: a 1s wall-clock guard absorbs
	// a burst on fast frames (a 3-click burst spans ~600ms), and a
	// 3-frame guard absorbs it when frames take seconds (llvmpipe
	// in this VM) and the wall-clock guard has already expired.
	// The frame guard also expires 15s after dismissal, so a
	// deliberate click much later is never swallowed.
	guardFramesLeft int
	guardSince      time.Time
	guardUntil      time.Time
	// suppressClicks is set at the start of each frame from the
	// guard state (see Layout).
	suppressClicks bool
	// repairJob is a running RepairTools job: when it finishes, the
	// device list is refreshed once. Refreshing immediately (while
	// the repair restarts the adb server) races the kill-server and
	// leaves a stale "adb devices failed" error behind.
	repairJob *engine.Job

	// Morph dialog (at most one at a time).
	dialog *Dialog

	lastFrame time.Time

	// Platform-tools download progress (written from a goroutine).
	dlProgress atomic.Int32
	dlActive   atomic.Bool
	dlDone     chan error
	dlErr      string
	dlDir      string // parent dir the download unzips into

	// Per-screen state.
	home     homeState
	files    filesState
	console  consoleState
	storage  storageState
	settings settingsState
}

type devResult struct {
	devs []engine.Device
	err  error
}

// NewApp builds the app state. It does not open a window; Run does.
func NewApp(eng *engine.Engine, s *settings.Settings) *App {
	if eng == nil {
		eng = engine.New()
	}
	if s == nil {
		s = settings.Load()
	}
	if s.PlatformToolsDir != "" {
		eng.SettingsDir = s.PlatformToolsDir
	}
	a := &App{
		Engine:   eng,
		Settings: s,
		Theme:    NewTheme(s),
		devCh:    make(chan devResult, 1),
		dlDone:   make(chan error, 1),
		selected: -1,
		tabBar: GlassTabBar{
			Tabs: []TabDef{
				{Label: "Home", Glyph: GlyphHome},
				{Label: "Files", Glyph: GlyphFiles},
				{Label: "Storage", Glyph: GlyphStorage},
				{Label: "Console", Glyph: GlyphConsole},
				{Label: "Settings", Glyph: GlyphSettings},
			},
		},
	}
	a.home = newHomeState()
	a.files = newFilesState()
	a.console = newConsoleState()
	a.storage = newStorageState(s.LastDir)
	a.settings = newSettingsState(s)
	// Load the About avatar (embedded photo immediately, live
	// GitHub photo in the background — see about.go).
	ensureAvatarLoaded()

	// Resolve the tools once at startup (local, fast).
	adb, fb, err := eng.DetectTools()
	a.toolsAdb, a.toolsFastboot, a.toolsErr = adb, fb, err
	if err == nil {
		eng.AdbPath, eng.FastbootPath = adb, fb
	}
	return a
}

// Run opens the 1100x750 window titled "FlashKit · v1.2.1" and runs the
// event loop. It blocks until the window is closed. main.go calls
// this; it owns app.Main on the main goroutine.
func Run() error {
	a := NewApp(engine.New(), settings.Load())
	go func() {
		w := new(app.Window)
		w.Option(
			app.Title("FlashKit · v1.2.1"),
			// 1000x680 default, 800x520 minimum: the old 1100x750
			// (min 900x600) did not fit 1024x768 low-end screens.
			app.Size(unit.Dp(1000), unit.Dp(680)),
			app.MinSize(unit.Dp(800), unit.Dp(520)),
		)
		a.win = w
		if a.Settings.Autodetect {
			a.RefreshDevices()
		}
		a.loop(w)
	}()
	app.Main()
	return nil
}

func (a *App) loop(w *app.Window) {
	var ops op.Ops
	var frames atomic.Int32
	// FlashKit diag (Wine/Winlator round 2): if no FrameEvent arrives
	// within 10 s, the window is alive but WM_PAINT never delivered
	// a frame — log that explicitly instead of leaving a black
	// screenshot as the only evidence.
	go func() {
		time.Sleep(10 * time.Second)
		if n := frames.Load(); n == 0 {
			uiDiagLogf("NO FrameEvent in 10s after start (window alive, no frames delivered)")
		} else {
			uiDiagLogf("frames in first 10s=%d", n)
		}
	}()
	// Auto-refresh the device list: the target changes state on its
	// own (recovery -> sideload, system -> fastboot, reboot ->
	// booted) and the list used to go stale until Refresh was
	// pressed by hand — on a real PC (2026-12-09) a phone already
	// in sideload still showed "recovery", a phone in fastboot
	// showed as nothing, and a rebooted phone stayed "No device
	// attached". RefreshDevices is already guarded against
	// overlapping refreshes, and the tick is process-lifetime: the
	// loop returning closes the window and the process exits.
	go func() {
		t := time.NewTicker(devicePollInterval)
		defer t.Stop()
		for range t.C {
			a.RefreshDevices()
		}
	}()
	for {
		e := w.Event()
		switch e := e.(type) {
		case app.DestroyEvent:
			uiDiagLogf("DestroyEvent err=%v frames=%d", e.Err, frames.Load())
			return
		case app.FileDropEvent:
			// Windows only: files dropped from Explorer.
			a.HandleDrop(e.Files)
		case app.FrameEvent:
			n := frames.Add(1)
			if n == 1 || n%100 == 0 {
				uiDiagLogf("FrameEvent #%d size=%v", n, e.Size)
			}
			gtx := app.NewContext(&ops, e)
			a.Layout(gtx)
			e.Frame(&ops)
		}
	}
}

// Invalidate asks Gio for another frame (e.g. after a background
// goroutine changed state).
func (a *App) Invalidate() {
	if a.win != nil {
		a.win.Invalidate()
	}
}

// ---------------------------------------------------------------------
// Devices.
// ---------------------------------------------------------------------

// devicePollInterval is how often the device list re-reads itself
// in the background (see loop). 3s keeps the Home state current
// across recovery/sideload/fastboot changes without hammering adb:
// each poll is one `adb devices -l` plus one `fastboot devices`.
const devicePollInterval = 3 * time.Second

// RefreshDevices re-lists attached targets in the background.
func (a *App) RefreshDevices() {
	if a.refreshing.Load() {
		return
	}
	a.refreshing.Store(true)
	go func() {
		devs, err := a.Engine.Devices()
		a.devCh <- devResult{devs: devs, err: err}
		// Wake the loop: pollDevices only runs during a frame, and
		// Gio only draws on input — without this a refresh that
		// finishes while the user is idle (e.g. the startup list,
		// or a Files listing) would sit on "Listing…" until the
		// next mouse move (live bug 2026-12-06).
		a.Invalidate()
	}()
}

// SelectedDevice returns the currently selected target, if any.
func (a *App) SelectedDevice() (engine.Device, bool) {
	if a.selected < 0 || a.selected >= len(a.devices) {
		return engine.Device{}, false
	}
	return a.devices[a.selected], true
}

// Serial returns the selected target's serial, or "".
func (a *App) Serial() string {
	if d, ok := a.SelectedDevice(); ok {
		return d.Serial
	}
	return ""
}

// HasDevice reports whether a target is selected.
func (a *App) HasDevice() bool { _, ok := a.SelectedDevice(); return ok }

// dismissGuardFrames is how many frames after a dismissal row
// clicks are ignored, and dismissGuardWall is the wall-clock span
// over which they are ignored. See the guard fields on App.
const dismissGuardFrames = 3

const dismissGuardWall = time.Second

// dismissGuardFrameWindow is how long after a dismissal the
// frame-count part of the guard stays armed.
const dismissGuardFrameWindow = 15 * time.Second

// armDismissGuard starts the post-dismissal click guard at now.
func (a *App) armDismissGuard(now time.Time) {
	a.guardFramesLeft = dismissGuardFrames
	a.guardSince = now
	a.guardUntil = now.Add(dismissGuardWall)
}

// clicksSuppressed reports whether row clicks should be ignored in
// this frame because a panel/dialog was just dismissed.
func (a *App) clicksSuppressed() bool {
	return a.suppressClicks
}

func (a *App) pollDevices() {
	select {
	case r := <-a.devCh:
		a.refreshing.Store(false)
		a.devices = r.devs
		if r.err != nil {
			a.devErr = r.err.Error()
		} else {
			a.devErr = ""
		}
		// Keep the selection if the serial is still there.
		if a.selected >= 0 && a.selected < len(a.devices) {
			// Selection stays by index; re-check below on refresh.
		}
		if len(a.devices) == 0 {
			a.selected = -1
		} else if a.selected < 0 || a.selected >= len(a.devices) {
			a.selected = 0
		}
		a.Invalidate()
	default:
	}
}

// ---------------------------------------------------------------------
// Toasts, jobs, dialogs.
// ---------------------------------------------------------------------

// Toast shows a short notice at the top of the window.
func (a *App) Toast(msg string) {
	a.toast = msg
	a.toastUntil = time.Now().Add(4 * time.Second)
	if a.win != nil {
		a.win.Invalidate()
	}
}

// StartRepair starts a RepairTools job and refreshes the device
// list once it finishes — not immediately, because refreshing while
// the repair restarts the adb server races the kill-server and
// leaves a stale "adb devices failed" error in the device panel.
func (a *App) StartRepair() {
	j := a.Engine.RepairTools()
	a.repairJob = j
	a.StartJob(j)
}

// StartJob shows a job in the floating job-log panel.
func (a *App) StartJob(j *engine.Job) {
	a.activeJob = j
	a.jobDismissed = false
	a.Invalidate()
}

// OpenDialog shows a centred dialog.
func (a *App) OpenDialog(d *Dialog) {
	a.dialog = d
	a.Invalidate()
}

// Confirm opens a two-button confirm dialog.
func (a *App) Confirm(title, body, okLabel string, onOK func(*App) bool) {
	a.OpenDialog(NewDialog(title, image.Rectangle{}, unit.Dp(440),
		func(gtx layout.Context, a *App) layout.Dimensions {
			return DrawLabel(gtx, a.Theme, body, TypeBody, font.Normal, a.Theme.Palette().Text)
		},
		[]DialogButton{
			{Label: "Cancel"},
			{Label: okLabel, Primary: true, OnClick: onOK},
		}))
}

// ApplySettings rebuilds the theme from the settings and persists.
func (a *App) ApplySettings() {
	a.Theme = NewTheme(a.Settings)
	_ = a.Settings.Save()
	a.Invalidate()
}

// DownloadTools downloads platform-tools in the background, reporting
// progress into dlProgress (0..100).
func (a *App) DownloadTools(dir string) {
	if a.dlActive.Load() {
		return
	}
	a.dlActive.Store(true)
	a.dlProgress.Store(0)
	a.dlErr = ""
	a.dlDir = dir
	go func() {
		err := a.Engine.DownloadPlatformTools(dir, func(pct int) {
			a.dlProgress.Store(int32(pct))
			a.Invalidate()
		})
		a.dlActive.Store(false)
		a.dlDone <- err
		a.Invalidate()
	}()
}

// ---------------------------------------------------------------------
// Layout.
// ---------------------------------------------------------------------

// Layout draws one frame: flat background, the active screen, the
// job-log panel, the docked tab bar, toasts and any dialog.
func (a *App) Layout(gtx layout.Context) {
	// Post-dismissal click guard (see armDismissGuard): the
	// wall-clock part absorbs a burst on fast frames; the
	// frame-count part absorbs it when frames take seconds.
	// Computed once per frame, before any rows are laid out.
	now := gtx.Now
	a.suppressClicks = now.Before(a.guardUntil)
	if a.guardFramesLeft > 0 {
		if now.Before(a.guardSince.Add(dismissGuardFrameWindow)) {
			a.suppressClicks = true
			a.guardFramesLeft--
		} else {
			a.guardFramesLeft = 0
		}
	}

	a.pollDevices()
	a.pollDownload()

	// A repair job just finished: re-list devices now that the adb
	// server is back up (see StartRepair).
	if a.repairJob != nil {
		select {
		case <-a.repairJob.Done:
			a.repairJob = nil
			a.RefreshDevices()
		default:
		}
	}

	// A dialog is modal: while one is open, screen controls ignore
	// clicks (see Theme.Modal). Dialog.Layout clears the flag for its
	// own content and restores it afterwards.
	a.Theme.Modal = a.dialog != nil

	// Tab selection (set during last frame's tab-bar layout) drives
	// the router.
	a.tab = TabID(a.tabBar.Selected)

	// Flat neutral background — no wallpaper, no gradient.
	FillRect(gtx, image.Rectangle{Max: gtx.Constraints.Max}, a.Theme.Palette().Bg)
	a.lastFrame = gtx.Now

	// Expire the toast.
	if a.toast != "" && time.Now().After(a.toastUntil) {
		a.toast = ""
	}

	winSize := gtx.Constraints.Max
	layout.Stack{}.Layout(gtx,
		// Screen content.
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{
				Top:    unit.Dp(16),
				Left:   unit.Dp(20),
				Right:  unit.Dp(20),
				Bottom: unit.Dp(64), // room for the docked tab bar
			}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return a.layoutScreen(gtx)
			})
		}),
		// Job-log floating panel (bottom-right, above the tab bar).
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			if a.activeJob == nil || a.jobDismissed {
				return layout.Dimensions{Size: winSize}
			}
			return layout.Inset{Bottom: unit.Dp(72), Right: unit.Dp(16)}.Layout(gtx,
				func(gtx layout.Context) layout.Dimensions {
					return layout.SE.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return a.layoutJobPanel(gtx)
					})
				})
		}),
		// Docked solid tab bar, full width at the bottom.
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			return layout.S.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return a.tabBar.Layout(gtx, a.Theme)
			})
		}),
		// Toast area (top centre).
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			if a.toast == "" {
				return layout.Dimensions{Size: winSize}
			}
			return layout.Inset{Top: unit.Dp(16)}.Layout(gtx,
				func(gtx layout.Context) layout.Dimensions {
					return layout.N.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return GlassCard(gtx, a.Theme, gtx.Dp(unit.Dp(8)), func(gtx layout.Context) layout.Dimensions {
							return layout.UniformInset(unit.Dp(12)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return DrawLabel(gtx, a.Theme, a.toast, TypeSubheadline, font.Medium, a.Theme.Palette().Text)
							})
						})
					})
				})
		}),
		// Dialog on top of everything.
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			if a.dialog == nil {
				return layout.Dimensions{Size: winSize}
			}
			if !a.dialog.Layout(gtx, a.Theme, a) {
				a.dialog = nil
			}
			return layout.Dimensions{Size: winSize}
		}),
	)
}

func (a *App) pollDownload() {
	select {
	case err := <-a.dlDone:
		if err != nil {
			a.dlErr = err.Error()
			a.Toast("Download failed: " + a.dlErr)
		} else {
			a.dlErr = ""
			// Tools were unzipped to <dlDir>/platform-tools.
			toolsDir := filepath.Join(a.dlDir, "platform-tools")
			adb, fb, derr := a.Engine.DetectToolsIn(toolsDir)
			if derr == nil {
				a.toolsAdb, a.toolsFastboot, a.toolsErr = adb, fb, nil
				a.Engine.AdbPath, a.Engine.FastbootPath = adb, fb
				a.Settings.PlatformToolsDir = toolsDir
				_ = a.Settings.Save()
			}
			a.Toast("Platform-tools downloaded")
			a.RefreshDevices()
		}
	default:
	}
}

func (a *App) layoutScreen(gtx layout.Context) layout.Dimensions {
	switch a.tab {
	case TabFiles:
		return layoutFiles(gtx, a)
	case TabStorage:
		return layoutStorage(gtx, a)
	case TabConsole:
		return layoutConsole(gtx, a)
	case TabSettings:
		return layoutSettings(gtx, a)
	default:
		return layoutHome(gtx, a)
	}
}

// layoutJobPanel draws the floating job-log panel: title, live
// lines, progress bar, Cancel / Done. It measures the card first
// (input disabled, ops discarded — the same two-pass trick the
// dialog uses) so the click guard can be registered over the exact
// panel rect BEFORE the real layout registers the buttons: a guard
// registered after the buttons blocks them too.
func (a *App) layoutJobPanel(gtx layout.Context) layout.Dimensions {
	j := a.activeJob
	if j == nil {
		return layout.Dimensions{}
	}
	// Pass 1 — measure only.
	mgtx := gtx
	mgtx.Source = input.Source{}
	macro := op.Record(gtx.Ops)
	dims := a.layoutJobPanelCard(mgtx, j)
	_ = macro.Stop() // discarded; only dims.Size is kept.
	// Guard: clicks on the panel's background must not reach the
	// rows beneath it. The panel floats over the screen; its card
	// draws no input area of its own, so a click on its empty area
	// used to fall through to the Home row underneath and open its
	// dialog (live bug 2026-12-06: a Done-button miss opened the
	// GSI dialog, then the Recovery dialog). Registering a handler
	// over the panel rect — without a PassOp — blocks pointer
	// events to handlers registered before the panel (the screen
	// rows). The panel's own buttons register during the real
	// layout below, after this guard, so they still receive their
	// clicks; the tab bar and dialogs are laid out after the panel
	// and are unaffected.
	clipStack := clip.Rect(image.Rectangle{Max: dims.Size}).Push(gtx.Ops)
	event.Op(gtx.Ops, &a.panelTag)
	clipStack.Pop()
	// Pass 2 — real layout.
	return a.layoutJobPanelCard(gtx, j)
}

// layoutJobPanelCard draws the panel card once and returns its size.
// Layout calls it twice per frame (measure, then draw), so it must
// not assume it runs only once.
func (a *App) layoutJobPanelCard(gtx layout.Context, j *engine.Job) layout.Dimensions {
	pal := a.Theme.Palette()
	// Job finished? Keep the panel until Done is tapped.
	done := false
	select {
	case <-j.Done:
		done = true
	default:
	}
	status := j.Status.String()
	lines := j.Lines()
	if len(lines) > 6 {
		lines = lines[len(lines)-6:]
	}
	if !done {
		// Drive frames while the job runs: log lines arrive from
		// the job goroutine, and a job with known progress does not
		// animate its bar (only the indeterminate bar invalidates).
		// Without this the log could freeze mid-run. 10 fps is
		// plenty for a log panel; low-end mode uses 2 fps.
		interval := 100 * time.Millisecond
		if a.Theme.LowEnd {
			interval = 500 * time.Millisecond
		}
		InvalidateSoon(gtx, gtx.Now.Add(interval))
	}
	// A finished job settles its bar: full on success, empty
	// otherwise. A finished indeterminate bar used to keep sliding
	// (and invalidating at 60 fps) forever after the job ended.
	barValue := j.Progress
	if done {
		if j.Status == engine.JobSuccess {
			barValue = 100
		} else if barValue < 0 {
			barValue = 0
		}
	}
	return ContentCard(gtx, a.Theme, gtx.Dp(unit.Dp(8)), func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Max.X = gtx.Dp(unit.Dp(420))
		gtx.Constraints.Min.X = gtx.Dp(unit.Dp(360))
		return layout.UniformInset(unit.Dp(14)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						// Status dot: amber while running, green on
						// success, red on failure, muted on cancel.
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							c := pal.Accent
							if done {
								switch j.Status {
								case engine.JobSuccess:
									c = pal.Success
								case engine.JobFailed:
									c = pal.Danger
								default:
									c = pal.Muted
								}
							}
							return statusDot(gtx, gtx.Dp(unit.Dp(10)), c)
						}),
						layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return DrawLabel(gtx, a.Theme, j.Title, TypeHeadline, font.SemiBold, pal.Text)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							c := pal.Muted
							if done {
								if j.Status == engine.JobSuccess {
									c = pal.Success
								} else if j.Status == engine.JobFailed {
									c = pal.Danger
								}
							}
							return DrawLabel(gtx, a.Theme, status, TypeFootnote, font.Medium, c)
						}),
					)
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					bar := ProgressBar{Value: barValue}
					return bar.Layout(gtx, a.Theme)
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if len(lines) == 0 {
						return DrawLabel(gtx, a.Theme, "Waiting for output…", TypeFootnote, font.Normal, pal.Muted)
					}
					children := make([]layout.FlexChild, len(lines))
					for i, line := range lines {
						line := line
						children[i] = layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return DrawLabelMono(gtx, a.Theme, line, TypeFootnote, font.Normal, pal.Text)
						})
					}
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if done {
						btn := &a.jobDone
						btn.Label = "Done"
						btn.Small = true
						dims := btn.Layout(gtx, a.Theme)
						if btn.Clicked(gtx) {
							a.activeJob = nil
							a.jobDismissed = true
							a.armDismissGuard(gtx.Now)
						}
						return dims
					}
					btn := &a.jobCancel
					btn.Label = "Cancel"
					btn.Small = true
					dims := btn.Layout(gtx, a.Theme)
					if btn.Clicked(gtx) {
						j.Cancel()
					}
					return dims
				}),
			)
		})
	})
}
