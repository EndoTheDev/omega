#!/usr/bin/env bash
set -euo pipefail

# Build script for omega. Runs vet + tests, then builds to bin/.
# Usage: ./build.sh

cd "$(dirname "$0")"

mkdir -p bin

echo "==> vet"
go vet $(go list ./... | grep -v '/bin/')
echo "==> dep law (llm/ and agent/ never import harness/)"
if OMEGA_GATE_FIXTURE=scripts/gate-deps_testdata/bad.txt ./scripts/gate-deps.sh; then
	echo "self-test broken: fixture violation not detected"
	exit 1
fi
./scripts/gate-deps.sh
echo "==> webui bundle gate (no conflict markers in the embedded SPA)"
if grep -rqE '<<<<<<<|Stashed changes' api/static/; then
	echo "conflict markers in the embedded SPA - regenerate via webui/scripts/build.sh"
	exit 1
fi
echo "==> test"
go test $(go list ./... | grep -v '/bin/')
echo "==> build"
# Short stamp shape (card t_8acdfe17): tag + 8-char hash, e.g.
# v0.9.1-nightly.20261022-c268097e - same shape the VCS-derived fallback
# produces for unstamped module builds (see cmd/omega shortBuildVersion).
TAG=$(git describe --tags --abbrev=0 2>/dev/null || echo "")
SHORT=$(git rev-parse --short=8 HEAD 2>/dev/null || echo "")
if [ -n "$TAG" ] && [ -n "$SHORT" ]; then
	VERSION="$TAG-$SHORT"
else
	VERSION="dev"
fi
# A GUI-subsystem exe never paints a console on a shell double-click; startup's
# AttachConsole decides the terminal launch (CLI loop) from the shell launch (window).
LDFLAGS="-X main.omegaVersion=$VERSION"
# Windows needs .exe; macOS/Linux don't.
HOST_OS=$(go env GOOS)
if [ "$HOST_OS" = "windows" ]; then
	BIN=bin/omega.exe
	# The icon group lives in the PE resource table: generate it before the build,
	# prove it landed after, or every shell surface shows a faceless exe.
	echo "==> icon resource"
	go run ./scripts/desktopicon -syso
	# The pair is the contract: omega.exe is the windowed image a double-click lands
	# on, omega.com the console image the typed word resolves to (PATHEXT checks .COM
	# before .EXE), so cmd.exe and PowerShell wait for the loop instead of racing it.
	go build -ldflags "-H=windowsgui $LDFLAGS" -o "$BIN" ./cmd/omega
	go build -ldflags "$LDFLAGS" -o bin/omega.com ./cmd/omega
	go run ./scripts/desktopicon -check "$BIN"
	go run ./scripts/desktopicon -check bin/omega.com
	go run ./scripts/desktopicon -subsystem "$BIN"
	go run ./scripts/desktopicon -console bin/omega.com
else
	BIN=bin/omega
	go build -ldflags "$LDFLAGS" -o "$BIN" ./cmd/omega
fi
echo "    $BIN (version: $VERSION)"
echo "==> done"