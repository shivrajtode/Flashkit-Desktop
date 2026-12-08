package ui

import (
	"image"
	"path/filepath"
	"strings"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/unit"

	"flashkit-desktop/internal/engine"
)

// Flow dialogs. Every flow shows its job in the job-log panel with
// live output (App.StartJob). No root / Shizuku / without-root
// concepts anywhere — on a PC adb handles device access.

func requireDevice(a *App) bool {
	if a.HasDevice() {
		return true
	}
	a.Toast("No device attached — connect a device first")
	return false
}

// ---------------------------------------------------------------------
// Partition picker (shared by Flash and Erase): the 12 partitions as
// a button grid, plus a field for a typed/custom name. A typed name
// overrides the selected button.
// ---------------------------------------------------------------------

type partitionPicker struct {
	selected string
	field    TextField
	btns     []GlassButton
}

func newPartitionPicker() *partitionPicker {
	p := &partitionPicker{}
	p.field.Editor.SingleLine = true
	p.field.Hint = "Or type a partition name…"
	p.btns = make([]GlassButton, len(engine.FlashPartitions))
	for i, name := range engine.FlashPartitions {
		p.btns[i] = GlassButton{Label: name, Small: true}
	}
	return p
}

// Partition returns the chosen partition: typed name wins.
func (p *partitionPicker) Partition() string {
	if t := strings.TrimSpace(p.field.Text()); t != "" {
		return t
	}
	return p.selected
}

func (p *partitionPicker) layout(gtx layout.Context, th *Theme) layout.Dimensions {
	rows := make([]layout.FlexChild, 0, 4)
	for start := 0; start < len(engine.FlashPartitions); start += 4 {
		start := start
		rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			children := make([]layout.FlexChild, 0, 7)
			for i := 0; i < 4 && start+i < len(engine.FlashPartitions); i++ {
				idx := start + i
				name := engine.FlashPartitions[idx]
				children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					btn := &p.btns[idx]
					btn.Primary = p.selected == name
					dims := btn.Layout(gtx, th)
					if btn.Clicked(gtx) {
						p.selected = name
						p.field.SetText("")
					}
					return dims
				}))
				if i < 3 && start+i+1 < len(engine.FlashPartitions) {
					children = append(children, layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout))
				}
			}
			return layout.Flex{Axis: layout.Horizontal}.Layout(gtx, children...)
		}))
		rows = append(rows, layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout))
	}
	rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return p.field.Layout(gtx, th)
	}))
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
}

// ---------------------------------------------------------------------
// Sideload.
// ---------------------------------------------------------------------

func openSideload(a *App) {
	if !requireDevice(a) {
		return
	}
	OpenPicker(a, PickerOptions{
		Title:  "Pick a ROM zip to sideload",
		Filter: []string{".zip"},
		OnPick: func(zip string) {
			confirmSideload(a, zip)
		},
	})
}

// confirmSideload shows the sideload confirm dialog for an already
// chosen zip (from the picker or from a file drop). The state is
// re-checked here, not only at pick time: the target may have
// changed between picking and confirming.
func confirmSideload(a *App, zip string) {
	if !requireDevice(a) {
		return
	}
	state := a.Engine.GetState(a.Serial())
	var body, okLabel string
	switch state {
	case "sideload":
		body = "The target is already in sideload mode.\n\nSend " + filepath.Base(zip) + " now?"
		okLabel = "Send it"
	case "device":
		body = "The target is booted. FlashKit will reboot it to sideload mode, wait for it, then send " + filepath.Base(zip) + ".\n\nReboot to sideload & send?"
		okLabel = "Reboot to sideload & send"
	default:
		a.Toast("Sideload needs a booted device or one already in sideload mode (state: " + state + ")")
		return
	}
	a.OpenDialog(NewDialog("Sideload ROM", image.Rectangle{}, unit.Dp(460),
		func(gtx layout.Context, a *App) layout.Dimensions {
			return DrawLabel(gtx, a.Theme, body, TypeBody, font.Normal, a.Theme.Palette().Text)
		},
		[]DialogButton{
			{Label: "Cancel"},
			{Label: okLabel, Primary: true, OnClick: func(a *App) bool {
				a.StartJob(a.Engine.Sideload(a.Serial(), zip))
				return false
			}},
		}))
}

