#!/usr/bin/env bash
set -uo pipefail

# lane-rebuild_test.sh - the lane rebuild's decision points.
# Run: bash scripts/lane-rebuild_test.sh   (needs go: the fixtures are real PE images)
#
# The real lane on :8098 is never touched. Every case drives the script through its
# fixture process table, into a throwaway bin/ folder and a throwaway staging folder,
# against a health server the test owns. `taskkill` and `schtasks` are stubs that
# record a call: a run that reaches either one touches the host, and the case fails.
#
# K1 the good pair: both icon groups and subsystems are read from the PE headers, the
#    icon object is generated before the build, both images print the checkout's
#    version, the pair replaces the folder's copies, and the run ends `done` with no
#    real kill and no scheduled task.
# K2 a build without the GUI setting: the run stops at the check, replaces nothing,
#    names the reason, and restarts the lane it stopped on the old binary.
# K3 a foreign listener on the lane port: a process that is not the lane image stops
#    the run before any build, names the holder, replaces nothing, and starts no task.
#    Two ways: a foreign row in the fixture table, and a live python socket.
# K4 a health answer with another version than the checkout is a stop with a reason.
# K5 a port with no listener is not a failure: the run proceeds and ends `done`.
# K6 a console twin with no icon group stops at the check, replaces nothing, and
#    restarts the lane it stopped on the old binary.
# K7 a failed icon-object generation stops before the pair builds, replaces nothing,
#    notes the tool's error, and leaves the lane it stopped down.

root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root" || exit 2
script="$root/scripts/lane-rebuild.sh"

# The lane is a Windows pair: the fixtures are PE images and the script reads their
# subsystem. There is nothing to prove on another host, so the suite says so.
case "$(uname -s)" in
MINGW* | MSYS* | CYGWIN*) ;;
*)
	echo "lane-rebuild_test: the lane pair is windows-only; host is $(uname -s)" >&2
	exit 2
	;;
esac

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
has() { grep -qF -- "$2" "$1"; }
hasnt() { ! grep -qF -- "$2" "$1"; }
last() { tail -1 "$1" | tr -d '\r'; }

work="$(cygpath -m "$(mktemp -d "${TMPDIR:-/tmp}/lane-rebuild-test.XXXXXX")")" || exit 2
# bash resolves the stub PATH entries in its own form; the tools take native paths.
stub_path="$(cygpath -u "$work")/stub"
health_pid=""
cleanup() {
	[ -n "$health_pid" ] && kill "$health_pid" 2>/dev/null
	[ -n "$foreign_pid" ] && kill "$foreign_pid" 2>/dev/null
	if [ "${KEEP_WORK:-0}" = "1" ] || [ "$fail" -ne 0 ]; then
		echo "lane-rebuild_test: work dir kept: $work"
		return
	fi
	rm -rf -- "$work"
}
trap cleanup EXIT

py=""
for cand in python3 python; do
	if command -v "$cand" >/dev/null 2>&1; then
		py="$cand"
		break
	fi
done
[ -n "$py" ] || {
	echo "lane-rebuild_test: no python interpreter" >&2
	exit 2
}
go_bin="$(command -v go)" || exit 2

tag="$(git describe --tags --abbrev=0 2>/dev/null || true)"
short="$(git rev-parse --short=8 HEAD 2>/dev/null || true)"
version="$tag-$short"

# --- fixtures ---------------------------------------------------------------
# Real PE images, one per subsystem, each printing the version the script
# computes. The PE reader is the repository's own tool, built once and handed to
# the stub, so the subsystem and icon-group checks read real headers. The icon
# object is the tool's own output, linked into the marked fixtures from a
# throwaway copy of the asset path (never into the repository).

mkdir -p "$work/fixtures" "$work/src" "$work/src-noicon" "$work/stub"

(cd "$root" && "$go_bin" build -o "$work/stub/desktopicon" ./scripts/desktopicon) || {
	echo "lane-rebuild_test: the desktopicon checker did not build" >&2
	exit 2
}

