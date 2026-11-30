#!/usr/bin/env bash
set -euo pipefail

# release-checksums.sh <dist-dir>
#
# Writes <dist-dir>/checksums.txt: ONE sha256sum-format line per release
# asset, and nothing else.
#
#   3e9a490...  omega-v0.19.3-windows_amd64.zip
#
# The file lists assets, so every name in it must BE one: the line is what a
# user hands to `sha256sum -c`, and a line the release cannot serve is a
# defect no matter how it got there. Two shapes never appear:
#
#   - a bare platform tag (windows_amd64, linux_arm64_desktop): not a
#     filename, so no download can carry it. Binaries built before v0.7.0
#     look one up by suffix and find nothing - those installs are replaced by
#     hand, not carried forward.
#   - a copy nested under an artifact or staging directory
#     (desktop-windows/omega-<ver>-windows-desktop.zip left by
#     download-artifact, omega-<ver>-linux_arm64/ left by the server builds):
#     build scaffolding, never released under that path.
#
# Only top-level archives are hashed. scripts/release-checksums_test.sh pins
# the shape, and the run ends with `sha256sum -c` over the file it wrote - a
# junk line fails the release step instead of shipping.
#
# Both fields are written here, never sha256sum's verbatim output: MSYS marks
# binary mode ("hash *name") and the Linux runner does not ("hash  name"), and
# the release file gets ONE canonical shape. The hash itself is raw-byte
# (binary) on every platform.

dist="${1:?usage: release-checksums.sh <dist-dir>}"
out="$dist/checksums.txt"

# C collation: the line order must not depend on the runner's locale.
LC_ALL=C
shopt -s nullglob
matched=("$dist"/omega-*.zip "$dist"/omega-*.tar.gz)
shopt -u nullglob

assets=()
for f in "${matched[@]}"; do
	if [ -f "$f" ]; then
		assets+=("$f")
	fi
done

if [ "${#assets[@]}" -eq 0 ]; then
	echo "release-checksums.sh: no omega-* assets in $dist" >&2
	exit 1
fi

tmp="$(mktemp "$dist/.checksums.XXXXXX")"
trap 'rm -f "$tmp"' EXIT

for f in "${assets[@]}"; do
	hash="$(sha256sum -- "$f")"
	hash="${hash%% *}"
	printf '%s  %s\n' "$hash" "$(basename "$f")" >>"$tmp"
done

# A malformed or duplicated line makes the file useless to its one consumer,
# so the generator refuses its own output rather than publishing it.
if ! awk 'NF != 2 { exit 1 } seen[$2]++ { exit 1 }' "$tmp"; then
	echo "release-checksums.sh: wrote a malformed or duplicated line - refusing" >&2
	exit 1
fi

# The gate: the file must verify against the tree it describes, so an entry
# with no matching file (an alias, a nested path, a stale name) fails here.
# The checksum file is read by its basename inside the cd: the release job
# invokes this script with a RELATIVE dist path, and a workspace-relative
# temp path does not resolve after the cd (run 46517027252).
if ! (cd "$dist" && sha256sum -c --quiet --strict "$(basename "$tmp")"); then
	echo "release-checksums.sh: the checksums it wrote do not verify in $dist" >&2
	exit 1
fi

mv "$tmp" "$out"
trap - EXIT
