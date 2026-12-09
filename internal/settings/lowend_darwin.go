//go:build darwin

package settings

import (
	"os/exec"
	"strconv"
	"strings"
)

// lowRAM reports whether the Mac has less than 4 GiB of physical
// RAM, from sysctl hw.memsize. (There is no /proc/meminfo on macOS,
// so the Linux implementation cannot run here.) Used once, on first
// run, to auto-enable Low-end mode on old / low-RAM desktops. Any
// error means "not low RAM" — the toggle in Settings still works.
func lowRAM() bool {
	out, err := exec.Command("sysctl", "-n", "hw.memsize").Output()
	if err != nil {
		return false
	}
	bytes, err := strconv.ParseUint(strings.TrimSpace(string(out)), 10, 64)
	if err != nil {
		return false
	}
	return bytes < 4<<30
}
