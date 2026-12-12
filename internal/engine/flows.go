package engine

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// FlashPartitions is the 12 partitions offered by the Flash flow
// (PLAN §8 / FlowLogic.kt FlashFlow.PARTITIONS).
var FlashPartitions = [12]string{
	"boot", "recovery", "vbmeta", "vbmeta_system", "dtbo", "vendor_boot",
	"init_boot", "system", "vendor", "product", "super", "userdata",
}

// RiskyPartitions are partitions whose flash needs a typed
// confirmation in the UI (the engine only exposes the list; the UI
// enforces the confirmation). Copied exactly from the APK's
// FlowLogic.RISKY_PARTITIONS (20 entries).
var RiskyPartitions = [20]string{
	"bootloader", "aboot", "abl", "xbl", "xbl_config", "sbl1", "tz",
	"hyp", "rpm", "pmic", "devcfg", "keymaster", "cmnlib", "cmnlib64",
	"storsec", "aop", "qupfw", "multiimgoem", "uefisecapp", "splash",
}

// IsRiskyPartition reports whether a partition is in RiskyPartitions.
func IsRiskyPartition(partition string) bool {
	p := strings.TrimSpace(strings.ToLower(partition))
	for _, r := range RiskyPartitions {
		if r == p {
			return true
		}
	}
	return false
}

// OffersDisableVerity reports whether a partition's flash offers the
// disable-verity + verification toggle (vbmeta / vbmeta_system).
func OffersDisableVerity(partition string) bool {
	p := strings.TrimSpace(strings.ToLower(partition))
	return p == "vbmeta" || p == "vbmeta_system"
}

// ---- shared pre-flight helpers ----

// requireAdb returns an error when adb is missing.
func (e *Engine) requireAdb() error {
	if e.AdbBinary() == "" {
		return missingToolError("adb")
	}
	return nil
}

// requireFastboot returns an error when fastboot is missing.
func (e *Engine) requireFastboot() error {
	if e.FastbootBinary() == "" {
		return missingToolError("fastboot")
	}
	return nil
}

// requireSerial returns an error when no serial was given.
func requireSerial(serial string) error {
	if strings.TrimSpace(serial) == "" {
		return fmt.Errorf("no device selected")
	}
	return nil
}

// failIf is a small helper: when err != nil it returns a failed Job
// titled title, otherwise nil.
func failIf(title string, err error) *Job {
	if err != nil {
		return failedJob(title, "%v", err)
	}
	return nil
}

// step runs one adb/fastboot command inside a chained job, with its
// own per-step timeout derived from the job context. It returns an
// error (already logged) when the command fails.
func (j *Job) step(ctx context.Context, binary string, timeout time.Duration, args ...string) error {
	stepCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	_, err := j.runCmd(stepCtx, binary, args...)
	if err != nil {
		if stepCtx.Err() == context.DeadlineExceeded {
			j.Append(fmt.Sprintf("Error: %s timed out after %s", strings.Join(args, " "), timeout))
		}
		return err
	}
	return nil
}

// stepStopAt100 is step for `adb sideload`: the transfer is done
// the moment it reaches 100%, so the step stops there instead of
// waiting for the adb process to exit on its own (the recovery can
// hold the connection open while it installs). See
// Job.runCmdStopAt100.
func (j *Job) stepStopAt100(ctx context.Context, binary string, timeout time.Duration, args ...string) error {
	stepCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	_, err := j.runCmdStopAt100(stepCtx, binary, args...)
	if err != nil {
		if stepCtx.Err() == context.DeadlineExceeded {
			j.Append(fmt.Sprintf("Error: %s timed out after %s", strings.Join(args, " "), timeout))
		}
		return err
	}
	return nil
}

// ---- Sideload ----

