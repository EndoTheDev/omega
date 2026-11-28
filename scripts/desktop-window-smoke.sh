#!/usr/bin/env bash
set -euo pipefail

# desktop-window-smoke.sh <home> <omega-binary> <log> [screenshot.png]
#
# The window gate: boot the desktop against <home> on the CURRENT display and require a
# REAL omega window - mapped, and at least the window's own minimum size. Wails keeps a
# hidden 10x10 window under the same name for its instance lock; it is unmapped and must
# never satisfy this gate, or a build whose window never opened passes here.
#
# Needs xdotool. With a screenshot path the capture is part of the gate: a mapped but
# blank webview is the other way this gate can lie, so the PNG must carry more than one
# colour (imagemagick's identify).
#
# Headless hosts wrap it: `xvfb-run -a -s "-screen 0 1600x1000x24" dbus-run-session --
# scripts/desktop-window-smoke.sh ...`. A bare Xvfb session has no StatusNotifier host,
# so the tray does not register; the window must open anyway, and this gate records which
# of the two it saw.

home="${1:?usage: desktop-window-smoke.sh <home> <omega-binary> <log> [screenshot.png]}"
binary="${2:?usage: desktop-window-smoke.sh <home> <omega-binary> <log> [screenshot.png]}"
log="${3:?usage: desktop-window-smoke.sh <home> <omega-binary> <log> [screenshot.png]}"
shot="${4:-}"

# The window's own floors are 340x480 (the SPA's narrow layout, the frameless minimum);
# the gate asks for a little less, so a scale factor cannot make a real window fail.
min_width=320
min_height=400

export OMEGA_HOME="$home"
"$binary" desktop >"$log" 2>&1 &
pid=$!
trap 'kill -TERM "$pid" 2>/dev/null || true' EXIT

win=""
width=0
height=0
for _ in $(seq 1 60); do
	# --onlyvisible: mapped windows only, which is what a user sees.
	for id in $(xdotool search --onlyvisible --name '^omega$' 2>/dev/null || true); do
		geometry="$(xdotool getwindowgeometry --shell "$id" 2>/dev/null || true)"
		[ -n "$geometry" ] || continue
		w="$(printf '%s\n' "$geometry" | sed -n 's/^WIDTH=//p')"
		h="$(printf '%s\n' "$geometry" | sed -n 's/^HEIGHT=//p')"
		if [ "${w:-0}" -ge "$min_width" ] && [ "${h:-0}" -ge "$min_height" ]; then
			win="$id"
			width="$w"
			height="$h"
			break
		fi
	done
	[ -n "$win" ] && break
	if ! kill -0 "$pid" 2>/dev/null; then
		echo "the desktop exited before a window appeared" >&2
		cat "$log" >&2
		exit 1
	fi
	sleep 0.5
done

if [ -z "$win" ]; then
	echo "no mapped omega window of at least ${min_width}x${min_height} on the display within 30s" >&2
	for id in $(xdotool search --name '^omega$' 2>/dev/null || true); do
		xdotool getwindowgeometry "$id" >&2 2>&1 || true
	done
	cat "$log" >&2
	exit 1
fi

echo "window: up (${width}x${height}, id $win)"
if grep -q "the tray did not register" "$log" 2>/dev/null; then
	echo "tray: unavailable (this session has no StatusNotifier host; the window opened without it)"
else
	echo "tray: registered"
fi

if [ -n "$shot" ]; then
	command -v import >/dev/null 2>&1 || { echo "screenshot: requested but imagemagick's import is absent" >&2; exit 1; }
	# Paint follows the map: give the webview its load and a layout pass.
	sleep 3
	import -window "$win" "$shot"
	[ -s "$shot" ] || { echo "screenshot: $shot is empty" >&2; exit 1; }
	colours="$(identify -format '%k' "$shot" 2>/dev/null || echo 0)"
	if [ "${colours:-0}" -lt 8 ]; then
		echo "screenshot: $shot carries $colours colours - the webview is blank" >&2
		exit 1
	fi
	echo "screenshot: $shot ($colours colours)"
fi

exit 0
