# FlashKit Desktop — Design

**Version:** v1.2 desktop (renamed from g12, same version number — FileVersion stays 12.0.0.0) · **Date:** 2026-12-06 (restyled: professional tool, no glass)
**Workspace:** `/home/hatch/workspace/flashkit-desktop/`
**Deliverable:** ONE universal Windows exe in the release
(2026-12-12): `FlashKit-Windows.exe` runs on 32-bit Windows
natively, 64-bit Windows via WOW64, and ARM64 Windows via x86
emulation — one file for every PC — plus a Linux binary of the
same code for testing. A native amd64 build may be produced
locally for verification but is not part of the release.

## 1. Stack — Go + Gio (gioui.org) — PROVEN on this VM

Evaluated in order (task requirement):

| Option | Verdict |
|---|---|
| (a) Go + Gio | **CHOSEN.** Go 1.24.4 installed from go.dev tarball to `/usr/local/go`. Gio v0.10.3 fetched from proxy.golang.org. Linux binary builds and **renders** under Xvfb :99 (verified with screenshot, "Gio works"). Windows cross-compile `CGO_ENABLED=0 GOOS=windows GOARCH=386 go build` produces a real PE32 .exe (verified — see §9). Pure Go, no CGO on the Windows target, custom-drawn UI — exactly what a flat, solid tool UI needs. |
| (b) Go + Fyne | Not tried — Gio worked first, and Fyne needs CGO + mingw for Windows cross-compiles. |
| (c) .NET 8 Avalonia | Not tried — Gio worked first; dotnet SDK is ~200 MB and far heavier to build on this VM. |
| (d) Electron | Not tried — needs wine for Windows builds; last resort only. |

### Linux build prerequisites (this VM, Ubuntu 24.04 noble)

Gio v0.10.3 on Linux uses Vulkan + EGL + X11/Wayland via CGO. These apt
packages were required before `go build` succeeded (all installed 2026-12-05):

```
apt-get install -y libvulkan-dev mesa-vulkan-drivers libegl-dev \
  libgles2-mesa-dev libxkbcommon-dev libxkbcommon-x11-dev \
  libx11-xcb-dev libxcursor-dev libxfixes-dev libxi-dev
```

Runtime under Xvfb uses the lavapipe software Vulkan ICD
(`/usr/share/vulkan/icd.d/lvp_icd.json`, set `VK_ICD_FILENAMES` to it).
The **Windows .exe needs none of this** — it is pure Go, CGO disabled.

### Build commands

```sh
export PATH=/usr/local/go/bin:$PATH
cd ~/workspace/flashkit-desktop
# Linux test binary:
go build -o flashkit-linux .
# The universal Windows .exe (32-bit, runs everywhere — §9):
CGO_ENABLED=0 GOOS=windows GOARCH=386 go build -trimpath -ldflags "-s -w -H windowsgui" -o FlashKit-Windows.exe .
# The 64-bit Windows .exe (native amd64, modern PCs):
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -H windowsgui" -o FlashKit-Windows-64bit.exe .
```

## 2. Layout

```
flashkit-desktop/
├── DESIGN.md            # this file (stack + professional-tool spec)
├── README.md            # build / run / test instructions (user-facing)
├── go.mod go.sum
├── main.go              # entry: window, event loop, screen router
├── build.sh             # builds linux + windows exe
└── internal/
    ├── engine/          # adb/fastboot engine — PURE Go stdlib, no UI
    │   ├── engine.go    # platform-tools detection + download
    │   ├── devices.go   # adb/fastboot device detection + state
    │   ├── jobs.go      # streaming Job (lines, progress, cancel)
    │   ├── presets.go   # 35 console presets (18 fastboot + 17 adb)
    │   ├── flows.go     # sideload/flash/erase/install/reboot/GSI/recovery-fix
    │   └── files.go     # remote file browser over adb (ls/push/pull/rm/mv)
    ├── settings/        # JSON settings persistence
    └── ui/              # Gio UI
        ├── theme.go     # flat palettes, type scale, springs, helpers
        ├── widgets.go   # solid button/panel/segmented/tab-bar/dialog
        ├── app.go       # window loop, navigation shell, job-log panel
        ├── home.go      # device panel + grouped action rows
        ├── files.go     # target file browser (adb)
        ├── console.go   # console presets + custom command + log
        ├── storage.go   # local file browser / picker
        ├── settings.go  # settings screen
        └── picker.go    # in-app file picker dialog
```

**Rules:** no root / Shizuku / without-root modes anywhere — on a PC adb
handles device access. Every device action fails gracefully with a clear
message when no device is attached. No shell interpolation — argv slices
only. All adb/fastboot calls have timeouts.

## 3. Professional-tool spec (2026-12-06)

Style note: the first build used a purple-gradient wallpaper, frosted
panels and a grid of identical rounded cards — a generic generated
look. The spec below replaces it with deliberate choices drawn from
the product itself.

FlashKit is a flashing/terminal tool for engineers. It looks like
one — think platform-tools GUI / professional flashing tools: dense,
utilitarian, honest. The old glass spec and its wallpaper are deleted
(wallpaper.go is gone; the glass ladder, specular rims and edge-warp
are gone from theme.go/widgets.go). The APK keeps its own look; this
spec is desktop-only.

### Rules

- **Flat neutral background, no decoration.** Dark: charcoal ink
  `#17181A`. Light: flat warm grey `#F4F4F2`. No gradient, no blobs,
  no aurora, no glow, no wallpaper of any kind.
- **Colours from the product.** Steel grey + ink + ONE flat signal
  accent: amber/orange (fastboot-style). Dark accent `#F59E0B`
  (dark text on it); light accent `#B45309` (white text on it).
  Accent is used sparingly and only on interactive/primary elements:
  the primary button, the active tab, the selected segment, the
  toggle-on state, progress fills. No purple, no blue-violet, no
  gradients anywhere.
- **Solid surfaces, not glass.** Hierarchy comes from borders and
  contrast. Panels and lists are flat fills with a 1px hairline
  border; nothing casts a shadow. The tab bar is a docked solid bar
  at the bottom of the window (full width, top hairline border),
  not a floating pill.
- **Radius varies by element.** Buttons and fields 6dp, panels and
  lists 8dp, dialogs 12dp. Only raised things (buttons, fields)
  have a border.
- **Typography with real hierarchy.** Go (UI) + Go Mono (console
  output, serials, paths, sizes). Screen titles 20sp semibold,
  section labels 14sp semibold, body 14sp, small labels 12–13sp,
  captions 11sp. Left-aligned, dense.
- **Layout: grouped rows, not card grids.** Home actions are grouped
  sections (Device / System / Tools) of full-width rows — glyph +
  name + one-line description + chevron, hairline dividers. Console
  presets are dense mono rows in a flat panel. File rows are tight,
  selection is an amber wash.
- **Copy: labels only.** No hype words, no paragraphs explaining the
  app, no credit lines. Status is shown honestly (device attached /
  no device, platform-tools found / missing).
- **Every visual element must be motivated.** If it does not help the
  user understand state or take an action, it is not drawn.

### Controls (internal/ui/widgets.go)

Widget type names (GlassButton, GlassCard, GlassSegmentedControl,
GlassTabBar, Dialog) are legacy from the glass build; the controls
themselves are solid now. **Click rule (critical, unchanged):**
`widget.Clickable.Layout` drains pending click events, so every
`Clicked()` check runs BEFORE the matching `Layout()` call in the
same frame. **Invalidation rule (added in the restyle):** the tab bar
and segmented control have no animation spring any more, so when a
click changes the selection they must schedule another frame
(`InvalidateSoon(gtx, gtx.Now)`) — the router reads `Selected` at the
top of `App.Layout`, i.e. next frame. Without this, the tab
highlights but the screen behind it never switches (found live
2026-12-06).

- **Button:** 36dp (30dp small), 6dp radius. Default: Surface2 fill
  + hairline border. Primary: flat amber fill. Pressed: fill darkens
  slightly. Disabled: muted text, no response.
