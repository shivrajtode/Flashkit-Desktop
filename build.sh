#!/bin/sh
# Builds FlashKit Desktop: a Linux test binary and ONE universal
# Windows .exe.
#
# UNIVERSAL BUILD (2026-12-06): the Windows .exe is 32-bit x86
# (GOOS=windows GOARCH=386) ON PURPOSE. One file runs everywhere:
#  - 32-bit Windows: runs natively.
#  - 64-bit Windows: runs via WOW64 (built into Windows).
#  - ARM64 Windows: runs via Microsoft's x86 emulation.
# There are no separate 32-bit / 64-bit / ARM64 downloads — the
# 386 exe IS the download for every PC. It is also smaller and
# lighter than the old amd64 build (stripped: ~12.5 MB), which
# helps old / low-end desktops.
#
# Gio is vendored at third_party/gioui.org (v0.10.3) with patches:
# RegisterTouchWindow / EnableMouseInPointer errors are ignored, so
# the app starts under Wine/Winlator, plus diag logging, an
# automatic WARP fallback when D3D11 hardware CreateDevice fails,
# and WM_DROPFILES drag-and-drop (see
# third_party/gioui.org/PATCHES.md). go.mod has a replace directive
# pointing at it; no network needed.
#
# The Windows .exe carries ALL its resources in ONE file,
# resource_windows_386.syso, built with
# github.com/josephspurrier/goversioninfo (-64=false) from
# versioninfo.json + assets/icon/flashkit.ico + flashkit.manifest:
# PE version info (CompanyName Shivraj Tode, ProductName FlashKit
# Desktop, FileVersion 12.0.0.0, copyright), the app icon (RT_ICON +
# RT_GROUP_ICON), and the manifest (asInvoker, Win7-Win10
# compatibility, PerMonitorV2 DPI). One .syso only: the Go linker
# refuses two .syso files that both contain a .rsrc section
# ("too many .rsrc sections"). The .syso is checked in, so a build
# works without goversioninfo; it is regenerated here only when a
# source is newer and the tool is available (PATH or ~/go/bin —
# install with: go install
# github.com/josephspurrier/goversioninfo/cmd/goversioninfo@latest).
# The old rsrc_windows_amd64.syso is left in the tree unused.
# ANTIVIRUS NOTE (2026-12-07): this does NOT make the exe "signed" and
# does NOT guarantee zero AV flags — the exe is still unsigned, and
# only a paid OV/EV code-signing certificate builds SmartScreen/AV
# reputation. It removes the cheap heuristics (no identity, no
# manifest, console subsystem) that make an unsigned Go binary look
# like a dropper. No packer, no obfuscation: -trimpath -s -w only.
# The Windows build also uses -H windowsgui (GUI subsystem, no console
# window behind the app) — the app never prints to stdout for users;
# diag logging goes to flashkit-diag.txt.
# TOOLCHAIN PIN (2026-12-07): the .exe MUST be built with the PATCHED
# Go 1.24.4 in /usr/local/go (see go-toolchain/). Stock Go >= 1.20
# fatally requires bcryptprimitives.dll at Windows startup, which old
# Wine (ExeBrowser) does not have — the app panics before any window.
# Go 1.23/1.22 have the same fatal load; 1.19 cannot build this app.
# The patched toolchain reverts to advapi32 RtlGenRandom. build.sh
# aborts below if the toolchain is not the patched one, so a stock
# Go reinstall after a VM replacement cannot silently re-introduce
# the crash. Rebuild it with go-toolchain/build-go124-patched.sh.
set -e
export PATH=/usr/local/go/bin:$PATH
if ! grep -q "RtlGenRandom" /usr/local/go/src/runtime/os_windows.go 2>/dev/null \
   || grep -q "bcryptprimitives" /usr/local/go/src/runtime/os_windows.go 2>/dev/null; then
	echo "ERROR: /usr/local/go is NOT the patched Go 1.24.4 toolchain." >&2
	echo "Stock Go would build an .exe that panics on old Wine/ExeBrowser" >&2
	echo "(fatal error: bcryptprimitives.dll not found). Run:" >&2
	echo "  sh go-toolchain/build-go124-patched.sh" >&2
	exit 1
fi
echo "== Toolchain: $(go version) (patched, RtlGenRandom) =="
cd "$(dirname "$0")"
if [ "assets/icon/flashkit.ico" -nt "resource_windows_386.syso" ] || [ "flashkit.manifest" -nt "resource_windows_386.syso" ] || [ "versioninfo.json" -nt "resource_windows_386.syso" ]; then
	GOVI=""
	if command -v goversioninfo >/dev/null 2>&1; then
		GOVI=goversioninfo
	elif [ -x "$HOME/go/bin/goversioninfo" ]; then
		GOVI="$HOME/go/bin/goversioninfo"
	fi
	if [ -n "$GOVI" ]; then
		echo "== Windows resources: version info + icon + manifest (386) =="
		"$GOVI" -64=false -icon assets/icon/flashkit.ico -manifest flashkit.manifest -o resource_windows_386.syso versioninfo.json
	else
		echo "WARNING: icon/manifest/versioninfo is newer than resource_windows_386.syso but goversioninfo is not installed; the .exe will carry the old resources." >&2
	fi
fi
echo "== Linux binary (stripped, release) =="
go build -trimpath -ldflags "-s -w" -o flashkit-linux .
echo "== Windows .exe (universal 32-bit) =="
CGO_ENABLED=0 GOOS=windows GOARCH=386 go build -trimpath -ldflags "-s -w -H windowsgui" -o FlashKit-Windows.exe .
ls -la flashkit-linux FlashKit-Windows.exe
