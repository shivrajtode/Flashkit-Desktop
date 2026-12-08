# Patched Go 1.24.4 toolchain — why it exists

## The problem
Stock Go >= 1.20 fatally requires `bcryptprimitives.dll` at Windows
startup: `runtime.loadOptionalSyscalls()` throws
`fatal error: bcryptprimitives.dll not found` before any app code runs.
Old Wine (ExeBrowser's Wine 1.7.55 / 8.0) does not have that DLL, and Go
loads it System32-only, so shipping the DLL beside the .exe cannot fix it.
Go 1.23 and 1.22 have the identical fatal load (verified in their source:
`src/runtime/os_windows.go:266-268`) — downgrading to them does NOT fix it.
The last stock Go without it is 1.19, which cannot build this app
(go.mod / Gio v0.10.3 require Go 1.24).

## The fix
This toolchain is stock Go 1.24.4 with one revert applied: the Go 1.20
commit `crypto/rand,runtime: switch RtlGenRandom for ProcessPrng` is
reverted, so the Windows runtime and `crypto/rand` use
`advapi32.dll SystemFunction036` (`RtlGenRandom`) again, exactly as in
Go <= 1.19 (and as the XTLS/go-win7 and MetaCubeX/go projects do).
`advapi32.dll` exists on every Windows and every Wine, so the fatal
startup panic is gone. No app code changed; only the toolchain's
Windows randomness source changed.

Patch: `go1.24.4-rtlgenrandom.patch` (5 files)
- `src/runtime/os_windows.go` — `loadOptionalSyscalls()` loads advapi32,
  `_RtlGenRandom` replaces `_ProcessPrng`, `readRandom()` uses it.
- `src/crypto/internal/sysrand/rand_windows.go` — `windows.RtlGenRandom`.
- `src/internal/syscall/windows/syscall_windows.go` — `//sys` directive.
- `src/internal/syscall/windows/zsyscall_windows.go` — generated wrapper.
- `src/crypto/rand/rand.go` — comment only.

## Reproduce (from scratch)
```sh
# 1. Stock Go 1.24.4 source + a bootstrap Go (>= 1.20, e.g. 1.23)
curl -sL -o go1.24.4.src.tar.gz https://dl.google.com/go/go1.24.4.src.tar.gz
mkdir go124src && tar -C go124src --strip-components=1 -xzf go1.24.4.src.tar.gz
# 2. Apply the patch
cd go124src && patch -p1 < ../flashkit-desktop/go-toolchain/go1.24.4-rtlgenrandom.patch
# 3. Build the toolchain (needs GOROOT_BOOTSTRAP pointing at a stock Go)
cd src && GOROOT_BOOTSTRAP=/path/to/go123 ./make.bash
# 4. Install it where build.sh expects it
sudo rm -rf /usr/local/go && sudo cp -r /path/to/go124src /usr/local/go
# 5. Verify: no bcryptprimitives string in a Windows binary
GO111MODULE=off GOOS=windows GOARCH=386 go build -o /tmp/t.exe ./hello
strings /tmp/t.exe | grep -i bcryptprimitives   # must print nothing
```
Or run `build-go124-patched.sh` in this directory — it does steps 1–4.

## Guard
`build.sh` aborts if `/usr/local/go` is not this patched toolchain
(it greps the toolchain source for `RtlGenRandom` and the absence of
`bcryptprimitives`). A plain `go install` of stock 1.24 would silently
re-introduce the ExeBrowser crash, so the guard exists to prevent that.
If the VM is replaced, re-run `build-go124-patched.sh` before `build.sh`.
