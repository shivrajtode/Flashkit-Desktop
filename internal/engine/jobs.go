package engine

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// JobStatus is the lifecycle state of a Job.
type JobStatus int

const (
	// JobRunning means the job's process (or step chain) is still going.
	JobRunning JobStatus = iota
	// JobSuccess means the job finished with exit code 0.
	JobSuccess
	// JobFailed means the job finished with a non-zero exit, an error,
	// or a failed pre-flight check.
	JobFailed
	// JobCancelled means the job was cancelled by the user or timed out.
	JobCancelled
)

// String returns a human-readable status name.
func (s JobStatus) String() string {
	switch s {
	case JobRunning:
		return "Running"
	case JobSuccess:
		return "Success"
	case JobFailed:
		return "Failed"
	case JobCancelled:
		return "Cancelled"
	default:
		return "Unknown"
	}
}

var jobCounter uint64

// Job is one running (or finished) adb/fastboot operation. Its log is
// a thread-safe append-only list of lines; Progress is -1 when unknown
// and 0-100 once a "%" progress line has been seen. Done is closed
// exactly once, when the job reaches a terminal status.
type Job struct {
	ID       string
	Title    string
	Status   JobStatus
	ExitCode int
	Progress float64 // -1 = unknown, otherwise 0-100
	Done     chan struct{}
	cancel   context.CancelFunc

	mu    sync.Mutex
	lines []string
	ctx   context.Context
}