// ---------------------------------------------------------------------
// Flash.
// ---------------------------------------------------------------------

func openFlash(a *App) {
	if !requireDevice(a) {
		return
	}
	st := &flashFlowState{picker: newPartitionPicker()}
	st.pickBtn = GlassButton{Label: "Choose image…", Glyph: GlyphFile, Small: true}
	a.OpenDialog(NewDialog("Flash an image", image.Rectangle{}, unit.Dp(520),
		func(gtx layout.Context, a *App) layout.Dimensions {
			return st.layout(gtx, a)
		},
		[]DialogButton{
			{Label: "Cancel"},
			{Label: "Flash", Primary: true, OnClick: func(a *App) bool {
				return st.confirmAndRun(a)
			}},
		}))
}

type flashFlowState struct {
	picker        *partitionPicker
	imagePath     string
	pickBtn       GlassButton
	verityToggle  Toggle
	disableVerity bool
}

func (st *flashFlowState) layout(gtx layout.Context, a *App) layout.Dimensions {
	pal := a.Theme.Palette()
	part := st.picker.Partition()
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return DrawLabel(gtx, a.Theme, "Partition", TypeSubheadline, font.SemiBold, pal.Text)
		}),
		layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return st.picker.layout(gtx, a.Theme)
		}),
		layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					label := "No image chosen"
					if st.imagePath != "" {
						label = filepath.Base(st.imagePath)
					}
					return DrawLabel(gtx, a.Theme, label, TypeBody, font.Normal, pal.Text)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					d := st.pickBtn.Layout(gtx, a.Theme)
					if st.pickBtn.Clicked(gtx) {
						OpenPicker(a, PickerOptions{
							Title:  "Pick an image to flash",
							Filter: []string{".img", ".bin", ".mbn", ".elf", ".zip"},
							OnPick: func(p string) { st.imagePath = p },
						})
					}
					return d
				}),
			)
		}),
		layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if !engine.OffersDisableVerity(part) {
				return layout.Dimensions{}
			}
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return DrawLabel(gtx, a.Theme, "Disable verity + verification", TypeBody, font.Normal, pal.Text)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					dims, changed := st.verityToggle.Layout(gtx, a.Theme)
					if changed {
						st.disableVerity = st.verityToggle.Value()
					}
					return dims
				}),
			)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if engine.IsRiskyPartition(part) {
				return DrawLabel(gtx, a.Theme, "This is a risky partition (bootloader chain). Flashing needs a typed confirmation.", TypeFootnote, font.Normal, pal.Danger)
			}
			if part != "" {
				return DrawLabel(gtx, a.Theme, "Target must be in fastboot mode.", TypeFootnote, font.Normal, pal.Muted)
			}
			return layout.Dimensions{}
		}),
	)
}

// confirmAndRun validates, gates risky partitions behind a
// type-the-name confirm, then starts the flash job.
func (st *flashFlowState) confirmAndRun(a *App) bool {
	part := st.picker.Partition()
	if part == "" {
		a.Toast("Pick a partition first")
		return true
	}
	if st.imagePath == "" {
		a.Toast("Choose an image first")
		return true
	}
	if engine.IsRiskyPartition(part) {
		field := &TextField{Hint: "Type " + part + " to confirm"}
		field.Editor.SingleLine = true
		a.OpenDialog(NewDialog("Risky partition: "+part, image.Rectangle{}, unit.Dp(460),
			func(gtx layout.Context, a *App) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return DrawLabel(gtx, a.Theme, "Flashing "+part+" can brick the target if the image is wrong. Type the partition name exactly to confirm.", TypeBody, font.Normal, a.Theme.Palette().Text)
					}),
					layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return field.Layout(gtx, a.Theme)
					}),
				)
			},
			[]DialogButton{
				{Label: "Cancel"},
				{Label: "Flash " + part, Primary: true, OnClick: func(a *App) bool {
					if field.Text() != part {
						a.Toast("Type the partition name exactly")
						return true
					}
					a.StartJob(a.Engine.Flash(a.Serial(), part, st.imagePath, st.disableVerity))
					return false
				}},
			}))
		return false // close the flash dialog; the confirm takes over
	}
	a.StartJob(a.Engine.Flash(a.Serial(), part, st.imagePath, st.disableVerity))
	return false
}

