package ui

import (
	"fmt"
	"image"
	"image/color"
	"runtime"
	"strings"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"

	"flashkit-desktop/internal/engine"
)

// homeActionDef is one row in the Home action groups.
type homeActionDef struct {
	label       string
	desc        string
	glyph       GlyphKind
	needsDevice bool
}

// homeActions is the full action list, grouped on screen as
// Device (0–2), System (3–6). Refresh and repair live on the
// device panel above, not as rows — they used to be duplicated
// there (Tools group) and the panel had two repair buttons.
var homeActions = []homeActionDef{
	{"Sideload a ROM zip", "Send a .zip to recovery sideload", GlyphUpload, true},
	{"Flash an image", "Write an image to a partition", GlyphFile, true},
	{"Install an APK", "Install an app package on the target", GlyphDevice, true},
	{"Reboot target", "Reboot to system, bootloader or recovery", GlyphRefresh, true},
	{"Erase a partition", "Wipe a partition — triple-gated", GlyphTrash, true},
	{"GSI flash", "Flash a generic system image", GlyphStorage, true},
	{"Recovery black-screen fix", "Fix the display in recovery", GlyphWarning, true},
}

type homeState struct {
	list       widget.List
	refreshBtn GlassButton
	fixBtn     GlassButton
	rowClicks  []*widget.Clickable
	seg        GlassSegmentedControl
}

func newHomeState() homeState {
	h := homeState{
		// NOTE: layout.List's zero Axis is Horizontal — set Vertical.
		list: widget.List{List: layout.List{Axis: layout.Vertical}},
	}
	h.refreshBtn = GlassButton{Label: "Refresh status", Glyph: GlyphRefresh, Small: true}
	h.fixBtn = GlassButton{Label: "Fix connection now", Glyph: GlyphCheck, Small: true, Primary: true}
	h.rowClicks = make([]*widget.Clickable, len(homeActions))
	for i := range h.rowClicks {
		h.rowClicks[i] = new(widget.Clickable)
	}
	return h
}

// deviceStatusWord returns the status word and its colour for the
// device panel. Bootloader and fastbootd get their own words: they
// accept different partitions (logical partitions only flash in
// fastbootd), so one shared FASTBOOT label hid which mode the
// phone was really in. States the user must clear by hand
// (offline / unauthorized / no-permissions) are red.
func deviceStatusWord(d engine.Device, pal Palette) (string, color.NRGBA) {
	switch d.State {
	case "fastbootd":
		return "FASTBOOTD", pal.Accent
	case "bootloader":
		return "BOOTLOADER", pal.Accent
	case "device":
		return "DEVICE", pal.Success
	case "recovery":
		return "RECOVERY", pal.Success
	case "sideload":
		return "SIDELOAD", pal.Accent
	case "offline":
		return "OFFLINE", pal.Danger
	case "unauthorized":
		return "UNAUTHORIZED", pal.Danger
	case "no-permissions":
		return "NO PERMISSIONS", pal.Danger
	default:
		if d.Fastboot {
			return "BOOTLOADER", pal.Accent
		}
		return strings.ToUpper(string(d.State)), pal.Muted
	}
}

// deviceHint is the one-line fix shown under the device detail for
// states that need the user's hands, or "" when all is well.
func deviceHint(d engine.Device) string {
	switch d.State {
	case "unauthorized":
		return "Unlock the phone and tap Allow on the USB debugging prompt. If the phone is in recovery/sideload there is no Allow prompt there: replug, try a USB 2.0 port, and use Settings \u2192 Install USB driver (optional) if it still does not show."
	case "offline":
		return "Unplug and replug the cable, try a USB 2.0 port or hub for older phones, use Settings \u2192 Install USB driver (optional), or tap Fix connection now."
	case "no-permissions":
		return "This PC cannot open the device: install Android udev rules (plugdev group), then replug."
	case "fastbootd":
		return "Userspace fastboot: logical partitions (system, vendor, product) flash here."
	}
	return ""
}