- **Panels (GlassCard / ContentCard):** flat Surface fill, hairline
  border, 8dp radius, no shadow. ContentCard expands full width.
- **Segmented control:** Surface2 strip, hairline border, 6dp
  radius; selected segment = amber wash + amber text.
- **Tab bar:** docked, 56dp, flat Surface, top hairline border;
  active tab = amber glyph + label + 2px amber bar at the top edge
  of its cell.
- **Dialog:** centred solid sheet, 12dp radius, hairline border,
  dark scrim. No morph, no fade. Dialogs are modal: while one is
  open, clicks on the controls behind it are ignored (Theme.Modal
  flag, set by App.Layout; the dialog clears it for its own content).
  The dialog lays its content out directly at the centred position
  (two-pass layout; the measurement pass runs with input disabled)
  so its buttons' hit areas register where they are drawn —
  replaying a recorded macro at an offset leaves the hit areas at
  the macro's un-offset position. After `Dialog.Close()` a frame is
  requested so the closed dialog does not stay painted.
  Regression tests: `TestDialogButtonsReceiveClicks`,
  `TestDialogIsModal`.
- **TextField:** Surface2 fill, hairline border, 6dp radius, 36dp.
- **Toggle:** pill switch, amber track when on, knob slides on a
  spring. **ProgressBar:** flat track, amber fill.
- **Glyphs:** thin monochrome line glyphs drawn as vector strokes
  (unchanged from the glass build). No emoji. A filled bolt glyph
  (`GlyphBolt`) exists for the brand mark.

### Identity — brand mark, status-led Home, section ticks (2026-12-06)

The restyle made the app professional but plain. The bug-hunt + UI
pass (same day) added a visual signature without breaking any rule
above — still flat, still one amber accent, still no decoration:

- **Brand mark (Home header):** a solid amber 30dp tile, 6dp
  radius, with a charcoal bolt glyph, then the wordmark `FLASHKIT`
  (20sp semibold) and the mono build tag `g12`. The bolt is the
  only mark; it appears nowhere else.
- **Status-led device panel:** the panel leads with the state, not
  a title. A filled 10dp status dot + the state word in the state
  colour (green `DEVICE`, amber `FASTBOOT`, red `OFFLINE` /
  `UNAUTHORIZED` / `NO DEVICE`), then the serial in Go Mono
  semibold, then a detail line (`model (product) · state ·
  transport`) that only joins parts that exist, then the adb binary
  path in mono (truncated to 64 chars) or a red
  "platform-tools not found" line. Refresh + Fix connection now are
  the only buttons — the duplicate "Repair adb/fastboot" button is
  gone, and the Tools action group (Refresh / Fix rows duplicating
  the panel buttons) is gone too.
- **Section ticks:** every screen title and group heading is drawn
  by `sectionLabel` — a 6dp amber square followed by the label.
  Home groups are Device / System only.
- **Console preset numbers:** preset rows carry their position in
  the tool's list in muted mono (`01`–`17` adb, `01`–`18`
  fastboot), left of the command.
- **Job-panel status dot:** the floating job panel leads with the
  same dot language — amber while running, green on success, red on
  failure, muted on cancel — and a finished job settles its bar
  (full on success, empty otherwise) instead of sliding forever.

### Accessibility

- **Reduce Transparency:** with no translucency left in the design,
  this strengthens selection highlights (amber wash 0.14 → 0.30).
- **Increased Contrast:** stronger text and borders on panels.
- Light + dark themes both restyled; settings persist as before.

### What this build must NOT look like

Not a purple gradient, not frosted glass, not a grid of identical
rounded cards, not a centred hero with a big title. If a screenshot
looks like a template, the professional-tool work is not done.

### Engine note — device parsing (fixed 2026-12-06)

`adb devices -l` output is parsed by `parseAdbDevices`
(internal/engine/devices.go). It skips the header, blank lines,
daemon chatter (`* daemon ...` lines, which appear when the adb
daemon was not already running and would otherwise parse as a
phantom device with serial `"*"`), and lines whose state token is
not a known adb state. A real device line always carries a known
state token in field 2. Covered by
`TestParseAdbDevicesSkipsDaemonLines`.

### Device state (fixed 2026-12-09, real-PC report) — shipped in v1.2.1

Two state bugs surfaced on a real PC (tulip in OrangeFox sideload):
the Home tab showed "recovery" while the phone was already in
sideload, and a phone in fastboot showed as nothing.

1. **The list was never re-read.** `RefreshDevices` ran only at
   startup, on manual Refresh, and after repair/reboot — there was
   no polling, so every state change after startup showed stale
   data. The UI now re-lists every 3s (`devicePollInterval` in
   internal/ui/app.go; `RefreshDevices` already guards against
   overlapping refreshes).
2. **`GetState` trusted `adb get-state`, which lags.** In sideload
   mode get-state still answered "recovery" while `adb devices`
   reported the true transport state "sideload". `GetState` now
   reads `adb devices` first (same source the Home tab shows) and
   keeps get-state only as a fallback, then the fastboot check.
   Covered by `TestGetStatePrefersAdbDevicesOverGetState`,
   `TestGetStateFallsBackWhenListFails`, `TestDevicesFastbootOnly`.
3. **Fastboot needs a driver on Windows.** A phone in fastboot mode
   is invisible to `fastboot devices` without the Android
   Bootloader Interface driver, which looks identical to "no
   device". Flash/Erase/GSI errors now say so instead of only
   "not in fastboot mode".
4. **Files tab in recovery.** `/sdcard` is encrypted in recovery,
   so the listing failed and the tab showed nothing. It now falls
   back to listing `/` with a hint (internal/ui/files.go).

### Device detection hardening (2026-12-11, test build, not released)

- `Devices()` probes adb and fastboot in parallel with short
  timeouts (6s/4s), so one hung tool cannot stall the 3s poll.
  An adb failure no longer hides a fastboot-mode phone.
- Fastboot entries are probed with `getvar all`: the panel now
  distinguishes BOOTLOADER from FASTBOOTD (`is-userspace`) and
  shows product + current slot. A stale adb entry (offline /
  unauthorized) for a serial answering fastboot no longer masks
  the bootloader state.
- Linux `no permissions` devices (missing udev rules) are listed
  as NO PERMISSIONS with the fix, instead of vanishing. Transient
  adb states fold into the actionable one (`authorizing` →
  unauthorized, `connecting` → offline, `rescue` → recovery), and
  flow errors name the exact fix (Allow prompt, replug, udev).
- Selection follows the serial across polls, never the list
  index; a vanished selected phone never silently retargets to
  another attached phone. A failed listing keeps the last known
  list, and while a job runs the panel holds the list through a
  few empty polls (the target rebooting between modes) instead
  of flashing NO DEVICE.
- `GetState` treats a successful `adb devices` list as complete
  (no get-state re-ask for absent serials), and the fastbootd
  probe checks `fastboot devices` before `getvar`, so waiting
  for a rebooting phone no longer burns a full timeout per poll.
- The no-device panel names the host-side fix per OS: Android
  Bootloader Interface driver on Windows, udev rules on Linux.

### Windows driver repair (2026-12-11, test build, not released)

Real-PC testing showed fastboot still invisible until a driver
was installed by hand: Windows had no driver bound to the
bootloader interface (Device Manager Code 28), which no amount
of adb/fastboot polling can fix from user space.

- Detection is a SetupAPI/CfgMgr32 PnP scan (no subprocess, no
  locale-fragile text parsing) run beside the device poll:
  present USB nodes whose compatible IDs are the Android
  fastboot (FF/42/03) or ADB (FF/42/01) interface classes, or a
  known Android hardware ID, with problem code 28/1/18 or no
  bound service. MediaTek preloader nodes are excluded.
- The repair bundles the standard signed Android USB driver
  package (`android_winusb.inf` with its signed catalogs and
  coinstallers, exactly as published; catalog signer Google
  LLC) inside the exe via go:embed — one file stays one file.
  An unsigned INF was rejected as a mechanism: 64-bit Windows
  refuses it at pnputil time (0xE000022F), so it would not work
  on a stock PC.
