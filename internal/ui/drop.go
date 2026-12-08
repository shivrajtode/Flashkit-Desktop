package ui

import (
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

// File drops (Windows, WM_DROPFILES — FlashKit Patch 4 in the vendored
// Gio). Dropping files onto the window routes them by what they are:
//
//   - exactly one .zip  -> sideload confirm dialog
//   - exactly one .apk  -> install confirm dialog
//   - one other file    -> push confirm (to the Files tab's folder)
//   - several files     -> one push confirm for the whole batch
//
// Folders are refused with a toast (adb push of a folder needs
// different handling and is not silently guessed at). With no device
// attached, dropping only toasts — nothing starts, nothing fails
// silently. There is no drag-over highlight: WM_DROPFILES only
// notifies on the drop itself, so the Home screen carries a static
// drop hint instead.

// HandleDrop routes files dropped onto the window (Windows only;
// on Linux the event never fires and the picker is the way in).
func (a *App) HandleDrop(paths []string) {
	var files []string
	var dirs []string
	for _, p := range paths {
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			dirs = append(dirs, p)
			continue
		}
		files = append(files, p)
	}
	if len(dirs) > 0 && len(files) == 0 {
		a.Toast("Folders cannot be dropped — drop files")
		return
	}
	if len(files) == 0 {
		return
	}
	if !a.HasDevice() {
		a.Toast("No device attached — connect a device first")
		return
	}
	if len(files) == 1 {
		switch strings.ToLower(filepath.Ext(files[0])) {
		case ".zip":
			confirmSideload(a, files[0])
			return
		case ".apk":
			confirmInstall(a, files[0])
			return
		}
	}
	// One other file, or a batch: push to the Files tab's folder.
	remoteDir := a.files.path
	if remoteDir == "" {
		remoteDir = "/sdcard"
	}
	names := make([]string, len(files))
	for i, f := range files {
		names[i] = filepath.Base(f)
	}
	title := "Push " + names[0] + " to the device?"
	body := files[0] + "\n→ " + path.Join(remoteDir, names[0])
	if len(files) > 1 {
		title = "Push " + strings.Join(names, ", ") + "?"
		if len(files) > 3 {
			title = "Push " + strings.Join(names[:3], ", ") + " and " + strconv.Itoa(len(files)-3) + " more?"
		}
		body = strings.Join(files, "\n") + "\n→ " + remoteDir
	}
	a.Confirm(title, body, "Push", func(a *App) bool {
		if len(files) == 1 {
			j := a.Engine.Push(a.Serial(), files[0], path.Join(remoteDir, names[0]))
			a.StartJob(j)
			a.files.refreshAfter = j
		} else {
			j := a.Engine.PushMany(a.Serial(), remoteDir, files)
			a.StartJob(j)
			a.files.refreshAfter = j
		}
		return false
	})
}
