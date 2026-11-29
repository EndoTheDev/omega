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
set -euo pipefail

usage() {
	echo "usage: $0 -v VERSION -a ARCH -b BINARY [-o OUTDIR] [-e EXAMPLES]" >&2
	exit 2
}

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

[ -n "$version" ] && [ -n "$arch" ] && [ -n "$binary" ] || usage

case "$arch" in
arm64 | amd64) ;;
*)
	echo "desktop-package-darwin: arch must be arm64 (Apple Silicon) or amd64, got '$arch'" >&2
	exit 1
	;;
esac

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

# On a Mac, the receipt that the bundle is well-formed and that it carries no signature:
# the ruling is unsigned, so an identity here would be a regression, not a nicety.
if command -v plutil >/dev/null 2>&1; then
	plutil -lint "$stage/omega.app/Contents/Info.plist" >/dev/null
fi
if command -v codesign >/dev/null 2>&1; then
	if codesign -dvv "$stage/omega.app" >/dev/null 2>&1; then
		echo "desktop-package-darwin: $stage/omega.app carries a code signature; the asset ships unsigned" >&2
		exit 1
	fi
fi

echo "packaged $zip"
