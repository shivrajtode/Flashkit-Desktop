#!/bin/sh
# Rebuilds the patched Go 1.24.4 toolchain (see README.md in this dir)
# and installs it at /usr/local/go, where build.sh expects it.
# Needs network (go.dev) and a bootstrap Go >= 1.20 already installed
# (e.g. /usr/local/go from a previous stock install, or set BOOTSTRAP_GO).
set -e
WORK="${GO_PATCH_WORK:-$HOME/go-dl}"
BOOTSTRAP_GO="${BOOTSTRAP_GO:-/usr/local/go}"
mkdir -p "$WORK"
cd "$WORK"
if [ ! -f go1.24.4.src.tar.gz ]; then
	echo "== Downloading stock Go 1.24.4 source =="
	curl -sL -o go1.24.4.src.tar.gz https://dl.google.com/go/go1.24.4.src.tar.gz
fi
rm -rf go124src
mkdir go124src
tar -C go124src --strip-components=1 -xzf go1.24.4.src.tar.gz
echo "== Applying RtlGenRandom patch =="
cd go124src
patch -p1 < "$HOME/workspace/flashkit-desktop/go-toolchain/go1.24.4-rtlgenrandom.patch"
# Guard: patch must apply to ALL 5 files, including the generated
# zsyscall wrapper — a partial apply (e.g. killed mid-run) leaves
# windows.RtlGenRandom undefined and the Windows build fails.
if grep -q "ProcessPrng\|bcryptprimitives" src/internal/syscall/windows/zsyscall_windows.go \
   || ! grep -q "RtlGenRandom" src/internal/syscall/windows/zsyscall_windows.go; then
	echo "ERROR: patch did not apply cleanly to src/internal/syscall/windows/zsyscall_windows.go" >&2
	exit 1
fi
echo "== Building toolchain (bootstrap: $BOOTSTRAP_GO) =="
cd src
GOROOT_BOOTSTRAP="$BOOTSTRAP_GO" ./make.bash
cd ..
echo "== Installing to /usr/local/go =="
sudo rm -rf /usr/local/go
sudo cp -r "$WORK/go124src" /usr/local/go
/usr/local/go/bin/go version
echo "== Verify: no bcryptprimitives in a Windows test binary =="
mkdir -p /tmp/hellowin && printf 'package main\nimport ("crypto/rand"; "fmt")\nfunc main(){ b:=make([]byte,8); rand.Read(b); fmt.Println("ok", b) }\n' > /tmp/hellowin/main.go
cd /tmp/hellowin
GO111MODULE=off GOOS=windows GOARCH=386 /usr/local/go/bin/go build -o hello.exe .
if strings hello.exe | grep -qi bcryptprimitives; then
	echo "ERROR: patched binary still references bcryptprimitives" >&2
	exit 1
fi
echo "OK: patched Go 1.24.4 installed, Windows binaries free of bcryptprimitives."
