<p align="center">
  <img src="assets/brand/banner.svg" alt="FlashKit Desktop — flash ROMs, sideload zips and run adb / fastboot from your PC." width="100%">
</p>

<p align="center">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-green.svg" alt="License: MIT"></a>
  <img src="https://img.shields.io/badge/platform-Windows%20%7C%20Linux-blue.svg" alt="Platform: Windows, Linux">
  <img src="https://img.shields.io/badge/Go-1.24-00ADD8.svg" alt="Go 1.24">
  <img src="https://img.shields.io/badge/UI-Gio%20v0.10.3-17181A.svg" alt="UI: Gio v0.10.3">
</p>

# FlashKit Desktop

**Flash, sideload and rescue an Android device over USB — from your Windows PC.**

One universal download: a single `FlashKit-Windows.exe` runs on every PC — 32-bit, 64-bit and ARM64 Windows. No separate downloads per PC type. It is light for old and low-end desktops: a stripped ~12.5 MB download, event-driven rendering (no idle frame loop), and a Low-end mode in Settings → Appearance.

No root, no Shizuku, no without-root modes — on a PC, adb/fastboot do everything. No adb/fastboot binaries are bundled; FlashKit uses the platform-tools on your computer.

> **Looking for the phone version?** [FlashKit](https://github.com/shivrajtode/flashkit) turns a rooted phone into a pocket flashing station over OTG. This repo is the PC version.

## Download

Get the latest exe from [**Releases**](https://github.com/shivrajtode/Flashkit-Desktop/releases). No install — just run it.

Requires [Android platform-tools](https://developer.android.com/tools/adb) (`adb` + `fastboot`) on your PC. On first run FlashKit looks for them in Settings, on `PATH`, in the usual SDK locations, and in a `platform-tools/` folder next to the exe. If nothing is found, Settings offers to download Google's official platform-tools zip (with your confirmation) and install it next to the app.

## What it can do

- **Device detection** (`adb devices` + `fastboot devices`, live refresh) with a clear "no device attached" state. Device actions are disabled, never silently failing, when nothing is plugged in.
- **Sideload** a ROM zip, **flash** images/partitions (12 partitions + typed name; risky partitions need a type-the-name confirm), **install APKs** (file picker, drag-and-drop where supported), **reboot** (system / bootloader / recovery / sideload / fastbootd), **GSI flash** (3 chained stages), **recovery black-screen fix**, **erase partition** (triple-gated: two confirms, then type the exact partition name).
- **Raw console** with all 35 presets (18 fastboot + 17 adb) plus custom commands (`adb …` / `fastboot …` typed input switches tool). Dangerous presets ask first.
- **File manager over adb** (`/sdcard`: browse, push, pull, delete, rename, new folder) and a **local file browser** for picking zips/images/APKs.
- **Job log** with live output, progress and Cancel.
- **Settings**: platform-tools location (auto-detect or download), theme (Light/Dark), Reduce Transparency, Increased Contrast, Low-end mode (old / low-RAM PCs: animations off, job log at 2 fps).
- **Professional tool look** — flat charcoal `#17181A` + amber `#F59E0B`, solid surfaces, Go + Go Mono type. No gradients, no glass, no decoration. See [DESIGN.md](DESIGN.md) for the spec.

## Screenshots

| Home | Files |
| --- | --- |
| ![Home](docs/screenshots/home.png) | ![Files](docs/screenshots/files.png) |

| Console | Storage |
| --- | --- |
| ![Console](docs/screenshots/console.png) | ![Storage](docs/screenshots/storage.png) |

| Settings | About |
| --- | --- |
| ![Settings](docs/screenshots/settings.png) | ![About](docs/screenshots/about.png) |

## Build from source

Requires the **patched Go 1.24.4 toolchain** (see [DESIGN.md](DESIGN.md) §11 and `go-toolchain/`): stock Go ≥ 1.20 builds an exe that panics on old Wine (`fatal error: bcryptprimitives.dll not found`). `build.sh` aborts if the toolchain is not patched; rebuild it with `sh go-toolchain/build-go124-patched.sh` after a VM replacement. Gio v0.10.3 is vendored (`third_party/gioui.org`).

```sh
./build.sh
# Linux test binary:   ./flashkit-linux
# Universal Windows .exe (runs on every PC): ./FlashKit-Windows.exe
```

On Linux, Gio v0.10.3 needs Vulkan/EGL/X11 dev packages to compile:

```sh
apt-get install -y libvulkan-dev mesa-vulkan-drivers libegl-dev \
  libgles2-mesa-dev libxkbcommon-dev libxkbcommon-x11-dev \
  libx11-xcb-dev libxcursor-dev libxfixes-dev libxi-dev
```

```sh
go vet ./...
go test -count=1 ./...
```

## Safety

Flashing can erase data or brick a device if the image is wrong. Risky partitions need you to type the exact partition name. Read the job log before you confirm anything, and keep a backup of anything you cannot afford to lose.

## Windows says "Virus detected" when downloading?

The exe is **not a virus** — it is **unsigned** (no paid code-signing certificate yet), new, and rarely downloaded, so Chrome / Windows Defender flag it on reputation alone. The source is public in this repo and the exe is built from it with no packer.

- **Keep the file:** in Chrome's Downloads page, click the file and choose **Keep** (or "Keep dangerous file"). In Windows Security → Virus & threat protection → Protection history, choose **Allow** on the FlashKit entry.
- **Do not remove your antivirus to run FlashKit.** Allow this one file instead — removing protection leaves the whole PC exposed.
- The permanent fix is a code-signed release; until then the file's SHA-256 on the release page is the way to check you got the real exe.

## Support

If FlashKit saved you time, you can support its development from **Settings → About → Buy me a coffee**.

<p align="center">
  <img src="docs/screenshots/coffee.png" alt="Buy Me a Coffee dialog" width="780">
</p>

## Credits

- Developer: **Shivraj Tode** — [GitHub](https://github.com/shivrajtode) · Telegram: [Updates](https://t.me/shivrajtode) · [Discussion](https://t.me/shivrajtodechat) · [Profile](https://t.me/Shivraj_editx)
- Built with [Go](https://go.dev) + [Gio](https://gioui.org) (vendored, see `third_party/gioui.org/PATCHES.md`)

## Code signing policy

Free code signing provided by [SignPath.io](https://about.signpath.io),
certificate by [SignPath Foundation](https://signpath.org).

Team roles:

- Authors: [Shivraj Tode](https://github.com/shivrajtode)
- Reviewers: [Shivraj Tode](https://github.com/shivrajtode)
- Approvers: [Shivraj Tode](https://github.com/shivrajtode)

Privacy: FlashKit Desktop does not collect telemetry or transfer user
data to any server. Network access happens only when the user asks for
it: downloading Android platform-tools from Google (after confirmation),
and fetching the developer avatar and support QR image from GitHub when
the About / Buy Me a Coffee dialogs open. If the Windows driver repair
is used, it installs the standard signed Android USB driver package
included with FlashKit, only after confirmation and a Windows
administrator prompt. Device operations run locally over USB through
adb/fastboot.

<div align="center">

<a href="https://t.me/Shivraj_editx"><img src="https://t.me/i/userpic/320/Shivraj_editx.jpg" width="105" height="105" alt="@Shivraj_editx on Telegram: the live profile picture"></a>&nbsp;<a href="https://t.me/Shivraj_editx"><img src="assets/brand/author-card.svg" alt="Made by @Shivraj_editx on Telegram, creator of FlashKit Desktop" width="420" height="105"></a>

If FlashKit saved you time, drop a ⭐ on the repo. It really helps!

<sub>FlashKit Desktop · MIT License · See <a href="LICENSE">LICENSE</a></sub>

</div>
