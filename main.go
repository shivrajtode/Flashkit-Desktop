// Command flashkit-desktop is FlashKit for the PC — a Windows .exe (and
// Linux binary) that flashes Android devices over USB using the
// computer's own adb/fastboot. Version v1.3.0. No root/Shizuku/without-root
// modes: on a PC, adb handles device access.
package main

import (
	"log"
	"os"

	"flashkit-desktop/internal/driverfix"
	"flashkit-desktop/internal/ui"
)

func main() {
	// Hidden elevated driver-repair instance: when FlashKit
	// relaunches itself as administrator with --driver-fix to
	// install the bundled Android USB driver, do that work and
	// exit without opening the GUI.
	if handled, code := driverfix.MaybeRunDriverFix(os.Args[1:]); handled {
		os.Exit(code)
	}
	if err := ui.Run(); err != nil {
		log.Fatal(err)
	}
}