- That package's INF lists Google hardware IDs only, so staging
  it binds Google phones directly but not other brands. For
  those, the elevated repair also assigns the package's
  Bootloader / Composite ADB model to the specific plugged-in
  interface with SetupAPI (`DiInstallDevice`) — the automated
  form of Device Manager's "Let me pick from a list". The
  kernel driver loaded is Microsoft's inbox WinUSB either way;
  no signature check is weakened and the assignment is
  removable in Device Manager.
- Elevation never executes a dropped file. The first design
  embedded a small unsigned helper exe and launched it from
  `%LOCALAPPDATA%\FlashKit\driverfix`; real-PC testing showed
  Windows Application Control (Smart App Control / WDAC)
  blocking that helper outright, even with FlashKit itself run
  as administrator. The repair now relaunches FlashKit ITSELF —
  the same exe the user already ran and Windows already
  allowed — with the `runas` verb via ShellExecuteEx and a
  hidden `--driver-fix` flag (one UAC prompt, owned by the
  foreground window; that instance installs and exits without
  opening the GUI). When the app already runs as administrator
  the install runs in-process: no prompt, no child process.
  Only ERROR_CANCELLED (1223) is reported as a declined prompt;
  every other launch failure names its real Windows error
  code. App and elevated instance both append to
  `driverfix.log` in the extraction folder (extraction,
  relaunch result and timing, pnputil path/output/exit code,
  binding, verification re-scan), and failure messages name
  that log.
- Staging runs the native pnputil: from this 32-bit process on
  64-bit Windows that means the `Sysnative` alias, since plain
  System32 redirects to SysWOW64 and its 32-bit pnputil cannot
  stage the 64-bit package correctly. Then `/scan-devices`,
  then a PnP re-scan verifies before success is claimed. The
  device list refreshes immediately after, so the phone
  appears without restarting FlashKit.
- Architecture limit, stated honestly in the UI: the SetupAPI
  assignment calls refuse to run from a 32-bit process on
  64-bit Windows (`ERROR_IN_WOW64` — driver installation must
  run at native architecture, and the universal exe is 386).
  There, staging still binds Google phones automatically; for
  other brands the package is in the driver store and the
  repair finishes with the exact short Device Manager
  pick-from-list steps instead of pretending. On 32-bit
  Windows the assignment runs in-process and the repair is
  fully automatic. Decision taken 2026-12-12: the release
  contains the universal exe only, with the honest manual
  finish above on 64-bit Windows when automatic binding is
  not possible from the universal build. Same code, same embedded signed package; the
  driverfix paths already keyed off `runtime.GOARCH`
  (Sysnative pnputil only from the 32-bit process, plain
  System32 from the native one). One correctness fix came
  with it: `SP_DRVINFO_DATA_W` cbSize is now set per process
  architecture (1564 x86 / 1568 x64) instead of always 1568.
- UI (2026-12-12): there is no driver button on Home. The Home
  panel only reports a detected driver problem and points to
  **Settings → Install USB driver (optional)** — the single,
  optional entry point, only needed when the phone is not
  detected in fastboot/adb; nothing installs automatically.
  Linux/macOS are unaffected (udev/kernel binding, no driver
  needed).
- Xiaomi fastboot fix (2026-12-12): a second optional Settings
  card, **Xiaomi fastboot fix (optional)**, for Xiaomi/Redmi
  phones that never enumerate in fastboot on USB 3 controllers.
  It bundles the signed Xiaomi USB driver package (INF listing
  Xiaomi fastboot/adb hardware IDs including
  `VID_18D1&PID_D00D`, Microsoft-signed catalogs, coinstallers;
  no vendor installer program) and applies the known usbflags
  compatibility values (`osvc`, `SkipContainerIdQuery`,
  `SkipBOSDescriptorQuery` under
  `HKLM\SYSTEM\CurrentControlSet\Control\usbflags\18D1D00D0100`)
  through the registry APIs inside the same elevated
  self-relaunch — no terminal, no manual registry editing.
  Before writing, the previous values are backed up to a
  timestamped `.reg` file under
  `%LOCALAPPDATA%\FlashKit\registry-backup`; **Restore registry
  backup** returns the key to its exact pre-fix state (values
  absent before are deleted). Re-applying when already fixed
  takes no new backup, so the original is never overwritten.
  Because the Xiaomi INF lists the fastboot hardware ID
  directly, staging binds the phone even from the universal
  exe on 64-bit Windows.
- Limits: the package has no ARM64 model, so ARM64 Windows
  gets an honest failure message; the exe is still unsigned,
  so SmartScreen/AV reputation is unchanged by this feature.

## 4. Environment notes (this VM)

- Go and the Vulkan/EGL/X11 dev packages live OUTSIDE `~` and are
  lost when the VM is replaced. If `go` is missing, reinstall Go
  1.24.4 from go.dev to `/usr/local/go`; if the Linux build fails
  at link time with `cannot find -lEGL` / `-lXcursor` / `-lXfixes`
  etc., reinstall the dev packages from DESIGN.md §1
  (`apt-get update` through the proxy is slow — allow minutes).
- The Go module cache survives in `~/go/pkg/mod` (Gio v0.10.3),
  so a Go reinstall does not need to re-fetch modules.
- The Windows .exe is pure Go (CGO off) and does not need any of
  the Linux dev packages. It runs under Wine 9.0 on this VM (see
  §6); the Linux twin remains the reference for full live testing
  (all 5 tabs, clicks, console presets).
- Live-click testing note: synthetic XSendEvent clicks are used
  (real XTest clicks are swallowed by this Xvfb+Openbox setup).
  Verify click coordinates from screenshot pixels before judging a
  control broken — several suspected failures in the 2026-12-06
  release-prep pass were clicks aimed ~15–20px above the real
  control (dialog Cancel, picker Up, theme segment, toggle).
- The file picker refreshes its entry list immediately when the path
  changes (double-click enter, Up); refreshing at layout start, before
  the click is processed, leaves the previous folder's entries on
  screen. Regression test: `TestPickerDoubleClickRefreshesEntries`.
- The Storage path label is drawn before the Up/Home click is
  processed in the same frame; invalidate after the refresh so the
  label updates in the same frame.

## 5. Credits and icon