(
	cd "$work" &&
		mkdir -p cmd/omega/assets &&
		cp "$root/cmd/omega/assets/omega.ico" cmd/omega/assets/omega.ico &&
		"$work/stub/desktopicon" -syso &&
		cp cmd/omega/rsrc_windows_amd64.syso "$work/src/rsrc_windows_amd64.syso"
) || {
	echo "lane-rebuild_test: the fixture icon object did not build" >&2
	exit 2
}

for dir in "$work/src" "$work/src-noicon"; do
	cat >"$dir/go.mod" <<'EOF'
module lanefixture

go 1.22
EOF
	cat >"$dir/main.go" <<'EOF'
package main

import "fmt"

var stamp = "unstamped"

func main() { fmt.Println("omega " + stamp) }
EOF
done

(
	cd "$work/src" &&
		"$go_bin" build -ldflags "-H=windowsgui -X main.stamp=$version" \
			-o "$work/fixtures/omega-window.exe" . &&
		"$go_bin" build -ldflags "-X main.stamp=$version" -o "$work/fixtures/omega-twin.exe" .
) || {
	echo "lane-rebuild_test: the marked fixture images did not build" >&2
	exit 2
}
(
	cd "$work/src-noicon" &&
		"$go_bin" build -ldflags "-H=windowsgui -X main.stamp=$version" \
			-o "$work/fixtures/omega-window-nomark.exe" . &&
		"$go_bin" build -ldflags "-X main.stamp=$version" -o "$work/fixtures/omega-twin-nomark.exe" .
) || {
	echo "lane-rebuild_test: the unmarked fixture images did not build" >&2
	exit 2
}

cat >"$work/stub/go" <<'STUB'
#!/usr/bin/env bash
set -uo pipefail
# fixture go: the desktopicon runs are the real checker; the two image builds copy
# a fixture. FIXTURE_WRONG=1 makes the window build a console image on purpose;
# FIXTURE_NOMARK_TWIN=1 makes the console twin an image with no icon group;
# FIXTURE_SYSO_FAIL=1 makes the icon-object generation fail; the -syso run is
# recorded instead of writing the repository's object (the marked fixtures already
# carry it).
if [ "${1:-}" = "run" ]; then
	shift 2
	if [ "${1:-}" = "-syso" ]; then
		if [ "${FIXTURE_SYSO_FAIL:-0}" = "1" ]; then
			echo "desktopicon: cannot write cmd/omega/rsrc_windows_amd64.syso: permission denied" >&2
			exit 1
		fi
		echo "syso" >>"$FIXTURE_STEPS"
		exit 0
	fi
	exec "$FIXTURE_CHECKER" "$@"
fi
if [ "${1:-}" = "build" ]; then
	shift
	out=""
	ldflags=""
	while [ $# -gt 0 ]; do
		case "$1" in
		-o)
			out=$2
			shift 2
			;;
		-ldflags)
			ldflags=$2
			shift 2
			;;
		*) shift ;;
		esac
	done
	src="$FIXTURE_TWIN"
	case "$ldflags" in
	*windowsgui*)
		if [ "${FIXTURE_WRONG:-0}" = "1" ]; then
			src="$FIXTURE_TWIN"
		else
			src="$FIXTURE_WINDOW"
		fi
		;;
	*)
		if [ "${FIXTURE_NOMARK_TWIN:-0}" = "1" ]; then
			src="$FIXTURE_TWIN_NOMARK"
		fi
		;;
	esac
	cp "$src" "$out"
	exit $?
fi
echo "stub go: unhandled: $*" >&2
exit 1
STUB
for tool in taskkill schtasks; do
	cat >"$work/stub/$tool" <<'STUB'
#!/usr/bin/env bash
echo "$(basename "$0") $*" >>"$FIXTURE_TRIP"
exit 0
STUB
done
chmod +x "$work/stub/go" "$work/stub/taskkill" "$work/stub/schtasks"

export FIXTURE_CHECKER="$work/stub/desktopicon"
export FIXTURE_WINDOW="$work/fixtures/omega-window.exe"
export FIXTURE_TWIN="$work/fixtures/omega-twin.exe"
export FIXTURE_TWIN_NOMARK="$work/fixtures/omega-twin-nomark.exe"
export FIXTURE_TRIP="$work/tripwire.log"
export FIXTURE_STEPS="$work/steps.log"
: >"$FIXTURE_TRIP"
: >"$FIXTURE_STEPS"

