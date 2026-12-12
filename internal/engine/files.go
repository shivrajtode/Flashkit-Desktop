package engine

import (
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// RemoteEntry is one entry of a remote (target-side) directory listing.
type RemoteEntry struct {
	Name       string // file name only (no path, no " -> target" suffix)
	Path       string // full remote path
	IsDir      bool   // directory, or symlink pointing to one
	Size       int64
	IsSymlink  bool
	LinkTarget string // symlink target as reported by ls ("" if not a link)
}

// validRemoteName reports whether name is a single safe path
// component for a rename / new-folder target: no separators, not
// "." or "..", not empty. Without this a name like "../x" would
// escape the current folder (path.Join silently follows it).
func validRemoteName(name string) bool {
	if name == "" || name == "." || name == ".." {
		return false
	}
	return !strings.ContainsAny(name, "/\\")
}

// hasDotDot reports whether any component of a slash path is "..".
// A ".." in the middle of a path escapes the folder even when the
// final component looks safe ("/sdcard/../x" ends in "x").
func hasDotDot(p string) bool {
	for _, c := range strings.Split(p, "/") {
		if c == ".." {
			return true
		}
	}
	return false
}

// shellQuote quotes one argument for the target's shell (single
// quotes, with embedded quotes escaped). Used only for the remote
// command string passed as a single argv element to `adb shell`.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// ListRemote lists a remote directory via `adb shell ls -la <path>/`.
// The trailing slash matters: /sdcard is a symlink to
// /storage/self/primary, and toybox ls on a symlink argument without
// the slash lists the link itself instead of the folder contents.
// Symlink entries are then probed once (batched) so links to folders
// are enterable. Returns a clear error when adb is missing, no
// device is attached, or the path does not exist.
func (e *Engine) ListRemote(serial, path string) ([]RemoteEntry, error) {
	if err := requireSerial(serial); err != nil {
		return nil, err
	}
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("no remote path given")
	}
	if err := e.requireAdb(); err != nil {
		return nil, err
	}
	if state := e.GetState(serial); state != "device" && state != "recovery" {
		return nil, fmt.Errorf("device %s is not reachable over adb (state %q)", serial, state)
	}
	adb := e.AdbBinary()
	listPath := path
	if !strings.HasSuffix(listPath, "/") {
		listPath += "/"
	}
	out, err := runOutput(adb, []string{"-s", serial, "shell", "ls -la " + shellQuote(listPath)}, 30*time.Second)
	if err != nil {
		return nil, fmt.Errorf("adb ls failed: %w", err)
	}
	if strings.Contains(out, "No such file or directory") {
		return nil, fmt.Errorf("remote path not found: %s", path)
	}
	if strings.Contains(out, "Not a directory") {
		return nil, fmt.Errorf("remote path is not a folder: %s", path)
	}
	entries, err := parseLsLa(out, path)
	if err != nil {
		return nil, err
	}
	e.resolveSymlinkDirs(adb, serial, entries)
	return entries, nil
}

// resolveSymlinkDirs marks symlink entries that point to a folder as
// IsDir, using one batched shell probe. Best-effort: on any failure
// the entries are left as-is (links still listed, just not enterable).
// Pull/delete/rename keep acting on the link path itself: adb pull
// follows the link to its content, rm/mv affect the link, not the
// target — the least surprising behaviour for a file browser.
func (e *Engine) resolveSymlinkDirs(adb, serial string, entries []RemoteEntry) {
	var quoted []string
	for _, en := range entries {
		if en.IsSymlink {
			quoted = append(quoted, shellQuote(en.Path))
		}
	}
	if len(quoted) == 0 {
		return
	}
	cmd := "for p in " + strings.Join(quoted, " ") +
		`; do if [ -d "$p" ]; then printf 'D %s\n' "$p"; elif [ -e "$p" ]; then printf 'F %s\n' "$p"; else printf 'X %s\n' "$p"; fi; done`
	out, err := runOutput(adb, []string{"-s", serial, "shell", cmd}, 30*time.Second)
	if err != nil {
		return
	}
	dirs := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.HasPrefix(line, "D ") {
			dirs[line[2:]] = true
		}
	}
	for i := range entries {
		if entries[i].IsSymlink && dirs[entries[i].Path] {
			entries[i].IsDir = true
		}
	}
}