// Sideload flashes a ROM zip through recovery sideload. When the
// target is booted (state "device") it first reboots to sideload, waits
// up to 120s for the sideload state, then sends the zip (3600s). When
// already in sideload it just sends the zip. Any other state fails
// fast with a clear message. The zip must exist and end in .zip.
//
// Completion is terminal: the transfer reaching 100% IS the finish —
// the step stops there (Job.runCmdStopAt100) instead of waiting for
// the adb process to exit, because the recovery can hold the
// connection open while it installs. After Done, the job runs
// nothing further: no poll, no follow-up command, no device refresh
// (see TestSideloadStopsWhenDone).
func (e *Engine) Sideload(serial, zipPath string) *Job {
	const title = "Sideload ROM"
	if j := failIf(title, requireSerial(serial)); j != nil {
		return j
	}
	if err := ValidateLocalPath(zipPath); err != nil {
		return failedJob(title, "%v", err)
	}
	if !strings.HasSuffix(strings.ToLower(zipPath), ".zip") {
		return failedJob(title, "not a zip file: %s", zipPath)
	}
	if j := failIf(title, e.requireAdb()); j != nil {
		return j
	}
	state := e.GetState(serial)
	switch state {
	case "sideload":
		// Already there: just send it.
	case "device":
		// Reboot & send (below).
	case "recovery":
		return failedJob(title, "device is in recovery, not sideload: run 'adb reboot sideload' on the target first, then try again")
	case "bootloader", "fastbootd":
		return failedJob(title, "device is in fastboot mode, not sideload: reboot to recovery, start ADB sideload there, then try again")
	case "offline", "unauthorized", "no-permissions":
		return failedJob(title, "device %s is %s: %s", serial, state, connectionHint(state))
	default:
		return failedJob(title, "no device found (serial %s, state %s): connect the target with USB debugging on or in sideload mode, then try again", serial, state)
	}

	return e.runSteps(title, 3750*time.Second, func(j *Job, ctx context.Context) error {
		adb := e.AdbBinary()
		if state == "device" {
			j.Append("Device is booted — rebooting to sideload…")
			if err := j.step(ctx, adb, 60*time.Second, "-s", serial, "reboot", "sideload"); err != nil {
				return err
			}
			j.Append("Waiting for sideload mode (up to 120s)…")
			if ok, state := e.waitForSideloadState(ctx, serial, 120*time.Second); !ok {
				if ctx.Err() != nil {
					return ctx.Err() // cancelled: runSteps marks it Cancelled
				}
				if state == "offline" || state == "unauthorized" {
					hint := connectionHintFor(state, "sideload")
					j.Append(fmt.Sprintf("Error: device is %s in sideload mode and not answering: %s", state, hint))
					return fmt.Errorf("device is %s in sideload mode: %s", state, hint)
				}
				j.Append(fmt.Sprintf("Error: device did not enter sideload mode (state is %q)", e.GetState(serial)))
				return fmt.Errorf("device did not enter sideload mode")
			}
		}
		j.Append(fmt.Sprintf("Sending %s (this can take a while; the recovery shows install progress)…", zipPath))
		// Stop at 100%: once the transfer is complete the job is
		// done — nothing after this point may run adb/fastboot
		// again for this sideload (no post-completion poll, no
		// follow-up command). The recovery installs the zip on
		// its own; reboot to system from the recovery when ready.
		if err := j.stepStopAt100(ctx, adb, 3600*time.Second, "-s", serial, "sideload", zipPath); err != nil {
			return err
		}
		j.Append("Sideload finished. Reboot to system from the recovery, or use Reboot → System.")
		return nil
	})
}

// ---- Flash ----

// Flash flashes one partition image with fastboot (1800s). The target
// must be in fastboot mode. When disableVerity is set and the
// partition is vbmeta/vbmeta_system, --disable-verity and
// --disable-verification are passed to fastboot.
func (e *Engine) Flash(serial, partition, imagePath string, disableVerity bool) *Job {
	title := "Flash " + partition
	if j := failIf(title, requireSerial(serial)); j != nil {
		return j
	}
	if strings.TrimSpace(partition) == "" {
		return failedJob(title, "no partition given")
	}
	if err := ValidateLocalPath(imagePath); err != nil {
		return failedJob(title, "%v", err)
	}
	if j := failIf(title, e.requireFastboot()); j != nil {
		return j
	}
	if !e.isFastbootDevice(serial) {
		return failedJob(title, "device %s is not in fastboot mode (state %q): reboot to the bootloader first — if the phone IS in fastboot mode but still not listed, this PC is missing the fastboot driver (install the Android Bootloader Interface driver, then try again)", serial, e.GetState(serial))
	}
	args := []string{"flash", partition, imagePath}
	if disableVerity && OffersDisableVerity(partition) {
		args = []string{"--disable-verity", "--disable-verification", "flash", partition, imagePath}
	}
	return e.Run("fastboot", serial, args, title, 1800*time.Second)
}

// ---- Erase ----

