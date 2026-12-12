package engine

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Detection diagnostics: when the device list comes up empty the
// panel alone cannot say why — a missing fastboot binary, a
// wedged adb server and a phone Windows will not open all look
// like "No device attached" (real PC, 2026-12-11: driver bound
// successfully, phone in fastboot, list still empty, nothing to
// go on). Devices() therefore keeps the raw probe it just ran
// (tool paths, stdout, stderr, exit codes) and the UI appends
// it to detect.log on a manual Refresh and once per transition
// into the empty state — never on every 3s poll, so the log
// stays readable and the poll stays cheap. Logging never fails
// detection.

// detectProbe is one Devices() listing, kept for diagnostics.
type detectProbe struct {
	at           time.Time
	adbPath      string // "" = not found
	fastbootPath string // "" = not found
	adbStdout    string
	adbStderr    string
	adbExit      int // -1 = not run / did not start / timed out
	adbErr       string
	fbStdout     string
	fbStderr     string
	fbExit       int
	fbErr        string
	deviceCount  int
}

// storeDetectProbe records the probe Devices() just ran.
func (e *Engine) storeDetectProbe(p detectProbe) {
	e.detectMu.Lock()
	defer e.detectMu.Unlock()
	cp := p
	e.lastDetect = &cp
}

// DetectLogPath returns where detection diagnostics are appended:
// %LOCALAPPDATA%\FlashKit\detect.log on Windows (beside the
// driverfix folder), the user config dir elsewhere
// (~/.config/flashkit/detect.log on Linux). "" when no home
// directory can be determined.
func DetectLogPath() string {
	local := os.Getenv("LOCALAPPDATA")
	config, _ := os.UserConfigDir()
	return detectLogPathFor(runtime.GOOS, local, config)
}

func detectLogPathFor(goos, localAppData, configDir string) string {
	if goos == "windows" {
		if localAppData != "" {
			return filepath.Join(localAppData, "FlashKit", "detect.log")
		}
		if configDir != "" {
			return filepath.Join(configDir, "FlashKit", "detect.log")
		}
		return ""
	}
	if configDir == "" {
		return ""
	}
	name := "flashkit"
	if goos == "darwin" {
		name = "FlashKit"
	}
	return filepath.Join(configDir, name, "detect.log")
}

// maxDetectLogBytes caps detect.log like the driver-repair log:
// past half a megabyte it starts fresh instead of growing
// without bound on a PC where the phone never appears.
const maxDetectLogBytes = 512 * 1024

// LogDetection appends the last Devices() probe to detect.log.
// reason says why this entry was written ("manual refresh",
// "device list empty"); issues and modes are the PnP scan
// result from the same poll (with full node details, not just
// a count) and scanErr is a failed PnP scan, so one entry
// shows tools, tool output and driver state together. Best
// effort: any failure is silent.
func (e *Engine) LogDetection(reason string, issues, modes []DriverIssue, scanErr error) {
	if e == nil {
		return
	}
	path := DetectLogPath()
	if path == "" {
		return
	}
	e.detectMu.Lock()
	var probe *detectProbe
	if e.lastDetect != nil {
		cp := *e.lastDetect
		probe = &cp
	}
	e.detectMu.Unlock()
	if probe == nil {
		probe = &detectProbe{at: time.Now(), adbExit: -1, fbExit: -1}
	}
	if st, err := os.Stat(path); err == nil && st.Size() > maxDetectLogBytes {
		_ = os.Remove(path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	_, _ = f.WriteString(formatDetectLog(time.Now(), reason, issues, modes, scanErr, *probe))
	_ = f.Close()
}

// formatDetectLog renders one detect.log entry. Tool output is
// indented verbatim (capped) so a support log shows exactly
// what adb/fastboot said, including daemon chatter on stderr.
func formatDetectLog(now time.Time, reason string, issues, modes []DriverIssue, scanErr error, p detectProbe) string {
	var b strings.Builder
	b.WriteString("=== detection " + now.Format("2006-01-02 15:04:05") +
		" (" + reason + "), probe at " + p.at.Format("15:04:05") + "\n")
	b.WriteString("devices listed: " + strconv.Itoa(p.deviceCount) +
		", driver issues (PnP scan): " + strconv.Itoa(len(issues)) + "\n")
	if scanErr != nil {
		b.WriteString("driver scan error: " + scanErr.Error() + "\n")
	}
	for _, issue := range issues {
		b.WriteString("driver issue: kind=" + issue.Kind +
			" code=" + strconv.Itoa(issue.ProblemCode) +
			" service=" + strconv.Quote(issue.Service) +
			" hwid=" + issue.HardwareID +
			" class=" + issue.InterfaceClass +
			" id=" + issue.InstanceID + "\n")
	}
	for _, mode := range modes {
		b.WriteString("detected mode: kind=" + mode.Kind +
			" code=" + strconv.Itoa(mode.ProblemCode) +
			" service=" + strconv.Quote(mode.Service) +
			" hwid=" + mode.HardwareID +
			" id=" + mode.InstanceID + "\n")
	}
	writeToolProbe(&b, "adb", p.adbPath, "devices -l", p.adbStdout, p.adbStderr, p.adbExit, p.adbErr)
	writeToolProbe(&b, "fastboot", p.fastbootPath, "devices", p.fbStdout, p.fbStderr, p.fbExit, p.fbErr)
	return b.String()
}

func writeToolProbe(b *strings.Builder, tool, path, args, stdout, stderr string, exit int, errText string) {
	if path == "" {
		b.WriteString(tool + ": not found\n")
		return
	}
	b.WriteString(tool + ": " + path + " " + args +
		" (exit " + strconv.Itoa(exit) + ")\n")
	if errText != "" {
		b.WriteString("  error: " + errText + "\n")
	}
	b.WriteString("  stdout:\n" + indentCapped(stdout))
	b.WriteString("  stderr:\n" + indentCapped(stderr))
}

// indentCapped indents tool output by four spaces, capping each
// stream so one wedged tool cannot flood the log.
func indentCapped(s string) string {
	const capBytes = 4096
	if len(s) > capBytes {
		s = s[:capBytes] + "\n[truncated]"
	}
	s = strings.TrimRight(s, "\n")
	if s == "" {
		return "    (empty)\n"
	}
	return "    " + strings.ReplaceAll(s, "\n", "\n    ") + "\n"
}