// noDeviceHint is the platform-specific line under "No device
// attached", ordered by what actually fixes an invisible phone:
// cable/port first (a charge-only cable or a flaky USB 3 port
// hides older phones in fastboot), then the phone's mode, then
// the host-side fix for the OS. Driver advice stays conditional
// ("if a driver problem is shown below") — the panel already
// reports a missing driver in the panel below when
// one is really missing, and unconditional driver advice sent a
// user whose driver was fine hunting through unrelated PC
// driver screens (2026-12-11).
func noDeviceHint(goos string) string {
	switch goos {
	case "windows":
		return "Phone plugged in but not showing? Check the cable, try another USB port (USB 2.0 preferred for older phones), and confirm the phone is in fastboot or has USB debugging on. If a driver problem is shown below, use Settings \u2192 Install USB driver (optional). Xiaomi/Redmi phone still not detected in fastboot? Use Settings \u2192 Xiaomi fastboot fix (optional)."
	case "linux":
		return "Phone plugged in but not showing? Check the cable, try another USB port (USB 2.0 preferred for older phones), and confirm the phone is in fastboot or has USB debugging on. If it still does not show, install Android udev rules and join the plugdev group, then replug."
	default:
		return "Phone plugged in but not showing? Check the cable, try another USB port (USB 2.0 preferred for older phones), and confirm the phone is in fastboot or has USB debugging on."
	}
}

// missingToolsMessage names any missing adb/fastboot binary and
// the one-tap fix, or "" when both tools are present. Without
// it, a PC missing fastboot showed the same "No targets found"
// as a PC with nothing plugged in, so a phone sitting in
// fastboot looked like a cable problem.
func missingToolsMessage(adbPath, fastbootPath string) string {
	var missing []string
	if adbPath == "" {
		missing = append(missing, "adb")
	}
	if fastbootPath == "" {
		missing = append(missing, "fastboot")
	}
	if len(missing) == 0 {
		return ""
	}
	return strings.Join(missing, " and ") + " not found — FlashKit cannot see the phone without it. Download platform-tools in Settings (Download platform-tools)."
}

// driverPanelMessage is the driver-state line under the
// device panel. It names the count when several interfaces
// have problems, distinguishes a bound-but-silent offline
// phone and a wrong/broken driver from a missing one, and
// shows informational vendor-mode guidance instead of a plain
// "no device" when such a mode is present.
func driverPanelMessage(issues, modes []engine.DriverIssue, driverMsg string) (string, bool) {
	if len(issues) > 0 {
		issue := issues[0]
		var msg string
		switch {
		case issue.Offline:
			msg = "Phone is plugged in but not answering (adb offline). Use Settings \u2192 Install USB driver (optional) to rebind its interface while it stays in this mode, and try a USB 2.0 port or hub for older phones."
		case issue.ProblemCode != 0:
			msg = fmt.Sprintf("Phone is plugged in but Windows cannot use its driver (%s, Code %d). Use Settings \u2192 Install USB driver (optional).", issue.Name, issue.ProblemCode)
		case issue.Service != "":
			msg = fmt.Sprintf("Phone is plugged in but Windows bound the wrong driver to it (%s, service %s). Use Settings \u2192 Install USB driver (optional).", issue.Name, issue.Service)
		default:
			msg = fmt.Sprintf("Phone is plugged in but Windows has no driver for it (%s). Use Settings \u2192 Install USB driver (optional).", issue.Name)
		}
		if len(issues) > 1 {
			msg += fmt.Sprintf(" %d interfaces have driver problems.", len(issues))
		}
		return msg, true
	}
	if len(modes) > 0 {
		msg := modes[0].Guidance
		if msg == "" {
			msg = modes[0].Name + " detected."
		}
		if len(modes) > 1 {
			msg += fmt.Sprintf(" %d such devices detected.", len(modes))
		}
		return msg, true
	}
	return driverMsg, driverMsg != ""
}

// modePanelTitle is the headline for an informational mode
// detection in place of "No device attached".
func modePanelTitle(mode engine.DriverIssue) string {
	switch mode.Kind {
	case "samsung-download":
		return "Samsung download mode detected"
	case "qualcomm-edl":
		return "Qualcomm EDL mode detected"
	case "mtk-preloader":
		return "MediaTek preloader mode detected"
	case "composite-parent":
		return "USB device problem detected"
	default:
		if mode.Name != "" {
			return mode.Name + " detected"
		}
		return "Device detected in another mode"
	}
}

