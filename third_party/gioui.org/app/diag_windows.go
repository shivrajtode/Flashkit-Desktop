// SPDX-License-Identifier: Unlicense OR MIT

//go:build windows

// FlashKit diagnostic logging (Patch 2, see PATCHES.md).
//
// diagLogf writes timestamped lines to flashkit-diag.txt next to the
// exe, but ONLY when the exe file name contains "diag" (the
// FlashKit-Windows-diag.exe build). The release exe never writes a
// log file. The log is how a black-but-alive window under
// Wine/Winlator can be diagnosed from the tablet instead of from a
// screenshot: it records which GPU driver Gio tried, whether
// D3D11 device / swapchain creation succeeded, how many frames were
// delivered, and what Present() returned.

package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var (
	diagMu      sync.Mutex
	diagEnabled = diagIsDiagBuild()
	diagOnce    sync.Once
	diagPath    string
)

func diagIsDiagBuild() bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	return strings.Contains(strings.ToLower(filepath.Base(exe)), "diag")
}

func diagInit() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	diagPath = filepath.Join(filepath.Dir(exe), "flashkit-diag.txt")
	// Append, never truncate: the app side (internal/ui/diag.go)
	// writes to the same file and may have logged first.
	f, err := os.OpenFile(diagPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "flashkit-diag g12 wine2 %s exe=%s\n",
		time.Now().Format(time.RFC3339), exe)
}

// diagLogf appends one line to flashkit-diag.txt. It is a no-op in
// the release build (exe name without "diag").
func diagLogf(format string, args ...any) {
	if !diagEnabled {
		return
	}
	diagOnce.Do(diagInit)
	if diagPath == "" {
		return
	}
	diagMu.Lock()
	defer diagMu.Unlock()
	f, err := os.OpenFile(diagPath, os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s %s\n", time.Now().Format("15:04:05.000"), fmt.Sprintf(format, args...))
}

// diagPresentSyncInterval returns the IDXGISwapChain.Present sync
// interval: 1 (wait for vblank, the Gio default) unless the
// FLASHKIT_PRESENT_SYNC env var says otherwise. Under some
// Wine/DXVK/Vulkan stacks the vblank wait never fires, which would
// leave the first Present blocked forever on a black window.
func diagPresentSyncInterval() int {
	if v := os.Getenv("FLASHKIT_PRESENT_SYNC"); v != "" {
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil && (n == 0 || n == 1) {
			return n
		}
	}
	return 1
}

// diagD3D11DriverTypes returns the D3D11 driver types to try, in
// order. Default is hardware first, then WARP (Patch 3: automatic
// fallback — Gio upstream tries hardware only and gives up, but under
// Winlator's DXVK/Vortek stack hardware CreateDevice fails with
// 0x80070057 E_INVALIDARG while WARP works, so a failed hardware
// attempt now retries with WARP before Gio falls through to EGL).
// With FLASHKIT_D3D11_DRIVER=warp, WARP is tried first, then hardware.
func diagD3D11DriverTypes() []uint32 {
	return d3d11DriverTypesForEnv(os.Getenv("FLASHKIT_D3D11_DRIVER"))
}
