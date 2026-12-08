// SPDX-License-Identifier: Unlicense OR MIT

//go:build !windows

// No-op diagnostic logging on non-Windows platforms (the FlashKit
// diag log only exists in the Windows diag build). See
// diag_windows.go and PATCHES.md Patch 2.

package app

func diagLogf(format string, args ...any) {}

func diagPresentSyncInterval() int { return 1 }

func diagD3D11DriverTypes() []uint32 { return []uint32{1} }
