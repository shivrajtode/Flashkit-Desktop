package engine

import (
	"strings"
	"testing"
)

// Regression tests for the Storage/Files name guards: a rename or
// new-folder name must be one plain component — no separators, no
// ".." anywhere in the path (a ".." in the middle escapes the
// current folder even when the final component looks safe).
func TestValidRemoteName(t *testing.T) {
	ok := []string{"rom.zip", "new folder", "a-b_c.d", "x"}
	for _, n := range ok {
		if !validRemoteName(n) {
			t.Errorf("validRemoteName(%q) = false, want true", n)
		}
	}
	bad := []string{"", ".", "..", "a/b", `a\b`, "../x", "x/.."}
	for _, n := range bad {
		if validRemoteName(n) {
			t.Errorf("validRemoteName(%q) = true, want false", n)
		}
	}
	if !hasDotDot("/sdcard/../x") || !hasDotDot("../x") {
		t.Error("hasDotDot missed a '..' component")
	}
	if hasDotDot("/sdcard/rom.zip") {
		t.Error("hasDotDot flagged a clean path")
	}
}

func TestRemoteNameGuardsRefuseEscapes(t *testing.T) {
	dir := fakeAdb(t, false)
	_ = dir
	e := New()
	for _, j := range []*Job{
		e.RemoteMkdir("ABC123", "/sdcard/../x"),
		e.RemoteRename("ABC123", "/sdcard/old", "/sdcard/../new"),
	} {
		<-j.Done
		if j.Status != JobFailed {
			t.Errorf("escape job %q: status %v, want Failed (log: %s)", j.Title, j.Status, strings.Join(j.Lines(), " | "))
		}
	}
	// A plain name still passes validation (it will fail only at
	// the fake-adb step, which is a different, honest failure —
	// here the fake adb accepts everything, so it succeeds).
	j := e.RemoteMkdir("ABC123", "/sdcard/new folder")
	<-j.Done
	if j.Status != JobSuccess {
		t.Errorf("plain mkdir: status %v, want Success (log: %s)", j.Status, strings.Join(j.Lines(), " | "))
	}
}