func newJob(title string, timeout time.Duration) *Job {
	if timeout <= 0 {
		timeout = DefaultJobTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	return &Job{
		ID:       fmt.Sprintf("job-%d", atomic.AddUint64(&jobCounter, 1)),
		Title:    title,
		Status:   JobRunning,
		ExitCode: -1,
		Progress: -1,
		Done:     make(chan struct{}),
		cancel:   cancel,
		ctx:      ctx,
	}
}

// Lines returns a copy of the job log lines so far.
func (j *Job) Lines() []string {
	j.mu.Lock()
	defer j.mu.Unlock()
	out := make([]string, len(j.lines))
	copy(out, j.lines)
	return out
}

// Append adds one line to the job log and updates Progress when the
// line carries a "%" value.
func (j *Job) Append(line string) {
	if pct, ok := ProgressFromLine(line); ok {
		j.mu.Lock()
		j.lines = append(j.lines, line)
		j.Progress = pct
		j.mu.Unlock()
		return
	}
	j.mu.Lock()
	j.lines = append(j.lines, line)
	j.mu.Unlock()
}

// appendNoProgress is Append without progress parsing (for lines the
// caller already knows carry no progress, e.g. "$ cmd" echoes).
func (j *Job) appendNoProgress(line string) {
	j.mu.Lock()
	j.lines = append(j.lines, line)
	j.mu.Unlock()
}

// Cancel asks the job to stop: the child process is killed via its
// context and the job finishes as Cancelled. Safe to call repeatedly
// or after the job already finished.
func (j *Job) Cancel() {
	if j.cancel != nil {
		j.cancel()
	}
}

// finish moves the job to a terminal status and closes Done. It is
// called exactly once, by the goroutine that owns the job.
func (j *Job) finish(status JobStatus, exitCode int) {
	j.mu.Lock()
	j.Status = status
	j.ExitCode = exitCode
	j.mu.Unlock()
	if j.cancel != nil {
		j.cancel()
	}
	close(j.Done)
}

// failedJob returns a Job that is already Failed, with the message in
// its log. Used for pre-flight refusals (missing tools, no device,
// bad paths) so callers always get a *Job, never nil or a panic.
func failedJob(title, format string, args ...any) *Job {
	j := newJob(title, time.Second)
	j.Append(fmt.Sprintf("Error: "+format, args...))
	j.finish(JobFailed, 1)
	return j
}

// ProgressFromLine parses a "%" progress value from one log line,
// e.g. " 47%", "sending 'system' (47%)" or a sideload-style
// "serving: 'rom.zip' (~47%)". It returns (pct, true) when a value
// was found, clamped to 0-100.
func ProgressFromLine(line string) (float64, bool) {
	return parseProgress(line)
}

// splitLinesCR is a bufio.SplitFunc that splits on '\n' or '\r'.
// adb progress (notably `adb sideload`) is printed with carriage
// returns and no newlines until the process exits, so the default
// line splitter would deliver the whole transfer as one giant line
// at the end — no live progress, and the first "%" value in it wins
// instead of the last. Splitting on '\r' too makes each progress
// update its own log line as it arrives.
func splitLinesCR(data []byte, atEOF bool) (advance int, token []byte, err error) {
	if atEOF && len(data) == 0 {
		return 0, nil, nil
	}
	for i, b := range data {
		if b == '\n' || b == '\r' {
			if i == 0 {
				// Empty token (e.g. "\r\n"): skip the separator.
				return 1, nil, nil
			}
			return i + 1, data[:i], nil
		}
	}
	if atEOF {
		return len(data), data, nil
	}
	return 0, nil, nil
}

// runCmd runs one child process, streaming stdout and stderr
// line-by-line into the job log. It returns the process exit code.
// A non-zero exit (or a context cancel/timeout) is returned as an
// error; the caller decides whether that aborts the job.
func (j *Job) runCmd(ctx context.Context, binary string, args ...string) (int, error) {
	return j.runCmdMode(ctx, binary, false, args...)
}

// runCmdStopAt100 runs one child process like runCmd, but once a
// 100% progress line is seen it stops waiting for the process to
// exit on its own: after a short grace period (2s, so the process
// can print its final lines such as "Total xfer") the process is
// killed and the command counts as a success.
//
// This is what `adb sideload` needs. The transfer hitting 100% is
// the completion; the recovery can hold the adb connection open
// while it installs, so the host `adb sideload` process may stay
// alive long after the transfer is done. Waiting for it to exit
// leaves the job "Running" after the sideload has completed — the
// user sees the job keep running for no reason. Stopping at 100%
// makes the job finish the moment the transfer does, exactly like
// the transfer completing on the command line.
func (j *Job) runCmdStopAt100(ctx context.Context, binary string, args ...string) (int, error) {
	return j.runCmdMode(ctx, binary, true, args...)
}

func (j *Job) runCmdMode(ctx context.Context, binary string, stopAt100 bool, args ...string) (int, error) {
	j.appendNoProgress("$ " + binary + " " + strings.Join(args, " "))
	// The process runs under its own derived context so the
	// stop-at-100 kill does not cancel the job context itself.
	procCtx, procCancel := context.WithCancel(ctx)
	defer procCancel()
	cmd := exec.CommandContext(procCtx, binary, args...) //nolint:gosec // argv slice only, no shell
	hideChildConsole(cmd)                                // Windows: no console window for the adb/fastboot child
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return -1, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return -1, err
	}
	if err := cmd.Start(); err != nil {
		j.Append(fmt.Sprintf("Error: failed to start %s: %v", binary, err))
		return -1, err
	}
	var completed100 atomic.Bool
	var graceOnce sync.Once
	var wg sync.WaitGroup
	scan := func(r interface{ Read([]byte) (int, error) }) {
		defer wg.Done()
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		sc.Split(splitLinesCR)
		for sc.Scan() {
			line := sc.Text()
			j.Append(line)
			if stopAt100 {
				if pct, ok := ProgressFromLine(line); ok && pct >= 100 {
					completed100.Store(true)
					graceOnce.Do(func() {
						go func() {
							select {
							case <-time.After(2 * time.Second):
								procCancel()
							case <-procCtx.Done():
							}
						}()
					})
				}
			}
		}
	}
	wg.Add(2)
	go scan(stdout)
	go scan(stderr)
	waitErr := cmd.Wait()
	wg.Wait()
	if ctx.Err() != nil {
		// The job itself was cancelled or timed out — that wins
		// over a 100% completion.
		return -1, ctx.Err()
	}
	if stopAt100 && completed100.Load() {
		// Transfer complete: the process was killed (or exited on
		// its own) after 100%. Either way the step succeeded.
		return 0, nil
	}
	if waitErr != nil {
		if ee, ok := waitErr.(*exec.ExitError); ok {
			return ee.ExitCode(), fmt.Errorf("%s exited with code %d", binary, ee.ExitCode())
		}
		return -1, waitErr
	}
	return 0, nil
}

