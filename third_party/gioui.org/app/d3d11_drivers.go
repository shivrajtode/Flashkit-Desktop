// SPDX-License-Identifier: Unlicense OR MIT

// D3D11 driver-type selection (FlashKit Patch 3, see PATCHES.md).
// Pure function, no build constraints, so it is unit-testable on any
// platform; the Windows-only diag_windows.go calls it with the real
// env var value.

package app

import "strings"

const (
	d3d11DriverHardware = 1 // D3D_DRIVER_TYPE_HARDWARE
	d3d11DriverWarp     = 5 // D3D_DRIVER_TYPE_WARP (software rasterizer)
)

// d3d11DriverTypesForEnv returns the D3D11 driver types to try, in
// order, for a given FLASHKIT_D3D11_DRIVER value. Default (empty or
// anything else) is hardware first, then WARP: under Winlator's
// DXVK/Vortek stack the hardware CreateDevice fails with 0x80070057
// (E_INVALIDARG) while WARP succeeds, so the fallback must be
// automatic — the user should not have to set an env var in the
// container. "warp" forces WARP first, then hardware.
func d3d11DriverTypesForEnv(env string) []uint32 {
	if strings.ToLower(strings.TrimSpace(env)) == "warp" {
		return []uint32{d3d11DriverWarp, d3d11DriverHardware}
	}
	return []uint32{d3d11DriverHardware, d3d11DriverWarp}
}
