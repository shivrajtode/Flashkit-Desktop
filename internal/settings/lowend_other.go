//go:build linux || freebsd || openbsd

package settings

import (
	"bufio"
	"os"
	"strconv"
	"strings"
)

// lowRAM reports whether the machine has less than 4 GiB of
// physical RAM, from /proc/meminfo. Used once, on first run, to
// auto-enable Low-end mode on old / low-RAM desktops. Any error
// means "not low RAM" — the toggle in Settings still works.
func lowRAM() bool {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "MemTotal:") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return false
		}
		kb, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			return false
		}
		return kb < 4*1024*1024
	}
	return false
}
