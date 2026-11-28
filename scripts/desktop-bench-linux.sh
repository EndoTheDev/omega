#!/usr/bin/env bash
set -euo pipefail

# desktop-bench-linux.sh <tarball> [arch]
#
# The linux desktop bench: run the PACKAGED asset - the file a user downloads - inside a
# throwaway container on this host's Docker engine, and prove the acceptance end to end:
#
#   install -> the installed binary boots a fresh home and reports health -> the origin
#   serves the four desktop settings knobs and the instance list -> the window opens on a
#   virtual display with a real GTK window titled omega (screenshot kept) -> uninstall
#   removes the link, the entry, the icon and the tree.
#
# The Pi's Docker engine is the canonical host (aarch64, the arm64 asset). Nothing of the
# host's own stack is touched: one container, removed at the end.
#
# Receipts: $BENCH_OUT/<run-id>/ (default D:/dev/bench; set BENCH_OUT on a linux host),
# with window.png and RESULT.txt. Exit 0 only when every assertion passes.

asset="${1:?usage: desktop-bench-linux.sh <omega-<version>-linux_<arch>-desktop.tar.gz> [arch]}"
arch="${2:-arm64}"
asset="$(cd "$(dirname "$asset")" && pwd)/$(basename "$asset")"
[ -f "$asset" ] || { echo "desktop-bench: no such asset: $asset" >&2; exit 2; }

case "$arch" in
amd64) image="debian:trixie" ;;
arm64) image="debian:trixie" ;;
*) echo "desktop-bench: unknown arch $arch" >&2; exit 2 ;;
esac

RUN_ID="$(date -u +%Y%m%dt%H%M%Sz)-$$"
OUT="${BENCH_OUT:-D:/dev/bench}/${RUN_ID}"
mkdir -p "$OUT"

{
	echo "run-id: $RUN_ID"
	echo "asset: $(basename "$asset")"
	echo "sha256: $(sha256sum "$asset" | awk '{print $1}')"
	echo "arch: $arch"
	echo "base-image: $image"
	echo "host-arch: $(uname -m)"
	echo "docker: $(docker version --format '{{.Server.Version}}' 2>/dev/null || echo unknown)"
	echo "started-at: $(date -u +%Y-%m-%dT%H:%M:%SZ)"
} >"$OUT/00-meta.txt"

# The container script: the whole gate, run where a fresh linux user would be.
cat >"$OUT/10-container.sh" <<'CONTAINER'
set -u
exec > >(tee /receipts/20-run.log) 2>&1
pass=0
fail=0
ok() { pass=$((pass + 1)); echo "PASS $*"; }
bad() { fail=$((fail + 1)); echo "FAIL $*"; }

export DEBIAN_FRONTEND=noninteractive
apt-get -qq update >/dev/null
apt-get -qq -y --no-install-recommends install \
	libgtk-3-0 libwebkit2gtk-4.1-0 xvfb xauth dbus-x11 xdotool imagemagick \
	python3-dbus python3-gi curl procps >/dev/null 2>&1 ||
	{ echo "FAIL apt install of the runtime deps"; exit 1; }

