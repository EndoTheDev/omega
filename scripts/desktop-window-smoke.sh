#!/usr/bin/env bash
set -euo pipefail

# desktop-window-smoke.sh <home> <omega-binary> <log>
#
# The window gate: boot the desktop against <home> on the CURRENT display, require a real
# GTK window titled omega, print its geometry, then close it. Needs xdotool. Headless
# hosts wrap it: `xvfb-run -a dbus-run-session -- scripts/desktop-window-smoke.sh ...`.
# A bare Xvfb session has no StatusNotifier host, so the tray registers its D-Bus object
# and is not drawn; a failing tray must never take the window with it.

home="${1:?usage: desktop-window-smoke.sh <home> <omega-binary> <log> [screenshot.png]}"
binary="${2:?usage: desktop-window-smoke.sh <home> <omega-binary> <log> [screenshot.png]}"
log="${3:?usage: desktop-window-smoke.sh <home> <omega-binary> <log> [screenshot.png]}"
shot="${4:-}"

export OMEGA_HOME="$home"
"$binary" desktop >"$log" 2>&1 &
pid=$!
trap 'kill -TERM "$pid" 2>/dev/null || true' EXIT

for _ in $(seq 1 60); do
	if win="$(xdotool search --name '^omega$' 2>/dev/null | head -1)" && [ -n "$win" ]; then
		xdotool getwindowgeometry "$win"
		echo "window: up"
		# A screenshot is the receipt a geometry line cannot give: the SPA must be
		# painted, not a blank webview. Best effort - the gate is the window itself.
		if [ -n "$shot" ] && command -v import >/dev/null 2>&1; then
			sleep 3
			import -window "$win" "$shot" 2>/dev/null || echo "screenshot: skipped" >&2
		fi
		exit 0
	fi
	if ! kill -0 "$pid" 2>/dev/null; then
		echo "the desktop exited before a window appeared" >&2
		cat "$log" >&2
		exit 1
	fi
	sleep 0.5
done

echo "no omega window on the display within 30s" >&2
cat "$log" >&2
exit 1
