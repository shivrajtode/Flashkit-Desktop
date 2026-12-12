package driverfix

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// fixLog is the driver-repair diagnostic log
// (%LOCALAPPDATA%\FlashKit\driverfix\driverfix.log on Windows).
// Both the app and the elevated FlashKit instance append to it,
// so a failed run leaves one timeline: extraction, relaunch
// (with the real Windows error code), pnputil output, binding,
// and the verification re-scan. Each line is opened, written
// and closed separately so the two processes never hold the
// file locked against each other. Logging never fails the
// repair.
type fixLog struct {
	path string
}

// openFixLog prepares the log at path, starting it fresh when a
// previous log has grown past half a megabyte.
func openFixLog(path string) *fixLog {
	if st, err := os.Stat(path); err == nil && st.Size() > 512*1024 {
		_ = os.Remove(path)
	}
	return &fixLog{path: path}
}

func formatLogLine(t time.Time, msg string) string {
	return t.Format("2006-01-02 15:04:05") + " " + msg + "\n"
}

func (l *fixLog) printf(format string, args ...any) {
	if l == nil || l.path == "" {
		return
	}
	f, err := os.OpenFile(l.path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	_, _ = f.WriteString(formatLogLine(time.Now(), fmt.Sprintf(format, args...)))
	_ = f.Close()
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// unzip extracts a zip archive into dest, rejecting entries
// that would escape dest (Zip Slip).
func unzip(src, dest string) error {
	zr, err := zip.OpenReader(src)
	if err != nil {
		return err
	}
	defer zr.Close()
	for _, zf := range zr.File {
		target := filepath.Join(dest, filepath.FromSlash(zf.Name))
		if !strings.HasPrefix(target, filepath.Clean(dest)+string(os.PathSeparator)) {
			return fmt.Errorf("zip entry %q escapes destination", zf.Name)
		}
		if zf.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := zf.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, zf.Mode())
		if err != nil {
			rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, rc)
		closeErr := out.Close()
		rc.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}