// Erase erases one partition with fastboot (120s). The target must be
// in fastboot mode. (The UI triple-gates this; the engine just runs it.)
func (e *Engine) Erase(serial, partition string) *Job {
	title := "Erase " + partition
	if j := failIf(title, requireSerial(serial)); j != nil {
		return j
	}
	if strings.TrimSpace(partition) == "" {
		return failedJob(title, "no partition given")
	}
	if j := failIf(title, e.requireFastboot()); j != nil {
		return j
	}
	if !e.isFastbootDevice(serial) {
		return failedJob(title, "device %s is not in fastboot mode (state %q): reboot to the bootloader first — if the phone IS in fastboot mode but still not listed, this PC is missing the fastboot driver (install the Android Bootloader Interface driver, then try again)", serial, e.GetState(serial))
	}
	return e.Run("fastboot", serial, []string{"erase", partition}, title, 120*time.Second)
}

// ---- Install APK ----

// InstallAPK installs an APK with `adb install` (600s). The -r
// (reinstall), -d (downgrade) and -g (grant permissions) flags follow
// the toggles, in that order. The target must be booted (adb "device").
func (e *Engine) InstallAPK(serial, apkPath string, reinstall, downgrade, grant bool) *Job {
	const title = "Install APK"
	if j := failIf(title, requireSerial(serial)); j != nil {
		return j
	}
	if err := ValidateLocalPath(apkPath); err != nil {
		return failedJob(title, "%v", err)
	}
	if !strings.HasSuffix(strings.ToLower(apkPath), ".apk") {
		return failedJob(title, "not an APK file: %s", apkPath)
	}
	if j := failIf(title, e.requireAdb()); j != nil {
		return j
	}
	if state := e.GetState(serial); state != "device" {
		if hint := connectionHint(state); hint != "" {
			return failedJob(title, "device %s is %s: %s", serial, state, hint)
		}
		return failedJob(title, "device %s is not booted (state %q): APK install needs a booted device", serial, state)
	}
	args := []string{"install"}
	if reinstall {
		args = append(args, "-r")
	}
	if downgrade {
		args = append(args, "-d")
	}
	if grant {
		args = append(args, "-g")
	}
	args = append(args, apkPath)
	return e.Run("adb", serial, args, title, 600*time.Second)
}

// ---- Reboot ----

// Reboot reboots the target. target is one of system, bootloader,
// recovery, sideload, fastbootd. The tool is picked by current device
// state: fastboot-mode targets use `fastboot reboot…`, adb targets use
// `adb reboot <target>` (fastbootd = `adb reboot fastboot`).
func (e *Engine) Reboot(serial, target string) *Job {
	title := "Reboot to " + target
	if j := failIf(title, requireSerial(serial)); j != nil {
		return j
	}
	target = strings.ToLower(strings.TrimSpace(target))
	switch target {
	case "system", "bootloader", "recovery", "sideload", "fastbootd":
	default:
		return failedJob(title, "unknown reboot target %q (want system, bootloader, recovery, sideload or fastbootd)", target)
	}

	if e.isFastbootDevice(serial) {
		if j := failIf(title, e.requireFastboot()); j != nil {
			return j
		}
		var args []string
		switch target {
		case "system":
			args = []string{"reboot"}
		case "bootloader":
			args = []string{"reboot-bootloader"}
		case "recovery":
			args = []string{"reboot-recovery"}
		case "fastbootd":
			args = []string{"reboot", "fastboot"}
		case "sideload":
			return failedJob(title, "cannot reboot to sideload from fastboot mode: boot to system or recovery first")
		}
		return e.Run("fastboot", serial, args, title, 60*time.Second)
	}

	if j := failIf(title, e.requireAdb()); j != nil {
		return j
	}
	if state := e.GetState(serial); state == "unknown" || state == "offline" || state == "unauthorized" || state == "no-permissions" {
		if hint := connectionHint(state); hint != "" {
			return failedJob(title, "device %s is %s: %s", serial, state, hint)
		}
		// Transport-neutral: the phone may be in fastboot
		// (adb cannot see it there) or simply unplugged —
		// blaming adb sent a fastboot user hunting the
		// wrong fix (2026-12-12).
		return failedJob(title, "device %s not found (state %s): connect the target in fastboot mode or with USB debugging on, then try again", serial, state)
	}
	var args []string
	switch target {
	case "system":
		args = []string{"reboot"}
	case "bootloader":
		args = []string{"reboot", "bootloader"}
	case "recovery":
		args = []string{"reboot", "recovery"}
	case "sideload":
		args = []string{"reboot", "sideload"}
	case "fastbootd":
		args = []string{"reboot", "fastboot"}
	}
	return e.Run("adb", serial, args, title, 60*time.Second)
}

// ---- GSI ----

