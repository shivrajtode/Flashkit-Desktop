// Package engine is the pure-Go adb/fastboot engine for FlashKit Desktop.
//
// It shells out to the adb/fastboot binaries on the PC (no root, no
// Shizuku, no without-root modes — those are APK concepts and do not
// exist on desktop). Standard library only: no UI code, no Gio imports.
//
// Every command runs through exec.Command with an argv slice — shell
// command strings are never built. Every device operation fails
// gracefully (returned error or failed Job) when the tools are missing
// or no device is attached, and every command has a timeout.
package engine

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Version is the FlashKit feature version this engine implements.
// It matches the g12 feature map in the APK (PLAN.md §8), now
// labelled v1.3.0 desktop.
const Version = "v1.3.0"

// DefaultJobTimeout is used when a caller passes a non-positive timeout.
const DefaultJobTimeout = 300 * time.Second

// Engine holds the resolved paths to the adb/fastboot binaries.
//
// AdbPath / FastbootPath may be set directly by the caller (e.g. from
// saved settings), or left empty and resolved by DetectTools, which
// also falls back to PATH and the well-known install locations.
// SettingsDir is an optional override directory (from settings) that
// DetectTools searches first.
type Engine struct {
	AdbPath      string
	FastbootPath string
	SettingsDir  string

	// lastDetect is the raw probe from the most recent
	// Devices() listing, kept for detect.log (see
	// detect_log.go). Guarded by detectMu: Devices runs on
	// the poll goroutine, LogDetection on the UI goroutine.
	detectMu   sync.Mutex
	lastDetect *detectProbe

	// lastDevices is the most recent non-empty Devices()
	// listing, kept so a flow preflight can still tell a
	// fastboot phone apart from a disconnected one when a
	// fresh `fastboot devices` probe transiently comes back
	// empty (seen on a real PC 2026-12-12: panel showed
	// BOOTLOADER, Reboot then failed with "no adb device
	// found" because the click-time probe listed nothing).
	// Guarded by devicesMu; only trusted for a few seconds
	// (see lastKnownDevice in devices.go).
	devicesMu     sync.Mutex
	lastDevices   []Device
	lastDevicesAt time.Time
}

// New returns an Engine with no tool paths resolved yet.
// Call DetectTools (or set AdbPath/FastbootPath directly) before use.
func New() *Engine { return &Engine{} }

// AdbBinary returns the adb binary to run: the configured AdbPath, or
// adb from PATH when unset. Empty string when adb cannot be found.
func (e *Engine) AdbBinary() string {
	if e.AdbPath != "" {
		return e.AdbPath
	}
	p, err := exec.LookPath("adb")
	if err != nil {
		return ""
	}
	return p
}

// FastbootBinary returns the fastboot binary to run: the configured
// FastbootPath, or fastboot from PATH when unset. Empty string when
// fastboot cannot be found.
func (e *Engine) FastbootBinary() string {
	if e.FastbootPath != "" {
		return e.FastbootPath
	}
	p, err := exec.LookPath("fastboot")
	if err != nil {
		return ""
	}
	return p
}

// toolBinary resolves "adb" or "fastboot" (or a literal binary path)
// to a runnable path, or "" when it cannot be found.
func (e *Engine) toolBinary(tool string) string {
	switch strings.ToLower(tool) {
	case "adb":
		return e.AdbBinary()
	case "fastboot":
		return e.FastbootBinary()
	default:
		if tool == "" {
			return ""
		}
		if filepath.IsAbs(tool) {
			return tool
		}
		p, err := exec.LookPath(tool)
		if err != nil {
			return ""
		}
		return p
	}
}

// binaryName returns the platform binary file name ("adb" or "adb.exe").
func binaryName(base string) string {
	if runtime.GOOS == "windows" {
		return base + ".exe"
	}
	return base
}

