package ui

import (
	"fmt"
	"image"
	"strings"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"

	"flashkit-desktop/internal/engine"
)

type consoleState struct {
	list         widget.List
	logList      widget.List
	seg          GlassSegmentedControl
	field        TextField
	runBtn       GlassButton
	presetClicks []*widget.Clickable
	presets      []engine.Preset
	tool         engine.Tool
	log          []string
	job          *engine.Job
}

func newConsoleState() consoleState {
	c := consoleState{
		// NOTE: layout.List's zero Axis is Horizontal — set Vertical.
		list:    widget.List{List: layout.List{Axis: layout.Vertical}},
		logList: widget.List{List: layout.List{Axis: layout.Vertical}},
		seg:     GlassSegmentedControl{Options: []string{"adb", "fastboot"}},
		tool:    engine.ToolADB,
	}
	c.field.Editor.SingleLine = true
	c.field.Editor.Submit = true
	c.field.Hint = "Type a command, e.g. shell getprop ro.product.model"
	c.runBtn = GlassButton{Label: "Run", Glyph: GlyphPlay, Primary: true}
	c.rebuildPresets()
	return c
}

func (c *consoleState) rebuildPresets() {
	if c.tool == engine.ToolFastboot {
		c.presets = engine.FastbootPresets
	} else {
		c.presets = engine.AdbPresets
	}
	c.presetClicks = make([]*widget.Clickable, len(c.presets))
	for i := range c.presetClicks {
		c.presetClicks[i] = new(widget.Clickable)
	}
}

// layoutConsole draws the console: tool toggle, custom command entry,
// Run, the presets as dense rows, and the mono output log.
func layoutConsole(gtx layout.Context, a *App) layout.Dimensions {
	c := &a.console
	pal := a.Theme.Palette()

	// Typing `adb …` / `fastboot …` switches the tool.
	if t, ok := engine.ToolFromTyped(c.field.Text()); ok && t != c.tool {
		c.tool = t
		c.seg.Selected = int(t)
		c.rebuildPresets()
	}
	// Segmented-control state from last frame's layout.
	if engine.Tool(c.seg.Selected) != c.tool {
		c.tool = engine.Tool(c.seg.Selected)
		c.rebuildPresets()
	}

	// Keep the local log in sync with the running job.
	if c.job != nil {
		c.log = c.job.Lines()
		if len(c.log) > 200 {
			c.log = c.log[len(c.log)-200:]
		}
	}

	// Preset clicks BEFORE layout: Clickable.Layout drains pending
	// click events, so a check after layout would never see them.
	// While a dialog is open (modal) presets ignore clicks, so a
	// click on the dialog cannot run a preset behind it.
	for i := range c.presets {
		if a.Theme.Modal {
			break
		}
		if i < len(c.presetClicks) && c.presetClicks[i].Clicked(gtx) && !a.clicksSuppressed() {
			p := c.presets[i]
			run := func() {
				job := a.Engine.RunPreset(a.Serial(), p)
				c.job = job
				a.StartJob(job)
			}
			if p.Dangerous {
				a.Confirm("Run \""+p.Label+"\"?",
					"This preset is marked dangerous ("+p.Tool.String()+" "+p.Command+"). Make sure you know what it does before running it.",
					"Run it", func(a *App) bool {
						run()
						return false
					})
			} else {
				run()
			}
		}
	}

	runCommand := func() {
		text := strings.TrimSpace(c.field.Text())
		if text == "" {
			a.Toast("Type a command first")
			return
		}
		if t, ok := engine.ToolFromTyped(text); ok {
			c.tool = t
			c.seg.Selected = int(t)
			c.rebuildPresets()
		}
		job := a.Engine.RunConsole(a.Serial(), text, c.tool)
		c.job = job
		a.StartJob(job)
	}

	sections := []func(gtx layout.Context) layout.Dimensions{
		func(gtx layout.Context) layout.Dimensions {
			return sectionLabel(gtx, a.Theme, "Console", TypeTitle)
		},
		func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return c.seg.Layout(gtx, a.Theme)
				}),
				layout.Rigid(layout.Spacer{Width: unit.Dp(12)}.Layout),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return c.field.Layout(gtx, a.Theme)
				}),
				layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					d := c.runBtn.Layout(gtx, a.Theme)
					if c.runBtn.Clicked(gtx) || c.field.Submitted() {
						runCommand()
					}
					return d
				}),
			)
		},
		func(gtx layout.Context) layout.Dimensions {
			return sectionLabel(gtx, a.Theme, "Presets — "+c.tool.String(), TypeHeadline)
		},
		func(gtx layout.Context) layout.Dimensions {
			return consolePresetList(gtx, a)
		},
		func(gtx layout.Context) layout.Dimensions {
			return sectionLabel(gtx, a.Theme, "Output", TypeHeadline)
		},
		func(gtx layout.Context) layout.Dimensions {
			return ContentCard(gtx, a.Theme, gtx.Dp(unit.Dp(8)), func(gtx layout.Context) layout.Dimensions {
				return layout.UniformInset(unit.Dp(12)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					if len(c.log) == 0 {
						return DrawLabel(gtx, a.Theme, "No output yet — run a preset or type a command.", TypeFootnote, font.Normal, pal.Muted)
					}
					children := make([]layout.FlexChild, len(c.log))
					for i, line := range c.log {
						line := line
						children[i] = layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return DrawLabelMono(gtx, a.Theme, line, TypeFootnote, font.Normal, pal.Text)
						})
					}
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
				})
			})
		},
	}

	return c.list.Layout(gtx, len(sections), func(gtx layout.Context, i int) layout.Dimensions {
		return layout.Inset{Bottom: unit.Dp(14)}.Layout(gtx, sections[i])
	})
}