// GSIFlash flashes a GSI in three chained stages sharing ONE job log
// (3600s total): (1) flash vbmeta (600s), (2) reboot to fastbootd and
// wait for it (up to 120s), (3) clean: erase system + erase product
// (failures ignored) then flash system, plus a best-effort
// resize-logical-partition; dirty: flash system — or super when
// imageKind is "super". The target must start in fastboot mode.
func (e *Engine) GSIFlash(serial, vbmetaPath, imagePath string, clean bool, imageKind string) *Job {
	const title = "GSI flash"
	if j := failIf(title, requireSerial(serial)); j != nil {
		return j
	}
	if err := ValidateLocalPath(vbmetaPath); err != nil {
		return failedJob(title, "vbmeta image: %v", err)
	}
	if err := ValidateLocalPath(imagePath); err != nil {
		return failedJob(title, "system/super image: %v", err)
	}
	imageKind = strings.ToLower(strings.TrimSpace(imageKind))
	if imageKind == "" {
		imageKind = "system"
	}
	if imageKind != "system" && imageKind != "super" {
		return failedJob(title, "unknown image kind %q (want system or super)", imageKind)
	}
	if j := failIf(title, e.requireFastboot()); j != nil {
		return j
	}
	if !e.isFastbootDevice(serial) {
		return failedJob(title, "device %s is not in fastboot mode (state %q): reboot to the bootloader first — if the phone IS in fastboot mode but still not listed, this PC is missing the fastboot driver (install the Android Bootloader Interface driver, then try again)", serial, e.GetState(serial))
	}
	// A '?'-serial phone can only be aimed at when it is the
	// lone fastboot device; refuse up front instead of failing
	// (or worse, flashing another phone) mid-chain.
	if _, err := e.fastbootCommandArgs(serial, "flash"); err != nil {
		return failedJob(title, "%v", err)
	}

	partition := imageKind // "system" or "super"
	return e.runSteps(title, 3600*time.Second, func(j *Job, ctx context.Context) error {
		fb := e.FastbootBinary()
		// Every fastboot step re-resolves its serial args, so a
		// '?'-serial never reaches -s and a second phone plugged
		// in mid-chain blocks the next step instead of receiving it.
		fbStep := func(timeout time.Duration, args ...string) error {
			full, err := e.fastbootCommandArgs(serial, args...)
			if err != nil {
				j.Append("Error: " + err.Error())
				return err
			}
			return j.step(ctx, fb, timeout, full...)
		}
		fbRun := func(args ...string) error {
			full, err := e.fastbootCommandArgs(serial, args...)
			if err != nil {
				return err
			}
			_, err = j.runCmd(ctx, fb, full...)
			return err
		}

		j.Append("Stage 1/3: Flash vbmeta")
		if err := fbStep(600*time.Second, "flash", "vbmeta", vbmetaPath); err != nil {
			return err
		}

		j.Append("Stage 2/3: Reboot to fastbootd")
		if err := fbStep(600*time.Second, "reboot", "fastboot"); err != nil {
			return err
		}
		j.Append("Waiting for fastbootd (up to 120s)…")
		if !e.waitForFastbootd(ctx, serial, 120*time.Second) {
			if ctx.Err() != nil {
				return ctx.Err() // cancelled: runSteps marks it Cancelled
			}
			j.Append("Error: device did not enter fastbootd")
			return fmt.Errorf("device did not enter fastbootd")
		}

		if clean {
			j.Append("Stage 3/3: Clean flash — erase system + product, flash system")
			// Erase failures are ignored: the partitions may not exist.
			_ = fbRun("erase", "system")
			_ = fbRun("erase", "product")
			if err := fbStep(1800*time.Second, "flash", "system", imagePath); err != nil {
				return err
			}
			// Best-effort: grow the logical partition to fill the super partition.
			_ = fbRun("resize-logical-partition", "system", "0")
			j.Append("GSI clean flash finished. Reboot to recovery from the fastbootd menu, or use Reboot → System.")
		} else {
			j.Append(fmt.Sprintf("Stage 3/3: Dirty flash — flash %s", partition))
			if err := fbStep(1800*time.Second, "flash", partition, imagePath); err != nil {
				return err
			}
			j.Append("GSI dirty flash finished. Reboot to system when ready.")
		}
		return nil
	})
}

// ---- Recovery black-screen fix ----