cat >"$work/health.py" <<'PY'
import json
import sys
from http.server import BaseHTTPRequestHandler, HTTPServer

version = sys.argv[1]
port = int(sys.argv[2])


class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        body = json.dumps({"status": "ok", "version": version}).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *args):
        pass


HTTPServer(("127.0.0.1", port), Handler).serve_forever()
PY

health_url=""
start_health() { # start_health <version>
	local spot n
	spot="$("$py" -c 'import socket
s = socket.socket()
s.bind(("127.0.0.1", 0))
print(s.getsockname()[1])
s.close()')" || return 1
	"$py" "$work/health.py" "$1" "$spot" &
	health_pid=$!
	health_url="http://127.0.0.1:$spot/health"
	n=0
	while [ "$n" -lt 100 ]; do
		curl -fsS --max-time 1 "$health_url" >/dev/null 2>&1 && return 0
		sleep 0.1
		n=$((n + 1))
	done
	return 1
}
stop_health() {
	[ -n "$health_pid" ] && kill "$health_pid" 2>/dev/null
	health_pid=""
}

# A live listener that is not omega-named at all: the probe must still see it.
foreign_pid=""
foreign_port=""
start_foreign_listener() {
	foreign_port="$("$py" -c 'import socket
s = socket.socket()
s.bind(("127.0.0.1", 0))
print(s.getsockname()[1])
s.close()')" || return 1
	"$py" -c 'import socket, sys, time
s = socket.socket()
s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
s.bind(("127.0.0.1", int(sys.argv[1])))
s.listen(1)
time.sleep(300)' "$foreign_port" &
	foreign_pid=$!
	local n=0
	while [ "$n" -lt 100 ]; do
		MSYS_NO_PATHCONV=1 netstat -ano 2>/dev/null |
			grep -q ":$foreign_port .*LISTENING" && return 0
		sleep 0.1
		n=$((n + 1))
	done
	return 1
}
stop_foreign_listener() {
	[ -n "$foreign_pid" ] && kill "$foreign_pid" 2>/dev/null
	foreign_pid=""
}

write_table() { # write_table <file> <bin-dir> <lane-port-line|"">
	local file=$1 where lane=$3
	where="$(cygpath -m "$2" 2>/dev/null || printf '%s\n' "$2")"
	{
		echo "# pid|name|cmdline|cwd|ports"
		[ -n "$lane" ] && echo "$lane"
		echo "2696|omega.exe|omega.exe|$where|"
		echo "777|omega.com|omega.com run --agent reviewer|C:/wt/wt_1|"
		echo "9001|omega.exe|omega.exe serve --config C:/omega-prod/config/config.yaml|C:/omega-prod|8099"
	} >"$file"
}

run_lane() { # run_lane <bin> <table> <url> [env assignment...]
	local bin=$1 table=$2 url=$3
	shift 3
	env PATH="$stub_path:$PATH" "$@" bash "$script" --bin "$bin" --table "$table" \
		--staging "$work/stage-$(basename "$bin")" --health-url "$url" --health-wait 10
}

seed_bin() { # seed_bin <dir>
	mkdir -p "$1"
	printf 'old window\n' >"$1/omega.exe"
	printf 'old console\n' >"$1/omega.com"
}

# --- K1: the good pair passes, and only the lane is stopped ------------------

bin1="$work/bin-one"
seed_bin "$bin1"
lane_line="4242|omega.exe|omega.exe serve|$(cygpath -m "$bin1")|8098"
write_table "$work/table-one.txt" "$bin1" "$lane_line"
start_health "$version" || bad "K1: the health server did not start"
run_lane "$bin1" "$work/table-one.txt" "$health_url" >"$work/k1.out" 2>&1
k1_rc=$?
stop_health

