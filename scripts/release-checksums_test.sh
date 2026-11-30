#!/usr/bin/env bash
set -uo pipefail

# release-checksums_test.sh - fixture tests for scripts/release-checksums.sh.
# Run: bash scripts/release-checksums_test.sh
#
# The contract: checksums.txt lists EXACTLY the release assets - one
# sha256sum-format line per published archive, each naming a file that sits in
# the release - and nothing else. C2, C3 and C4 are the bite: a bare platform
# tag (windows_amd64, linux_arm64_desktop) or an artifact/staging copy nested
# in dist/ never reaches the file, whatever shape the dist tree arrives in.
# C5 pins the run-time gate: the file the generator writes verifies under
# `sha256sum -c`, and the same file with one junk line appended does not.

SUT="$(cd "$(dirname "$0")" && pwd)/release-checksums.sh"

pass=0
fail=0
ok() { pass=$((pass + 1)); }
bad() { fail=$((fail + 1)); echo "FAIL: $1"; }
# chk <label> <command...> - the command's exit status is the verdict.
chk() {
	local label=$1
	shift
	if "$@"; then
		ok
	else
		bad "$label"
	fi
}

new_dist() {
	local d
	d="$(mktemp -d "${TMPDIR:-/tmp}/relcs-fx.XXXXXX")"
	echo "$d"
}

# run_sut <dist>: exit code -> RC
run_sut() {
	bash "$SUT" "$1" >/dev/null 2>&1
	RC=$?
}

sha() { sha256sum -- "$1" | awk '{print $1}'; }
lines() { wc -l <"$1/checksums.txt" | tr -d '[:space:]'; }

# line_is <dist> <filename>: exactly one line carries that name and its hash.
line_is() {
	awk -v n="$2" -v h="$(sha "$1/$2")" \
		'$1 == h && $2 == n { found++ } END { exit found == 1 ? 0 : 1 }' \
		"$1/checksums.txt"
}

# no_entry <dist> <name>: no line names exactly <name>.
no_entry() {
	awk -v n="$2" '$2 == n { found = 1 } END { exit found ? 1 : 0 }' "$1/checksums.txt"
}

# canonical <dist>: two fields, a hex hash, no sha256sum binary marker.
canonical() {
	awk 'NF != 2 || $1 !~ /^[0-9a-f]+$/ || $0 ~ / \*/ { exit 1 }' "$1/checksums.txt"
}

# flat_names <dist>: every listed name is a bare filename, not a nested path.
flat_names() {
	awk '$2 ~ /\// { exit 1 }' "$1/checksums.txt"
}

verifies() { (cd "$1" && sha256sum -c --quiet --strict checksums.txt >/dev/null 2>&1); }
not_verifies() { ! verifies "$1"; }

# --- C1: one canonical line per asset, correct hashes ------------------------
fx=$(new_dist)
printf 'win\n' >"$fx/omega-v0.19.3-windows_amd64.zip"
printf 'lin\n' >"$fx/omega-v0.19.3-linux_amd64.tar.gz"
printf 'pi\n' >"$fx/omega-v0.19.3-linux_arm64.tar.gz"
run_sut "$fx"
chk "C1: script exited $RC" test "$RC" -eq 0
for n in omega-v0.19.3-windows_amd64.zip \
	omega-v0.19.3-linux_amd64.tar.gz \
	omega-v0.19.3-linux_arm64.tar.gz; do
	chk "C1: line for $n missing, duplicated or carrying the wrong hash" line_is "$fx" "$n"
done
chk "C1: want 3 lines (one per asset), got $(lines "$fx")" test "$(lines "$fx")" -eq 3
chk "C1: the file is not sha256sum-canonical" canonical "$fx"
chk "C1: checksums.txt does not verify against the tree it describes" verifies "$fx"

