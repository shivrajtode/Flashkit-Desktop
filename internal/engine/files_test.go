package engine

import (
	"os"
	"path/filepath"
	"testing"
)

// Android toybox `ls -la` prints ISO dates ("2026-12-11 23:58 name"),
// one field fewer than GNU/busybox ("Dec 11 23:58 name"). The old
// parser assumed the GNU layout, so on a real phone every normal
// entry was dropped and the /sdcard symlink line became a bogus
// "-> /storage/self/primary" entry (real-PC report, 2026-12-11).
const toyboxLsLa = `total 96
drwxrwx--x 2 root sdcard_rw 4096 2026-12-11 23:58 .
drwxr-xr-x 3 root root 4096 2026-12-11 23:58 ..
drwxrwx--x 2 root sdcard_rw 4096 2026-12-11 23:58 Download
drwxrwx--x 2 root sdcard_rw 4096 2026-12-11 23:58 DCIM
-rw-rw---- 1 root sdcard_rw 123 2026-12-11 23:58 my file.zip
lrwxrwxrwx 1 root root 19 2026-12-11 23:58 pics link -> /sdcard/DCIM
lrwxrwxrwx 1 root root 16 2026-12-11 23:58 rom link -> /sdcard/my file.zip
lrwxrwxrwx 1 root root 10 2026-12-11 23:58 broken -> /nope
crw------- 1 root root 5, 1 2026-12-11 23:58 console
`

func TestParseLsLaToybox(t *testing.T) {
	entries, err := parseLsLa(toyboxLsLa, "/sdcard")
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]RemoteEntry{}
	for _, en := range entries {
		byName[en.Name] = en
	}
	if len(entries) != 7 {
		t.Fatalf("got %d entries, want 7: %+v", len(entries), entries)
	}
	if d := byName["Download"]; !d.IsDir || d.Path != "/sdcard/Download" {
		t.Errorf("Download: %+v", d)
	}
	if d := byName["DCIM"]; !d.IsDir {
		t.Errorf("DCIM: %+v", d)
	}
	if f := byName["my file.zip"]; f.IsDir || f.Size != 123 || f.Path != "/sdcard/my file.zip" {
		t.Errorf("spaced file: %+v", f)
	}
	if l := byName["pics link"]; !l.IsSymlink || l.LinkTarget != "/sdcard/DCIM" || l.Path != "/sdcard/pics link" {
		t.Errorf("dir symlink: %+v", l)
	}
	if l := byName["rom link"]; !l.IsSymlink || l.LinkTarget != "/sdcard/my file.zip" {
		t.Errorf("file symlink: %+v", l)
	}
	if l := byName["broken"]; !l.IsSymlink || l.LinkTarget != "/nope" {
		t.Errorf("broken symlink: %+v", l)
	}
	if c := byName["console"]; c.IsDir {
		t.Errorf("device file: %+v", c)
	}
	if _, bad := byName["-> /storage/self/primary"]; bad {
		t.Errorf("bogus symlink entry present: %+v", entries)
	}
}

// The /sdcard symlink line itself must parse with its real name.
func TestParseLsLaSymlinkLineName(t *testing.T) {
	out := "lrwxrwxrwx 1 root root 21 2026-12-11 23:58 sdcard -> /storage/self/primary\n"
	entries, err := parseLsLa(out, "/")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name != "sdcard" ||
		entries[0].LinkTarget != "/storage/self/primary" ||
		entries[0].Path != "/sdcard" || !entries[0].IsSymlink {
		t.Errorf("entries = %+v", entries)
	}
}

// Nested folder with spaces in the path itself.
func TestParseLsLaNestedSpacedPath(t *testing.T) {
	out := "drwxrwx--x 2 root sdcard_rw 4096 2026-12-11 23:58 Sub Folder\n"
	entries, err := parseLsLa(out, "/sdcard/My Folder")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Path != "/sdcard/My Folder/Sub Folder" || !entries[0].IsDir {
		t.Errorf("entries = %+v", entries)
	}
}

// ListRemote must list '/sdcard/' (trailing slash dereferences the
// symlink) and mark symlink-to-folder entries enterable via the
// batched probe. The fake adb only answers the slashed form.
func TestListRemoteSdcardSymlink(t *testing.T) {
	dir := t.TempDir()
	adb := `#!/bin/sh
if [ "$1" = "devices" ]; then printf 'List of devices attached\nABC123\tdevice\n'; exit 0; fi
if [ "$1" = "-s" ] && [ "$3" = "get-state" ]; then echo device; exit 0; fi
if [ "$1" = "-s" ] && [ "$3" = "shell" ]; then
  case "$4" in
    "ls -la '/sdcard/'")
      cat <<'EOF'
` + toyboxLsLa + `EOF
      ;;
    "for p in "*)
      printf 'D /sdcard/pics link\nF /sdcard/rom link\nX /sdcard/broken\n'
      ;;
    *)
      echo "unexpected shell command: $4"
      ;;
  esac
  exit 0
fi
echo "fake-adb: $*"
exit 0
`
	if err := os.WriteFile(filepath.Join(dir, "adb"), []byte(adb), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	e := New()
	entries, err := e.ListRemote("ABC123", "/sdcard")
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]RemoteEntry{}
	for _, en := range entries {
		byName[en.Name] = en
	}
	if len(entries) != 7 {
		t.Fatalf("got %d entries, want 7: %+v", len(entries), entries)
	}
	if l := byName["pics link"]; !l.IsDir {
		t.Errorf("symlink to folder not enterable: %+v", l)
	}
	if l := byName["rom link"]; l.IsDir {
		t.Errorf("symlink to file marked as folder: %+v", l)
	}
	if l := byName["broken"]; l.IsDir {
		t.Errorf("broken symlink marked as folder: %+v", l)
	}
	if d := byName["Download"]; !d.IsDir {
		t.Errorf("Download: %+v", d)
	}
}
