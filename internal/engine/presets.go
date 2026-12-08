package engine

import "strings"

// Tool selects which binary a console command runs under.
type Tool int

const (
	// ToolADB runs the command with adb.
	ToolADB Tool = iota
	// ToolFastboot runs the command with fastboot.
	ToolFastboot
)

// String returns "adb" or "fastboot".
func (t Tool) String() string {
	if t == ToolFastboot {
		return "fastboot"
	}
	return "adb"
}

// Preset is one console shortcut: a label, the command text after the
// tool name, and whether running it needs a danger confirmation.
type Preset struct {
	Tool      Tool
	Label     string
	Command   string
	Dangerous bool
}

// FastbootPresets is the 18 fastboot console presets, copied exactly
// from FlowLogic.kt (ConsolePresets.FASTBOOT) in the APK.
var FastbootPresets = []Preset{
	{ToolFastboot, "devices", "devices", false},
	{ToolFastboot, "reboot", "reboot", false},
	{ToolFastboot, "reboot bootloader", "reboot bootloader", false},
	{ToolFastboot, "reboot recovery", "reboot recovery", false},
	{ToolFastboot, "reboot fastbootd", "reboot fastbootd", false},
	{ToolFastboot, "getvar all", "getvar all", false},
	{ToolFastboot, "getvar product", "getvar product", false},
	{ToolFastboot, "getvar unlocked", "getvar unlocked", false},
	{ToolFastboot, "flashing unlock", "flashing unlock", true},
	{ToolFastboot, "flashing lock", "flashing lock", true},
	{ToolFastboot, "flashing unlock_critical", "flashing unlock_critical", true},
	{ToolFastboot, "flashing lock_critical", "flashing lock_critical", true},
	{ToolFastboot, "oem unlock", "oem unlock", true},
	{ToolFastboot, "oem lock", "oem lock", true},
	{ToolFastboot, "erase cache", "erase cache", false},
	{ToolFastboot, "format userdata", "format userdata", false},
	{ToolFastboot, "set_active a/b", "set_active a", false},
	{ToolFastboot, "reboot-edl (oem edl)", "oem edl", false},
}

// AdbPresets is the 17 adb console presets, copied exactly from
// FlowLogic.kt (ConsolePresets.ADB) in the APK.
var AdbPresets = []Preset{
	{ToolADB, "devices", "devices", false},
	{ToolADB, "reboot", "reboot", false},
	{ToolADB, "reboot bootloader", "reboot bootloader", false},
	{ToolADB, "reboot recovery", "reboot recovery", false},
	{ToolADB, "reboot sideload", "reboot sideload", false},
	{ToolADB, "reboot fastboot", "reboot fastboot", false},
	{ToolADB, "shell getprop ro.product.model", "shell getprop ro.product.model", false},
	{ToolADB, "shell getprop ro.build.version.release", "shell getprop ro.build.version.release", false},
	{ToolADB, "shell wm size", "shell wm size", false},
	{ToolADB, "shell dumpsys battery", "shell dumpsys battery", false},
	{ToolADB, "shell pm list packages", "shell pm list packages", false},
	{ToolADB, "shell df -h", "shell df -h", false},
	{ToolADB, "shell ls /sdcard", "shell ls /sdcard", false},
	{ToolADB, "push / pull", "push", false},
	{ToolADB, "kill-server", "kill-server", false},
	{ToolADB, "start-server", "start-server", false},
	{ToolADB, "remount", "remount", true},
}

// AllPresets returns all 35 console presets (18 fastboot + 17 adb).
func AllPresets() []Preset {
	out := make([]Preset, 0, len(FastbootPresets)+len(AdbPresets))
	out = append(out, FastbootPresets...)
	out = append(out, AdbPresets...)
	return out
}

// ToolFromTyped detects the tool named by typed console input:
// typing `adb …` / `fastboot …` switches the active tool. It returns
// (Tool, true) when the first word names a tool, (0, false) otherwise.
// Same semantics as FlowLogic.kt ConsolePresets.toolFromTyped.
func ToolFromTyped(text string) (Tool, bool) {
	// Exact port of the Kotlin: first word of the
	// leading-trimmed text, lowercased.
	trimmed := strings.TrimLeft(text, " \t")
	word := trimmed
	if i := strings.IndexAny(trimmed, " \t"); i >= 0 {
		word = trimmed[:i]
	}
	switch strings.ToLower(word) {
	case "adb":
		return ToolADB, true
	case "fastboot":
		return ToolFastboot, true
	default:
		return 0, false
	}
}

// StripToolPrefix strips a leading `adb` / `fastboot` word from typed
// console input and returns the rest, trimmed of leading space.
// Input naming no tool is returned trimmed but otherwise unchanged.
// Same semantics as FlowLogic.kt ConsolePresets.stripToolPrefix.
func StripToolPrefix(text string) string {
	trimmed := strings.TrimSpace(text)
	first := trimmed
	if i := strings.IndexAny(trimmed, " \t"); i >= 0 {
		first = trimmed[:i]
	}
	if strings.ToLower(first) == "adb" || strings.ToLower(first) == "fastboot" {
		return strings.TrimLeft(trimmed[len(first):], " \t")
	}
	return trimmed
}
