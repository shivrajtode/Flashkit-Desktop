package ui

import (
	"runtime"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"

	"flashkit-desktop/internal/settings"
)

type settingsState struct {
	list             widget.List
	themeSeg         GlassSegmentedControl
	reduceToggle     Toggle
	contrastToggle   Toggle
	animToggle       Toggle
	lowEndToggle     Toggle
	autofixToggle    Toggle
	browseBtn        GlassButton
	downloadBtn      GlassButton
	driverBtn        GlassButton
	xiaomiBtn        GlassButton
	xiaomiRestoreBtn GlassButton
	redetectBtn      GlassButton
	coffeeBtn        GlassButton
	// One Open button per Credits row (only rows with a URL use one).
	creditBtns []GlassButton
}

func newSettingsState(s *settings.Settings) settingsState {
	st := settingsState{
		// NOTE: layout.List's zero Axis is Horizontal — set Vertical.
		list:     widget.List{List: layout.List{Axis: layout.Vertical}},
		themeSeg: GlassSegmentedControl{Options: []string{"Light", "Dark"}},
	}
	if s.Theme == "light" {
		st.themeSeg.Selected = 0
	} else {
		st.themeSeg.Selected = 1
	}
	st.reduceToggle.Set(s.ReduceTransparency)
	st.contrastToggle.Set(s.IncreasedContrast)
	st.animToggle.Set(s.Animations)
	st.lowEndToggle.Set(s.LowEnd)
	st.autofixToggle.Set(s.Autofix)
	st.browseBtn = GlassButton{Label: "Browse…", Glyph: GlyphFolder, Small: true}
	st.downloadBtn = GlassButton{Label: "Download platform-tools", Glyph: GlyphDownload, Small: true}
	st.driverBtn = GlassButton{Label: "Install USB driver (optional)", Glyph: GlyphDownload, Small: true, Primary: true}
	st.xiaomiBtn = GlassButton{Label: "Apply Xiaomi fastboot fix", Glyph: GlyphDownload, Small: true, Primary: true}
	st.xiaomiRestoreBtn = GlassButton{Label: "Restore registry backup", Small: true}
	st.redetectBtn = GlassButton{Label: "Re-run detection", Glyph: GlyphRefresh, Small: true}
	st.coffeeBtn = GlassButton{Label: "Buy me a coffee", Primary: true}
	st.creditBtns = make([]GlassButton, len(Credits))
	for i := range st.creditBtns {
		st.creditBtns[i] = GlassButton{Label: "Open", Small: true}
	}
	return st
}

