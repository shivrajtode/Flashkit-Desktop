package ui

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"gioui.org/io/key"

	"flashkit-desktop/internal/engine"
	"flashkit-desktop/internal/settings"
)

// fakeToolsForTest writes fake adb/fastboot scripts (as in the engine
// tests) into a temp dir and returns it. The app under test must be
// pointed at it via Settings.PlatformToolsDir: DetectTools searches
// the settings dir before PATH, and the real platform-tools on this
// machine would otherwise win. The fake adb answers get-state
// "device" for ABC123 and lists a canned /sdcard; the fake fastboot
// lists ABC123 as a fastboot device.
func fakeToolsForTest(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	adb := `#!/bin/sh
if [ "$1" = "devices" ]; then
  printf 'List of devices attached\nABC123\tdevice product:tulip model:Redmi_Note_6_Pro device:tulip\nXYZ999\toffline\n\n'
  exit 0
fi
if [ "$1" = "-s" ] && [ "$3" = "get-state" ]; then
  if [ "$2" = "ABC123" ]; then echo device; else echo unknown; fi
  exit 0
fi
if [ "$1" = "-s" ] && [ "$3" = "shell" ]; then
  echo "total 8"
  echo "drwxrwx--x  2 root sdcard_rw 4096 Dec  5 14:00 Download"
  echo "-rw-rw----  1 root sdcard_rw 42 Dec  5 12:30 rom.zip"
  exit 0
fi
echo "fake-adb: $*"
exit 0
`
	if err := os.WriteFile(filepath.Join(dir, "adb"), []byte(adb), 0o755); err != nil {
		t.Fatal(err)
	}
	fb := "#!/bin/sh\nprintf 'ABC123\tfastboot\\n'\nexit 0\n"
	if err := os.WriteFile(filepath.Join(dir, "fastboot"), []byte(fb), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return dir
}

// newTestHarnessWithFakeTools builds a test harness whose app uses the
// fake tools dir, so it sees the fake device ABC123.
func newTestHarnessWithFakeTools(t *testing.T) *testHarness {
	t.Helper()
	dir := fakeToolsForTest(t)
	s := settings.Defaults()
	s.PlatformToolsDir = dir
	h := &testHarness{t: t, app: NewApp(engine.New(), s)}
	h.frame()
	return h
}

// waitForDevice blocks until the app sees a device (or the test times
// out), driving frames so the background refresh can land.
func waitForDevice(t *testing.T, h *testHarness) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !h.app.HasDevice() && time.Now().Before(deadline) {
		h.app.RefreshDevices()
		h.frame()
		time.Sleep(50 * time.Millisecond)
	}
	if !h.app.HasDevice() {
		t.Fatal("fake device did not appear")
	}
}

// dialogButtonCenter returns the centre of the i-th button of an open
// dialog of the given width, mirroring cancelButtonCenter in
// dialog_test.go (buttons pack at the row's start with a 14dp inset
// and an 8dp spacer after each button).
func dialogButtonCenter(t *testing.T, dlg *Dialog, width, i int) (int, int) {
	t.Helper()
	if dlg == nil || len(dlg.btns) <= i || dlg.height <= 0 {
		t.Fatalf("dialog not laid out (want button %d): %+v", i, dlg)
	}
	sheetMinX := (1100 - width) / 2
	sheetMaxY := (750-dlg.height)/2 + dlg.height
	x := sheetMinX + 14
	for j := 0; j < i; j++ {
		x += dlg.btns[j].Rect().Dx() + 8
	}
	x += dlg.btns[i].Rect().Dx() / 2
	return x, sheetMaxY - 14 - 15
}

// typeIntoFocusedField queues an IME edit event for the field that
// currently has keyboard focus (click it first), replacing the given
// range with text.
func (h *testHarness) typeIntoFocusedField(text string, start, end int) {
	h.t.Helper()
	h.now += time.Second
	h.router.Queue(key.EditEvent{
		Range: key.Range{Start: start, End: end},
		Text:  text,
	})
	h.frame()
}

// clickAtPoint is clickAt with a named point, for readability.
func (h *testHarness) clickAtPoint(x, y int) { h.clickAt(x, y) }

// TestGSIDialogButtons is a regression test for a live bug found
// 2026-12-06: with a device attached, the GSI flash dialog's buttons
// did not respond to clicks at their drawn positions — neither Cancel
// (dialog stayed open) nor "Flash GSI" (no toast, no job).
func TestGSIDialogButtons(t *testing.T) {
	h := newTestHarnessWithFakeTools(t)
	waitForDevice(t, h)
	openGSI(h.app)
	h.frame()
	dlg := h.app.dialog
	if dlg == nil || dlg.Title != "GSI flash" {
		t.Fatalf("GSI dialog did not open: %+v", h.app.dialog)
	}
	// "Flash GSI" with no images must toast and keep the dialog open.
	x, y := dialogButtonCenter(t, dlg, 520, 1)
	h.clickAt(x, y)
	h.frame()
	if h.app.dialog == nil {
		t.Fatal("clicking Flash GSI with no images closed the dialog (want it kept open with a toast)")
	}
	if h.app.toast == "" {
		t.Error("clicking Flash GSI with no images showed no toast")
	}
	// Cancel must close the dialog.
	x, y = dialogButtonCenter(t, dlg, 520, 0)
	h.clickAt(x, y)
	h.frame()
	if h.app.dialog != nil {
		t.Errorf("clicking Cancel at (%d,%d) did not close the GSI dialog", x, y)
	}
	if h.app.activeJob != nil {
		t.Errorf("clicking around the GSI dialog started a job: %+v", h.app.activeJob)
	}
}