var lsMonths = map[string]bool{
	"Jan": true, "Feb": true, "Mar": true, "Apr": true, "May": true,
	"Jun": true, "Jul": true, "Aug": true, "Sep": true, "Oct": true,
	"Nov": true, "Dec": true,
}

// lsNameIndex returns the field index where the entry name starts in
// an `ls -la` line, or -1 if the line has no recognisable date.
// Android toybox prints "2026-12-11 23:58 name" (name at 7) while
// GNU/busybox print "Dec 11 23:58 name" (name at 8); assuming the
// GNU layout on toybox output dropped every normal entry and turned
// the /sdcard symlink line into a bogus "-> /storage/self/primary"
// entry. Device files ("5, 1" major/minor) shift the date by one.
func lsNameIndex(fields []string) int {
	for i := 4; i+2 < len(fields); i++ {
		f := fields[i]
		if len(f) == 10 && f[4] == '-' && f[7] == '-' {
			return i + 2 // YYYY-MM-DD HH:MM name
		}
		if lsMonths[f] {
			return i + 3 // Mon DD HH:MM|YYYY name
		}
	}
	return -1
}

// parseLsLa parses `ls -la` output into entries rooted at dirPath.
// It skips the "total N" line and "." / "..", treats a leading "d" as
// a directory, and records symlink targets separately from names.
func parseLsLa(out, dirPath string) ([]RemoteEntry, error) {
	var entries []RemoteEntry
	base := strings.TrimRight(dirPath, "/")
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "total ") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 8 {
			continue // not an `ls -la` line; skip rather than fail
		}
		perms := fields[0]
		if len(perms) < 1 || (perms[0] != 'd' && perms[0] != '-' && perms[0] != 'l' && perms[0] != 'b' && perms[0] != 'c' && perms[0] != 'p' && perms[0] != 's') {
			continue
		}
		nameIdx := lsNameIndex(fields)
		if nameIdx < 0 || nameIdx >= len(fields) {
			continue
		}
		size, _ := strconv.ParseInt(strings.TrimSuffix(fields[4], ","), 10, 64)
		name := strings.Join(fields[nameIdx:], " ")
		isLink := perms[0] == 'l'
		target := ""
		if isLink {
			if idx := strings.Index(name, " -> "); idx >= 0 {
				target = name[idx+4:]
				name = name[:idx]
			}
		}
		if name == "." || name == ".." || name == "" {
			continue
		}
		entries = append(entries, RemoteEntry{
			Name:       name,
			Path:       base + "/" + name,
			IsDir:      perms[0] == 'd',
			Size:       size,
			IsSymlink:  isLink,
			LinkTarget: target,
		})
	}
	return entries, nil
}

// requireAdbDevice returns a failed Job when adb is missing or the
// device is not reachable over adb, or nil when the operation may run.
func (e *Engine) requireAdbDevice(title, serial string) *Job {
	if j := failIf(title, requireSerial(serial)); j != nil {
		return j
	}
	if j := failIf(title, e.requireAdb()); j != nil {
		return j
	}
	if state := e.GetState(serial); state != "device" && state != "recovery" {
		return failedJob(title, "no device attached (serial %s, state %s): connect the target and try again", serial, state)
	}
	return nil
}

// Push pushes a local file to the target (3600s). The local file must
// exist; the target must be reachable over adb.
func (e *Engine) Push(serial, local, remote string) *Job {
	const title = "Push file"
	if j := e.requireAdbDevice(title, serial); j != nil {
		return j
	}
	if err := ValidateLocalPath(local); err != nil {
		return failedJob(title, "%v", err)
	}
	if strings.TrimSpace(remote) == "" {
		return failedJob(title, "no remote destination given")
	}
	return e.Run("adb", serial, []string{"push", local, remote}, title, 3600*time.Second)
}

// Pull pulls a remote file or folder to a local path (3600s).
func (e *Engine) Pull(serial, remote, local string) *Job {
	const title = "Pull file"
	if j := e.requireAdbDevice(title, serial); j != nil {
		return j
	}
	if strings.TrimSpace(remote) == "" {
		return failedJob(title, "no remote path given")
	}
	if strings.TrimSpace(local) == "" {
		return failedJob(title, "no local destination given")
	}
	return e.Run("adb", serial, []string{"pull", remote, local}, title, 3600*time.Second)
}