// ---------------------------------------------------------------------
// Erase — TRIPLE-GATED.
// ---------------------------------------------------------------------

func openErase(a *App) {
	if !requireDevice(a) {
		return
	}
	picker := newPartitionPicker()
	a.OpenDialog(NewDialog("Erase a partition", image.Rectangle{}, unit.Dp(520),
		func(gtx layout.Context, a *App) layout.Dimensions {
			return picker.layout(gtx, a.Theme)
		},
		[]DialogButton{
			{Label: "Cancel"},
			{Label: "Continue", Primary: true, OnClick: func(a *App) bool {
				part := picker.Partition()
				if part == "" {
					a.Toast("Pick a partition first")
					return true
				}
				eraseWarning1(a, part)
				return false
			}},
		}))
}

func eraseWarning1(a *App, part string) {
	a.OpenDialog(NewDialog("WARNING 1 of 3", image.Rectangle{}, unit.Dp(460),
		func(gtx layout.Context, a *App) layout.Dimensions {
			return DrawLabel(gtx, a.Theme, "You are about to ERASE the "+part+" partition on the target.\n\nEverything on that partition will be permanently destroyed.", TypeBody, font.Normal, a.Theme.Palette().Text)
		},
		[]DialogButton{
			{Label: "Cancel"},
			{Label: "I understand — continue", Primary: true, OnClick: func(a *App) bool {
				eraseWarning2(a, part)
				return false
			}},
		}))
}

func eraseWarning2(a *App, part string) {
	a.OpenDialog(NewDialog("WARNING 2 of 3", image.Rectangle{}, unit.Dp(460),
		func(gtx layout.Context, a *App) layout.Dimensions {
			return DrawLabel(gtx, a.Theme, "This cannot be undone. If "+part+" holds the bootloader, system, or user data, the target may not boot again until it is re-flashed.\n\nAre you sure you want to erase "+part+"?", TypeBody, font.Normal, a.Theme.Palette().Text)
		},
		[]DialogButton{
			{Label: "Cancel"},
			{Label: "Yes, erase it", Primary: true, OnClick: func(a *App) bool {
				eraseWarning3(a, part)
				return false
			}},
		}))
}

func eraseWarning3(a *App, part string) {
	field := &TextField{Hint: "Type " + part + " to confirm"}
	field.Editor.SingleLine = true
	a.OpenDialog(NewDialog("WARNING 3 of 3", image.Rectangle{}, unit.Dp(460),
		func(gtx layout.Context, a *App) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return DrawLabel(gtx, a.Theme, "Final check: type the partition name exactly to erase it.", TypeBody, font.Normal, a.Theme.Palette().Text)
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return field.Layout(gtx, a.Theme)
				}),
			)
		},
		[]DialogButton{
			{Label: "Cancel"},
			{Label: "Erase " + part, Primary: true, OnClick: func(a *App) bool {
				if field.Text() != part {
					a.Toast("Type the partition name exactly")
					return true
				}
				a.StartJob(a.Engine.Erase(a.Serial(), part))
				return false
			}},
		}))
}

// ---------------------------------------------------------------------
// Install APK.
// ---------------------------------------------------------------------

func openInstall(a *App) {
	if !requireDevice(a) {
		return
	}
	OpenPicker(a, PickerOptions{
		Title:  "Pick an APK to install",
		Filter: []string{".apk"},
		OnPick: func(apk string) {
			confirmInstall(a, apk)
		},
	})
}

