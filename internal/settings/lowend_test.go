package settings

import (
	"bufio"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// lowRAM must agree with an independent /proc/meminfo read on any
// machine (it is environment-dependent, so the test checks
// consistency, not a fixed true/false).
func TestLowRAMMatchesMeminfo(t *testing.T) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		t.Skip("no /proc/meminfo on this platform")
	}
	defer f.Close()
	var totalKB uint64
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if strings.HasPrefix(sc.Text(), "MemTotal:") {
			fields := strings.Fields(sc.Text())
			totalKB, err = strconv.ParseUint(fields[1], 10, 64)
			if err != nil {
				t.Fatal(err)
			}
			break
		}
	}
	if totalKB == 0 {
		t.Fatal("MemTotal not found in /proc/meminfo")
	}
	want := totalKB < 4*1024*1024
	if got := lowRAM(); got != want {
		t.Fatalf("lowRAM()=%v, MemTotal=%d KiB (want %v)", got, totalKB, want)
	}
}

// First run (no settings file) must not crash and must pick up the
// low-RAM default; a saved file must round-trip LowEnd.
func TestLoadFirstRunAndLowEndRoundTrip(t *testing.T) {
	dir := t.TempDir()
	// Point the config home at the temp dir. On Linux that is
	// XDG_CONFIG_HOME; on macOS os.UserConfigDir ignores
	// XDG_CONFIG_HOME and uses $HOME/Library/Application Support,
	// so point HOME there instead.
	wantFile := filepath.Join(dir, "flashkit", "settings.json")
	if runtime.GOOS == "darwin" {
		t.Setenv("HOME", dir)
		wantFile = filepath.Join(dir, "Library", "Application Support", "flashkit", "settings.json")
	} else {
		t.Setenv("XDG_CONFIG_HOME", dir)
	}
	s := Load()
	if s == nil {
		t.Fatal("Load returned nil on first run")
	}
	if s.LowEnd != lowRAM() {
		t.Fatalf("first-run LowEnd=%v, lowRAM()=%v", s.LowEnd, lowRAM())
	}
	s.LowEnd = true
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	// The file must exist under the temp config home.
	p, err := Path()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("settings file not written at %s: %v", p, err)
	}
	// Sanity: the saved JSON names the field low_end.
	data, err := os.ReadFile(wantFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"low_end": true`) {
		t.Fatalf("saved JSON lacks low_end=true: %s", data)
	}
	if got := Load(); !got.LowEnd {
		t.Fatal("reloaded settings lost LowEnd=true")
	}
}