- Settings > Credits lists the developer (Shivraj Tode), GitHub
  (https://github.com/shivrajtode), Telegram Updates
  (https://t.me/shivrajtode), Telegram Discussion
  (https://t.me/shivrajtodechat), Telegram Profile
  (https://t.me/Shivraj_editx) and the version (g12), each URL with
  an Open button (Windows: `rundll32 url.dll,FileProtocolHandler`;
  Linux: `xdg-open`). Covered by `links_test.go`. The same block is
  in README.md.
- App icon: `assets/icon/` — a **flash-memory chip**: a charcoal
  rounded-square chip body (`#17181A`) with three steel-grey pins
  (`#8A919C`) on each side, and on its face a bold amber (`#F59E0B`)
  **"F" for FlashKit whose middle crossbar IS a lightning bolt**
  (the bolt juts right from the stem, tip pointing down-right,
  extending slightly past the top bar). The F and the flash are one
  gesture, and the chip-pin silhouette is what no other flashing
  tool uses. Flat solid fills only, no gradients/glow/glass. Drawn
  by the deterministic PIL script `make_icon.py` (no generated
  image). PNG masters at 512px and 256px, `flashkit.ico` with
  16/32/48/256px sizes, `preview.png` legibility check at
  16/32/48px. Embedded into the Windows .exe via `akavel/rsrc`
  (`rsrc_windows_amd64.syso`, regenerated by `build.sh` when the
  .ico is newer); the built exe's `.rsrc` section carries RT_ICON
  and RT_GROUP_ICON. Gio exposes no window-icon option, so no
  Linux window icon is set.
- Current build (2026-12-06): ONE universal 32-bit Windows .exe,
  `FlashKit-Windows.exe` — see §9 for size, hash and verification.
  The old amd64 build (18,169,856 bytes, SHA-256 `c03bde1b…`) is
  superseded; there is no separate 64-bit download any more.
  Update 2026-12-12: the release is the universal exe only;
  a native 64-bit build is local verification only.

## 6. Wine / Winlator support

### Symptom (2026-12-06)

Under Wine 9.0 on this VM the exe exited at startup with exit code
2 and Gio's panic `window initialization failed without a
DestroyEvent` (`app/window.go:739`), before drawing anything. In
Winlator on an Android tablet (container 800x600, Vulkan Vortek +
OpenGL VirGL, DXVK/VKD3D) the same failure appeared as a black
window for ~3–4 seconds, then the window closed by itself.

### Root cause (verified, not guessed)

Gio v0.10.3 `app/os_windows.go` `window.init()` treats any error
from `RegisterTouchWindow` and `EnableMouseInPointer` as a fatal
window-creation failure. Wine does not implement either call — both
return FALSE with `ERROR_CALL_NOT_IMPLEMENTED`. Verified by
instrumenting a copy of Gio to log each init step and running the
exe under Wine 9: `os init err=RegisterTouchWindow failed: Call not
implemented.` A direct probe also showed `D3D11CreateDevice` with
`DRIVER_TYPE_HARDWARE` succeeds under Wine (S_OK, feature level
11.0, via llvmpipe), `WARP` fails, and `libEGL.dll` /
`libGLESv2.dll` are absent (so Gio's EGL fallback is unavailable) —
the GPU path was never the problem. Gio's `NewContext` was never
reached; the misleading panic comes from a race in Gio's own
DestroyEvent delivery after the init failure.

### Fix

Gio is vendored at `third_party/gioui.org` (v0.10.3, the latest
release; `go.mod` has a `replace` directive pointing at it) with one
patch, documented in `third_party/gioui.org/PATCHES.md`:
`RegisterTouchWindow` and `EnableMouseInPointer` errors are ignored
(best-effort). Touch/pen input is not used by this app, so the patch
changes nothing on real Windows, where both calls succeed.

### Verification (2026-12-06)

- `go vet ./...` clean; `go test -count=1 ./...` green (engine 14
  tests, ui tests).
- Final exe under Wine 9.0 (Xvfb :99, prefix `~/.wine-flashkit`):
  window opens, Home tab renders fully, process stays alive past
  45 s (ended only by the test timeout). Screenshot:
  `flashkit-wine-home.png`. D3D11 device creation via llvmpipe;
  only benign Wine fixmes in the log.
- Not verified under Wine: tab switching by click — synthetic
  XSendEvent clicks do not reach the app under Wine (test-harness
  limitation; the same tab bar was verified live on the Linux twin).
  Not verified: Winlator retest on a tablet with the fixed exe, and
  adb/fastboot over USB from inside Winlator (no USB passthrough is
  expected, so device detection there will still report no device).

### Round 2 — crash fixed, Winlator window still black (2026-12-06)

Shiva ran the fixed exe on the tablet (Winlator, Vortek + VirGL,
800x600, DXVK/VKD3D): the window no longer exits after 3–4 s — it
stays open, black, titled `D:\FlashKit-Windows.exe`. The crash fix
worked; rendering under Winlator did not. The same exe renders
Home fully under Wine 9.0 here.

Stale-exe caveat: the old exe was 18,094,592 bytes, the new one
18,097,152 — 2,560 bytes apart. In a file manager both show as
~17.3 MB, so size cannot prove which build ran; only the diag
log's header (or the file date) can.

Root-cause hypothesis (from the vendored Gio source, not a guess):
on Windows Gio tries D3D11 first (priority 1, `DRIVER_TYPE_HARDWARE`
only, no WARP/software fallback upstream) and EGL second
(priority 2, needs `libEGL.dll`, absent under Wine). If context
creation failed, Gio would set `gpuErr` and close the window — so
black-but-alive means either (a) no FrameEvent was ever delivered
(WM_PAINT drives frames in `os_windows.go`), or (b) frames are
produced but `Present(1, 0)` never shows them: it waits for vblank,
and DXVK over Winlator's Vortek Vulkan driver (the tablet is a
Helio P22T / PowerVR GE8320, not Mali — Vortek's PowerVR path is
the least-tested one) may never signal it, or Present returns
`DXGI_STATUS_OCCLUDED`, which Gio's `wrapErr` swallows to nil.
The VM cannot distinguish (a) from (b): under Wine 9 + llvmpipe
every step succeeds.

Diagnostic build (this round, release exe unchanged):
`FlashKit-Windows-diag.exe`, 18,109,952 bytes, SHA-256
`c64865d2cb72efadb381eb3cf82a391a571d86f1d55f8ebb232df2be5b102aad`,
built by `./build-diag.sh`. Same app plus Patch 2 logging (see
`third_party/gioui.org/PATCHES.md`): it writes
`flashkit-diag.txt` next to the exe (in Winlator that is the
Downloads folder on the tablet), recording the D3D11 driver tried,
device / swapchain result, WM_PAINT count, FrameEvent count, a
10 s no-frame warning, and Present results. Verified under Wine 9
here: the diag exe renders Home (screenshot
`flashkit-wine-diag-home.png`) and its log shows D3D11 hardware
(feature level 11.0), swapchain, `gpu.New` and Presents all
succeeding; `FLASHKIT_PRESENT_SYNC=0` and
`FLASHKIT_D3D11_DRIVER=warp` (WARP succeeds under Wine 9, then
hardware fallback is available) both render too. Note: Go had to
be reinstalled on this VM first (1.24.4, `/usr/local/go` is lost
on VM replacement; the module cache in `~/go/pkg/mod` survived).

Next steps on the tablet, in order:
1. Delete the old `FlashKit-Windows.exe` from Downloads first,
   then download `FlashKit-Windows-diag.exe`, run it in the same
   container, wait ~30 s, close it, and send back
   `flashkit-diag.txt` from Downloads. That log decides the next
   fix; no further guessing from screenshots.
2. If the log shows frames delivered but Present failing/occluded,
   change the container DX Wrapper from DXVK to WineD3D (D3D11
   via OpenGL/VirGL instead of DXVK via Vulkan/Vortek) and retry.
3. If the log shows no frames at all, try an older DXVK version,
   then WineD3D.
4. Env-var tries (container Environment Variables, one at a time):
   `FLASHKIT_PRESENT_SYNC=0`, then `FLASHKIT_D3D11_DRIVER=warp`.
   Each needs the diag exe; each run produces a fresh log.
5. If none of that renders, the remaining options are a real PC
   (the definitive test) or a different UI toolkit — a rewrite
   was deliberately not started in this round.

### Round 3 — diag log: hardware CreateDevice fails, auto-WARP fallback (2026-12-06)

Shiva ran the diag exe and sent `flashkit-diag.txt` back
(timestamped 14:11:50Z). It settled Round 2's question: a
FrameEvent WAS delivered (`app FrameEvent #1`), so hypothesis (a)
was wrong — but `d3d11 CreateDevice driver=1` fails with
0x80070057 (E_INVALIDARG) under Winlator's DXVK/Vortek stack, and
EGL then fails (`libEGL.dll` missing), so `NewContext` fails and
the app exits with a fatal error. Present is never reached.

Fix (Patch 3, see `third_party/gioui.org/PATCHES.md`): the D3D11
driver order is now hardware first, then WARP automatically — no
env var needed on the tablet. `FLASHKIT_D3D11_DRIVER=warp` still
forces WARP first. The diag build logs the fallback attempt, so
the next tablet log proves which driver was used. New builds:
`FlashKit-Windows.exe` and `FlashKit-Windows-diag.exe`, both
18,113,024 bytes, SHA-256
`bee421af6e6595e811365654c95ba5106849ba19550f241b290211fd9d68f0a0`
(same code, same hash; only the exe name differs, and diag logging
is gated on the name). Verified under Wine 9 here: both exes
render Home and stay alive; the diag log shows hardware
succeeding. The fallback path itself was proven with a scratch
build in /tmp that forced the hardware attempt to fail with
0x80070057: its log shows driver=1 failed, the fallback line,
driver=5 (WARP) succeeding, and Home rendering. The scratch
build was deleted.

Next step on the tablet: delete the old exe from Downloads, run
the new `FlashKit-Windows.exe` in the same container — no env
vars, no diag exe needed this time. If it still shows black, run
the new diag exe ~30 s and send `flashkit-diag.txt` back; if the
log shows WARP also failing, the remaining levers are the DX
Wrapper DXVK → WineD3D, then a real PC.

## 7. Bug-hunt + UI pass (2026-12-06 evening, same g12 build)

Shiva will test on a real PC now (Winlator parked — it cannot
render Gio D3D11 on his tablet's PowerVR or his Redmi's Adreno
512, and gives no USB adb). The exe will be given to other PC
users, so this pass hunted live bugs on the Linux twin under
Xvfb:99 (synthetic clicks via XSendEvent; screenshots via ffmpeg
x11grab) with fake adb/fastboot scripts standing in for a device,
and fixed them. `go vet ./...` clean, `go test ./...` green.

Bugs found live and fixed (each with a regression test unless
noted):

1. **Background completions never woke the UI.** After switching
   to Files, the listing finished in ~2 ms (proven by the fake-adb
   log) but the screen still showed "Listing…" 8 s later with no
   further input — the refresh goroutine only sent to a channel and
   nothing called `win.Invalidate()`, so no frame ran to consume
   it. Same for the startup device list. Fixed: the device-refresh
   and files-refresh goroutines call `a.Invalidate()` after
   delivering; a running job also drives frames at 10 fps so its
   log lines update live even with known (non-indeterminate)
   progress. Verified live: Files listing and the startup device
   list now appear with zero input.
2. **Picker double-click swallowed the follow-up dialog.** The
   double-click handler called `pick()` — whose OnPick opens the
   Sideload/Install confirm dialog, replacing `a.dialog` — and
   then closed `a.dialog`, i.e. the NEW dialog. Fixed: close the
   picker dialog captured before `pick()`. Regression test
   `TestPickerDoubleClickKeepsFollowUpDialog` (fails on the old
   code). Verified live: double-clicking test-rom.zip opens the
   Sideload ROM confirm.
3. **Cancel ignored during state waits.** A Sideload job waited
   the full 120 s for sideload mode even after Cancel, then
   Failed — `waitForAdbState`/`waitForFastbootd` polled with
   2 s sleeps and never checked the job context. Fixed: both take
   the job ctx and return promptly on cancel (via
   `sleepOrDone`); the flows return `ctx.Err()` so the job is
   marked Cancelled, not Failed, with no spurious error line.
   Regression tests `TestWaitForAdbStateRespectsCancel`,
   `TestWaitForFastbootdRespectsCancel` (0.2 s each). Verified
   live: Cancel during the sideload wait → "Cancelled" in ~2 s.
4. **Job-panel background clicks fell through to the rows
   beneath.** The floating panel draws no input area, so a click
   on its empty area acted on the Home row underneath — a missed
   Done click opened the GSI dialog, then the Recovery dialog
   (observed live). Fixed: the panel is now laid out two-pass
   (measure with input disabled, like the dialog) and a handler
   over the measured rect is registered before the real layout,
   so it blocks pointer events to handlers registered before the
   panel while the panel's own buttons (registered after the
   guard) still work. Regression test
   `TestJobPanelBlocksClicksToRowsBelow` (fails without the
   guard — the click opened the Reboot dialog). Verified live
   with live rows: a click on the panel over the Reboot row
   opened nothing.
5. **Repair race left a stale error.** "Fix connection now"
   started the repair job AND refreshed immediately; the refresh
   raced `adb kill-server` and failed, leaving a persistent red
   "adb devices failed: exit status 1" in the panel even though
   the repair succeeded. Fixed: `App.StartRepair()` records the
   repair job and `App.Layout` refreshes once when it finishes.
   Verified live with the real adb: no red error after repair.
6. **Device info line had a leading "·" when the model was
   empty** (a device with an empty model showed "· offline · USB (adb)"). Fixed: the
   line only joins non-empty parts.
7. **A finished job's progress bar kept sliding** (and
   invalidating at 60 fps) forever after the job ended, because
   Progress stayed -1. Fixed: a finished job settles its bar
   (full on success, empty otherwise).

Not bugs (checked, working): the GSI dialog's buttons — live
clicks at (350,485)/(455,485) looked dead, but the buttons are at
y 490–509; the clicks missed by 5 px. Harness test
`TestGSIDialogButtons` passes, and Cancel at the measured
(348,500) closes it live. The erase triple-gate works end to end
(harness `TestEraseTripleGate`: wrong name rejected, exact name
starts the job). Run-with-empty-field toasts "Type a command
first". The dangerous `remount` preset asks for confirmation.
Reboot / Recovery-fix dialogs open and cancel cleanly.

Live-test notes (worth re-learning): always measure a control's
rect from screenshot pixels before judging it broken — three
separate "bugs" this session were clicks 2–6 px outside the
button. XSendEvent clicks work under Xvfb+Openbox; xdotool clicks
do not. Synthetic typing does not reach Gio text fields here, so
type-confirm gates are verified in the harness (queued
`key.EditEvent`), not live. The `/tmp/sendclick` helper, fake
tools and fake files live in /tmp and are lost on VM restart.

New build (same g12 label): `FlashKit-Windows.exe`
18,134,016 bytes, SHA-256
`1a73e43a99d984275a5711470fc4ae2bf8825f7d4785e3f776b379c08b4c496e`.
Gio was not touched, so the diag exe was not rebuilt. Verified
under Wine 9 here (the `wine` wrapper is missing after the VM
replacement — the loader is `/usr/lib/wine/wine64`): the new exe
renders Home and stays alive; it honestly reports "adb not
found" in the Wine prefix. Still untested on a real PC and with a
real USB device — all device flows used the fake adb/fastboot
scripts.

## 8. Round 2 fixes (2026-12-06 evening, same g12 build)

Shiva's feedback after the bug-hunt build: sideload must stop
cleanly when done; the fake test serials from the
last round's testing leaked into the screenshots; Storage/Files
must work end to end without problems; drag-and-drop; new icon.

1. **Sideload stops cleanly when done.** The engine itself made
   zero adb/fastboot calls after a sideload job's Done, but the
   job's progress stuck at 47%: real `adb sideload` prints
   progress with carriage returns (`serving: 'rom.zip' (~47%)\r`)
   and Gio's default line scanner only splits on `\n`, so the
   whole transfer arrived as one giant line and the first `%`
   won. Fixed: `internal/engine/jobs.go` — `splitLinesCR`
   splitter (splits on `\n` or `\r`), `runCmdStopAt100` /
   `runCmdMode` (once a 100% line is seen, a 2 s grace period
   lets the process print its final lines, then the process is
   killed and the step counts as success — the recovery can hold
   the adb connection open while installing, so waiting for the
   process to exit left the job "Running" after 100%);
   `internal/engine/flows.go` — `Job.stepStopAt100`, used by the
   Sideload send step. Regression test
   `TestSideloadStopsWhenDone`: fake adb prints 100% then holds
   the process open 30 s; the job finishes in ~7 s with Success,
   progress 100, zero invocations in the 5 s watch after Done.
   Verified live with the logging fake adb: sideload ran
   `get-state`, `reboot sideload`, `get-state`, `sideload ...`,
   showed Success with "(~100%)", and the adb log stayed at 4
   lines in the 5 s after Done.
2. **Fake serials removed from anything user-facing.** The fake
   test serials existed only in `*_test.go` fixtures, never in
   shipped code; they leaked into the screenshots because the
   last round's live shots were taken with the fake adb running.
   All round-2 deliverable screenshots were retaken in the honest
   no-device state (no fake tools on PATH, real adb absent):
   Home shows "No device attached" / "adb not found", Files
   shows "An ADB device is required", Storage shows the PC's own
   home. Grep audit at the end of this round: no fake test serials
   outside `*_test.go`.
3. **Storage + Files fixed end to end.** Engine
   (`internal/engine/files.go`): `validRemoteName` /
   `hasDotDot` guards in `RemoteMkdir`/`RemoteRename` (reject
   `/`, `\`, `.`, `..` and any `..` component), `pathBase`
   helper, `Engine.PushMany` (batch push, validates all files up
   front, one job). UI (`internal/ui/files.go`): fixed the
   empty-folder infinite refresh loop (the old first-load
   condition re-ran `adb shell ls` on every frame when a folder
   was empty; now a `loaded` flag + `listedSerial` govern it);
   double-click matches by entry path, not row index; rename /
   mkdir dialogs reject `/` `\` `.` `..` with a toast and keep
   the dialog open. UI (`internal/ui/storage.go`): same `loaded`
   flag and path-based double-click fixes; new Push action
   ("Push selected to device", disabled with a reason when no
   file selected / folder selected / no device), a hint line
   showing the selected file, its size and destination
   (`→ /sdcard/<name>`), double-clicking a file opens the same
   push confirm. Picker (`internal/ui/picker.go`): double-click
   now matches by entry NAME, not row index (same bug class).
   Live bugs found and fixed during this round's testing: a
   crash double-clicking a folder in Storage whose target is
   EMPTY — the row loop called the synchronous `s.refresh()`
   (replacing `s.entries` with an empty slice) and then read
   `s.entries[i]` → `panic: index out of range`. Fixed in
   `storage.go` and `files.go`: capture the entry name/path and
   IsDir before any refresh, and `break` after handling one
   click. Regression tests: `TestValidRemoteName`,
   `TestRemoteNameGuardsRefuseEscapes`,
   `TestStorageUpButtonNavigates`, `TestPickerUpButtonNavigates`,
   `TestPickerDoubleClickMatchesByName`. Verified live on the
   Linux twin with the logging fake adb: Files /sdcard lists
   spaces/unicode names; empty folder = exactly 1 `ls -la` in
   8 s; Big Folder (200 files) lists instantly; Storage push ran
   `adb push ... /sdcard/test rom.zip` → Success;
   Files pull created the local file; rename with `bad/name`
   toasted and kept the dialog open; mkdir ran
   `adb shell mkdir -p '/sdcard/New Folder 1'`. Console preset
   01 ran `adb devices` → Success; theme Dark→Light
   works live. Still untested: a real PC, a real USB device.
4. **Drag-and-drop (Windows, Patch 4).** Gio v0.10.3 has no OS
   file-drop support (`io/transfer` only brokers in-app drags).
   Implemented with the classic Win32 `WM_DROPFILES` API via
   `golang.org/x/sys/windows` LazyDLL (pure Go, no cgo — the
   Windows build is CGO_ENABLED=0): new `FileDropEvent{Files
   []string}` in vendored Gio `app/app.go`, new
   `app/filedrop_windows.go` (`DragAcceptFiles` /
   `DragQueryFileW` / `DragFinish`, best-effort), `window.init()`
   enables it, `windowProc` handles `_WM_DROPFILES`. UI:
   `internal/ui/drop.go` `HandleDrop` — single `.zip` → sideload
   confirm, single `.apk` → install confirm, single other file
   → push confirm to the Files tab's folder, multiple files →
   one batch push confirm via `Engine.PushMany`; folders refused
   with a toast; no device → toast only. Home shows a static
   drop hint. There is NO drag-over highlight with
   `WM_DROPFILES` — Windows only notifies on the drop itself.
   On Linux the event never fires and the picker remains the way
   in. Regression test `TestHandleDropRouting` passes. **Wine
   verification is partial (see below) — do not claim the full
   drop flow works until it is verified on a real PC.**
5. **New icon** (see §5): flash-memory chip with the F-whose-
   crossbar-is-a-bolt. Embedded via rsrc; the exe's `.rsrc`
   carries RT_ICON (type 3) + RT_GROUP_ICON (type 14),
   verified by parsing the PE resource directory.

New build (same g12 label): `FlashKit-Windows.exe`
18,169,856 bytes, SHA-256
`c03bde1b959bbfddf9210b6b5391a5a2f00a14b018b57f0929d9837d9ea08c47`
(release and diag exes, same hash — the diag exe was rebuilt
too because Patch 4 touched Gio). `go vet ./...` clean,
`go test ./...` green (engine + ui). Verified under Wine 9
here: the release exe renders Home and stays alive.

Drag-and-drop Wine result, stated plainly: a helper exe
(`dropsend`, in /tmp, not shipped) posting a fabricated
`WM_DROPFILES` to the FlashKit window DID reach the window —
the diag build's log shows `drop hDrop=... count=0` — but
`DragQueryFile` reads 0 files: under Wine 9 a cross-process
HDROP allocated with `GlobalAlloc` in the sender is not
readable by the receiver (Wine's global heap is per-process;
the same test with `GMEM_DDESHARE` also reads 0). A real drag
from Wine's File Manager onto the window also produced no
drop. On real Windows, Explorer allocates the HDROP in the
shared global heap and `DragQueryFile` returns the files, so
the code path is the standard one — but the final link
(HDROP → file list → dialog) has NOT been verified here and
must be checked on a real PC: drag a .zip onto the window and
the Sideload confirm should appear. The UI routing itself is
unit-tested (`TestHandleDropRouting`).

Live-click note from this round: sendclick coordinates are
ROOT coords; the openbox title bar is ~24 px, so screenshot y
minus 24 gives client y. Measure small buttons/rows from
screenshots with a pixel scan before clicking — the theme
segment and several picker/Storage buttons were missed by
5–30 px in this round before re-measuring.

## 9. Universal build — ONE 32-bit exe for every PC (2026-12-06)

Shiva's correction: do NOT ship separate 32-bit / 64-bit / ARM64
exes. There is exactly one download, `FlashKit-Windows.exe`,
built as `GOOS=windows GOARCH=386` (32-bit x86). Why it runs
everywhere:

- **32-bit Windows:** runs natively.
- **64-bit Windows:** runs via WOW64, built into every 64-bit
  Windows since XP — a 32-bit app is fully supported there.
- **ARM64 Windows:** runs via Microsoft's built-in x86 emulation
  (the same layer that runs 32-bit apps on Snapdragon laptops).

Gio v0.10.3 supports windows/386 out of the box — the vendored
patches compile unchanged for 386: Patch 1 (touch/pen calls),
Patch 3 (D3D11 hardware→WARP fallback) and Patch 4
(`WM_DROPFILES` via `x/sys/windows` LazyDLL, all `uintptr`
arguments, no pointer-size assumptions) — verified with
`GOOS=windows GOARCH=386 go vet ./...` (clean) and a full
`go test ./...` (green). All Windows resources live in ONE file,
`resource_windows_386.syso`, generated by goversioninfo from
`versioninfo.json` + `assets/icon/flashkit.ico` +
`flashkit.manifest` (see §12); the PE resource directory of the
shipped exe was parsed and carries RT_ICON (type 3) +
RT_GROUP_ICON (type 14) + RT_VERSION (type 16) + RT_MANIFEST
(type 24). The old `rsrc_windows_amd64.syso` is left in the tree
but is no longer used by any build. Update 2026-12-11: the
64-bit exe (§3) carries its resources the same way in
`resource_windows_amd64.syso` (goversioninfo `-64=true`, same
versioninfo.json/icon/manifest); the stale
`rsrc_windows_amd64.syso` was removed so the amd64 link has
exactly one `.rsrc` section. `build.sh` regenerates each
`.syso` when its sources are newer and builds both exes.

Build (see `build.sh`): `CGO_ENABLED=0 GOOS=windows GOARCH=386
go build -trimpath -ldflags "-s -w -H windowsgui" -o FlashKit-Windows.exe .`
`-trimpath -s -w` strips debug info; `-H windowsgui` makes it a GUI-subsystem exe (no console window behind the app). The 386 exe is
12,602,880 bytes, SHA-256
`e78fb4f6b4a3acd5a41b0e4445ee9e56880bc5b927edc5133ee91e31e0dbc632`,
versus 17,429,504 bytes unstripped and 18,169,856 bytes for the
old amd64 build — ~5.6 MB smaller to download, with identical
features (all 5 tabs, 35 presets, sideload/flash/install,
Files/Storage, drag-and-drop, Low-end mode). The deliverable is
verified by `file` as `PE32 executable (GUI) Intel 80386,
for MS Windows`. Reproducible: an independent rebuild produced
the identical SHA-256.

### Low-end desktops

The app was already event-driven (no idle frame loop: springs
only invalidate while moving, the job panel drives 10 fps only
while a job runs, a finished job settles its bar instead of
sliding at 60 fps). This round added, without removing any
feature:

- **Low-end mode** (`Settings.LowEnd`, `Settings > Appearance >
  Low-end mode`): springs snap instantly (Animations forced
  off), the job-log panel refreshes at 2 fps instead of 10 fps,
  and the indeterminate progress bar steps at 100 ms instead of
  16 ms (10 fps instead of 60 fps). Auto-enabled on first run
  when the PC has less than 4 GiB of RAM — Windows via
  `GlobalMemoryStatusEx` (`internal/settings/lowend_windows.go`),
  Linux via `/proc/meminfo` (`lowend_other.go`); any detection
  failure means "not low RAM" and the toggle still works.
  Regression test `TestLowEndThemeDisablesAnimations` (theme
  + JSON round-trip).
- **Smaller window:** default 1000x680, minimum 800x520 (was
  1100x750 / 900x600, which did not fit 1024x768 screens).
- **Smaller download:** the stripped 386 exe above.

Measurements (this VM, Linux twin under Xvfb, 2026-12-06):
startup to a rendered Home took ~3 s (including llvmpipe
software-Vulkan init); idle for 10 s the process used less
than 1 s of CPU time (TIME stayed 00:00:00) and RSS held
steady at ~150 MB — that RSS is dominated by llvmpipe software
rendering on this VM, not the app itself, so it is not a
Windows figure. Idle, the app draws no frames with no input
(event-driven; only a running job or a moving spring schedules
frames), so idle CPU is ~0 and the live-update cost is bounded
by the 10 fps / 2 fps job-panel rate above. Startup is a local
tools-detect + one device list — no network, no bundled
adb/fastboot.

Still untested on a real PC: a real 32-bit Windows install,
a real low-end PC (RAM/CPU under load), a real USB device, and
the 386 exe under Wine — Wine was lost in the VM replacement
and reinstalling wine32 would take hours at this VM's proxy
speed (~32 kB/s), so the 386 exe is verified by PE header +
icon check + `go vet` for windows/386 + full `go test` +
the Linux twin rendering the same code live (Home + Settings
with Low-end mode, screenshots in `~/workspace/your_files/`).
The Windows-only code paths (D3D11/WARP, WM_DROPFILES) are
unchanged from the amd64 build that did render under Wine 9
in earlier rounds; the 386 difference is the target arch
only. The diag build (`build-diag.sh`) is also 386 now
(same hash as the release — identical code, name-gated
logging); it is a dev tool in the workspace, not a second
download.

## 10. About section + Buy Me a Coffee (2026-12-07)

Shiva asked for an About section with his live GitHub profile
picture and a Buy Me a Coffee option, in Material 3 Expressive
style, with one ring around the picture — and no chat or
conversation content anywhere in it.

- **About** (`internal/ui/about.go`, shown in Settings below
  Appearance, above Credits): a large-radius (24dp) card —
  the expressive shape in an otherwise flat app — with the
  circular avatar, developer name "Shivraj Tode" in 22sp
  semibold, handle `@shivrajtode`, the one-line description
  ("Flash ROMs, sideload zips and run adb/fastboot from your
  PC."), "FlashKit Desktop · version g12", and a primary amber
  "Buy me a coffee" button. The rest of the app keeps its flat
  charcoal/amber professional look; the About card is the one
  expressive moment. Credits below it are unchanged.
- **Live avatar, one ring:** the picture is Shiva's real GitHub
  avatar, fetched live from
  `https://avatars.githubusercontent.com/shivrajtode`
  (verified 2026-12-07: 460x460 JPEG, 26,868 bytes). The app
  shows an embedded copy of that same photo from the first
  frame (`internal/ui/avatar.jpg`, `//go:embed`), starts one
  background fetch at startup to refresh it, and caches a
  successful download in the settings folder
  (`avatar.jpg`) for the next launch. Offline, the embedded
  photo stays on screen — never a broken image, never a
  placeholder face. If no image loads at all, the circle shows
  the initials "ST". The picture is a circle with exactly ONE
  ring: a single 3dp amber ellipse stroke around it. No second
  ring, no glow, no gradient.
- **Buy Me a Coffee — QR, offline shows no QR (2026-12-07):**
  the QR is fetched when the dialog opens — never embedded, never
  cached to disk. When offline the dialog shows NO QR at all and
  instead says "Please connect to the internet to view the QR
  code." (the "Scan the QR code" line is hidden too). A fetch
  failure shows the same message, never a broken image; HTTP 404
  means no QR is hosted yet and shows the placeholder "QR code
  will appear here". Pinned by `TestFetchCoffeeQR` and
  `TestCoffeeDialogOffline`; `FLASHKIT_COFFEE_OFFLINE=1` forces
  the offline path for testing. There is NO payment number, UPI
  ID or payment link anywhere in the UI, code or docs for this
  feature.
- **Verification (2026-12-07):** `go vet ./...` clean,
  `go test ./...` green (new `TestAvatarURL`,
  `TestAvatarFallbackDecodes`, `TestCoffeeDialogPlaceholder`,
  `TestHeadlessAbout`). Headless renders pass (avatar centre
  is a photo pixel, ring pixel is amber, photo varies across
  the circle, dialog sheet is drawn — dark + light). Live on
  the Linux twin under Xvfb :99 with real synthetic clicks:
  Settings tab opens, wheel scroll reaches About, the avatar
  + ring + name + button render, clicking "Buy me a coffee"
  opens the dialog with the QR placeholder, Close dismisses
  it, Home tab still works, and switching to Light theme live
  renders About on white with the darker amber ring
  (settings.json confirmed `theme: light`; reset to dark
  afterwards). The live fetch was proven: the avatar was
  cached to `~/.config/flashkit/avatar.jpg` (26,868 bytes)
  during the live run. Updated build (offline-QR rule,
  2026-12-07): `FlashKit-Windows.exe` 12,585,984 bytes,
  SHA-256
  `d8c42b6d3f26033ff5859db4e102d07fe9d3a283fa57444dc3f7ab3cc533eb6f`
  (PE32 386, RT_ICON + RT_GROUP_ICON verified by parsing the
  PE resource directory). Live-verified on the Linux twin:
  online the dialog shows the placeholder (the QR URL
  currently 404s — no QR hosted yet), offline
  (`FLASHKIT_COFFEE_OFFLINE=1`) it shows "Please connect to
  the internet to view the QR code." with no QR and no scan
  line. Screenshots: `flashkit-about.png`,
  `flashkit-about-light.png`,
  `flashkit-coffee-dialog.png` (online placeholder),
  `flashkit-coffee-dialog-offline.png` (offline message).
  Still untested on a real PC / real USB device; the clipboard
  is not involved in this feature at all (there is no Copy
  button — the QR is the payment path, pending Shiva's image).

## 11. Patched Go toolchain — no bcryptprimitives.dll panic (2026-12-07)

Shiva retried the 12,585,984-byte exe on ExeBrowser (online Wine,
32- and 64-bit) and got the identical crash as 2026-12-05:
`fatal error: bcryptprimitives.dll not found`, panic in
`runtime.loadOptionalSyscalls()` (`os_windows.go:269`) before any
window. That log is ExeBrowser/Wine, not a real PC — real
Windows 10/11 ships that DLL, so the old exe would likely open
there. The fix is for ExeBrowser / old Wine / old Windows.

Root cause, verified: the exe was built with stock Go 1.24.4, whose
Windows runtime fatally loads `bcryptprimitives.dll` at startup
(`windowsLoadSystemLib` + `throw`, System32-only search, so a DLL
beside the exe cannot help). Downgrading does NOT fix it: Go 1.23.0
source was checked and contains the identical fatal load
(`os_windows.go:266-268`, and Go 1.23.9 binaries panic the same
way); the load was introduced in Go 1.20, so 1.22 has it too, and
Go 1.19 (the last stock Go without it) cannot build this app
(go.mod / Gio v0.10.3 require Go 1.24).

Fix: stock Go 1.24.4 with the Go 1.20 commit
`crypto/rand,runtime: switch RtlGenRandom for ProcessPrng` reverted
— runtime + `crypto/rand` use `advapi32.dll SystemFunction036`
(`RtlGenRandom`) again, as in Go <= 1.19 (same approach as
XTLS/go-win7, MetaCubeX/go). `advapi32.dll` exists on every Windows
and every Wine. Patch + reproduction steps: `go-toolchain/`
(`go1.24.4-rtlgenrandom.patch`, `README.md`,
`build-go124-patched.sh`). The toolchain lives at `/usr/local/go`;
`build.sh` / `build-diag.sh` abort if it is not the patched one, so
a stock Go reinstall after a VM replacement cannot silently
re-introduce the crash.

Verification (2026-12-07): `go vet ./...` clean, `go test -count=1
./...` green (engine, settings, ui) with the patched toolchain; a
test Windows/386 binary built with it contains no
`bcryptprimitives` string at all (a stock Go 1.23 binary built for
comparison still contains `bcryptprimitives.dll not found`). New
exe: `FlashKit-Windows.exe` 12,585,472 bytes, SHA-256
`0366b0fe739a6be6bc5576104215840c37cbf617d2e20ebd93cad0a75502f26c`
(PE32 Intel 80386, RT_ICON + RT_GROUP_ICON verified). No app code
changed — same 5 tabs, 35 presets, sideload stop-at-100,
drag-and-drop, low-end mode, live-QR About with offline message.
NOT verified: ExeBrowser itself (cannot be driven from here) and
a real PC — the strings proof is strong evidence, not a run.

## 12. Antivirus false positives — version info, manifest, GUI subsystem (2026-12-07)

Shiva: "Make the exe virus free, so if any virus protection app should
not say that it is a virus." His exact AV and message are NOT known —
assumed Windows Defender / SmartScreen is the main one. The diagnosis
below is what could be checked on this VM; no vendor list for this
exact binary could be obtained (no local AV engine, VirusTotal's page
is a JS app with no extractable text, and uploading the binary to a
scanner from here was not attempted).

Why the old exe looked suspicious to heuristics (all verified in the
12,585,472-byte build):
- No PE version info at all (no `VS_VERSION_INFO`, no CompanyName,
  no FileDescription) — an anonymous unsigned blob.
- No manifest (no `requestedExecutionLevel`, no compatibility list).
- Console subsystem (3): a console window pops up behind the GUI app.
- Unsigned (no code-signing certificate), as before.
- Legitimate-but-heuristic-triggering behaviour, all documented and
  unchanged: `exec.Command` launching adb/fastboot (argv slice only,
  no shell), downloading Google's official platform-tools zip,
  `rundll32 url.dll,FileProtocolHandler` to open links in the browser.
  No process injection, no shell execution, no PowerShell/cmd,
  no download-and-execute of arbitrary code, no packing (no UPX,
  no obfuscation, 7 normal sections).

What changed (no app code changed; same 5 tabs, 35 presets, sideload
stop-at-100, drag-and-drop, low-end mode, live-QR About):
- `resource_windows_386.syso` (goversioninfo, `-64=false`): PE version
  info — CompanyName "Shivraj Tode", ProductName "FlashKit Desktop",
  FileDescription, FileVersion/ProductVersion 12.0.0.0 ("g12" in
  Comments), OriginalFilename FlashKit-Windows.exe, copyright 2026.
- Same file also carries the icon (RT_ICON + RT_GROUP_ICON) and the
  manifest (`flashkit.manifest`: `asInvoker`, Win7-Win10
  `supportedOS`, PerMonitorV2 DPI). One .syso only — the Go linker
  refuses two .syso files that both contain a .rsrc section
  ("too many .rsrc sections"); the old `rsrc_windows_386.syso` and
  `versioninfo_windows_386.syso` were replaced by the single file.
  `build.sh` regenerates it when the .ico / .manifest /
  versioninfo.json is newer (goversioninfo in PATH or ~/go/bin).
- Windows build now uses `-H windowsgui` (GUI subsystem, 2) — no
  console window. The app never prints to stdout for users; diag
  logging goes to `flashkit-diag.txt`.

Verification (2026-12-07): `go vet ./...` clean (Linux and
windows/386), `go test -count=1 ./...` green; PE resource directory
parsed — RT_ICON x8, RT_GROUP_ICON x2, RT_VERSION (all strings
present), RT_MANIFEST (1303 bytes, asInvoker); subsystem 2; no
`bcryptprimitives` string; no UPX. Reproducible: independent rebuild
= identical SHA-256. New exe: 12,602,880 bytes, SHA-256
`e78fb4f6b4a3acd5a41b0e4445ee9e56880bc5b927edc5133ee91e31e0dbc632`
(diag exe rebuilt, same hash).

What this does NOT fix (honest): the exe is still UNSIGNED — a
self-signed cert would not help SmartScreen/AV reputation. Only a
paid OV/EV code-signing certificate (~$200-400/yr, identity
verification) builds reputation quickly, and even that does not
guarantee zero flags from every vendor. If Defender still flags the
new build, submit it as a false positive at
https://www.microsoft.com/en-us/wdsi/filesubmission (needs a
Microsoft account; upload this exact exe, choose "I believe this
file is incorrectly detected as malware") — NOT done from here, it
needs Shiva's Microsoft sign-in. Still needed from Shiva: which AV
flagged it and the exact detection name, so other vendors can be
submitted to as well.

## 13. Terminal-popup fix + rename g12 → v1.2 (2026-12-08)

First real-PC test: the exe runs on Windows. Bug: "Fix connection
now" (and every other adb/fastboot option) popped the PC's own black
terminal window. Root cause: FlashKit is a GUI-subsystem exe
(`-H windowsgui`), adb.exe/fastboot.exe are console-subsystem
binaries, and Windows allocates a new console window for a
console-subsystem child of a GUI process with no console. The
screenshot's terminal titled `...\platform-tools\adb.exe` was
adb.exe's console, not cmd.exe — not by design.

Fix: `internal/engine/cmd_windows.go` — `hideChildConsole(cmd)`
sets `SysProcAttr.CreationFlags |= windows.CREATE_NO_WINDOW`
(`golang.org/x/sys/windows`, already in go.mod; promoted from
indirect to direct require by `go mod tidy`). `cmd_other.go` is a
no-op off Windows. Called at both exec sites: `runOutput`
(engine.go) and `runCmdMode` (jobs.go). No shell wrapper, no argv
or timeout change; pipes, progress parsing, exit codes and cancel
behaviour unchanged. Regression tests:
`TestHideChildConsoleSetsNoWindow`, `TestRunOutputStillCapturesOnWindows`
(windows), `TestHideChildConsoleIsNoop`, `TestRunOutputStillCaptures`
(other platforms). `go vet ./...` clean (Linux + windows/386),
`go test -count=1 ./...` green.

Rename: label g12 → v1.2 desktop, version number unchanged.
FileVersion/ProductVersion stay 12.0.0.0; `engine.Version = "v1.2"`;
window title "FlashKit · v1.2"; Home brand tag, Credits Version row
and About section (via `engine.Version`) all show v1.2.
versioninfo.json Comments: "FlashKit Desktop v1.2". Exe filename
unchanged: `FlashKit-Windows.exe`.

New build: `FlashKit-Windows.exe` — 12,605,440 bytes, SHA-256
`8a1d20881afe913b5aeb31b1ea50ca1e74c26f92529f6decc5aaae9ece608fe7`. Still needs a real-PC check: press Fix
connection now → no terminal window should appear; same for any
preset, sideload or file push.