# --- C2: the full released set - one line each, no bare platform tag --------
names="omega-v0.19.3-windows-desktop.zip
omega-v0.19.3-desktop-linux-arm64.tar.gz
omega-v0.19.3-desktop-linux-amd64.tar.gz
omega-v0.19.3-windows_amd64.zip
omega-v0.19.3-linux_amd64.tar.gz
omega-v0.19.3-linux_arm64.tar.gz
omega-v0.19.3-darwin_amd64.tar.gz
omega-v0.19.3-darwin_arm64.tar.gz"
fx=$(new_dist)
while read -r n; do
	printf 'asset %s\n' "$n" >"$fx/$n"
done <<<"$names"
run_sut "$fx"
chk "C2: script exited $RC" test "$RC" -eq 0
chk "C2: want 8 lines (one per release asset), got $(lines "$fx")" test "$(lines "$fx")" -eq 8
while read -r n; do
	chk "C2: line for $n missing, duplicated or wrong hash" line_is "$fx" "$n"
done <<<"$names"
for tag in windows_amd64 linux_amd64 linux_arm64 darwin_amd64 darwin_arm64 \
	windows_desktop linux_arm64_desktop linux_amd64_desktop darwin_arm64_desktop \
	desktop arm64 amd64; do
	chk "C2: a bare '$tag' line reached checksums.txt" no_entry "$fx" "$tag"
done
chk "C2: checksums.txt does not verify under sha256sum -c" verifies "$fx"

# --- C3: artifact and staging copies inside dist never add a line -----------
# The shape the release job hands over: the published archives at the top
# level, the server builds' staging trees beside them, and a copy of one
# archive nested under an artifact directory. The nested copy carries
# different bytes, so a line carrying its hash proves the wrong file was read.
fx=$(new_dist)
printf 'released linux\n' >"$fx/omega-v0.19.3-linux_arm64.tar.gz"
printf 'released desktop\n' >"$fx/omega-v0.19.3-windows-desktop.zip"
printf 'not an asset\n' >"$fx/release-body.md"
mkdir -p "$fx/omega-v0.19.3-linux_arm64" "$fx/omega-v0.19.3-windows_amd64" "$fx/desktop-windows"
printf 'staged binary\n' >"$fx/omega-v0.19.3-linux_arm64/omega"
printf 'staged exe\n' >"$fx/omega-v0.19.3-windows_amd64/omega.exe"
printf 'artifact copy, other bytes\n' >"$fx/desktop-windows/omega-v0.19.3-linux_arm64.tar.gz"
run_sut "$fx"
chk "C3: script exited $RC" test "$RC" -eq 0
chk "C3: want 2 lines (the two top-level assets), got $(lines "$fx")" test "$(lines "$fx")" -eq 2
chk "C3: the linux asset line is missing or holds the nested copy's hash" \
	line_is "$fx" omega-v0.19.3-linux_arm64.tar.gz
chk "C3: the desktop asset line is missing or holds the nested copy's hash" \
	line_is "$fx" omega-v0.19.3-windows-desktop.zip
chk "C3: a nested path reached checksums.txt" flat_names "$fx"
chk "C3: release-body.md was hashed as an asset" no_entry "$fx" release-body.md
chk "C3: checksums.txt does not verify under sha256sum -c" verifies "$fx"

# --- C4: a nested copy is scaffolding, never the asset ----------------------
# Degenerate but real: if the release job ever stops flattening the download,
# the archive exists only under its artifact directory. The generator must
# refuse rather than publish a checksums.txt that hashes build scaffolding.
fx=$(new_dist)
mkdir -p "$fx/desktop-windows"
printf 'desk\n' >"$fx/desktop-windows/omega-v0.19.3-windows-desktop.zip"
run_sut "$fx"
chk "C4: a dist with no top-level asset must exit nonzero, got $RC" test "$RC" -ne 0
chk "C4: a refused dist must not leave checksums.txt" test ! -e "$fx/checksums.txt"

