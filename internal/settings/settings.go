// Package settings persists FlashKit Desktop preferences as JSON.
//
// Location is the OS user config dir: %APPDATA%\FlashKit on Windows,
// ~/.config/flashkit on Linux (os.UserConfigDir handles both).
package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Settings is the full persisted preference set.
type Settings struct {
	// PlatformToolsDir is the directory holding adb/fastboot, as chosen
	// in the Settings screen. Empty means "auto-detect".
	PlatformToolsDir string `json:"platform_tools_dir"`
	// Theme is "light" or "dark".
	Theme string `json:"theme"`
	// GlassOpaque renders glass surfaces as solid (frosted) instead of
	// translucent. Honours the "Opaque" glass-mode choice.
	GlassOpaque bool `json:"glass_opaque"`
	// ReduceTransparency makes glass frostier and disables shimmer.
	ReduceTransparency bool `json:"reduce_transparency"`
	// IncreasedContrast strengthens text and borders.
	IncreasedContrast bool `json:"increased_contrast"`
	// Animations enables spring/morph animation. Off = instant state.
	Animations bool `json:"animations"`
	// LowEnd is the low-end mode: fewer animations (springs snap
	// instantly), slower live updates (job log 2 fps instead of
	// 10 fps, indeterminate bar steps at 100 ms instead of 16 ms).
	// It is auto-enabled on first run when the PC has less than
	// 4 GiB of RAM (see lowRAM in lowend_*.go), and can be toggled
	// in Settings > Appearance. It removes no features.
	LowEnd bool `json:"low_end"`
	// Autofix runs RepairTools automatically when a connection fails.
	Autofix bool `json:"autofix"`
	// Autodetect refreshes the device list automatically on start.
	Autodetect bool `json:"autodetect"`
	// LastDir is the last directory used by the local file browser /
	// picker, so the picker reopens where the user left off.
	LastDir string `json:"last_dir"`
}

// Defaults returns the factory settings.
func Defaults() *Settings {
	return &Settings{
		Theme:       "dark",
		GlassOpaque: false,
		Animations:  true,
		Autofix:     true,
		Autodetect:  true,
		LastDir:     "",
	}
}

// Dir returns the settings directory (os.UserConfigDir + FlashKit /
// flashkit). It is created on demand by Save.
func Dir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	// Windows: %APPDATA%\FlashKit ; Linux: ~/.config/flashkit.
	name := "flashkit"
	if filepath.Separator == '\\' {
		name = "FlashKit"
	}
	return filepath.Join(base, name), nil
}

// Path returns the full path of settings.json.
func Path() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "settings.json"), nil
}

// Load reads settings.json, returning Defaults when the file is
// missing or unreadable (a corrupt file is ignored, never fatal).
// On a first run (no file yet) LowEnd is auto-enabled when the PC
// has less than 4 GiB of RAM, so old / low-end desktops start
// light without the user having to find the toggle.
func Load() *Settings {
	s := Defaults()
	p, err := Path()
	if err != nil {
		return s
	}
	data, err := os.ReadFile(p)
	if err != nil {
		s.LowEnd = lowRAM()
		return s
	}
	// Unmarshal over the defaults, so fields missing from an older
	// file keep their default values (notably the booleans that
	// default to true).
	loaded := *s
	if err := json.Unmarshal(data, &loaded); err != nil {
		return s
	}
	if loaded.Theme != "light" && loaded.Theme != "dark" {
		loaded.Theme = s.Theme
	}
	return &loaded
}

// Save writes the settings atomically (temp file + rename).
func (s *Settings) Save() error {
	dir, err := Dir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	p, err := Path()
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}