// statusDot draws a filled circle of the given size and colour.
func statusDot(gtx layout.Context, size int, col color.NRGBA) layout.Dimensions {
	r := image.Rectangle{Max: image.Pt(size, size)}
	paint.FillShape(gtx.Ops, col, clip.Ellipse(r).Op(gtx.Ops))
	return layout.Dimensions{Size: image.Pt(size, size)}
}

// layoutHome draws the Home screen: brand header, status-led device
// panel, grouped action rows (Device / System). No card grid, no
// credit line.
func layoutHome(gtx layout.Context, a *App) layout.Dimensions {
	h := &a.home
	pal := a.Theme.Palette()
	hasDevice := a.HasDevice()

	// Row clicks BEFORE layout: Clickable.Layout drains pending
	// click events, so a check after layout would never see them.
	// Events read here were tagged using last frame's area
	// registration. While a dialog is open (modal) rows ignore
	// clicks, so a click on the dialog cannot act on the screen
	// behind it.
	for i := range homeActions {
		if a.Theme.Modal {
			break
		}
		if h.rowClicks[i].Clicked(gtx) && !a.clicksSuppressed() {
			if homeActions[i].needsDevice && !hasDevice {
				continue
			}
			homeAction(a, i)
		}
	}

	// Device selector options (serials) for the segmented control.
	serials := make([]string, len(a.devices))
	for i, d := range a.devices {
		serials[i] = d.Serial
	}

	sections := []func(gtx layout.Context) layout.Dimensions{
		// Header: brand mark — solid amber tile with a charcoal
		// bolt, wordmark, build tag. Flat, no gradient.
		func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					sz := gtx.Dp(unit.Dp(30))
					r := image.Rectangle{Max: image.Pt(sz, sz)}
					FillRRect(gtx, r, gtx.Dp(unit.Dp(6)), pal.Accent)
					in := gtx.Dp(unit.Dp(5))
					drawGlyph(gtx, GlyphBolt, image.Rectangle{
						Min: image.Pt(in, in),
						Max: image.Pt(sz-in, sz-in),
					}, color.NRGBA{R: 0x17, G: 0x18, B: 0x1A, A: 0xFF}, false)
					return layout.Dimensions{Size: image.Pt(sz, sz)}
				}),
				layout.Rigid(layout.Spacer{Width: unit.Dp(10)}.Layout),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return DrawLabel(gtx, a.Theme, "FLASHKIT", TypeTitle, font.SemiBold, pal.Text)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return DrawLabelMono(gtx, a.Theme, "v1.3.0", TypeFootnote, font.Normal, pal.Muted)
				}),
			)
		},
		// Device panel: status-led. The state word + dot lead; the
		// serial is mono; the detail line only joins parts that
		// exist (an empty model used to leave a leading "·"); the
		// tools line names the adb binary in use.
		func(gtx layout.Context) layout.Dimensions {
			return ContentCard(gtx, a.Theme, gtx.Dp(unit.Dp(8)), func(gtx layout.Context) layout.Dimensions {
				return layout.UniformInset(unit.Dp(16)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						// Status row: dot + state word.
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							word, col := "NO DEVICE", pal.Danger
							if hasDevice {
								d, _ := a.SelectedDevice()
								word, col = deviceStatusWord(d, pal)
							}
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return statusDot(gtx, gtx.Dp(unit.Dp(10)), col)
								}),
								layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return DrawLabel(gtx, a.Theme, word, TypeHeadline, font.SemiBold, col)
								}),
							)
						}),
						layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
						// Serial + detail, or the no-device hint.
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if !hasDevice {
								if len(a.driverModes) > 0 && len(a.driverIssues) == 0 {
									mode := a.driverModes[0]
									return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											return DrawLabel(gtx, a.Theme, modePanelTitle(mode), TypeBody, font.Medium, pal.Text)
										}),
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											return DrawLabel(gtx, a.Theme, mode.Guidance, TypeFootnote, font.Normal, pal.Muted)
										}),
									)
								}
								return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return DrawLabel(gtx, a.Theme, "No device attached", TypeBody, font.Medium, pal.Text)
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return DrawLabel(gtx, a.Theme, "Connect a device over USB with USB debugging on.", TypeFootnote, font.Normal, pal.Muted)
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return DrawLabel(gtx, a.Theme, noDeviceHint(runtime.GOOS), TypeFootnote, font.Normal, pal.Muted)
									}),
								)
							}
							d, _ := a.SelectedDevice()
							transport := "USB (adb)"
							if d.Fastboot || d.State == "bootloader" || d.State == "fastbootd" {
								transport = "fastboot"
							}
							model := d.Model
							if d.Product != "" && d.Product != d.Model {
								if model == "" {
									model = d.Product
								} else {
									model = fmt.Sprintf("%s (%s)", d.Model, d.Product)
								}
							}
							parts := []string{}
							if model != "" {
								parts = append(parts, model)
							}
							parts = append(parts, string(d.State), transport)
							if d.Slot != "" {
								parts = append(parts, "slot "+strings.ToUpper(d.Slot))
							}
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return DrawLabelMono(gtx, a.Theme, d.Serial, TypeSubheadline, font.SemiBold, pal.Text)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return DrawLabel(gtx, a.Theme, strings.Join(parts, " · "), TypeFootnote, font.Normal, pal.Muted)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									if a.toolsErr != nil {
										return DrawLabel(gtx, a.Theme, "platform-tools not found — download in Settings", TypeFootnote, font.Normal, pal.Danger)
									}
									path := a.toolsAdb
									if len(path) > 64 {
										path = "..." + path[len(path)-61:]
									}
									return DrawLabelMono(gtx, a.Theme, path, TypeFootnote, font.Normal, pal.Muted)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									if hint := deviceHint(d); hint != "" {
										return DrawLabel(gtx, a.Theme, hint, TypeFootnote, font.Normal, pal.Danger)
									}
									return layout.Dimensions{}
								}),
							)
						}),
						layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							// A missing tool outranks the generic
							// empty-list text (and the duplicate
							// listing error): it is the actual
							// reason the phone cannot appear, and
							// it names the fix.
							if msg := missingToolsMessage(a.toolsAdb, a.toolsFastboot); msg != "" && len(a.devices) == 0 {
								return DrawLabel(gtx, a.Theme, msg, TypeFootnote, font.Normal, pal.Danger)
							}
							if a.devErr != "" {
								return DrawLabel(gtx, a.Theme, a.devErr, TypeFootnote, font.Normal, pal.Danger)
							}
							if len(a.devices) == 0 {
								return DrawLabel(gtx, a.Theme, "No targets found. Check the cable, USB debugging, and the RSA prompt on the device.", TypeFootnote, font.Normal, pal.Muted)
							}
							return layout.Dimensions{}
						}),
						layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if len(serials) > 1 {
								h.seg.Options = serials
								h.seg.Selected = a.selected
								dims := h.seg.Layout(gtx, a.Theme)
								a.selected = h.seg.Selected
								if a.selected >= 0 && a.selected < len(a.devices) {
									a.selectedSerial = a.devices[a.selected].Serial
								}
								return dims
							}
							return layout.Dimensions{}
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							modes := a.driverModes
							if !hasDevice && len(a.driverIssues) == 0 {
								modes = nil // already shown in place of "No device attached"
							}
							msg, show := driverPanelMessage(a.driverIssues, modes, a.driverMsg)
							if !show {
								return layout.Dimensions{}
							}
							col := pal.Muted
							if len(a.driverIssues) > 0 {
								col = pal.Danger
							}
							return layout.Inset{Top: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return DrawLabel(gtx, a.Theme, msg, TypeFootnote, font.Normal, col)
							})
						}),
						layout.Rigid(layout.Spacer{Height: unit.Dp(12)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									d := h.refreshBtn.Layout(gtx, a.Theme)
									if h.refreshBtn.Clicked(gtx) {
										a.RefreshDevicesManual()
									}
									return d
								}),
								layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									d := h.fixBtn.Layout(gtx, a.Theme)
									if h.fixBtn.Clicked(gtx) {
										a.StartRepair()
									}
									return d
								}),
							)
						}),
					)
				})
			})
		},
		// Action groups.
		func(gtx layout.Context) layout.Dimensions {
			return homeActionGroup(gtx, a, "Device", []int{0, 1, 2})
		},
		func(gtx layout.Context) layout.Dimensions {
			return homeActionGroup(gtx, a, "System", []int{3, 4, 5, 6})
		},
		// Drop hint (Windows): files dropped onto the window are
		// routed by type — .zip sideloads, .apk installs, other
		// files push to the target. No drag-over highlight exists
		// with WM_DROPFILES, so the hint is static text.
		func(gtx layout.Context) layout.Dimensions {
			return DrawLabel(gtx, a.Theme, "Drop a .zip, .apk or file onto this window to sideload, install or push it.", TypeFootnote, font.Normal, pal.Muted)
		},
	}

	return h.list.Layout(gtx, len(sections), func(gtx layout.Context, i int) layout.Dimensions {
		// Full-width sections.
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.Inset{Bottom: unit.Dp(16)}.Layout(gtx, sections[i])
	})
}

