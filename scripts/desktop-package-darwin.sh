#!/usr/bin/env bash
# Packages the macOS desktop asset: dist/omega-<version>-desktop-darwin-<arch>.zip
#
# Shape: a real .app bundle (omega.app/Contents/{MacOS/omega, Info.plist, Resources/
# icon.icns, PkgInfo}) plus install.txt, uninstall.sh and the example configs. The
# family token leads and the platform keeps its hyphen: no bare goos_goarch token
# appears in the name, so no updater that matches on one can pick a desktop asset.
# The packer (scripts/desktopbundle) reads the binary's Mach-O header before it stages
# anything, so a slice built for the other arch never ships under this asset's name.
#
# The app is UNSIGNED by ruling (no Apple developer account): no codesign, no notarization.
# The install notes and the release body carry the Gatekeeper path a first launch needs
# (right-click > Open).
#
# Usage: scripts/desktop-package-darwin.sh -v v0.19.3 -a arm64 -b dist/omega-arm64
#
# --print-name prints the `packaged <path>` line a real run ends on and exits before it
# stages anything; scripts/desktop-package_test.sh compares that line with the paths
# release.yml consumes.
set -euo pipefail

self="$(cd "$(dirname "$0")" && pwd)"

usage() {
	echo "usage: $0 [--print-name] -v VERSION -a ARCH -b BINARY [-o OUTDIR] [-e EXAMPLES]" >&2
	exit 2
}

print_name=0
if [ "${1:-}" = "--print-name" ]; then
	print_name=1
	shift
fi

version=""
arch=""
binary=""
out="dist"
examples="cmd/omega/examples"

while getopts "v:a:b:o:e:h" opt; do
	case "$opt" in
	v) version="$OPTARG" ;;
	a) arch="$OPTARG" ;;
	b) binary="$OPTARG" ;;
	o) out="$OPTARG" ;;
	e) examples="$OPTARG" ;;
	*) usage ;;
	esac
done

[ -n "$version" ] && [ -n "$arch" ] || usage

case "$arch" in
arm64 | amd64) ;;
*)
	echo "desktop-package-darwin: arch must be arm64 (Apple Silicon) or amd64, got '$arch'" >&2
	exit 1
	;;
esac

# the zip's name is desktopbundle's own derivation; ask it for the path rather than
# spelling the name a second time here
if [ "$print_name" = 1 ]; then
	go run ./scripts/desktopbundle -version "$version" -arch "$arch" -out "$out" -print-name
	exit 0
fi

[ -n "$binary" ] || usage

if [ ! -f "$binary" ]; then
	echo "desktop-package-darwin: no binary at $binary" >&2
	exit 1
fi

work="$(mktemp -d "${TMPDIR:-/tmp}/omega-darwin-pkg.XXXXXX")"
trap 'rm -rf "$work"' EXIT

# The icon set is ours, not an asset blob: scripts/desktopicon owns the mark and renders
# every size the Finder asks for.
go run ./scripts/desktopicon -icns "$work/icon.icns"

zip="$(go run ./scripts/desktopbundle -version "$version" -arch "$arch" -binary "$binary" \
	-icns "$work/icon.icns" -out "$out" -examples "$examples")"
zip="${zip##*packaged }"

# the stage is the zip's own name: one place derives it, so a rename never leaves the
# receipt below pointing at a tree the packer no longer writes
stage="${zip%.zip}"

# On a Mac, the receipt that the bundle is well-formed, and that it carries no signing
# identity: an ad-hoc signature is the one the arm64 Go linker writes and arm64 macOS
# needs to execute the bundle at all, so it ships; a certificate is the regression.
if command -v plutil >/dev/null 2>&1; then
	plutil -lint "$stage/omega.app/Contents/Info.plist" >/dev/null
fi
bash "$self/desktop-signature-gate.sh" "$stage/omega.app"

echo "packaged $zip"