// layoutSettings draws the Settings screen.
func layoutSettings(gtx layout.Context, a *App) layout.Dimensions {
	s := &a.settings
	pal := a.Theme.Palette()

	// Theme segmented control.
	if s.themeSeg.Selected == 0 {
		if a.Settings.Theme != "light" {
			a.Settings.Theme = "light"
			a.ApplySettings()
		}
	} else {
		if a.Settings.Theme != "dark" {
			a.Settings.Theme = "dark"
			a.ApplySettings()
		}
	}
	// Toggles are laid out (and their changes detected) inside the
	// appearance rows below — exactly once per frame, at their real
	// position.

	sections := []func(gtx layout.Context) layout.Dimensions{
		func(gtx layout.Context) layout.Dimensions {
			return sectionLabel(gtx, a.Theme, "Settings", TypeTitle)
		},
		// Platform-tools.
		func(gtx layout.Context) layout.Dimensions {
			return ContentCard(gtx, a.Theme, gtx.Dp(unit.Dp(8)), func(gtx layout.Context) layout.Dimensions {
				return layout.UniformInset(unit.Dp(18)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return DrawLabel(gtx, a.Theme, "Platform-tools", TypeSubheadline, font.SemiBold, pal.Text)
						}),
						layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							adb := a.toolsAdb
							if adb == "" {
								adb = "not found"
							}
							fb := a.toolsFastboot
							if fb == "" {
								fb = "not found"
							}
							return DrawLabel(gtx, a.Theme, "adb: "+adb+"\nfastboot: "+fb, TypeFootnote, font.Normal, pal.Text)
						}),
						layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if a.toolsErr != nil {
								return DrawLabel(gtx, a.Theme, a.toolsErr.Error(), TypeFootnote, font.Normal, pal.Danger)
							}
							return layout.Dimensions{}
						}),
						layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									d := s.browseBtn.Layout(gtx, a.Theme)
									if s.browseBtn.Clicked(gtx) {
										OpenPicker(a, PickerOptions{
											Title:   "Choose the platform-tools folder",
											DirMode: true,
											OnPick: func(dir string) {
												a.Settings.PlatformToolsDir = dir
												_ = a.Settings.Save()
												adb, fb, err := a.Engine.DetectToolsIn(dir)
												a.toolsAdb, a.toolsFastboot, a.toolsErr = adb, fb, err
												if err != nil {
													a.Toast("Tools not found in that folder")
												} else {
													a.Toast("Platform-tools set")
													a.RefreshDevices()
												}
											},
										})
									}
									return d
								}),
								layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									d := s.downloadBtn.Layout(gtx, a.Theme)
									if s.downloadBtn.Clicked(gtx) {
										a.Confirm("Download platform-tools?",
											"This downloads Google's official platform-tools (~15 MB) for this OS and installs it under the FlashKit config folder.",
											"Download", func(a *App) bool {
												dir, err := settings.Dir()
												if err != nil {
													a.Toast("Cannot find config folder: " + err.Error())
													return false
												}
												a.DownloadTools(dir)
												return false
											})
									}
									return d
								}),
								layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									d := s.redetectBtn.Layout(gtx, a.Theme)
									if s.redetectBtn.Clicked(gtx) {
										adb, fb, err := a.Engine.DetectTools()
										a.toolsAdb, a.toolsFastboot, a.toolsErr = adb, fb, err
										if adb != "" {
											a.Engine.AdbPath = adb
										}
										if fb != "" {
											a.Engine.FastbootPath = fb
										}
										a.RefreshDevices()
									}
									return d
								}),
							)
						}),
						layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if a.dlActive.Load() {
								bar := ProgressBar{Value: float64(a.dlProgress.Load())}
								return bar.Layout(gtx, a.Theme)
							}
							if a.dlErr != "" {
								return DrawLabel(gtx, a.Theme, a.dlErr, TypeFootnote, font.Normal, pal.Danger)
							}
							return layout.Dimensions{}
						}),
					)
				})
			})
		},
		// Appearance.
		func(gtx layout.Context) layout.Dimensions {
			return ContentCard(gtx, a.Theme, gtx.Dp(unit.Dp(8)), func(gtx layout.Context) layout.Dimensions {
				return layout.UniformInset(unit.Dp(18)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return DrawLabel(gtx, a.Theme, "Appearance", TypeSubheadline, font.SemiBold, pal.Text)
						}),
						layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									return DrawLabel(gtx, a.Theme, "Theme", TypeBody, font.Normal, pal.Text)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return s.themeSeg.Layout(gtx, a.Theme)
								}),
							)
						}),
						layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							dims, changed := settingsToggleRow(gtx, a, "Reduce Transparency", "Stronger selection highlights.", &s.reduceToggle)
							if changed {
								a.Settings.ReduceTransparency = s.reduceToggle.Value()
								a.ApplySettings()
							}
							return dims
						}),
						layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							dims, changed := settingsToggleRow(gtx, a, "Increased Contrast", "Stronger text and borders.", &s.contrastToggle)
							if changed {
								a.Settings.IncreasedContrast = s.contrastToggle.Value()
								a.ApplySettings()
							}
							return dims
						}),
						layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							dims, changed := settingsToggleRow(gtx, a, "Animations", "Spring animations.", &s.animToggle)
							if changed {
								a.Settings.Animations = s.animToggle.Value()
								if a.Settings.Animations && a.Settings.LowEnd {
									// Animations on implies Low-end
									// off — the two cannot both be
									// on, or the toggle would lie
									// about the effective state.
									a.Settings.LowEnd = false
									s.lowEndToggle.Set(false)
								}
								a.ApplySettings()
							}
							return dims
						}),
						layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							dims, changed := settingsToggleRow(gtx, a, "Low-end mode", "Fewer animations, slower live updates. For old or low-RAM PCs.", &s.lowEndToggle)
							if changed {
								a.Settings.LowEnd = s.lowEndToggle.Value()
								if a.Settings.LowEnd {
									// Low-end mode turns animations
									// off: the Animations toggle
									// must show the effective state,
									// not stay lit while springs are
									// snapped. (Turning Low-end off
									// leaves Animations off — the
									// user can re-enable it.)
									a.Settings.Animations = false
									s.animToggle.Set(false)
								}
								a.ApplySettings()
							}
							return dims
						}),
						layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							dims, changed := settingsToggleRow(gtx, a, "Auto-fix connection", "Repair adb/fastboot automatically when a connection fails.", &s.autofixToggle)
							if changed {
								a.Settings.Autofix = s.autofixToggle.Value()
								a.ApplySettings()
							}
							return dims
						}),
					)
				})
			})
		},
		// About — the Material 3 Expressive section: live GitHub
		// avatar with one ring, name, description, version, and
		// the Buy Me a Coffee button (see about.go).
		func(gtx layout.Context) layout.Dimensions {
			return layoutAboutCard(gtx, a)
		},
		// Credits.
		func(gtx layout.Context) layout.Dimensions {
			return ContentCard(gtx, a.Theme, gtx.Dp(unit.Dp(8)), func(gtx layout.Context) layout.Dimensions {
				return layout.UniformInset(unit.Dp(18)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					children := make([]layout.FlexChild, 0, len(Credits)*2+2)
					children = append(children,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return DrawLabel(gtx, a.Theme, "Credits", TypeSubheadline, font.SemiBold, pal.Text)
						}),
						layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
					)
					for i, c := range Credits {
						i, c := i, c
						if i > 0 {
							children = append(children, layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout))
						}
						children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											return DrawLabel(gtx, a.Theme, c.Label, TypeCaption, font.Normal, pal.Muted)
										}),
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											return DrawLabelMono(gtx, a.Theme, c.Text, TypeBody, font.Normal, pal.Text)
										}),
									)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									if c.URL == "" {
										return layout.Dimensions{}
									}
									btn := &s.creditBtns[i]
									d := btn.Layout(gtx, a.Theme)
									if btn.Clicked(gtx) {
										if err := OpenURL(c.URL); err != nil {
											a.Toast("Could not open link")
										}
									}
									return d
								}),
							)
						}))
					}
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
				})
			})
		},
	}

	// Windows USB driver card sits between Platform-tools and
	// Appearance on Windows only. It is inserted conditionally
	// (not an empty section) so other platforms' layout — and
	// its click coordinates — do not shift.
	if runtime.GOOS == "windows" {
		driverCard := func(gtx layout.Context) layout.Dimensions {
			return ContentCard(gtx, a.Theme, gtx.Dp(unit.Dp(8)), func(gtx layout.Context) layout.Dimensions {
				return layout.UniformInset(unit.Dp(18)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return DrawLabel(gtx, a.Theme, "USB driver (optional)", TypeSubheadline, font.SemiBold, pal.Text)
						}),
						layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return DrawLabel(gtx, a.Theme, "Optional \u2014 only needed if your phone is not detected in fastboot or adb. Nothing installs automatically. This installs the standard signed Android USB driver included with FlashKit and asks for administrator permission. On 64-bit Windows this universal build stages the signed driver and may guide you through one short Device Manager pick-from-list step if automatic binding is not possible.", TypeFootnote, font.Normal, pal.Muted)
						}),
						layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							s.driverBtn.Label = "Install USB driver (optional)"
							if a.driverFixActive.Load() {
								s.driverBtn.Label = "Installing driver…"
							}
							d := s.driverBtn.Layout(gtx, a.Theme)
							if s.driverBtn.Clicked(gtx) {
								a.StartDriverFix()
							}
							return d
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if a.driverMsg == "" {
								return layout.Dimensions{}
							}
							return layout.Inset{Top: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return DrawLabel(gtx, a.Theme, a.driverMsg, TypeFootnote, font.Normal, pal.Muted)
							})
						}),
					)
				})
			})

		}
		xiaomiCard := func(gtx layout.Context) layout.Dimensions {
			return ContentCard(gtx, a.Theme, gtx.Dp(unit.Dp(8)), func(gtx layout.Context) layout.Dimensions {
				return layout.UniformInset(unit.Dp(18)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return DrawLabel(gtx, a.Theme, "Xiaomi fastboot fix (optional)", TypeSubheadline, font.SemiBold, pal.Text)
						}),
						layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return DrawLabel(gtx, a.Theme, "Optional \u2014 only for Xiaomi/Redmi phones that are not detected in fastboot mode on Windows. FlashKit backs up the current registry values to a file first, then applies the USB compatibility fix for Xiaomi fastboot and installs the signed Xiaomi USB driver included with FlashKit. Windows asks for administrator permission once; nothing runs automatically and no terminal or manual registry editing is needed. Afterwards, replug the phone in fastboot mode, and restart the PC if it still does not appear.", TypeFootnote, font.Normal, pal.Muted)
						}),
						layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							s.xiaomiBtn.Label = "Apply Xiaomi fastboot fix"
							if a.driverFixActive.Load() {
								s.xiaomiBtn.Label = "Working\u2026"
							}
							return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									d := s.xiaomiBtn.Layout(gtx, a.Theme)
									if s.xiaomiBtn.Clicked(gtx) {
										a.StartXiaomiFix()
									}
									return d
								}),
								layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									d := s.xiaomiRestoreBtn.Layout(gtx, a.Theme)
									if s.xiaomiRestoreBtn.Clicked(gtx) {
										a.StartXiaomiRestore()
									}
									return d
								}),
							)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if a.xiaomiMsg == "" {
								return layout.Dimensions{}
							}
							return layout.Inset{Top: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return DrawLabel(gtx, a.Theme, a.xiaomiMsg, TypeFootnote, font.Normal, pal.Muted)
							})
						}),
					)
				})
			})
		}
		sections = append(sections[:2], append([]func(gtx layout.Context) layout.Dimensions{driverCard, xiaomiCard}, sections[2:]...)...)
	}

	return s.list.Layout(gtx, len(sections), func(gtx layout.Context, i int) layout.Dimensions {
		return layout.Inset{Bottom: unit.Dp(14)}.Layout(gtx, sections[i])
	})
}

func settingsToggleRow(gtx layout.Context, a *App, label, hint string, t *Toggle) (layout.Dimensions, bool) {
	pal := a.Theme.Palette()
	changed := false
	dims := layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return DrawLabel(gtx, a.Theme, label, TypeBody, font.Normal, pal.Text)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return DrawLabel(gtx, a.Theme, hint, TypeCaption, font.Normal, pal.Muted)
				}),
			)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d, c := t.Layout(gtx, a.Theme)
			changed = c
			return d
		}),
	)
	return dims, changed
}
