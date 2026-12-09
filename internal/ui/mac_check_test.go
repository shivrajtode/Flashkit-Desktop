package ui

// Mac function check: the Storage tab's local file browser on macOS.
// Run on the GitHub macOS runner by macos-smoke.yml.
// Gated on FLASHKIT_MAC_CHECK=1. Exercises the exact refresh() path
// the Storage tab uses (os.ReadDir + sort), on a directory with
// files and a subfolder. Push to a device cannot be tested on the
// runner (no device attached); listing is the Mac-side half.

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMacCheckStorage(t *testing.T) {
	if os.Getenv("FLASHKIT_MAC_CHECK") == "" {
		t.Skip("set FLASHKIT_MAC_CHECK=1 to run the macOS function check")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "b.zip"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	s := newStorageState(dir)
	s.refresh()
	if s.err != "" {
		t.Fatalf("storage refresh: %s", s.err)
	}
	if !s.loaded {
		t.Fatal("storage not loaded after refresh")
	}
	want := map[string]bool{"a.txt": false, "b.zip": false, "sub": false}
	for _, e := range s.entries {
		if _, ok := want[e.Name()]; ok {
			want[e.Name()] = true
		}
	}
	for name, seen := range want {
		if !seen {
			t.Errorf("storage listing missing %q (got %d entries)", name, len(s.entries))
		}
	}
	if len(s.entries) != 3 {
		t.Errorf("storage listing has %d entries, want 3", len(s.entries))
	}
}