// RecoveryFixSteps is the mount-vendor / restore-display script run
// by RecoveryFix (PLAN §8; RecoveryFixScreen.kt in the APK). Each
// entry is one shell command run on the target via `adb shell`.
var RecoveryFixSteps = []string{
	"mount -t ext4 /dev/block/mapper/vendor /vendor",
	"ls /vendor/lib64/hw/ 2>/dev/null | head -5",
	"mount -t ext4 /dev/block/bootdevice/by-name/vendor /vendor 2>/dev/null; ls /vendor 2>/dev/null | head -5",
	"setprop debug.sf.enable_hwc_vds 0",
	"echo 255 > /sys/class/backlight/panel0-backlight/brightness 2>/dev/null || echo 255 > /sys/class/leds/lcd-backlight/brightness 2>/dev/null || true",
}

// RecoveryFix mounts the vendor partition (where the display blobs
// live) and tries to bring the backlight/display back on a
// black-screen recovery (300s). The target must be in recovery with
// working adb, or booted. Best-effort: a recovery with missing display
// drivers needs a different recovery build.
func (e *Engine) RecoveryFix(serial string) *Job {
	const title = "Recovery black-screen fix"
	if j := failIf(title, requireSerial(serial)); j != nil {
		return j
	}
	if j := failIf(title, e.requireAdb()); j != nil {
		return j
	}
	switch state := e.GetState(serial); state {
	case "recovery", "device":
		// Good: adb shell works in both.
	default:
		if hint := connectionHint(state); hint != "" {
			return failedJob(title, "device %s is %s: %s", serial, state, hint)
		}
		return failedJob(title, "device %s is not in recovery (state %q): boot into recovery first", serial, state)
	}
	return e.runSteps(title, 300*time.Second, func(j *Job, ctx context.Context) error {
		adb := e.AdbBinary()
		for _, step := range RecoveryFixSteps {
			// Each step is one argv element to `adb shell`, so the
			// device shell interprets pipes/redirects — no host shell.
			if _, err := j.runCmd(ctx, adb, "-s", serial, "shell", step); err != nil {
				j.Append(fmt.Sprintf("Note: step failed (%v) — continuing with the next step", err))
			}
		}
		j.Append("Done. If the screen is still black, the recovery's display blobs are missing — try a different recovery build.")
		return nil
	})
}

// ---- Repair tools ----

// RepairTools first asks adb to reconnect offline transports
// (`adb reconnect offline`, which often revives a bound-but-
// silent sideload interface without a server restart), then
// restarts the adb server and re-probes: `adb kill-server` +
// `adb start-server` + `adb devices`. No device needs to be
// attached.
func (e *Engine) RepairTools() *Job {
	const title = "Repair adb/fastboot"
	if j := failIf(title, e.requireAdb()); j != nil {
		return j
	}
	return e.runSteps(title, 120*time.Second, func(j *Job, ctx context.Context) error {
		adb := e.AdbBinary()
		// Reconnect offline transports first; failure (nothing
		// offline, older adb) is not fatal.
		j.Append("Reconnecting offline devices…")
		_, _ = j.runCmd(ctx, adb, "reconnect", "offline")
		// kill-server failing (no server running) is not fatal.
		_, _ = j.runCmd(ctx, adb, "kill-server")
		if err := j.step(ctx, adb, 60*time.Second, "start-server"); err != nil {
			return err
		}
		if err := j.step(ctx, adb, 30*time.Second, "devices"); err != nil {
			return err
		}
		j.Append("adb server restarted. Check the device list. If a booted phone shows as unauthorized, unlock it and tap Allow; recovery/sideload has no Allow prompt, so replug and try a USB 2.0 port there.")
		return nil
	})
}

// ---- Console ----

// RunPreset runs one console preset against a device (60s per run is
// too short for some presets, so console runs get 300s like PLAN §8).
// Serial may be "" for host-only commands (kill-server, start-server).
func (e *Engine) RunPreset(serial string, p Preset) *Job {
	tool := p.Tool.String()
	args := strings.Fields(p.Command)
	return e.Run(tool, serial, args, p.Label, 300*time.Second)
}

// RunConsole runs a typed console command: an optional leading
// `adb`/`fastboot` word selects the tool (ToolFromTyped), the rest is
// split into argv fields. tool is the active tool when the text names
// none. Serial may be "" for host-only commands.
func (e *Engine) RunConsole(serial, text string, active Tool) *Job {
	tool := active
	if t, ok := ToolFromTyped(text); ok {
		tool = t
	}
	cmd := StripToolPrefix(text)
	if strings.TrimSpace(cmd) == "" {
		return failedJob("Console", "empty command")
	}
	return e.Run(tool.String(), serial, strings.Fields(cmd), cmd, 300*time.Second)
}
