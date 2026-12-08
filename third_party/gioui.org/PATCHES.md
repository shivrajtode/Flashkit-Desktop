# Patches to vendored Gio v0.10.3 (FlashKit Desktop)

This is an unmodified copy of `gioui.org v0.10.3`, except for the
patches below. Gio's own LICENSE/README apply. Upstream is at v0.10.3
(the latest release as of 2026-12-06); there is no newer version with
these fixes.

## Patch 1 — `app/os_windows.go`, `window.init()`: touch/pen calls are best-effort

Upstream code:

```go
if err := windows.RegisterTouchWindow(hwnd, 0); err != nil {
    return err
}
if err := windows.EnableMouseInPointer(1); err != nil {
    return err
}
```

Patched to ignore both errors (`_ = ...`).

Why: Wine (9.0, and the Wine 10 used by Winlator) does not implement
`RegisterTouchWindow` or `EnableMouseInPointer` — both return FALSE
with `ERROR_CALL_NOT_IMPLEMENTED`. Gio treats either error as a fatal
window-creation failure, so the app exits at startup under Wine and
Winlator (black window for a few seconds, then the process closes;
on this VM it surfaces as Gio's misleading panic `window
initialization failed without a DestroyEvent`). D3D11 device creation
itself works under Wine (verified: `D3D11CreateDevice` with
`DRIVER_TYPE_HARDWARE` returns S_OK, feature level 11.0, via
llvmpipe), and with this patch the full FlashKit UI renders under
Wine 9. Touch/pen input is not used by FlashKit (mouse + keyboard
only), so ignoring the failures loses nothing on real Windows either:
on real Windows both calls succeed and behave exactly as before.

To re-apply after a Gio upgrade: copy the new Gio module over this
directory (keeping this file), then re-apply the two `_ =` lines in
`app/os_windows.go` `window.init()`.

## Patch 2 — diagnostic logging + D3D11 driver / Present levers
(2026-12-06, Winlator black-window round 2)

Files: `app/diag_windows.go` (Windows-only logger),
`app/diag_other.go` (no-op stub so the shared `app/window.go`
compiles on Linux), logging calls in `app/d3d11_windows.go`
(CreateDevice driver + feature level, CreateSwapChain, Refresh
errors, Present number / sync interval / error / duration),
`app/os_windows.go` (`NewContext` driver tried + result,
WM_PAINT `draw()` count), `app/window.go` (`NewContext` failure,
`gpu.New` result, `gpu.Frame` and `Present` errors), and
`internal/ui/diag.go` + `internal/ui/app.go` in the app itself
(FrameEvent count, a 10 s no-frame watchdog, DestroyEvent error).

Behaviour: logging writes to `flashkit-diag.txt` next to the exe,
but ONLY when the exe file name contains "diag" (the
`FlashKit-Windows-diag.exe` build, `./build-diag.sh`). The release
exe never writes a log file. Two env vars change the GPU path
without a rebuild (set them in Winlator's container Environment
Variables): `FLASHKIT_D3D11_DRIVER=warp` tries the WARP software
rasterizer first, then hardware (default is hardware only, as
upstream); `FLASHKIT_PRESENT_SYNC=0` makes Present not wait for
vblank (default 1, the Gio default). Both were verified under
Wine 9.0 on this VM: each variant renders Home and its log shows
the expected driver / sync values.

Why: after Patch 1 the exe no longer exits under Winlator, but its
window stays black and alive (Vortek + VirGL, 800x600, DXVK) while
the same exe renders under Wine 9 here. A failed GPU context would
close the window (Gio sets `gpuErr` and performs ActionClose), so a
black-but-alive window means either no frame was ever delivered
(WM_PAINT) or Present is returning without showing anything
(DXGI_STATUS_OCCLUDED, 0x087a0001, is swallowed to nil by Gio's
`wrapErr`). Only a log from the tablet can tell those apart, and
the old/new exe sizes differ by only 2,560 bytes, so the log's
`flashkit-diag g12 wine2` header is also the reliable proof of
which build ran.

## Patch 3 — automatic WARP fallback when D3D11 hardware CreateDevice fails
(2026-12-06, Winlator black-window round 3)

Files: `app/d3d11_drivers.go` (new; pure driver-order function
`d3d11DriverTypesForEnv`, unit-tested in `app/d3d11_drivers_test.go`),
`app/diag_windows.go` (`diagD3D11DriverTypes()` now calls it),
`app/d3d11_windows.go` (retry loop logs the fallback attempt).

Behaviour: the D3D11 driver order is now hardware first, then WARP
(`DRIVER_TYPE_WARP`, software rasterizer) — automatically, with no
env var needed. `FLASHKIT_D3D11_DRIVER=warp` still forces WARP
first, then hardware. If a hardware attempt fails, the diag build
logs `d3d11 CreateDevice driver=1 failed, falling back to driver=5`
followed by the WARP attempt's result, so the tablet log proves
which driver was actually used. Only after both D3D11 drivers fail
does Gio fall through to EGL (which needs `libEGL.dll`, absent
under Wine).

Why: Shiva's diag log from the tablet (2026-12-06 14:11:50Z)
showed FrameEvents ARE delivered, but `D3D11CreateDevice`
driver=1 (HARDWARE) fails with 0x80070057 (E_INVALIDARG) under
Winlator's DXVK/Vortek stack, and EGL then fails too, so
`NewContext` fails and the app exits with a fatal error — the
black window. WARP had already been verified to succeed under
Wine 9 on this VM, so the fix is to retry with it automatically
instead of asking the user to set an env var in the container.
On real Windows the hardware path succeeds first, so behaviour
there is unchanged (one extra code path, never taken).

Verification (2026-12-06): `go vet ./...` clean (main module,
Linux + Windows); `go test ./...` green; new unit test
`TestD3D11DriverTypesForEnv` passes. Under Wine 9 on this VM both
new exes render Home and stay alive; the diag log shows hardware
succeeding (fallback not taken — hardware works here). The
fallback itself was exercised with a scratch-only build in /tmp
whose only difference was forcing the hardware attempt to fail
with 0x80070057: its log shows driver=1 failed, the fallback
line, driver=5 succeeding, swapchain + Presents succeeding, and
Home rendering. That scratch build was deleted; the shipped
builds contain no forced-failure hook.

To re-apply after a Gio upgrade: copy the new Gio module over
this directory (keeping this file), then re-apply Patches 1–3:
the two `_ =` lines in `app/os_windows.go`, the diag logging in
`app/diag_windows.go` / `app/d3d11_windows.go`, and the
`d3d11_drivers.go` fallback (plus its test).

## Patch 4 — Windows file drag-and-drop via `WM_DROPFILES`
(2026-12-06, round 2)

Files: `app/app.go` (new `FileDropEvent{Files []string}` type
with `ImplementsEvent()`), `app/filedrop_windows.go` (new;
build-tagged `windows`), `app/os_windows.go` (`window.init()`
calls `w.enableFileDrop()` after the hwnd is set; `windowProc`
has a `_WM_DROPFILES` case), `app/diag_windows.go` users
(`diagLogf` calls in `handleDropFiles`, diag builds only).

Behaviour: Gio v0.10.3 has no OS file-drop support
(`io/transfer` only brokers in-app pointer drags and the
clipboard). This patch uses the classic Win32 `WM_DROPFILES`
API: `shell32.DragAcceptFiles(hwnd, 1)` (best-effort, called
once per window), and on the message `shell32.DragQueryFileW`
to read the dropped paths (UTF-16, `0xFFFFFFFF` for the count)
followed by `DragFinish` (always, even when the count is 0).
The shell32 procs are resolved through
`golang.org/x/sys/windows` `NewLazySystemDLL` — pure Go, no
cgo, so the `CGO_ENABLED=0` Windows build is unaffected. The
paths are delivered to the app as a `FileDropEvent`, handled in
`internal/ui/app.go` / `internal/ui/drop.go`. There is no
drag-over highlight with `WM_DROPFILES`: Windows only notifies
on the drop itself, so the app cannot highlight while the file
is hovering.

Why this API and not OLE `IDropTarget`: a real `IDropTarget`
needs a COM object with a vtable and `CoInitialize`/`OleInitialize`
per thread — doable in pure Go via `x/sys/windows` but a much
larger surface (registration, `DragEnter`/`DragOver`/`Drop`,
`IDataObject` format enumeration) for a feature whose only job
is "which files were dropped". `WM_DROPFILES` is the legacy
API every Windows file manager speaks, it is one message, and
it is exactly what `DragAcceptFiles` windows (Notepad, paint,
most tools) have used for decades.

Verification (2026-12-06): `go vet ./...` clean (Linux +
Windows cross-build), `go test ./...` green, UI routing
unit-tested in `internal/ui/drop_test.go`
(`TestHandleDropRouting`). Under Wine 9 on this VM the
message demonstrably reaches the window: a helper exe posting
a fabricated `WM_DROPFILES` produced `drop hDrop=... count=0`
in the diag build's log. `DragQueryFile` reads 0 files there
because Wine 9's `GlobalAlloc` heap is per-process — a
cross-process HDROP is not readable by the receiver under
Wine (also true with `GMEM_DDESHARE`); a real drag from Wine's
File Manager produced no drop either. On real Windows
Explorer allocates the HDROP in the shared global heap, so the
final link (HDROP → file list → dialog) still needs a real-PC
check: drag a .zip onto the window and the Sideload confirm
should appear.

To re-apply after a Gio upgrade: copy the new Gio module over
this directory (keeping this file), then re-apply Patches 1–4:
the two `_ =` lines, the diag logging, the `d3d11_drivers.go`
fallback, and `app/filedrop_windows.go` + the
`FileDropEvent` type + the `window.init()` /
`windowProc` hooks (plus the `diagLogf` lines in
`handleDropFiles`).