// confirmInstall shows the install dialog for an already chosen APK
// (from the picker or from a file drop).
func confirmInstall(a *App, apk string) {
	if !requireDevice(a) {
		return
	}
	st := &installFlowState{apkPath: apk}
	st.reinstall.Set(true)
	a.OpenDialog(NewDialog("Install APK", image.Rectangle{}, unit.Dp(460),
		func(gtx layout.Context, a *App) layout.Dimensions {
			return st.layout(gtx, a)
		},
		[]DialogButton{
			{Label: "Cancel"},
			{Label: "Install", Primary: true, OnClick: func(a *App) bool {
				a.StartJob(a.Engine.InstallAPK(a.Serial(), st.apkPath,
					st.reinstall.Value(), st.downgrade.Value(), st.grant.Value()))
				return false
			}},
		}))
}

type installFlowState struct {
	apkPath   string
	reinstall Toggle
	downgrade Toggle
	grant     Toggle
}

func (st *installFlowState) layout(gtx layout.Context, a *App) layout.Dimensions {
	pal := a.Theme.Palette()
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return DrawLabel(gtx, a.Theme, filepath.Base(st.apkPath), TypeBody, font.SemiBold, pal.Text)
		}),
		layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return DrawLabel(gtx, a.Theme, st.apkPath, TypeFootnote, font.Normal, pal.Muted)
		}),
		layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return installToggleRow(gtx, a, "-r  Reinstall", "Keep data when reinstalling.", &st.reinstall)
		}),
		layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return installToggleRow(gtx, a, "-d  Allow downgrade", "Install even if the APK is older than the installed app.", &st.downgrade)
		}),
		layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return installToggleRow(gtx, a, "-g  Grant permissions", "Grant all runtime permissions on install.", &st.grant)
		}),
	)
}

func installToggleRow(gtx layout.Context, a *App, label, hint string, t *Toggle) layout.Dimensions {
	dims, _ := settingsToggleRow(gtx, a, label, hint, t)
	return dims
}

// ---------------------------------------------------------------------
// Reboot.
// ---------------------------------------------------------------------

func openReboot(a *App) {
	if !requireDevice(a) {
		return
	}
	d, _ := a.SelectedDevice()
	targets := []string{"system", "bootloader", "recovery", "sideload", "fastbootd"}
	if d.Fastboot || d.State == "bootloader" || d.State == "fastbootd" {
		// Fastboot-mode targets cannot reboot to sideload.
		targets = []string{"system", "bootloader", "recovery", "fastbootd"}
	}
	seg := &GlassSegmentedControl{Options: targets}
	a.OpenDialog(NewDialog("Reboot target", image.Rectangle{}, unit.Dp(480),
		func(gtx layout.Context, a *App) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return DrawLabel(gtx, a.Theme, "Current state: "+d.State, TypeBody, font.Normal, a.Theme.Palette().Text)
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return seg.Layout(gtx, a.Theme)
				}),
			)
		},
		[]DialogButton{
			{Label: "Cancel"},
			{Label: "Reboot", Primary: true, OnClick: func(a *App) bool {
				target := targets[seg.Selected]
				a.StartJob(a.Engine.Reboot(a.Serial(), target))
				// The device list changes after a reboot.
				a.RefreshDevices()
				return false
			}},
		}))
}

// ---------------------------------------------------------------------
// GSI.
// ---------------------------------------------------------------------

func openGSI(a *App) {
	if !requireDevice(a) {
		return
	}
	st := &gsiFlowState{
		modeSeg: GlassSegmentedControl{Options: []string{"Clean flash", "Dirty flash system.img", "Dirty flash super.img"}},
	}
	st.vbmetaBtn = GlassButton{Label: "Choose vbmeta…", Glyph: GlyphFile, Small: true}
	st.imageBtn = GlassButton{Label: "Choose image…", Glyph: GlyphFile, Small: true}
	a.OpenDialog(NewDialog("GSI flash", image.Rectangle{}, unit.Dp(520),
		func(gtx layout.Context, a *App) layout.Dimensions {
			return st.layout(gtx, a)
		},
		[]DialogButton{
			{Label: "Cancel"},
			{Label: "Flash GSI", Primary: true, OnClick: func(a *App) bool {
				clean := st.modeSeg.Selected == 0
				kind := "system"
				if st.modeSeg.Selected == 2 {
					kind = "super"
				}
				if st.vbmetaPath == "" {
					a.Toast("Choose a vbmeta image first")
					return true
				}
				if st.imagePath == "" {
					a.Toast("Choose a system/super image first")
					return true
				}
				a.StartJob(a.Engine.GSIFlash(a.Serial(), st.vbmetaPath, st.imagePath, clean, kind))
				return false
			}},
		}))
}