// homeActionGroup draws one labelled group of action rows inside a
// flat panel, rows separated by hairlines.
func homeActionGroup(gtx layout.Context, a *App, title string, idxs []int) layout.Dimensions {
	pal := a.Theme.Palette()
	hasDevice := a.HasDevice()
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return sectionLabel(gtx, a.Theme, title, TypeHeadline)
		}),
		layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return ContentCard(gtx, a.Theme, gtx.Dp(unit.Dp(8)), func(gtx layout.Context) layout.Dimensions {
				return layout.UniformInset(unit.Dp(4)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					children := make([]layout.FlexChild, 0, len(idxs)*2)
					for n, idx := range idxs {
						idx := idx
						if n > 0 {
							children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return layout.Inset{Left: unit.Dp(14), Right: unit.Dp(14)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									w := gtx.Constraints.Max.X
									FillRect(gtx, image.Rect(0, 0, w, 1), pal.Border)
									return layout.Dimensions{Size: image.Pt(w, 1)}
								})
							}))
						}
						children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return homeActionRow(gtx, a, idx, hasDevice)
						}))
					}
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
				})
			})
		}),
	)
}

// homeActionRow draws one action row: glyph + name + one-line
// description + chevron. Disabled rows (no device) are dimmed and
// do not respond.
func homeActionRow(gtx layout.Context, a *App, idx int, hasDevice bool) layout.Dimensions {
	h := &a.home
	pal := a.Theme.Palette()
	act := homeActions[idx]
	disabled := act.needsDevice && !hasDevice
	return h.rowClicks[idx].Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		nameCol, descCol, glyphCol := pal.Text, pal.Muted, pal.Muted
		if disabled {
			nameCol, descCol, glyphCol = pal.Muted, pal.Muted, pal.Muted
		}
		return layout.UniformInset(unit.Dp(10)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					sz := gtx.Dp(unit.Dp(18))
					drawGlyph(gtx, act.glyph, image.Rect(0, 0, sz, sz), glyphCol, false)
					return layout.Dimensions{Size: image.Pt(sz, sz)}
				}),
				layout.Rigid(layout.Spacer{Width: unit.Dp(12)}.Layout),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return DrawLabel(gtx, a.Theme, act.label, TypeBody, font.Medium, nameCol)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return DrawLabel(gtx, a.Theme, act.desc, TypeFootnote, font.Normal, descCol)
						}),
					)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					sz := gtx.Dp(unit.Dp(18))
					drawGlyph(gtx, GlyphChevronRight, image.Rect(0, 0, sz, sz), glyphCol, false)
					return layout.Dimensions{Size: image.Pt(sz, sz)}
				}),
			)
		})
	})
}

func homeAction(a *App, idx int) {
	switch idx {
	case 0:
		openSideload(a)
	case 1:
		openFlash(a)
	case 2:
		openInstall(a)
	case 3:
		openReboot(a)
	case 4:
		openErase(a)
	case 5:
		openGSI(a)
	case 6:
		openRecoveryFix(a)
	}
}
