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

## Related projects — pick your platform

> **No PC? Use [Super Flasher Advanced](https://github.com/shivrajtode/Super-Flasher-Advanced)** — the no-PC alternative that flashes, sideloads and rescues a second Android device straight from your phone or tablet over USB OTG (Root, Shizuku and Non-root modes). This repo, FlashKit Desktop, is the **PC version**.

More flashing tools by the same developer:

- **[Super Flasher Advanced](https://github.com/shivrajtode/Super-Flasher-Advanced)** — native Android app, the **alternative for a PC**: flash from your phone or tablet over USB OTG, no computer needed. [![Stars](https://img.shields.io/github/stars/shivrajtode/Super-Flasher-Advanced?style=flat-square)](https://github.com/shivrajtode/Super-Flasher-Advanced/stargazers)
- **[FlashKit (Termux)](https://github.com/shivrajtode/flashkit)** — the **Termux version**: flash, sideload and rescue a second Android device over OTG from a rooted phone, powered by Termux. [![Stars](https://img.shields.io/github/stars/shivrajtode/flashkit?style=flat-square)](https://github.com/shivrajtode/flashkit/stargazers)


One universal Windows download: **`FlashKit-Windows.exe`** runs on every PC — 64-bit Windows, old 32-bit Windows, and ARM64 Windows. Light for old and low-end desktops. Event-driven rendering (no idle frame loop), and a Low-end mode in Settings → Appearance.

No root, no Shizuku, no without-root modes — on a PC, adb/fastboot do everything. No adb/fastboot binaries are bundled; FlashKit uses the platform-tools on your computer.


## Download

Get `FlashKit-Windows.exe` from [**Releases**](https://github.com/shivrajtode/Flashkit-Desktop/releases). No install — just run it. One file for every PC.

Requires [Android platform-tools](https://developer.android.com/tools/adb) (`adb` + `fastboot`) on your PC. On first run FlashKit looks for them in Settings, on `PATH`, in the usual SDK locations, and in a `platform-tools/` folder next to the exe. If nothing is found, Settings offers to download Google's official platform-tools zip (with your confirmation) and install it next to the app.

## What it can do

- **Device detection** (`adb devices` + `fastboot devices`, live refresh) that tells booted / recovery / sideload / bootloader / fastbootd apart, and names the fix when a phone is unauthorized, offline, or blocked by missing drivers (Windows) or udev rules (Linux). On Windows, a phone plugged in with no driver bound is detected as such. **Settings → Install USB driver (optional)** installs the standard signed Android USB driver included with FlashKit — optional, only needed if your phone is not detected in fastboot or adb; nothing installs automatically. It asks for administrator permission; nothing unsigned is installed, and the driver can be removed later in Device Manager. On 64-bit Windows this universal build stages the signed driver and may guide you through one short Device Manager pick-from-list step if automatic binding is not possible. **Settings → Xiaomi fastboot fix (optional)** is for Xiaomi/Redmi phones not detected in fastboot mode on Windows: FlashKit backs up the current registry values to a file first, applies the USB compatibility fix for Xiaomi fastboot, and installs the signed Xiaomi USB driver included with FlashKit — no terminal or manual registry editing, one administrator prompt, and **Restore registry backup** undoes the registry part exactly. Device actions are disabled, never silently failing, when nothing is plugged in.
- **Sideload** a ROM zip, **flash** images/partitions (12 partitions + typed name; risky partitions need a type-the-name confirm), **install APKs** (file picker, drag-and-drop where supported), **reboot** (system / bootloader / recovery / sideload / fastbootd), **GSI flash** (3 chained stages), **recovery black-screen fix**, **erase partition** (triple-gated: two confirms, then type the exact partition name).
- **Raw console** with all 35 presets (18 fastboot + 17 adb) plus custom commands (`adb …` / `fastboot …` typed input switches tool). Dangerous presets ask first.
- **File manager over adb** (`/sdcard`: browse, push, pull, delete, rename, new folder) and a **local file browser** for picking zips/images/APKs.
- **Job log** with live output, progress and Cancel.
- **Settings**: platform-tools location (auto-detect or download), theme (Light/Dark), Reduce Transparency, Increased Contrast, Low-end mode (old / low-RAM PCs: animations off, job log at 2 fps).
- **Professional tool look** — flat charcoal `#17181A` + amber `#F59E0B`, solid surfaces, Go + Go Mono type. No gradients, no glass, no decoration. See [DESIGN.md](DESIGN.md) for the spec.

## Phone not detected? How to fix

Work through this list in order — most detection problems are fixed by one of these steps:

1. **Check the basics.** Use a good data cable (not charge-only), plug directly into the PC (avoid hubs), and try another USB port — a USB 2.0 port works better with some older phones. For a booted phone, turn on **USB debugging** (Settings → Developer options) and accept the "Allow USB debugging?" prompt on the phone. Then replug the phone and tap **Refresh** in FlashKit. The device list also refreshes automatically every few seconds.
2. **Check platform-tools.** FlashKit needs Android platform-tools (`adb` + `fastboot`). If they are missing, open **Settings → Download platform-tools** and confirm, or point FlashKit to your existing platform-tools folder with **Settings → Browse…**.
3. **Install the USB driver (optional).** If the phone is still not detected in fastboot or adb on Windows, open **Settings → Install USB driver (optional)**. This is optional and nothing installs automatically. It installs the standard signed Android USB driver included with FlashKit after an administrator prompt; nothing unsigned is installed, and the driver can be removed later in Device Manager. On 64-bit Windows this universal build stages the signed driver and may guide you through one short Device Manager pick-from-list step if automatic binding is not possible. Replug the phone afterwards.
4. **Xiaomi/Redmi fastboot fix (optional).** If a Xiaomi or Redmi phone is not detected in **fastboot mode** on Windows, open **Settings → Xiaomi fastboot fix (optional)** and tap **Apply Xiaomi fastboot fix**. FlashKit first backs up the current registry values to a file (under `%LOCALAPPDATA%\FlashKit\registry-backup`), then applies the USB compatibility fix for Xiaomi fastboot and installs the signed Xiaomi USB driver included with FlashKit — one administrator prompt, no terminal and no manual registry editing. Afterwards replug the phone in fastboot mode; restart the PC if it still does not appear. To undo the registry part, use **Settings → Restore registry backup** — it returns the values to exactly what they were before the fix.
5. **Administrator / Smart App Control.** If a driver option cannot restart FlashKit as administrator because Windows Smart App Control blocked it, close FlashKit, right-click `FlashKit-Windows.exe` → **Run as administrator**, then use the same Settings option again.
6. **Antivirus / SmartScreen warning.** FlashKit is not code-signed yet, so Windows may warn on first run. Allow the one file (see ["Virus detected"](#windows-says-virus-detected-when-downloading) below) — never remove your antivirus to run FlashKit.

Samsung download mode, Qualcomm EDL, and MediaTek preloader modes are detected and explained in the app instead of showing as "no device" — those modes need their own vendor tools and are not fixed by the USB driver options above.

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
# 64-bit Windows .exe (modern PCs, one-click driver fix): ./FlashKit-Windows-64bit.exe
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

## Code signing

FlashKit Desktop is not code-signed yet, so Windows may show a SmartScreen
warning on first run. The source is public in this repository and every
release lists the SHA-256 of the exe so you can verify your download.
Code signing is planned as the project grows.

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