type gsiFlowState struct {
	modeSeg    GlassSegmentedControl
	vbmetaPath string
	imagePath  string
	vbmetaBtn  GlassButton
	imageBtn   GlassButton
}

func (st *gsiFlowState) layout(gtx layout.Context, a *App) layout.Dimensions {
	pal := a.Theme.Palette()
	imgLabel := "system.img"
	if st.modeSeg.Selected == 2 {
		imgLabel = "super.img"
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return st.modeSeg.Layout(gtx, a.Theme)
		}),
		layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return DrawLabel(gtx, a.Theme, "Target must be in fastboot mode. Clean flash erases system + product first; dirty flash keeps data.", TypeFootnote, font.Normal, pal.Muted)
		}),
		layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					label := "vbmeta: no image chosen"
					if st.vbmetaPath != "" {
						label = "vbmeta: " + filepath.Base(st.vbmetaPath)
					}
					return DrawLabel(gtx, a.Theme, label, TypeBody, font.Normal, pal.Text)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					d := st.vbmetaBtn.Layout(gtx, a.Theme)
					if st.vbmetaBtn.Clicked(gtx) {
						OpenPicker(a, PickerOptions{
							Title:  "Pick a vbmeta image",
							Filter: []string{".img", ".bin"},
							OnPick: func(p string) { st.vbmetaPath = p },
						})
					}
					return d
				}),
			)
		}),
		layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					label := imgLabel + ": no image chosen"
					if st.imagePath != "" {
						label = imgLabel + ": " + filepath.Base(st.imagePath)
					}
					return DrawLabel(gtx, a.Theme, label, TypeBody, font.Normal, pal.Text)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					d := st.imageBtn.Layout(gtx, a.Theme)
					if st.imageBtn.Clicked(gtx) {
						OpenPicker(a, PickerOptions{
							Title:  "Pick a " + imgLabel + " image",
							Filter: []string{".img", ".bin"},
							OnPick: func(p string) { st.imagePath = p },
						})
					}
					return d
				}),
			)
		}),
	)
}

// ---------------------------------------------------------------------
// Recovery black-screen fix.
// ---------------------------------------------------------------------

func openRecoveryFix(a *App) {
	if !requireDevice(a) {
		return
	}
	steps := ""
	for _, s := range engine.RecoveryFixSteps {
		steps += "• " + s + "\n"
	}
	a.OpenDialog(NewDialog("Recovery black-screen fix", image.Rectangle{}, unit.Dp(520),
		func(gtx layout.Context, a *App) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return DrawLabel(gtx, a.Theme, "The target must be in recovery with working adb, or booted.\n\nThis mounts the vendor partition (where the display blobs live), disables the HWC virtual display, and forces the backlight on:", TypeBody, font.Normal, a.Theme.Palette().Text)
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return DrawLabel(gtx, a.Theme, strings.TrimRight(steps, "\n"), TypeFootnote, font.Normal, a.Theme.Palette().Muted)
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return DrawLabel(gtx, a.Theme, "Best-effort: a recovery with missing display drivers needs a different recovery build.", TypeFootnote, font.Normal, a.Theme.Palette().Muted)
				}),
			)
		},
		[]DialogButton{
			{Label: "Cancel"},
			{Label: "Run fix", Primary: true, OnClick: func(a *App) bool {
				a.StartJob(a.Engine.RecoveryFix(a.Serial()))
				return false
			}},
		}))
}
