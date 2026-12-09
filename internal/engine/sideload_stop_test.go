package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestSideloadStopsWhenDone is a regression test for Shiva's report
// that "after sideload completes, something keeps running".
//
// It runs a full sideload (booted -> reboot to sideload -> wait ->
// send zip) against a fake adb that logs every invocation with a
// timestamp, waits for the job to reach Done, then watches for 5s.
// No adb/fastboot invocation may happen after the job is done: the
// job must be terminal, exactly like running `adb sideload` on the
// command line. The fake adb also prints sideload progress with
// carriage returns (as real adb does: "serving: 'rom.zip' (~47%)\r"),
// so this test also proves the progress reaches the log live and the
// job ends at 100%.
func TestSideloadStopsWhenDone(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "invocations.log")
	statePath := filepath.Join(dir, "state")
	zip := filepath.Join(dir, "rom.zip")
	if err := os.WriteFile(zip, []byte("fake rom"), 0o644); err != nil {
		t.Fatal(err)
	}
	adb := `#!/bin/sh
echo "$(date +%s.%N) adb $*" >> "$FK_LOG"
if [ "$1" = "devices" ]; then
  # The devices list and get-state both read the same server-side
  # transport state on real adb, so the fake keeps them in sync:
  # after "reboot sideload" both report sideload. (GetState trusts
  # "adb devices" first — a fake that left it at "device" would
  # make the wait below hang, which cannot happen on real adb.)
  if [ -f "$FK_STATE" ]; then st=$(cat "$FK_STATE"); else st=device; fi
  printf "List of devices attached\nABC123\t%s product:tulip model:Redmi_Note_6_Pro device:tulip\n\n" "$st"
  exit 0
fi
if [ "$1" = "-s" ] && [ "$3" = "get-state" ]; then
  if [ -f "$FK_STATE" ]; then cat "$FK_STATE"; else echo device; fi
  exit 0
fi
if [ "$1" = "-s" ] && [ "$3" = "reboot" ]; then
  echo sideload > "$FK_STATE"
  exit 0
fi
if [ "$1" = "-s" ] && [ "$3" = "sideload" ]; then
  printf "serving: 'rom.zip' (~47%%)\rserving: 'rom.zip' (~100%%)\r"
  # Simulate the real recovery holding the adb connection open
  # while it installs: the host process does NOT exit for 30s
  # after the transfer is complete. The job must still finish
  # promptly at 100% instead of waiting for the process.
  sleep 30
  printf "Total xfer: 1.00x\n"
  exit 0
fi
echo "fake-adb: $*"
exit 0
`
	adbPath := filepath.Join(dir, "adb")
	if err := os.WriteFile(adbPath, []byte(adb), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FK_LOG", logPath)
	t.Setenv("FK_STATE", statePath)
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))

	e := New()
	started := time.Now()
	j := e.Sideload("ABC123", zip)
	doneAt := time.Now()
	select {
	case <-j.Done:
		doneAt = time.Now()
	case <-time.After(30 * time.Second):
		t.Fatal("sideload job did not finish in 30s")
	}
	// The fake adb holds the sideload process open for 30s after
	// 100%; the job must finish ~2s after 100%, not after 30s.
	if doneAt.Sub(started) > 15*time.Second {
		t.Errorf("sideload took %v to finish, want < 15s (must stop at 100%%)", doneAt.Sub(started))
	}
	if j.Status != JobSuccess {
		t.Fatalf("sideload status %v, log:\n%s", j.Status, strings.Join(j.Lines(), "\n"))
	}
	if j.Progress != 100 {
		t.Errorf("sideload progress = %v, want 100 (progress lines must reach the log)", j.Progress)
	}

	// Watch for 5s after Done: nothing may invoke adb/fastboot.
	time.Sleep(5 * time.Second)
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	doneUnix := float64(doneAt.UnixNano()) / 1e9
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var ts float64
		if _, err := fmt.Sscanf(line, "%f", &ts); err != nil {
			continue
		}
		if ts > doneUnix+0.5 {
			t.Errorf("adb/fastboot invoked after sideload finished: %q", line)
		}
	}
}
