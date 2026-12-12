//go:build windows

package driverfix

import _ "embed"

// Bundled driver-repair payload, embedded so each exe stays
// one file: the standard signed Android USB
// driver package (android_winusb.inf + signed catalogs +
// coinstallers, exactly as published). There is deliberately no
// embedded helper exe: Windows Application Control blocks
// unsigned executables dropped into AppData, so elevation
// relaunches FlashKit itself instead (see driver_fix_windows.go).

//go:embed assets/android_usb_driver.zip
var bundledDriverZip []byte

// Bundled Xiaomi USB driver package for the optional Xiaomi
// fastboot fix: the signed Xiaomi winusb package (INF listing
// Xiaomi fastboot/adb hardware IDs, Microsoft-signed catalogs,
// coinstallers) exactly as published, without the vendor
// installer program around it.

//go:embed assets/xiaomi_usb_driver.zip
var bundledXiaomiDriverZip []byte
