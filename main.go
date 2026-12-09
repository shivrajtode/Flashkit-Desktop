// Command flashkit-desktop is FlashKit for the PC — a Windows .exe (and
// Linux binary) that flashes Android devices over USB using the
// computer's own adb/fastboot. Version v1.2.1. No root/Shizuku/without-root
// modes: on a PC, adb handles device access.
package main

import (
	"log"

	"flashkit-desktop/internal/ui"
)

func main() {
	if err := ui.Run(); err != nil {
		log.Fatal(err)
	}
}