// runSteps starts a Job that runs fn (a chain of runCmd steps sharing
// one log) in a goroutine. The job's context bounds the whole chain
// by timeout. fn returns nil on success; any error fails the job.
func (e *Engine) runSteps(title string, timeout time.Duration, fn func(j *Job, ctx context.Context) error) *Job {
	j := newJob(title, timeout)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				j.Append(fmt.Sprintf("Error: internal panic: %v", r))
				j.finish(JobFailed, 1)
			}
		}()
		err := fn(j, j.ctx)
		switch {
		case j.ctx.Err() == context.Canceled:
			j.finish(JobCancelled, -1)
		case j.ctx.Err() == context.DeadlineExceeded:
			j.Append(fmt.Sprintf("Error: timed out after %s", timeout))
			j.finish(JobCancelled, -1)
		case err != nil:
			j.finish(JobFailed, 1)
		default:
			j.finish(JobSuccess, 0)
		}
	}()
	return j
}

// Run starts an adb or fastboot child process and streams its output
// line-by-line into the returned Job's log. tool is "adb" or
// "fastboot" (or a literal binary path); serial, when non-empty, is
// passed as "-s <serial>" — except a fastboot '?'-serial, which is
// never passed to -s (fastboot would wait for it forever; see
// fastboot_serial.go). args is an argv slice — never a shell
// string. The process is killed on Cancel or when timeout elapses
// (timeout <= 0 means DefaultJobTimeout). A missing tool binary
// produces a failed Job with a clear message, never a panic.
//
// Path validation: Run itself cannot tell which argv entries are local
// file paths (remote paths such as /sdcard/x must not be checked
// against the local filesystem), so callers validate their own local
// paths with ValidateLocalPath before calling Run — every flow builder
// in flows.go and files.go does this.
func (e *Engine) Run(tool, serial string, args []string, title string, timeout time.Duration) *Job {
	binary := e.toolBinary(tool)
	if binary == "" {
		return failedJob(title, "%s", missingToolError(tool))
	}
	var fullArgs []string
	if strings.EqualFold(tool, "fastboot") ||
		(!strings.EqualFold(tool, "adb") && binary == e.FastbootBinary()) {
		// Central fastboot serial handling: a '?'-serial omits
		// -s for a lone phone and blocks when another fastboot
		// phone is attached, so no caller can hang fastboot on
		// "< waiting for ???????????? >" or aim at the wrong
		// phone. adb keeps plain "-s <serial>" (real serials).
		var err error
		fullArgs, err = e.fastbootCommandArgs(serial, args...)
		if err != nil {
			return failedJob(title, "%v", err)
		}
	} else {
		fullArgs = make([]string, 0, len(args)+2)
		if serial != "" {
			fullArgs = append(fullArgs, "-s", serial)
		}
		fullArgs = append(fullArgs, args...)
	}
	return e.runSteps(title, timeout, func(j *Job, ctx context.Context) error {
		code, err := j.runCmd(ctx, binary, fullArgs...)
		if err != nil {
			j.mu.Lock()
			j.ExitCode = code
			j.mu.Unlock()
			return err
		}
		return nil
	})
}

// ValidateLocalPath checks that a user-supplied local path is
// non-empty and exists (as a file, not a directory). It is the path
// check every flow builder runs before starting a job.
func ValidateLocalPath(path string) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("no file selected")
	}
	fi, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("file not found: %s", path)
	}
	if fi.IsDir() {
		return fmt.Errorf("not a file: %s", path)
	}
	return nil
}

var progressRe = regexp.MustCompile(`(\d{1,3}(?:\.\d+)?)\s*%`)

// parseProgress extracts a "%" progress value from one log line.
func parseProgress(line string) (float64, bool) {
	m := progressRe.FindStringSubmatch(line)
	if m == nil {
		return 0, false
	}
	v, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0, false
	}
	if v < 0 {
		v = 0
	}
	if v > 100 {
		v = 100
	}
	return v, true
}