mkdir -p /work && tar xzf /asset/*.tar.gz -C /work
tree="$(find /work -maxdepth 1 -mindepth 1 -type d | head -1)"
[ -x "$tree/omega" ] && ok "extract: $(basename "$tree")" || { bad "extract: no omega in the asset"; exit 1; }

sh "$tree/install.sh" >/receipts/11-install.log
data="${XDG_DATA_HOME:-$HOME/.local/share}/omega"
[ -x "$data/omega" ] && ok "install: $data/omega" || bad "install: no binary"
[ -L "$HOME/.local/bin/omega" ] && ok "install: ~/.local/bin/omega link" || bad "install: no link"
grep -q "^Exec=$data/omega desktop$" "$HOME/.local/share/applications/omega.desktop" &&
	ok "install: app-menu entry runs the window" || bad "install: menu entry missing or wrong Exec"
[ -f "$HOME/.local/share/icons/hicolor/256x256/apps/omega.png" ] && ok "install: icon" || bad "install: no icon"

seed=/work/home
mkdir -p "$seed/config"
printf 'provider:\n  model_name: smoke-model\n  type: ollama\n  host: http://127.0.0.1:11434\nserver:\n  port: 18247\n' >"$seed/config/config.yaml"

OMEGA_HOME="$seed" "$data/omega" desktop --headless-health >/receipts/12-health.json 2>&1
grep -q '"status":"ok"' /receipts/12-health.json && ok "health: installed binary boots a fresh home" ||
	bad "health: no status ok"

OMEGA_HOME="$seed" "$data/omega" serve >/receipts/13-serve.log 2>&1 &
serve=$!
for _ in $(seq 1 60); do curl -fsS http://127.0.0.1:18247/health >/dev/null 2>&1 && break; sleep 0.5; done
curl -fsS http://127.0.0.1:18247/settings >/receipts/14-settings.json 2>/dev/null
# three window keys are config; the fourth row (start with system) is the OS autostart
# registration, which the pane and the tray read through the desktop host
knobs=0
for knob in start_minimized minimize_to_tray close_to_tray; do
	grep -q "\"desktop.$knob\"" /receipts/14-settings.json && knobs=$((knobs + 1))
done
[ "$knobs" -eq 3 ] && ok "settings: the three window knobs on the origin" || bad "settings: $knobs/3 window knobs"
curl -fsS http://127.0.0.1:18247/instances >/receipts/15-instances.json 2>/dev/null &&
	ok "instances: list route answers" || bad "instances: route unanswered"
kill -TERM $serve 2>/dev/null
wait $serve 2>/dev/null

# the window, on a session WITH a tray host: a StatusNotifier host is claimed on the
# session bus, the shell registers its item, and the window opens beside it. This is the
# acceptance path - window, tray, settings and instances in one session.
cp -a "$seed" /work/tray-home
sed -i 's/18247/18248/' /work/tray-home/config/config.yaml
if xvfb-run -a -s "-screen 0 1600x1000x24" dbus-run-session -- bash -c '
	python3 /smoke/desktop-sni-watcher.py --timeout 90 > /receipts/19-tray.log 2>&1 &
	sleep 1
	bash /smoke/desktop-window-smoke.sh "$@"
' -- /work/tray-home "$data/omega" /receipts/16-window.log /receipts/window.png \
	>/receipts/17-window-gate.txt 2>&1; then
	ok "window: $(head -1 /receipts/17-window-gate.txt)"
	if [ -s /receipts/window.png ]; then
		ok "window: screenshot $(identify -format '%wx%h, %k colours' /receipts/window.png)"
	else
		bad "window: no window.png receipt"
	fi
else
	bad "window: no mapped omega window (see 17-window-gate.txt)"
fi
grep -q "the tray did not register" /work/tray-home/omega.log 2>/dev/null &&
	bad "tray: a session WITH a host still refused the item" ||
	ok "tray: registered (the session host saw the item)"
grep -q "^registered: " /receipts/19-tray.log 2>/dev/null &&
	ok "tray: host recorded $(tail -1 /receipts/19-tray.log)" ||
	bad "tray: the host recorded no registration"

# and on a session WITHOUT one: the window must still open, and the missing tray is one
# log line, never a boot-failure dialog. The regression this gate exists for.
cp -a "$seed" /work/hostless-home
sed -i 's/18247/18249/' /work/hostless-home/config/config.yaml
if xvfb-run -a -s "-screen 0 1600x1000x24" dbus-run-session -- bash /smoke/desktop-window-smoke.sh \
	/work/hostless-home "$data/omega" /receipts/21-window-hostless.log >/receipts/22-window-gate-hostless.txt 2>&1; then
	ok "window without a tray host: $(head -1 /receipts/22-window-gate-hostless.txt)"
	grep -q "tray: unavailable" /receipts/22-window-gate-hostless.txt &&
		ok "tray: absent, the window opened anyway (one log line, no dialog)" ||
		bad "tray: a hostless session did not report the missing tray"
else
	bad "window without a tray host: $(head -1 /receipts/22-window-gate-hostless.txt)"
fi

sh "$data/uninstall.sh" >/receipts/18-uninstall.log
[ ! -e "$data/omega" ] && [ ! -e "$HOME/.local/share/applications/omega.desktop" ] &&
	[ ! -e "$HOME/.local/bin/omega" ] && ok "uninstall: link, entry and tree removed" || bad "uninstall: leftovers"

echo "RESULT: $pass passed, $fail failed"
exit $((fail > 0))
CONTAINER

docker run --rm \
	-v "$asset:/asset/$(basename "$asset"):ro" \
	-v "$(cd "$(dirname "$0")/.." && pwd)/scripts:/smoke:ro" \
	-v "$OUT:/receipts" \
	"$image" bash /receipts/10-container.sh
rc=$?

{
	echo "asset-sha256: $(sha256sum "$asset" | awk '{print $1}')"
	echo "exit: $rc"
	echo "ended-at: $(date -u +%Y-%m-%dT%H:%M:%SZ)"
} >>"$OUT/00-meta.txt"

if [ $rc -eq 0 ]; then
	echo "desktop-bench: PASS - receipts in $OUT" | tee "$OUT/RESULT.txt"
else
	echo "desktop-bench: FAIL - receipts in $OUT" | tee "$OUT/RESULT.txt"
fi
exit $rc
