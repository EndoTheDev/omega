#!/usr/bin/env bash
set -euo pipefail

# desktop-package-linux.sh [--print-name] <version> <arch> <binary> [out-dir]
#
# Packages the linux desktop asset: dist/omega-<version>-desktop-linux-<arch>.tar.gz
#
# --print-name prints the `packaged <path>` line a real run ends on and exits before it
# reads the binary: the asset name has ONE spelling, and scripts/desktop-package_test.sh
# compares that line with the paths release.yml consumes.
#
# Shape: the window-capable binary plus install.sh / uninstall.sh, the .desktop entry and
# the omega mark, and the example configs. install.sh copies the tree into
# ${XDG_DATA_HOME:-~/.local/share}/omega, links omega into ~/.local/bin and installs the
# app-menu entry, so the release's install steps are "extract, run install.sh".
#
# The binary's two invariants are read off the ELF before anything is staged: it must be
# the machine the asset names, and it must link WebKitGTK. A core build links neither, and
# an asset named desktop whose binary cannot open a window is the failure this gate
# exists to catch.

print_name=0
if [ "${1:-}" = "--print-name" ]; then
	print_name=1
	shift
fi

version="${1:?usage: desktop-package-linux.sh [--print-name] <version> <arch> <binary> [out-dir]}"
arch="${2:?usage: desktop-package-linux.sh [--print-name] <version> <arch> <binary> [out-dir]}"
binary="${3:-}"
outdir="${4:-dist}"
if [ "$print_name" = 0 ] && [ -z "$binary" ]; then
	echo "desktop-package-linux: no binary named" >&2
	exit 2
fi
examples="cmd/omega/examples"
icon="cmd/omega/assets/omega.png"

machine_of() {
	case "$1" in
	amd64) echo 'X86-64' ;;
	arm64) echo 'AArch64' ;;
	*) echo "desktop-package-linux: unknown arch $1 (amd64 or arm64)" >&2; exit 2 ;;
	esac
}

want_machine="$(machine_of "$arch")"

name="omega-$version-desktop-linux-$arch"
stage="$outdir/$name"
tarball="$outdir/$name.tar.gz"

if [ "$print_name" = 1 ]; then
	echo "packaged $tarball"
	exit 0
fi

if ! readelf -h "$binary" 2>/dev/null | grep -q "Machine:.*$want_machine"; then
	echo "desktop-package-linux: refusing $binary (not an ELF for $arch / $want_machine)" >&2
	exit 1
fi
if ! readelf -d "$binary" 2>/dev/null | grep -q 'webkit2gtk'; then
	echo "desktop-package-linux: refusing $binary (no WebKitGTK link: this is not a desktop build)" >&2
	exit 1
fi

rm -rf "$stage"
mkdir -p "$stage"
install -m 0755 "$binary" "$stage/omega"
install -m 0644 "$icon" "$stage/omega.png"
install -m 0644 "$examples/config.yaml.example" "$stage/config.yaml.example"
install -m 0644 "$examples/mcp.yaml.example" "$stage/mcp.yaml.example"

display_version="${version#v}"

cat >"$stage/omega.desktop" <<'ENTRY'
[Desktop Entry]
Type=Application
Name=omega
Comment=omega desktop - the agent's window
Exec=@EXEC@ desktop
Icon=omega
Terminal=false
Categories=Development;Utility;
StartupWMClass=omega
ENTRY

cat >"$stage/install.sh" <<'INSTALL'
#!/bin/sh
# omega desktop installer: run it from the extracted folder.
set -eu

src=$(cd "$(dirname "$0")" && pwd)
data="${OMEGA_INSTALL_DIR:-${XDG_DATA_HOME:-$HOME/.local/share}/omega}"
bin="${XDG_BIN_HOME:-$HOME/.local/bin}"
share="${XDG_DATA_HOME:-$HOME/.local/share}"
apps="$share/applications"
icons="$share/icons/hicolor/256x256/apps"

mkdir -p "$data" "$bin" "$apps" "$icons"
install -m 0755 "$src/omega" "$data/omega"
install -m 0755 "$src/uninstall.sh" "$data/uninstall.sh"
install -m 0644 "$src/omega.png" "$data/omega.png"
for f in "$src"/*.example; do install -m 0644 "$f" "$data/"; done

ln -sf "$data/omega" "$bin/omega"
install -m 0644 "$src/omega.png" "$icons/omega.png"
sed "s|@EXEC@|$data/omega|" "$src/omega.desktop" >"$apps/omega.desktop"
command -v update-desktop-database >/dev/null 2>&1 && update-desktop-database "$apps" >/dev/null 2>&1 || true
command -v gtk-update-icon-cache >/dev/null 2>&1 && gtk-update-icon-cache -q -t "$share/icons/hicolor" >/dev/null 2>&1 || true

echo "omega desktop @@VERSION@@ installed in $data"
echo "app menu: omega    terminal: $bin/omega desktop"
echo "First run: $bin/omega setup (a desktop launch opens the wizard in a terminal), then omega desktop"
INSTALL
sed -i "s|@@VERSION@@|$display_version|" "$stage/install.sh"

cat >"$stage/uninstall.sh" <<'UNINSTALL'
#!/bin/sh
# omega desktop uninstaller: removes the link, the menu entry, the icon and the tree.
set -eu

data="${OMEGA_INSTALL_DIR:-${XDG_DATA_HOME:-$HOME/.local/share}/omega}"
bin="${XDG_BIN_HOME:-$HOME/.local/bin}"
share="${XDG_DATA_HOME:-$HOME/.local/share}"

if [ -L "$bin/omega" ] && [ "$(readlink "$bin/omega")" = "$data/omega" ]; then
	rm -f "$bin/omega"
fi
rm -f "$share/applications/omega.desktop"
rm -f "$share/icons/hicolor/256x256/apps/omega.png"
rm -rf "$data"
echo "omega desktop uninstalled"
UNINSTALL

cat >"$stage/INSTALL.md" <<DOC
# omega desktop @@VERSION@@ (linux/$arch)

1. Extract: \`tar xzf $name.tar.gz\`
2. Install: \`./$name/install.sh\` (copies to \`~/.local/share/omega\`, links
   \`~/.local/bin/omega\`, adds the app-menu entry) - or run \`./$name/omega desktop\`
   straight from the extracted folder.
3. First run opens the setup wizard in a terminal; after that the window starts the
   agent itself when none answers on \`server.port\`.

Needs a graphical session (X11 or Wayland) and \`libwebkit2gtk-4.1\` / \`libgtk-3\`
installed - both are in the default install on desktop distros. Uninstall with
\`./$name/uninstall.sh\`.
DOC
sed -i "s|@@VERSION@@|$display_version|" "$stage/INSTALL.md"

rm -f "$tarball"
tar -C "$outdir" -czf "$tarball" "$name"
echo "packaged $tarball"
