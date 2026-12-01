#!/usr/bin/env bash
set -uo pipefail

# desktop-package_test.sh - the release packagers' contract.
# Run: bash scripts/desktop-package_test.sh   (needs go: the darwin name is its own)
#
# P1-P4 pin ONE spelling of each desktop asset name: the packer prints the path it
# wrote, and release.yml consumes that line for copy-boot and upload. P5 holds the
# workflow's remaining prose and publish list to the same spelling, so a rename cannot
# leave a consumer behind. P6 bans the pre-0.19.2 linux shape: `linux_<arch>-desktop`
# sorts ahead of the server archive under a bare-substring match, so an old updater
# installed the window binary on a headless host.
#
# S1-S3 pin the darwin signature gate. The ruling is unsigned DISTRIBUTION, not unsigned
# bytes: the Go linker writes an ad-hoc signature into every darwin/arm64 slice and arm64
# macOS refuses to execute unsigned code, so an ad-hoc signature must pass. A signing
# identity (Authority/TeamIdentifier) is the regression the gate exists to catch.
# S4 runs the packer itself over both fixtures, with `go` stubbed.

root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root" || exit 2
workflow=".github/workflows/release.yml"
version=v0.19.3

pass=0
fail=0
ok() { pass=$((pass + 1)); }
bad() {
	fail=$((fail + 1))
	echo "FAIL: $1"
}
chk() {
	local label=$1
	shift
	if "$@"; then ok; else bad "$label"; fi
}

# emit <command...>: the path after `packaged `, slashes normalised for Windows hosts.
emit() {
	"$@" 2>/dev/null | sed -n 's/^packaged //p' | tail -1 | tr '\\' '/'
}
linux_name() { emit bash scripts/desktop-package-linux.sh --print-name "$version" "$1"; }
darwin_name() { emit bash scripts/desktop-package-darwin.sh --print-name -v "$version" -a "$1"; }

# --- P1-P4: the packers print the names the release publishes -----------------
same() { [ "$1" = "$2" ] || { echo "  got  $1" >&2; echo "  want $2" >&2; return 1; }; }
chk "P1: linux amd64 name" same "$(linux_name amd64)" "dist/omega-$version-desktop-linux-amd64.tar.gz"
chk "P2: linux arm64 name" same "$(linux_name arm64)" "dist/omega-$version-desktop-linux-arm64.tar.gz"
chk "P3: darwin arm64 name" same "$(darwin_name arm64)" "dist/omega-$version-desktop-darwin-arm64.zip"
chk "P4: darwin amd64 name" same "$(darwin_name amd64)" "dist/omega-$version-desktop-darwin-amd64.zip"

packer_names="$({
	linux_name amd64
	linux_name arm64
	darwin_name arm64
	darwin_name amd64
} | sed 's|^dist/||' | sort -u)"

# --- P5: release.yml restates no name the packers do not print ----------------
# the workflow's version expression is @V@ after normalisation, so prose and the publish
# list compare against the packers at one known version.
restated_names() {
	sed -E 's/\$\{\{[^}]*\}\}/@V@/g' "$workflow" |
		grep -oE 'omega-@V@-desktop-(linux|darwin)-[a-z0-9]+\.(tar\.gz|zip)' |
		sed "s/@V@/$version/" | sed 's|.*/||' | sort -u
}
globbed_families() {
	sed -E 's/\$\{\{[^}]*\}\}/@V@/g' "$workflow" |
		grep -oE 'omega-@V@-desktop-(linux|darwin)-\*\.(tar\.gz|zip)' |
		sed -E 's/^omega-@V@-(desktop-(linux|darwin))-\*.*$/\1/' | sort -u
}
chk "P5: release.yml still names at least the four desktop assets" test "$(restated_names | wc -l | tr -d ' ')" -ge 4
while read -r name; do
	[ -n "$name" ] || continue
	if printf '%s\n' "$packer_names" | grep -qxF "$name"; then ok; else bad "P5: release.yml names $name, no packer prints it"; fi
done <<<"$(restated_names)"

chk "P5: the publish list globs each family instead of restating its arch" test "$(globbed_families | wc -l | tr -d ' ')" -ge 2
while read -r family; do
	[ -n "$family" ] || continue
	if printf '%s\n' "$packer_names" | grep -q -- "-$family-"; then ok; else bad "P5: release.yml globs $family, no packer prints that family"; fi
done <<<"$(globbed_families)"