// consolePresetList draws the presets as dense rows in a flat panel:
// mono command label + chevron, hairline dividers. All 35 presets
// (17 adb + 18 fastboot) are reachable by scrolling.
func consolePresetList(gtx layout.Context, a *App) layout.Dimensions {
	c := &a.console
	pal := a.Theme.Palette()
	return ContentCard(gtx, a.Theme, gtx.Dp(unit.Dp(8)), func(gtx layout.Context) layout.Dimensions {
		return layout.UniformInset(unit.Dp(4)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			children := make([]layout.FlexChild, 0, len(c.presets)*2)
			for i, p := range c.presets {
				i, p := i, p
				if i > 0 {
					children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Left: unit.Dp(12), Right: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							w := gtx.Constraints.Max.X
							FillRect(gtx, image.Rect(0, 0, w, 1), pal.Border)
							return layout.Dimensions{Size: image.Pt(w, 1)}
						})
					}))
				}
				children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return c.presetClicks[i].Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.UniformInset(unit.Dp(8)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								// Dense tool-list numbering: the
								// preset's position in its tool's
								// list, in muted mono.
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return DrawLabelMono(gtx, a.Theme, fmt.Sprintf("%02d", i+1), TypeFootnote, font.Normal, pal.Muted)
								}),
								layout.Rigid(layout.Spacer{Width: unit.Dp(10)}.Layout),
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									return DrawLabelMono(gtx, a.Theme, p.Label, TypeSubheadline, font.Normal, pal.Text)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									if p.Dangerous {
										return DrawLabel(gtx, a.Theme, "dangerous", TypeCaption, font.Medium, pal.Danger)
									}
									return layout.Dimensions{}
								}),
								layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									sz := gtx.Dp(unit.Dp(16))
									drawGlyph(gtx, GlyphChevronRight, image.Rect(0, 0, sz, sz), pal.Muted, false)
									return layout.Dimensions{Size: image.Pt(sz, sz)}
								}),
							)
						})
					})
				}))
			}
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
		})
	})
}
