package ui

import (
	"os"
	"path/filepath"
	"testing"
)

// Regression tests for file drops (Windows WM_DROPFILES -> HandleDrop):
// a single .zip opens the sideload confirm, a single .apk opens the
// install confirm, another single file opens a push confirm, several
// files open one batch push confirm, and with no device attached a
// drop only toasts — nothing starts.
func TestHandleDropRouting(t *testing.T) {
	dir := t.TempDir()
	zip := filepath.Join(dir, "rom.zip")
	apk := filepath.Join(dir, "app.apk")
	txt := filepath.Join(dir, "notes.txt")
	for _, p := range []string{zip, apk, txt} {
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	h := newTestHarnessWithFakeTools(t)
	waitForDevice(t, h)

	h.app.HandleDrop([]string{zip})
	if h.app.dialog == nil || h.app.dialog.Title != "Sideload ROM" {
		t.Fatalf("drop .zip: dialog = %+v, want Sideload ROM", h.app.dialog)
	}
	h.app.dialog = nil

	h.app.HandleDrop([]string{apk})
	if h.app.dialog == nil || h.app.dialog.Title != "Install APK" {
		t.Fatalf("drop .apk: dialog = %+v, want Install APK", h.app.dialog)
	}
	h.app.dialog = nil

	h.app.HandleDrop([]string{txt})
	if h.app.dialog == nil || h.app.dialog.Title != "Push notes.txt to the device?" {
		t.Fatalf("drop .txt: dialog = %+v, want push confirm", h.app.dialog)
	}
	h.app.dialog = nil

	h.app.HandleDrop([]string{txt, apk, zip})
	if h.app.dialog == nil || h.app.dialog.Title == "" {
		t.Fatalf("drop batch: no dialog opened")
	}
	// A batch goes to push (not sideload/install): the title names
	// the files and asks to push.
	if h.app.dialog.Title != "Push notes.txt, app.apk, rom.zip?" {
		t.Fatalf("drop batch: dialog title = %q, want batch push", h.app.dialog.Title)
	}
	h.app.dialog = nil

	// A dropped folder is refused with a toast, no dialog, no job.
	h.app.HandleDrop([]string{dir})
	if h.app.dialog != nil {
		t.Fatalf("drop folder: dialog opened: %+v", h.app.dialog)
	}
	if h.app.toast == "" {
		t.Error("drop folder: no toast shown")
	}
	h.app.toast = ""

	// No device: a drop only toasts, nothing starts.
	h2 := newTestHarnessWithFakeTools(t)
	// Do not wait for a device; the harness app has none yet.
	h2.app.HandleDrop([]string{zip})
	if h2.app.dialog != nil {
		t.Fatalf("drop with no device: dialog opened: %+v", h2.app.dialog)
	}
	if h2.app.activeJob != nil {
		t.Fatalf("drop with no device: job started: %+v", h2.app.activeJob)
	}
	if h2.app.toast == "" {
		t.Error("drop with no device: no toast shown")
	}
}