has() { grep -qF -- "$2" "$1"; }
chk "P5: the linux copy-boot opens the packer's path" has "$workflow" 'tarball="${{ steps.package.outputs.asset }}"'
chk "P5: the darwin copy-boot opens the packer's path" bash -c 'grep -qE "$2" "$1"' _ "$workflow" 'ZIP="\$\{\{ steps\.package(_arm64|_amd64)?\.outputs\.asset \}\}"'
chk "P5: every upload takes the packer's path" test "$(grep -cE 'path: \$\{\{ steps\.package(_arm64|_amd64)?\.outputs\.asset \}\}' "$workflow" | tr -d ' ')" -ge 3
chk "P5: no copy-boot restates a linux path" bash -c '! grep -qF "tarball=\"dist/omega-" "$1"' _ "$workflow"
chk "P5: no copy-boot restates a darwin path" bash -c '! grep -qF "ZIP=\"dist/omega-" "$1"' _ "$workflow"

# --- P6: the retired linux shape stays retired ---------------------------------
legacy_files=(
	"$workflow" README.md docs/cli.md docs/pipeline.md docs/bench.md
	scripts/desktop-package-linux.sh scripts/desktop-bench-linux.sh
)
chk "P6: no linux_<arch>-desktop shape in the release surface" \
	bash -c '! grep -qE "linux_[a-z0-9<>]+-desktop" "$@"' _ "${legacy_files[@]}"

# --- S1-S4: the darwin signature gate ------------------------------------------
stub="$(mktemp -d "${TMPDIR:-/tmp}/desktop-pkg.XXXXXX")"
trap 'rm -rf "$stub"' EXIT
mkdir -p "$stub/tools" "$stub/signature-adhoc" "$stub/signature-identity" "$stub/signature-none"

# codesign -dvv writes its report to stderr; each fixture is one real shape.
# The ad-hoc fixture carries the "not set" sentinel the real tool prints beside
# Signature=adhoc - a fixture without it passed the gate bug that tripped the
# first real arm64 run (2026-11-30).
printf '#!/usr/bin/env bash\nprintf "Signature=adhoc\\nTeamIdentifier=not set\\n" >&2\n' >"$stub/signature-adhoc/codesign"
printf '#!/usr/bin/env bash\nprintf "Authority=Developer ID Application: Example Corp (ABCDE12345)\\nTeamIdentifier=ABCDE12345\\n" >&2\n' \
	>"$stub/signature-identity/codesign"
printf '#!/usr/bin/env bash\necho "code object is not signed at all" >&2\nexit 1\n' >"$stub/signature-none/codesign"
chmod +x "$stub"/signature-*/codesign

# the packer's tool calls, faked: desktopicon renders the icon, desktopbundle stages the
# bundle and answers the zip path. The real ones run under go test ./scripts/desktopbundle.
printf '#!/usr/bin/env bash\nexit 0\n' >"$stub/tools/plutil"
cat >"$stub/tools/go" <<'STUB'
#!/usr/bin/env bash
case "$*" in
*desktopbundle*)
	out=dist
	version=
	arch=
	while [ $# -gt 0 ]; do
		case "$1" in
		-out) out=$2; shift 2 ;;
		-version) version=$2; shift 2 ;;
		-arch) arch=$2; shift 2 ;;
		*) shift ;;
		esac
	done
	stage="$out/omega-$version-desktop-darwin-$arch"
	mkdir -p "$stage/omega.app/Contents"
	: >"$stage/omega.app/Contents/Info.plist"
	echo "packaged $stage.zip"
	;;
*) exit 0 ;;
esac
STUB
chmod +x "$stub/tools/go" "$stub/tools/plutil"

gate() {  # gate <codesign fixture dir> <app path>
	PATH="$stub/$1:$stub/tools:$PATH" bash scripts/desktop-signature-gate.sh "$2"
}
mkdir -p "$stub/app"
chk "S1: the ad-hoc signature the arm64 linker writes passes" gate signature-adhoc "$stub/app"
chk "S2: an unsigned bundle passes" gate signature-none "$stub/app"
refuses_identity() { ! gate signature-identity "$stub/app" 2>/dev/null; }
chk "S3: a signing identity fails" refuses_identity

# S4: the packer itself, both fixtures, with go stubbed
packer_run() { # packer_run <codesign fixture dir> -> rc
	local dir="$stub/run-$1"
	mkdir -p "$dir"
	: >"$dir/omega"
	(cd "$dir" &&
		PATH="$stub/$1:$stub/tools:$PATH" \
			bash "$root/scripts/desktop-package-darwin.sh" -v "$version" -a arm64 -b omega -o dist >/dev/null 2>&1)
}
packer_refuses_identity() { ! packer_run signature-identity; }
chk "S4: the packer ships an ad-hoc-signed bundle" packer_run signature-adhoc
chk "S4: the packer refuses a bundle with a signing identity" packer_refuses_identity

echo "desktop-package_test.sh: $pass passed, $fail failed"
[ "$fail" -eq 0 ]
