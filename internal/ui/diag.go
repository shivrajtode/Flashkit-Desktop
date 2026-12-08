// FlashKit diagnostic logging (Wine/Winlator round 2).
//
// uiDiagLogf appends timestamped lines to flashkit-diag.txt next to
// the exe, but only when the exe file name contains "diag" (the
// FlashKit-Windows-diag.exe build). The release exe never writes a
// log file. The Gio side logs to the same file (see
// third_party/gioui.org/app/diag_windows.go). Shiva runs the diag
// exe in Winlator, waits ~30 s, closes it, and sends
// flashkit-diag.txt (it appears in Downloads on the tablet) back, so
// a black-but-alive window can be diagnosed instead of guessed at
// from a screenshot.

package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var (
	uiDiagMu      sync.Mutex
	uiDiagEnabled = uiDiagIsDiagBuild()
	uiDiagOnce    sync.Once
	uiDiagPath    string
)

func uiDiagIsDiagBuild() bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	return strings.Contains(strings.ToLower(filepath.Base(exe)), "diag")
}

func uiDiagLogf(format string, args ...any) {
	if !uiDiagEnabled {
		return
	}
	uiDiagOnce.Do(func() {
		if exe, err := os.Executable(); err == nil {
			uiDiagPath = filepath.Join(filepath.Dir(exe), "flashkit-diag.txt")
		}
	})
	if uiDiagPath == "" {
		return
	}
	uiDiagMu.Lock()
	defer uiDiagMu.Unlock()
	f, err := os.OpenFile(uiDiagPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s app %s\n", time.Now().Format("15:04:05.000"), fmt.Sprintf(format, args...))
}