chk "K1: the run exits 0" test "$k1_rc" -eq 0
chk "K1: the last line is done" test "$(last "$work/k1.out")" = "done"
chk "K1: step 1 names the lane and its port" has "$work/k1.out" "1/7 stop (fixture): pid 4242"
chk "K1: step 1 names no other pid" bash -c '! grep -E "^1/7 " "$1" | grep -qE "\b(2696|777|9001)\b"' _ "$work/k1.out"
chk "K1: the window subsystem is read from the PE header" has "$work/k1.out" "subsystem 2 (IMAGE_SUBSYSTEM_WINDOWS_GUI)"
chk "K1: the twin subsystem is read from the PE header" has "$work/k1.out" "subsystem 3 (IMAGE_SUBSYSTEM_WINDOWS_CUI)"
chk "K1: the icon object is generated before the pair builds" has "$FIXTURE_STEPS" "syso"
chk "K1: both images carry the icon group" bash -c \
	'[ "$(grep -cF "icon group 1: 16 24 32 48 64 128 256" "$1")" -eq 2 ]' _ "$work/k1.out"
chk "K1: both images print the checkout's version" has "$work/k1.out" \
	"4/7 check: both images carry their subsystem and icon group and print omega $version"
chk "K1: the window program replaced omega.exe" cmp -s "$work/fixtures/omega-window.exe" "$bin1/omega.exe"
chk "K1: the console twin replaced omega.com" cmp -s "$work/fixtures/omega-twin.exe" "$bin1/omega.com"
chk "K1: the replace line names both programs" has "$work/k1.out" \
	"5/7 replace: $bin1/omega.exe, $bin1/omega.com"
chk "K1: every other omega process is still running" has "$work/k1.out" \
	"keep: 3 other omega process(es) still running"
chk "K1: the start line names the scheduled task" has "$work/k1.out" \
	"6/7 start (fixture): schtasks /run /tn omega-dev-lane"
chk "K1: no process was stopped for real" hasnt "$FIXTURE_TRIP" "taskkill"
chk "K1: no scheduled task was started" hasnt "$FIXTURE_TRIP" "schtasks"

# --- K2: a build without the GUI setting stops at the check -----------------

bin2="$work/bin-two"
seed_bin "$bin2"
write_table "$work/table-two.txt" "$bin2" "4242|omega.exe|omega.exe serve|$(cygpath -m "$bin2")|8098"
run_lane "$bin2" "$work/table-two.txt" "http://127.0.0.1:1/health" FIXTURE_WRONG=1 >"$work/k2.out" 2>&1
k2_rc=$?

chk "K2: the run fails" test "$k2_rc" -ne 0
chk "K2: the last line is the reason it stopped" bash -c \
	'case "$(tail -1 "$1")" in stop:*) exit 0 ;; *) exit 1 ;; esac' _ "$work/k2.out"
chk "K2: the check names the missing GUI subsystem" has "$work/k2.out" \
	"the window program is not a GUI-subsystem image"
chk "K2: the check step is the one that failed" has "$work/k2.out" "4/7 check: the window program is not a GUI-subsystem image"
chk "K2: bin/omega.exe was not replaced" has "$bin2/omega.exe" "old window"
chk "K2: bin/omega.com was not replaced" has "$bin2/omega.com" "old console"
chk "K2: the stopped lane is restarted on the old binary" has "$work/k2.out" \
	"restart (fixture): schtasks /run /tn omega-dev-lane"
chk "K2: nothing past the check ran" bash -c '! grep -qE "^5/7 " "$1"' _ "$work/k2.out"
chk "K2: no process was stopped for real" hasnt "$FIXTURE_TRIP" "taskkill"

# --- K6: a console twin with no icon group stops at the check -----------------

bin6="$work/bin-six"
seed_bin "$bin6"
write_table "$work/table-six.txt" "$bin6" "4242|omega.exe|omega.exe serve|$(cygpath -m "$bin6")|8098"
run_lane "$bin6" "$work/table-six.txt" "http://127.0.0.1:1/health" FIXTURE_NOMARK_TWIN=1 >"$work/k6.out" 2>&1
k6_rc=$?

