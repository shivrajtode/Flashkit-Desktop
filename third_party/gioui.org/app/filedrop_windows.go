// SPDX-License-Identifier: Unlicense OR MIT

//go:build windows

package app

import (
	"unsafe"

	windows "golang.org/x/sys/windows"
)

// FlashKit Patch 4 — OS file drag-and-drop on Windows (WM_DROPFILES).
//
// Gio v0.10.3 has no OS file-drop support: its io/transfer protocol
// only brokers pointer-guided drags between Gio sources/targets
// inside the app, and the Windows backend never calls
// DragAcceptFiles, so dropping a file from Explorer onto the window
// did nothing. This file adds the classic Win32 drop path, which
// needs no COM and no cgo: DragAcceptFiles registers the window as
// a drop target, the window procedure receives WM_DROPFILES with an
// HDROP, and DragQueryFileW/DragFinish extract the dropped paths.
// It is best-effort (a failure to register only means drops are
// ignored) and changes nothing on real Windows beyond accepting
// drops. There is no drag-over highlight with this API — Windows
// only notifies on the drop itself — so the app shows a static
// drop hint instead. Linux has no equivalent here (Xdnd is a
// different protocol); on Linux the file picker remains the way in.

const _WM_DROPFILES = 0x0233

var (
	modShell32         = windows.NewLazySystemDLL("shell32.dll")
	procDragAcceptFile = modShell32.NewProc("DragAcceptFiles")
	procDragQueryFile  = modShell32.NewProc("DragQueryFileW")
	procDragFinish     = modShell32.NewProc("DragFinish")
)

// enableFileDrop registers the window as a file-drop target.
// Best-effort: any error only means drops are ignored.
func (w *window) enableFileDrop() {
	_, _, _ = procDragAcceptFile.Call(uintptr(w.hwnd), 1)
}

// handleDropFiles extracts the dropped paths from an HDROP
// (wParam of WM_DROPFILES) and delivers them to the app as a
// FileDropEvent. DragFinish is always called, even when the query
// fails, so the shell can free the drop data.
func (w *window) handleDropFiles(hDrop uintptr) {
	defer func() {
		_, _, _ = procDragFinish.Call(hDrop)
	}()
	// 0xFFFFFFFF asks for the file count.
	count, _, _ := procDragQueryFile.Call(hDrop, 0xFFFFFFFF, 0, 0)
	// FlashKit diag (Patch 2): always log the drop, even when the
	// count is 0 — under Wine a cross-process HDROP may not be
	// readable, and the count is what distinguishes that from the
	// message never arriving.
	diagLogf("drop hDrop=%x count=%d", hDrop, count)
	if count == 0 {
		return
	}
	var files []string
	for i := uintptr(0); i < count; i++ {
		// Query the required length (including the terminator).
		n, _, _ := procDragQueryFile.Call(hDrop, i, 0, 0)
		if n == 0 {
			continue
		}
		buf := make([]uint16, n)
		_, _, _ = procDragQueryFile.Call(hDrop, i, uintptr(unsafe.Pointer(&buf[0])), n)
		files = append(files, windows.UTF16ToString(buf))
	}
	if len(files) > 0 {
		// FlashKit diag (Patch 2): record drops so a drop test
		// under Wine can be verified from flashkit-diag.txt even
		// when the resulting toast has already expired.
		diagLogf("drop files=%d first=%s", len(files), files[0])
		w.ProcessEvent(FileDropEvent{Files: files})
	}
}