// isExecutable reports whether path exists and is an executable file.
func isExecutable(path string) bool {
	fi, err := os.Stat(path)
	if err != nil || fi.IsDir() {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return fi.Mode()&0o111 != 0
}

// platformToolsDirs returns the well-known platform-tools locations
// for the current OS, in search order (after PATH).
func platformToolsDirs() []string {
	home, _ := os.UserHomeDir()
	exeDir := ""
	if exe, err := os.Executable(); err == nil {
		exeDir = filepath.Dir(exe)
	}
	var dirs []string
	switch runtime.GOOS {
	case "windows":
		if v := os.Getenv("LOCALAPPDATA"); v != "" {
			dirs = append(dirs, filepath.Join(v, "Android", "Sdk", "platform-tools"))
		}
		if v := os.Getenv("ProgramFiles"); v != "" {
			dirs = append(dirs, filepath.Join(v, "Android", "platform-tools"))
		}
	case "darwin":
		// macOS: Android Studio's default SDK is under ~/Library.
		if home != "" {
			dirs = append(dirs, filepath.Join(home, "Library", "Android", "sdk", "platform-tools"))
			dirs = append(dirs, filepath.Join(home, "Android", "Sdk", "platform-tools"))
		}
	default: // linux (and other unix-likes)
		if home != "" {
			dirs = append(dirs, filepath.Join(home, "Android", "Sdk", "platform-tools"))
		}
		dirs = append(dirs,
			"/opt/android-sdk/platform-tools",
			"/usr/lib/android-sdk/platform-tools",
		)
	}
	// ./platform-tools next to the exe, last.
	if exeDir != "" {
		dirs = append(dirs, filepath.Join(exeDir, "platform-tools"))
	}
	return dirs
}

// findTool searches dirs (in order) for an executable binary, then
// falls back to PATH. Returns "" when not found.
func findTool(base string, dirs []string) string {
	name := binaryName(base)
	for _, d := range dirs {
		if d == "" {
			continue
		}
		if p := filepath.Join(d, name); isExecutable(p) {
			return p
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	return ""
}

// DetectToolsIn searches for adb and fastboot in order: the given
// override directory (typically from settings), PATH, then the
// well-known platform-tools locations. Found paths are stored on the
// Engine. It returns an error naming any tool that could not be found.
func (e *Engine) DetectToolsIn(dir string) (adb, fastboot string, err error) {
	if dir != "" {
		e.SettingsDir = dir
	}
	dirs := []string{}
	if e.SettingsDir != "" {
		dirs = append(dirs, e.SettingsDir)
	}
	dirs = append(dirs, platformToolsDirs()...)

	adb = e.AdbPath
	if adb == "" {
		adb = findTool("adb", dirs)
	}
	fastboot = e.FastbootPath
	if fastboot == "" {
		fastboot = findTool("fastboot", dirs)
	}
	if adb != "" {
		e.AdbPath = adb
	}
	if fastboot != "" {
		e.FastbootPath = fastboot
	}
	var missing []string
	if adb == "" {
		missing = append(missing, "adb")
	}
	if fastboot == "" {
		missing = append(missing, "fastboot")
	}
	if len(missing) > 0 {
		return adb, fastboot, fmt.Errorf(
			"%s not found: download platform-tools in Settings (Download platform-tools), or set the tools directory there (searched settings dir, PATH, %s)",
			strings.Join(missing, " and "), strings.Join(platformToolsDirs(), ", "))
	}
	return adb, fastboot, nil
}

// DetectTools searches for adb and fastboot using the Engine's
// SettingsDir override (if set), then PATH, then the well-known
// platform-tools locations. See DetectToolsIn.
func (e *Engine) DetectTools() (adb, fastboot string, err error) {
	return e.DetectToolsIn("")
}

// PlatformToolsURL returns Google's official platform-tools zip URL
// for the current OS.
func PlatformToolsURL() (string, error) {
	base := "https://dl.google.com/android/repository/platform-tools-latest-"
	switch runtime.GOOS {
	case "linux":
		return base + "linux.zip", nil
	case "windows":
		return base + "windows.zip", nil
	case "darwin":
		return base + "darwin.zip", nil
	default:
		return "", fmt.Errorf("platform-tools download is not supported on %s", runtime.GOOS)
	}
}

// progressReader reports download progress to onProgress as bytes flow.
type progressReader struct {
	r         io.Reader
	total     int64
	read      int64
	lastPct   int
	onProgess func(pct int)
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	if n > 0 && p.total > 0 && p.onProgess != nil {
		p.read += int64(n)
		pct := int(p.read * 100 / p.total)
		if pct != p.lastPct {
			p.lastPct = pct
			p.onProgess(pct)
		}
	}
	return n, err
}

// DownloadPlatformTools downloads Google's official platform-tools zip
// for the current OS, unzips it into dir, and validates that the result
// contains working adb and fastboot binaries before reporting success.
// On success the Engine's AdbPath/FastbootPath are updated.
// onProgress, when non-nil, receives 0-100 as the download proceeds.
func (e *Engine) DownloadPlatformTools(dir string, onProgress func(pct int)) error {
	if strings.TrimSpace(dir) == "" {
		return fmt.Errorf("platform-tools download: no destination directory given")
	}
	url, err := PlatformToolsURL()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("platform-tools download: cannot create %s: %w", dir, err)
	}
	if onProgress != nil {
		onProgress(0)
	}

	client := &http.Client{Timeout: 10 * time.Minute}
	resp, err := client.Get(url) //nolint:gosec // URL is a fixed Google constant per-OS.
	if err != nil {
		return fmt.Errorf("platform-tools download failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("platform-tools download failed: %s", resp.Status)
	}

	tmpZip := filepath.Join(dir, "platform-tools-download.zip")
	f, err := os.Create(tmpZip)
	if err != nil {
		return fmt.Errorf("platform-tools download: cannot write %s: %w", tmpZip, err)
	}
	body := io.Reader(resp.Body)
	if resp.ContentLength > 0 {
		body = &progressReader{r: resp.Body, total: resp.ContentLength, onProgess: onProgress}
	}
	if _, err := io.Copy(f, body); err != nil {
		f.Close()
		os.Remove(tmpZip)
		return fmt.Errorf("platform-tools download failed: %w", err)
	}
	if err := f.Close(); err != nil {
		os.Remove(tmpZip)
		return fmt.Errorf("platform-tools download failed: %w", err)
	}
	defer os.Remove(tmpZip)

	// Validate the zip before extracting: it must contain both binaries.
	zr, err := zip.OpenReader(tmpZip)
	if err != nil {
		return fmt.Errorf("platform-tools download: invalid zip: %w", err)
	}
	adbName, fbName := binaryName("adb"), binaryName("fastboot")
	hasAdb, hasFb := false, false
	for _, zf := range zr.File {
		switch filepath.Base(zf.Name) {
		case adbName:
			hasAdb = true
		case fbName:
			hasFb = true
		}
	}
	zr.Close()
	if !hasAdb || !hasFb {
		return fmt.Errorf("platform-tools download: zip does not contain adb and fastboot binaries")
	}

	if err := unzip(tmpZip, dir); err != nil {
		return fmt.Errorf("platform-tools download: unzip failed: %w", err)
	}

	// Google's zip extracts to platform-tools/adb; also accept dir/adb.
	adbPath, fbPath := "", ""
	for _, cand := range []string{
		filepath.Join(dir, "platform-tools", adbName),
		filepath.Join(dir, adbName),
	} {
		if isExecutable(cand) || fileExists(cand) {
			adbPath = cand
			break
		}
	}
	for _, cand := range []string{
		filepath.Join(dir, "platform-tools", fbName),
		filepath.Join(dir, fbName),
	} {
		if isExecutable(cand) || fileExists(cand) {
			fbPath = cand
			break
		}
	}
	if adbPath == "" || fbPath == "" {
		return fmt.Errorf("platform-tools download: adb/fastboot binaries missing after unzip")
	}
	if runtime.GOOS != "windows" {
		os.Chmod(adbPath, 0o755) //nolint:errcheck
		os.Chmod(fbPath, 0o755)  //nolint:errcheck
	}
	e.AdbPath, e.FastbootPath = adbPath, fbPath
	if onProgress != nil {
		onProgress(100)
	}
	return nil
}

// unzip extracts a zip archive into dest, rejecting entries that would
// escape dest (Zip Slip).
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

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// runOutput runs a binary with argv args and returns its combined
// stdout+stderr output. It never hangs: timeout bounds the run.
func runOutput(binary string, args []string, timeout time.Duration) (string, error) {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, args...) //nolint:gosec // argv slice only, no shell
	hideChildConsole(cmd)                            // Windows: no console window for the adb/fastboot child
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return string(out), fmt.Errorf("command timed out after %s: %s %s", timeout, binary, strings.Join(args, " "))
	}
	return string(out), err
}

// runOutputSplit is runOutput with stdout and stderr kept apart
// plus the process exit code (-1 when the process never ran to
// completion). Device detection uses it so detect.log can show
// exactly which stream a tool complained on; parsing still sees
// stdout+stderr joined, as before, because adb daemon chatter
// and fastboot getvar output arrive on stderr.
func runOutputSplit(binary string, args []string, timeout time.Duration) (stdout, stderr string, exit int, err error) {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, args...) //nolint:gosec // argv slice only, no shell
	hideChildConsole(cmd)                            // Windows: no console window for the adb/fastboot child
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err = cmd.Run()
	exit = -1
	if cmd.ProcessState != nil {
		exit = cmd.ProcessState.ExitCode()
	}
	if ctx.Err() != nil {
		return outBuf.String(), errBuf.String(), exit,
			fmt.Errorf("command timed out after %s: %s %s", timeout, binary, strings.Join(args, " "))
	}
	return outBuf.String(), errBuf.String(), exit, err
}