chk "K6: the run fails" test "$k6_rc" -ne 0
chk "K6: the last line is the reason it stopped" bash -c \
	'case "$(tail -1 "$1")" in stop:*) exit 0 ;; *) exit 1 ;; esac' _ "$work/k6.out"
chk "K6: the check names the twin's missing icon mark" has "$work/k6.out" \
	"the console twin carries no icon mark"
chk "K6: the check step is the one that failed" has "$work/k6.out" \
	"4/7 check: the console twin carries no icon mark"
chk "K6: bin/omega.exe was not replaced" has "$bin6/omega.exe" "old window"
chk "K6: bin/omega.com was not replaced" has "$bin6/omega.com" "old console"
chk "K6: the stopped lane is restarted on the old binary" has "$work/k6.out" \
	"restart (fixture): schtasks /run /tn omega-dev-lane"
chk "K6: nothing past the check ran" bash -c '! grep -qE "^5/7 " "$1"' _ "$work/k6.out"
chk "K6: no process was stopped for real" hasnt "$FIXTURE_TRIP" "taskkill"

# --- K7: a failed icon-object generation stops before the pair builds --------

bin7="$work/bin-seven"
seed_bin "$bin7"
write_table "$work/table-seven.txt" "$bin7" "4242|omega.exe|omega.exe serve|$(cygpath -m "$bin7")|8098"
run_lane "$bin7" "$work/table-seven.txt" "http://127.0.0.1:1/health" FIXTURE_SYSO_FAIL=1 >"$work/k7.out" 2>&1
k7_rc=$?

chk "K7: the run fails" test "$k7_rc" -ne 0
chk "K7: the last line is the reason it stopped" bash -c \
	'case "$(tail -1 "$1")" in stop:*) exit 0 ;; *) exit 1 ;; esac' _ "$work/k7.out"
chk "K7: the stop names the failed icon object" has "$work/k7.out" \
	"stop: the icon resource object did not generate"
chk "K7: the tool's own error is noted" has "$work/k7.out" \
	"desktopicon: cannot write cmd/omega/rsrc_windows_amd64.syso"
chk "K7: nothing past the icon step ran" bash -c '! grep -qE "^(2|3|4|5|6|7)/7 " "$1"' _ "$work/k7.out"
chk "K7: bin/omega.exe was not replaced" has "$bin7/omega.exe" "old window"
chk "K7: bin/omega.com was not replaced" has "$bin7/omega.com" "old console"
chk "K7: the stopped lane stays down" bash -c '! grep -q "^restart" "$1"' _ "$work/k7.out"
chk "K7: no process was stopped for real" hasnt "$FIXTURE_TRIP" "taskkill"
chk "K7: no scheduled task was started" hasnt "$FIXTURE_TRIP" "schtasks"

# --- K3: a foreign listener on the lane port stops the run -------------------
#
# Table first: a python row holds the lane port. Live second: a python socket on a
# throwaway port, read from the real process table. Neither may build or replace.

bin3="$work/bin-three"
seed_bin "$bin3"
where3="$(cygpath -m "$bin3")"
{
	echo "# pid|name|cmdline|cwd|ports"
	echo "5150|python.exe|python.exe -m http.server|C:/tools|8098"
	echo "2696|omega.exe|omega.exe|$where3|"
	echo "777|omega.com|omega.com run --agent reviewer|C:/wt/wt_1|"
} >"$work/table-three.txt"
run_lane "$bin3" "$work/table-three.txt" "http://127.0.0.1:1/health" >"$work/k3.out" 2>&1
k3_rc=$?

chk "K3: a foreign row on the lane port stops the run" test "$k3_rc" -ne 0
chk "K3: step 1 names the foreign holder" has "$work/k3.out" \
	"stop: port :8098 is held by pid 5150, which is not the lane image under"
chk "K3: nothing was built" bash -c '! grep -qE "^(2|3|5|6)/7 " "$1"' _ "$work/k3.out"
chk "K3: bin/omega.exe was not replaced" has "$bin3/omega.exe" "old window"
chk "K3: bin/omega.com was not replaced" has "$bin3/omega.com" "old console"
chk "K3: no process was stopped for real" hasnt "$FIXTURE_TRIP" "taskkill"
chk "K3: no scheduled task was started" hasnt "$FIXTURE_TRIP" "schtasks"

