#!/usr/bin/env bash
set -euo pipefail

# desktop-signature-gate.sh <app-bundle>
#
# Refuses a bundle that carries a signing IDENTITY. The ruling is unsigned
# distribution, not unsigned bytes: the Go linker writes an ad-hoc signature into every
# darwin/arm64 slice, and arm64 macOS refuses to execute unsigned code, so the bundle
# MUST carry one to boot. What must never appear is an identity - Authority=... or
# TeamIdentifier=... means a real certificate, and that is the regression this gate
# catches. A host without codesign (the linux lanes, the packer's stubbed tests) has
# nothing to read and passes.
app="${1:?usage: desktop-signature-gate.sh <app-bundle>}"

command -v codesign >/dev/null 2>&1 || exit 0

# -dvv reports to stderr; a failing codesign means no signature at all, which is legal
signature="$(codesign -dvv "$app" 2>&1 || true)"
# Ad-hoc prints the sentinel "TeamIdentifier=not set"; a real identity names a
# 10-char TeamID. The sentinel tripped the bare = grep on the first real arm64
# run (2026-11-30, run 46499836167) - the fixture never printed it.
if printf '%s\n' "$signature" | grep -q '^Authority=' ||
   printf '%s\n' "$signature" | grep -qE '^TeamIdentifier=[A-Z0-9]{10}$'; then
	echo "desktop-signature-gate: $app carries a signing identity; the asset ships unsigned" >&2
	printf '%s\n' "$signature" >&2
	exit 1
fi