// TestEraseTripleGate is an end-to-end test of the erase safety
// chain against the fake device: pick a partition, walk WARNING 1
// and 2, then at WARNING 3 a wrong typed name must be rejected
// (dialog stays open) and the exact name must start the erase job.
func TestEraseTripleGate(t *testing.T) {
	h := newTestHarnessWithFakeTools(t)
	waitForDevice(t, h)
	openErase(h.app)
	h.frame()
	dlg := h.app.dialog
	if dlg == nil || dlg.Title != "Erase a partition" {
		t.Fatalf("erase dialog did not open: %+v", h.app.dialog)
	}
	// Continue with no partition: the dialog must stay open.
	x, y := dialogButtonCenter(t, dlg, 520, 1)
	h.clickAt(x, y)
	h.frame()
	if h.app.dialog == nil || h.app.dialog.Title != "Erase a partition" {
		t.Fatalf("Continue with no partition left the erase dialog: %+v", h.app.dialog)
	}

	// Pick the "boot" partition: first button of the grid. The grid
	// starts below the title + content inset; buttons are ~115px
	// wide, 30px tall, 8px apart.
	sheetTop := (750 - dlg.height) / 2
	sheetMinX := (1100 - 520) / 2
	gridTop := sheetTop + 18 + 17 + 18
	bootX := sheetMinX + 18 + 115/2
	bootY := gridTop + 15
	picked := false
	for _, yy := range []int{bootY - 4, bootY, bootY + 4} {
		h.clickAt(bootX, yy)
		h.frame()
		x, y := dialogButtonCenter(t, h.app.dialog, 520, 1)
		h.clickAt(x, y)
		h.frame()
		if h.app.dialog != nil && h.app.dialog.Title == "WARNING 1 of 3" {
			picked = true
			break
		}
		if h.app.dialog == nil || h.app.dialog.Title != "Erase a partition" {
			t.Fatalf("unexpected dialog after picking a partition: %+v", h.app.dialog)
		}
	}
	if !picked {
		t.Fatal("could not pick the boot partition from the erase dialog grid")
	}

	// WARNING 1 of 3 -> WARNING 2 of 3.
	dlg = h.app.dialog
	x, y = dialogButtonCenter(t, dlg, 460, 1)
	h.clickAt(x, y)
	h.frame()
	if h.app.dialog == nil || h.app.dialog.Title != "WARNING 2 of 3" {
		t.Fatalf("WARNING 1 did not advance to WARNING 2: %+v", h.app.dialog)
	}
	// WARNING 2 of 3 -> WARNING 3 of 3 (type the name).
	dlg = h.app.dialog
	x, y = dialogButtonCenter(t, dlg, 460, 1)
	h.clickAt(x, y)
	h.frame()
	if h.app.dialog == nil || h.app.dialog.Title != "WARNING 3 of 3" {
		t.Fatalf("WARNING 2 did not advance to WARNING 3: %+v", h.app.dialog)
	}

	// The type-confirm field: content inset (18) + text (~17) + spacer
	// (10), field is 36 tall; its centre is 18 above its bottom edge,
	// which sits 18 above the content's bottom inset.
	dlg = h.app.dialog
	fieldY := (750-dlg.height)/2 + 53 + 18 + 17 + 10 + 18
	fieldX := (1100-460)/2 + 460/2
	h.clickAt(fieldX, fieldY)
	h.frame()
	// Wrong name: rejected, dialog stays open.
	h.typeIntoFocusedField("cache", 0, 0)
	x, y = dialogButtonCenter(t, dlg, 460, 1)
	h.clickAt(x, y)
	h.frame()
	if h.app.dialog == nil {
		t.Fatal("typing the wrong partition name closed the dialog (want it kept open)")
	}
	if h.app.activeJob != nil {
		t.Fatal("typing the wrong partition name started a job")
	}
	// Exact name: the erase job starts.
	h.typeIntoFocusedField("boot", 0, 5)
	x, y = dialogButtonCenter(t, dlg, 460, 1)
	h.clickAt(x, y)
	h.frame()
	if h.app.dialog != nil {
		t.Fatalf("typing the exact partition name did not close the dialog: %+v", h.app.dialog)
	}
	if h.app.activeJob == nil || h.app.activeJob.Title != "Erase boot" {
		t.Fatalf("erase job did not start: activeJob=%+v", h.app.activeJob)
	}
}