# The live probe reads the real process table, so the foreign pid is not in any
# fixture row: only a listener read from netstat can name it.
bin3live="$work/bin-three-live"
seed_bin "$bin3live"
start_foreign_listener || bad "K3 live: the foreign listener did not start"
live_port=$foreign_port
env PATH="$stub_path:$PATH" bash "$script" --bin "$bin3live" --port "$live_port" \
	--staging "$work/stage-bin-three-live" \
	--health-url "http://127.0.0.1:$live_port/health" --health-wait 10 \
	>"$work/k3-live.out" 2>&1
k3live_rc=$?
# The socket's owner is the pid netstat names; a launcher shim can differ from $!.
live_seen="$(MSYS_NO_PATHCONV=1 netstat -ano 2>/dev/null |
	awk -v want=":$live_port" '$1 == "TCP" && $2 ~ (want "$") && $4 == "LISTENING" { print $5; exit }')"
stop_foreign_listener

chk "K3 live: the foreign listener stops the run" test "$k3live_rc" -ne 0
chk "K3 live: netstat named the listener" bash -c 'case "$1" in ""|*[!0-9]*) exit 1 ;; esac' _ "$live_seen"
chk "K3 live: step 1 names the live holder" has "$work/k3-live.out" \
	"stop: port :$live_port is held by pid $live_seen"
chk "K3 live: the holder's image is named" has "$work/k3-live.out" "python"
chk "K3 live: nothing was built" bash -c '! grep -qE "^(2|3|5|6)/7 " "$1"' _ "$work/k3-live.out"
chk "K3 live: bin/omega.exe was not replaced" has "$bin3live/omega.exe" "old window"
chk "K3 live: bin/omega.com was not replaced" has "$bin3live/omega.com" "old console"
chk "K3 live: no process was stopped for real" hasnt "$FIXTURE_TRIP" "taskkill"
chk "K3 live: no scheduled task was started" hasnt "$FIXTURE_TRIP" "schtasks"

# --- K4: a health answer at another version is a stop -----------------------

bin4="$work/bin-four"
seed_bin "$bin4"
write_table "$work/table-four.txt" "$bin4" "4242|omega.exe|omega.exe serve|$(cygpath -m "$bin4")|8098"
start_health "v0.0.0-deadbeef" || bad "K4: the health server did not start"
run_lane "$bin4" "$work/table-four.txt" "$health_url" >"$work/k4.out" 2>&1
k4_rc=$?
stop_health

chk "K4: the run fails" test "$k4_rc" -ne 0
chk "K4: the last line names the served version and the checkout's" has "$work/k4.out" \
	"stop: the lane serves v0.0.0-deadbeef, the checkout gives $version"
chk "K4: the run reached the start step and no further" bash -c \
	'grep -qF "6/7 start (fixture): schtasks /run /tn omega-dev-lane" "$1" && ! grep -qE "^7/7 " "$1"' _ "$work/k4.out"
chk "K4: no process was stopped for real" hasnt "$FIXTURE_TRIP" "taskkill"

# --- K5: no listener on the port is not a failure ---------------------------

bin5="$work/bin-five"
seed_bin "$bin5"
write_table "$work/table-five.txt" "$bin5" ""
start_health "$version" || bad "K5: the health server did not start"
run_lane "$bin5" "$work/table-five.txt" "$health_url" >"$work/k5.out" 2>&1
k5_rc=$?
stop_health

chk "K5: the run exits 0" test "$k5_rc" -eq 0
chk "K5: step 1 says the lane is not running" has "$work/k5.out" \
	"1/7 stop: no listener on :8098, the lane is not running"
chk "K5: no restart line for a lane this run did not stop" hasnt "$work/k5.out" "restart"
chk "K5: the last line is done" test "$(last "$work/k5.out")" = "done"

echo "lane-rebuild_test.sh: $pass passed, $fail failed"
[ "$fail" -eq 0 ]