# --- C5: the run-time gate rejects a junk line ------------------------------
fx=$(new_dist)
printf 'pi\n' >"$fx/omega-v0.19.3-linux_arm64.tar.gz"
run_sut "$fx"
chk "C5: script exited $RC" test "$RC" -eq 0
printf '%s  %s\n' "$(sha "$fx/omega-v0.19.3-linux_arm64.tar.gz")" linux_arm64 >>"$fx/checksums.txt"
chk "C5: sha256sum -c accepted a bare-tag alias line" not_verifies "$fx"
printf '%s  %s\n' "$(sha "$fx/omega-v0.19.3-linux_arm64.tar.gz")" omega-v0.19.3-linux_arm64.tar.gz >>"$fx/checksums.txt"
chk "C5: sha256sum -c accepted a duplicated asset line" not_verifies "$fx"

# --- C6: a nightly filename is one line, named exactly ----------------------
fx=$(new_dist)
printf 'n\n' >"$fx/omega-v0.19.1-nightly.20261125-linux_arm64.tar.gz"
run_sut "$fx"
chk "C6: script exited $RC" test "$RC" -eq 0
chk "C6: nightly asset line missing or wrong hash" \
	line_is "$fx" omega-v0.19.1-nightly.20261125-linux_arm64.tar.gz
chk "C6: want 1 line, got $(lines "$fx")" test "$(lines "$fx")" -eq 1

# --- C7: partial dist (zip only, no tar.gz) - no glob leakage ---------------
fx=$(new_dist)
printf 'solo\n' >"$fx/omega-v0.19.3-darwin_arm64.zip"
run_sut "$fx"
chk "C7: script exited $RC on zip-only dist" test "$RC" -eq 0
chk "C7: want 1 line for one asset, got $(lines "$fx")" test "$(lines "$fx")" -eq 1
chk "C7: literal glob leaked into output" no_entry "$fx" 'omega-*'

# --- C8: empty dist refuses loud --------------------------------------------
fx=$(new_dist)
run_sut "$fx"
chk "C8: empty dist must exit nonzero" test "$RC" -ne 0
chk "C8: empty dist must not write checksums.txt" test ! -e "$fx/checksums.txt"

# --- C9: re-run overwrites (idempotent on re-build) -------------------------
fx=$(new_dist)
printf 'a\n' >"$fx/omega-v1.0.0-windows_amd64.zip"
bash "$SUT" "$fx" >/dev/null 2>&1
bash "$SUT" "$fx" >/dev/null 2>&1
chk "C9: re-run duplicated lines: got $(lines "$fx")" test "$(lines "$fx")" -eq 1

# --- C10: no self-entry, no temp file left behind ---------------------------
fx=$(new_dist)
printf 'a\n' >"$fx/omega-v1.0.0-windows_amd64.zip"
run_sut "$fx"
chk "C10: checksums.txt lists itself" no_entry "$fx" checksums.txt
leftover=$(find "$fx" -maxdepth 1 -name '.checksums.*' | wc -l | tr -d '[:space:]')
chk "C10: the temp file survived the run ($leftover found)" test "$leftover" -eq 0

# --- C11: a RELATIVE dist path verifies (the release job invokes `dist`) -----
# The CI step calls `release-checksums.sh dist` from the workspace root: after
# the gate cd's into dist, a workspace-relative temp path no longer resolves
# and sha256sum -c dies on the checksum file itself. The absolute-path fixtures
# above cannot see this - only the relative shape bites (run 46517027252,
# 2026-12-01: five earlier attempts died on the darwin acquisition before this
# step ever executed).
relparent="$(mktemp -d "${TMPDIR:-/tmp}/relcs-rel.XXXXXX")"
mkdir -p "$relparent/dist"
printf 'rel\n' >"$relparent/dist/omega-v0.19.3-linux_arm64.tar.gz"
relRC=0
( cd "$relparent" && bash "$SUT" dist >/dev/null 2>&1 ) || relRC=$?
chk "C11: a relative dist invocation exited $relRC (the CI shape)" test "$relRC" -eq 0
chk "C11: checksums.txt not written on the relative shape" test -e "$relparent/dist/checksums.txt"
chk "C11: checksums.txt does not verify on the relative shape" verifies "$relparent/dist"
rm -rf "$relparent"

echo "release-checksums_test.sh: $pass passed, $fail failed"
[ "$fail" -eq 0 ]