// PushMany pushes several local files to the same remote folder in
// one job (one log, one Done): used for dropping several files at
// once. Each file is validated before the job starts; a missing file
// fails the whole job up front instead of half-pushing.
func (e *Engine) PushMany(serial, remoteDir string, locals []string) *Job {
	const title = "Push files"
	if j := e.requireAdbDevice(title, serial); j != nil {
		return j
	}
	if strings.TrimSpace(remoteDir) == "" {
		return failedJob(title, "no remote destination given")
	}
	if len(locals) == 0 {
		return failedJob(title, "no files given")
	}
	for _, local := range locals {
		if err := ValidateLocalPath(local); err != nil {
			return failedJob(title, "%v", err)
		}
	}
	return e.runSteps(title, 3600*time.Second, func(j *Job, ctx context.Context) error {
		adb := e.AdbBinary()
		for i, local := range locals {
			remote := remoteDir + "/" + filepath.Base(local)
			j.Append(fmt.Sprintf("Pushing %d/%d: %s", i+1, len(locals), local))
			if err := j.step(ctx, adb, 3600*time.Second, "-s", serial, "push", local, remote); err != nil {
				return err
			}
		}
		j.Append(fmt.Sprintf("Pushed %d file(s) to %s.", len(locals), remoteDir))
		return nil
	})
}

// RemoteDelete deletes a remote path with `rm -rf`. It refuses empty
// paths and refuses to delete "/" or "/sdcard" itself.
func (e *Engine) RemoteDelete(serial, remote string) *Job {
	const title = "Delete on device"
	if j := e.requireAdbDevice(title, serial); j != nil {
		return j
	}
	remote = strings.TrimSpace(remote)
	switch remote {
	case "", "/", "/sdcard", "/sdcard/":
		return failedJob(title, "refusing to delete %q", remote)
	}
	return e.Run("adb", serial, []string{"shell", "rm -rf " + shellQuote(remote)}, title, 300*time.Second)
}

// RemoteMkdir creates a remote directory (mkdir -p).
func (e *Engine) RemoteMkdir(serial, remote string) *Job {
	const title = "New folder on device"
	if j := e.requireAdbDevice(title, serial); j != nil {
		return j
	}
	if strings.TrimSpace(remote) == "" || remote == "/" {
		return failedJob(title, "invalid remote path %q", remote)
	}
	if !validRemoteName(pathBase(remote)) {
		return failedJob(title, "invalid folder name %q: use a plain name, not a path", pathBase(remote))
	}
	if hasDotDot(remote) {
		return failedJob(title, "invalid remote path %q: '..' is not allowed", remote)
	}
	return e.Run("adb", serial, []string{"shell", "mkdir -p " + shellQuote(remote)}, title, 60*time.Second)
}

// pathBase is filepath-free path.Base for remote (slash) paths.
func pathBase(p string) string {
	p = strings.TrimSuffix(p, "/")
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	return p
}

// RemoteRename renames / moves a remote path (mv).
func (e *Engine) RemoteRename(serial, oldPath, newPath string) *Job {
	const title = "Rename on device"
	if j := e.requireAdbDevice(title, serial); j != nil {
		return j
	}
	if strings.TrimSpace(oldPath) == "" || strings.TrimSpace(newPath) == "" {
		return failedJob(title, "both the old and new remote paths are required")
	}
	if strings.TrimSpace(oldPath) == "/" || strings.TrimSpace(newPath) == "/" {
		return failedJob(title, "refusing to rename %q", "/")
	}
	if !validRemoteName(pathBase(newPath)) {
		return failedJob(title, "invalid new name %q: use a plain name, not a path", pathBase(newPath))
	}
	if hasDotDot(newPath) || hasDotDot(oldPath) {
		return failedJob(title, "invalid remote path: '..' is not allowed")
	}
	return e.Run("adb", serial, []string{"shell", "mv " + shellQuote(oldPath) + " " + shellQuote(newPath)}, title, 60*time.Second)
}
