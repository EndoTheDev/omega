#!/usr/bin/env bash
set -uo pipefail

# desktop-package_test.sh - the release packagers' contract.
# Run: bash scripts/desktop-package_test.sh   (needs go: the darwin name is its own)
#
# W1-W4 pin ONE pre-built binary per OS on windows: the packer names
# omega-<ver>-windows_amd64.zip, stages the installer scripts with the GUI image and no
# console twin, and the workflow installs the archive for real before publishing it.
# L1-L2 pin the linux collapse: one tarball per arch, the desktop-linux lane gone.
# D1 holds the docs to the same shape, so a rename cannot leave a reader behind.
# P1-P3 pin the darwin names (unchanged: darwin already ships one host).
# S1-S4 pin the darwin signature gate. The ruling is unsigned DISTRIBUTION, not unsigned
# bytes: the Go linker writes an ad-hoc signature into every darwin/arm64 slice and arm64
# macOS refuses to execute unsigned code, so an ad-hoc signature must pass. A signing
# identity (Authority/TeamIdentifier) is the regression the gate exists to catch.
# S4 runs the packer itself over both fixtures, with `go` stubbed.
#
# A finding here is a release-shape regression, not a style nit: every pin names a file a
# user downloads or a step that boots one.

root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root" || exit 2
workflow=".github/workflows/release.yml"
packer="scripts/desktop-package.ps1"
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
darwin_name() { emit bash scripts/desktop-package-darwin.sh --print-name -v "$version" -a "$1"; }
same() { [ "$1" = "$2" ] || { echo "  got  $1" >&2; echo "  want $2" >&2; return 1; }; }
has() { grep -qF -- "$2" "$1"; }

# --- W1: the windows packer ships one image and the installer -----------------
chk "W1: the windows packer names omega-<ver>-windows_amd64" has "$packer" 'omega-$Version-windows_amd64'
chk "W1: the windows packer stages install.ps1" has "$packer" 'install.ps1'
chk "W1: the windows packer stages uninstall.ps1" has "$packer" 'uninstall.ps1'
chk "W1: the windows packer carries both example configs" bash -c \
	'grep -qF "config.yaml.example" "$1" && grep -qF "mcp.yaml.example" "$1"' _ "$packer"
chk "W1: no console twin is staged in the windows packer" bash -c \
	'! grep -qE "Copy-Item.*omega\\.com|-Destination \\(Join-Path \\$stage .omega\\.com" "$1"' _ "$packer"
chk "W1: the installer removes a twin an older release left" has "$packer" 'omega.com'
chk "W1: no console-subsystem parameter in the windows packer" bash -c '! grep -qF "ConsoleExe" "$1"' _ "$packer"

# --- W2: release.yml builds that one image and nothing else -------------------
chk "W2: the windows build takes the GUI subsystem" has "$workflow" '-H=windowsgui'
chk "W2: no console-subsystem build in the workflow" bash -c \
	'! grep -qF -- "-o dist/omega.com" "$1" && ! grep -qF "desktopicon -console" "$1"' _ "$workflow"
chk "W2: the workflow refuses a non-GUI windows image" has "$workflow" 'desktopicon -subsystem'
chk "W2: the packaged zip is the one the packer names" bash -c \
	'grep -qE "windows_amd64\.zip" "$1"' _ "$workflow"

# --- W3: the publish list is one asset per OS+arch ----------------------------
publish_list() {
	awk '/files: \|/{on=1; next} on && /dist\//{print; next} on{exit}' "$workflow"
}
publish_names() { sed -E 's/\$\{\{[^}]*\}\}/@V@/g' <<<"$(publish_list)" | sed 's|^ *||' | sort -u; }
chk "W3: exactly one windows asset" test "$(publish_names | grep -c 'windows_amd64\.zip')" -eq 1
chk "W3: one linux tarball per arch" test "$(publish_names | grep -cE 'linux_(amd64|arm64)\.tar\.gz')" -eq 2
chk "W3: the publish list carries no retired desktop asset" test -z "$(publish_names | grep -E 'windows-desktop|desktop-linux')"
download_lines() {
	awk '/### Downloads/{on=1; next} on && /^          - /{print; next} on && /### Install/{exit}' "$workflow"
}
chk "W3: the Downloads block carries no retired desktop line" bash -c \
	'! grep -qiE "windows desktop|linux desktop" <<<"$1"' _ "$(download_lines)"

# --- W4: the workflow installs the packaged archive for real ------------------
chk "W4: the windows gate installs the archive with install.ps1" bash -c \
	'grep -qF "install.ps1" "$1" && grep -qF "Expand-Archive" "$1"' _ "$workflow"
chk "W4: the windows gate runs the installed GUI exe as a CLI" bash -c \
	'grep -qF "Start-Process" "$1" && grep -qF -- "--version" "$1"' _ "$workflow"
chk "W4: the windows gate boots the installed exe headless" has "$workflow" 'headless-health'

# --- L1-L2: the linux desktop lane stays retired ------------------------------
chk "L1: no linux/windows desktop job in the workflow" bash -c '! grep -qE "^  desktop-(linux|windows):" "$1"' _ "$workflow"
chk "L2: the desktop-linux packer is gone" test ! -e scripts/desktop-package-linux.sh

# --- D1: the docs name the shipped shape --------------------------------------
doc_files=(README.md docs/cli.md docs/pipeline.md docs/bench.md)
chk "D1: no retired desktop asset name in the docs" bash -c \
	'! grep -qE "(desktop-linux[-<a-z0-9]*\\.(zip|tar\\.gz)|windows-desktop\\.zip)" "$@"' _ "${doc_files[@]}"
chk "D1: the docs name the single windows asset" bash -c 'grep -qF "windows_amd64.zip" "$@"' _ "${doc_files[@]}"
chk "D1: the docs name the single linux tarball" bash -c 'grep -qF "linux_amd64.tar.gz" "$@"' _ "${doc_files[@]}"

# --- P1-P3: the darwin packers print the names the release publishes ----------
chk "P1: darwin arm64 name" same "$(darwin_name arm64)" "dist/omega-$version-desktop-darwin-arm64.zip"
chk "P2: darwin amd64 name" same "$(darwin_name amd64)" "dist/omega-$version-desktop-darwin-amd64.zip"
chk "P3: the darwin copy-boot opens the packer's path" bash -c 'grep -qE "$2" "$1"' _ "$workflow" 'ZIP="\$\{\{ steps\.package(_arm64|_amd64)?\.outputs\.asset \}\}"'
while read -r name; do
	[ -n "$name" ] || continue
	case "$name" in
	"omega-$version-desktop-darwin-arm64.zip" | "omega-$version-desktop-darwin-amd64.zip") ok ;;
	*) bad "P3: release.yml names $name, no packer prints it" ;;
	esac
done <<<"$(sed -E 's/\$\{\{[^}]*\}\}/@V@/g' "$workflow" |
	grep -oE 'omega-@V@-desktop-darwin-[a-z0-9]+\.zip' |
	sed "s/@V@/$version/" | sed 's|.*/||' | sort -u)"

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

gate() { # gate <codesign fixture dir> <app path>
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
