#!/usr/bin/env bash
set -uo pipefail

# lane-rebuild.sh - rebuild the dev lane, and prove the pair before the swap.
#
# Why: the lane binary was rebuilt by hand with a plain `go build`. The result is a
# console program, so a double-click opened the terminal instead of the window, and
# nothing checked the kind of the program afterwards. The rebuild is one script now,
# and the check runs before anything in bin/ is replaced.
#
# The fixed order. Each step prints one line; the last line is `done` or `stop: why`.
#   1 stop the lane only - the omega image that listens on the port from under bin/
#   2 build the window program (GUI subsystem) into the throwaway folder, regenerating
#     the gitignored icon resource object beside cmd/omega first
#   3 build the console twin (console subsystem) into the same folder
#   4 check the pair there: each image's icon group and subsystem read from its PE
#     header, and the version each image prints. A failure replaces nothing and
#     restarts the old lane.
#   5 replace bin/omega.exe and bin/omega.com
#   6 start the lane through the scheduled task
#   7 poll /health until it answers and its version equals the checkout's
#
# The script builds from the current checkout and changes no code: the caller decides
# which code is checked out. It writes nothing outside bin/, the staging folder and the
# gitignored icon resource object in cmd/omega that the build regenerates.
#
# The lane is identified by two facts, never by its name alone: it listens on the port
# and its image sits under bin/. Every other omega process is recorded before and after
# the run and must still be running at the end.
#
# Usage:
#
#   scripts/lane-rebuild.sh [--bin <dir>] [--port <n>] [--staging <dir>]
#                           [--table <file>] [--health-url <url>] [--health-wait <s>]
#
#   --bin <dir>         the lane folder the pair is replaced in (default: <checkout>/bin)
#   --port <n>          the lane's listening port (default: 8098)
#   --staging <dir>     the throwaway output folder (default: a fresh temp dir, removed
#                       at exit; a folder the caller names is left in place)
#   --table <file>      judge a FIXTURE process table instead of the live host. Rows are
#                       pid|name|cmdline|cwd|ports, `#` starts a comment. Under a table
#                       no process is stopped and no scheduled task is started: the stop
#                       and start lines name what a live run does. Test surface only.
#   --health-url <url>  the lane's health address (default: http://127.0.0.1:<port>/health)
#   --health-wait <s>   how long to wait for that answer (default: 60)
#
# Exits 0 only on `done`.

usage() {
  sed -n '/^# Usage:/,/^# Exits 0 only/p' "$0" | sed 's/^# \{0,1\}//'
}

repo="$(cd "$(dirname "$0")/.." && pwd)"
bin="$repo/bin"
port=8098
staging=""
table=""
health_url=""
health_wait=60
task="omega-dev-lane"

while [ $# -gt 0 ]; do
  case "$1" in
  --bin | --port | --staging | --table | --health-url | --health-wait)
    [ $# -ge 2 ] || {
      echo "lane-rebuild: $1 needs a value" >&2
      exit 2
    }
    case "$1" in
    --bin) bin=$2 ;;
    --port) port=$2 ;;
    --staging) staging=$2 ;;
    --table) table=$2 ;;
    --health-url) health_url=$2 ;;
    --health-wait) health_wait=$2 ;;
    esac
    shift
    ;;
  -h | --help)
    usage
    exit 0
    ;;
  *)
    echo "lane-rebuild: unknown argument: $1" >&2
    usage >&2
    exit 2
    ;;
  esac
  shift
done

stop() {
  echo "stop: $*"
  exit 1
}
say() { echo "$1/7 $2"; }
note() { echo "    $*"; }

case "$(uname -s)" in
MINGW* | MSYS* | CYGWIN*) ;;
*) stop "the window program is a PE image and this host is $(uname -s)" ;;
esac

py=""
for cand in "${LANE_REBUILD_PYTHON:-}" python3 python; do
  [ -n "$cand" ] || continue
  if command -v "$cand" >/dev/null 2>&1; then
    py="$cand"
    break
  fi
done
[ -n "$py" ] || stop "no python interpreter found (set LANE_REBUILD_PYTHON)"
command -v curl >/dev/null 2>&1 || stop "curl is missing: the health answer needs it"
command -v netstat >/dev/null 2>&1 || stop "netstat is missing: the lane listener needs it"

# A path handed to a native interpreter must be Windows-visible: MSYS /tmp is not.
winpath() {
  if command -v cygpath >/dev/null 2>&1; then
    cygpath -m "$1"
  else
    printf '%s\n' "$1"
  fi
}

[ -d "$bin" ] || stop "the lane folder does not exist: $bin"
if [ -n "$table" ]; then
  [ -f "$table" ] || stop "fixture table not found: $table"
fi

own_staging=0
if [ -z "$staging" ]; then
  staging="$(winpath "$(mktemp -d "${TMPDIR:-/tmp}/lane-rebuild.XXXXXX")")" ||
    stop "cannot create a staging folder under ${TMPDIR:-/tmp}"
  own_staging=1
else
  mkdir -p "$staging" || stop "cannot create the staging folder: $staging"
fi
if [ "$own_staging" -eq 1 ]; then
  trap 'rm -rf -- "$staging" 2>/dev/null || true' EXIT
fi

[ -n "$health_url" ] || health_url="http://127.0.0.1:$port/health"

# The version is the one build.sh stamps: <nearest tag>-<8 chars of HEAD>.
tag="$(git -C "$(winpath "$repo")" describe --tags --abbrev=0 2>/dev/null || true)"
short="$(git -C "$(winpath "$repo")" rev-parse --short=8 HEAD 2>/dev/null || true)"
if [ -n "$tag" ] && [ -n "$short" ]; then
  version="$tag-$short"
else
  version=dev
fi

cat >"$staging/probe.py" <<'PY'
"""lane-rebuild probe: name the lane process, and record the omega process list.

The lane is one process, named by two facts: it listens on the asked port and its
image sits under the asked folder. A listener that is not that omega image is
reported as OTHER, so the caller stops nothing it cannot name.

Live mode reads the process table from kernel32 (toolhelp snapshot) and each
candidate's command line and current directory from its own PEB. wmic is dead on
this host build and powershell is blocked in cron, so neither can be the source;
plain `ps` misses Windows pids. Fixture mode judges a table instead, so the test
suite never touches a real process.
"""

import argparse
import ctypes
import os
import re
import sys

OMEGA_NAMES = ("omega.exe", "omega.com", "omega")


def norm(path):
  return (path or "").replace("\\", "/")


def tokens(cmdline):
  out = []
  for raw in (cmdline or "").split():
    tok = raw.strip("\"'").strip()
    if tok:
      out.append(tok)
  return out


def image_of(cmdline, cwd):
  """The image path the process runs, resolved against its current directory."""
  toks = tokens(cmdline)
  if not toks:
    return ""
  img = toks[0]
  if not re.match(r"^[A-Za-z]:", img) and not img.startswith("\\\\"):
    img = norm(cwd).rstrip("/") + "/" + img
  return img


def under(folder, path):
  """<path> is <folder> or sits under it; case and separator blind."""
  want = norm(folder).rstrip("/").lower()
  here = norm(path).lower()
  if not want or not here:
    return False
  return here == want or here.startswith(want + "/")


# ---------------------------------------------------------------- fixture table

def table_rows(path):
  rows = []
  with open(path, "r", encoding="utf-8", errors="replace") as handle:
    for line in handle:
      line = line.rstrip("\r\n")
      if not line.strip() or line.lstrip().startswith("#"):
        continue
      cells = line.split("|")
      if len(cells) < 4:
        sys.stderr.write("lane-rebuild: fixture row needs 4 fields: %s\n" % line)
        continue
      pid = cells[0].strip()
      ports = []
      if len(cells) > 4 and cells[4].strip():
        ports = [int(p) for p in cells[4].replace(",", " ").split() if p.isdigit()]
      rows.append(
        {
          "pid": int(pid) if pid.isdigit() else 0,
          "name": cells[1].strip(),
          "cmdline": cells[2].strip(),
          "cwd": cells[3].strip(),
          "ports": ports,
        }
      )
  return rows


# --------------------------------------------------------------- live processes

def win32():
  """(snapshot, identity) over kernel32/ntdll: pids and each process's own PEB."""
  import ctypes.wintypes as wintypes

  k32 = ctypes.WinDLL("kernel32", use_last_error=True)
  ntdll = ctypes.WinDLL("ntdll", use_last_error=True)
  TH32CS_SNAPPROCESS = 0x00000002
  PROC_QUERY_INFORMATION = 0x0400
  PROC_VM_READ = 0x0010

  class PROCESSENTRY32W(ctypes.Structure):
    _fields_ = [
      ("dwSize", wintypes.DWORD),
      ("cntUsage", wintypes.DWORD),
      ("th32ProcessID", wintypes.DWORD),
      ("th32DefaultHeapID", ctypes.POINTER(ctypes.c_ulong)),
      ("th32ModuleID", wintypes.DWORD),
      ("cntThreads", wintypes.DWORD),
      ("th32ParentProcessID", wintypes.DWORD),
      ("pcPriClassBase", ctypes.c_long),
      ("dwFlags", wintypes.DWORD),
      ("szExeFile", wintypes.WCHAR * 260),
    ]

  class PROCESS_BASIC_INFORMATION(ctypes.Structure):
    _fields_ = [
      ("Reserved1", ctypes.c_void_p),
      ("PebBaseAddress", ctypes.c_void_p),
      ("Reserved2", ctypes.c_void_p * 2),
      ("UniqueProcessId", ctypes.c_void_p),
      ("Reserved3", ctypes.c_void_p),
    ]

  def snapshot():
    snap = k32.CreateToolhelp32Snapshot(TH32CS_SNAPPROCESS, 0)
    ent = PROCESSENTRY32W()
    ent.dwSize = ctypes.sizeof(ent)
    rows = []
    if not k32.Process32FirstW(snap, ctypes.byref(ent)):
      k32.CloseHandle(snap)
      return rows
    while True:
      rows.append((ent.th32ProcessID, ent.th32ParentProcessID, ent.szExeFile))
      if not k32.Process32NextW(snap, ctypes.byref(ent)):
        break
    k32.CloseHandle(snap)
    return rows

  def read_mem(handle, addr, size):
    buf = ctypes.create_string_buffer(size)
    got = ctypes.c_size_t(0)
    if not k32.ReadProcessMemory(handle, ctypes.c_void_p(addr), buf, size, ctypes.byref(got)):
      return None
    return buf.raw[: got.value]

  def read_ustr(handle, addr):
    """A UNICODE_STRING at addr: {USHORT len, USHORT max, DWORD pad, PVOID buf}."""
    raw = read_mem(handle, addr, 16)
    if not raw:
      return None
    length = int.from_bytes(raw[0:2], "little")
    bufptr = int.from_bytes(raw[8:16], "little")
    if length == 0:
      return ""
    if not bufptr:
      return None
    data = read_mem(handle, bufptr, length)
    if data is None:
      return None
    return data.decode("utf-16-le", "replace")

  def identity(pid):
    handle = k32.OpenProcess(PROC_QUERY_INFORMATION | PROC_VM_READ, False, pid)
    if not handle:
      return "", "", "OpenProcess err %d" % ctypes.get_last_error()
    try:
      pbi = PROCESS_BASIC_INFORMATION()
      ret = ctypes.c_ulong(0)
      status = ntdll.NtQueryInformationProcess(
        handle, 0, ctypes.byref(pbi), ctypes.sizeof(pbi), ctypes.byref(ret)
      )
      if status != 0:
        return "", "", "NtQueryInformationProcess %#x" % (status & 0xFFFFFFFF)
      raw = read_mem(handle, pbi.PebBaseAddress + 0x20, 8)
      if not raw:
        return "", "", "PEB->ProcessParameters unreadable"
      params = int.from_bytes(raw, "little")
      # RTL_USER_PROCESS_PARAMETERS (x64): CurrentDirectory.DosPath at 0x38,
      # CommandLine at 0x70.
      cmdline = read_ustr(handle, params + 0x70)
      cwd = read_ustr(handle, params + 0x38)
      if cmdline is None:
        return "", cwd or "", "command line unreadable"
      return cmdline, cwd or "", ""
    finally:
      k32.CloseHandle(handle)

  return snapshot, identity


def read_netstat(path):
  """pid -> listening ports, from a saved `netstat -ano`."""
  ports = {}
  if not path:
    return ports
  try:
    with open(path, "r", encoding="utf-8", errors="replace") as handle:
      for line in handle:
        parts = line.split()
        if len(parts) < 5 or parts[0].upper() != "TCP":
          continue
        if "LISTENING" not in line.upper():
          continue
        pid = parts[-1]
        if not pid.isdigit():
          continue
        local = parts[1].rsplit(":", 1)[-1]
        if local.isdigit():
          ports.setdefault(int(pid), []).append(int(local))
  except OSError:
    return {}
  return ports


def live_rows(netstat, port=0):
  snapshot, identity = win32()
  ports = read_netstat(netstat)
  snap = snapshot()
  names = {pid: (name or "") for pid, _ppid, name in snap}
  rows = []
  seen = set()
  for pid, _ppid, name in snap:
    if (name or "").lower() not in OMEGA_NAMES:
      continue
    seen.add(pid)
    cmdline, cwd, err = identity(pid)
    if err:
      cmdline = ""
    rows.append(
      {
        "pid": pid,
        "name": name,
        "cmdline": cmdline,
        "cwd": cwd,
        "ports": ports.get(pid, []),
        "omega": True,
      }
    )
  # A listener on the port that is not an omega image is still a listener. Drop it,
  # and the caller would read "no listener" and start a second serve onto a held port.
  for pid in sorted(ports):
    if pid in seen or port not in ports[pid]:
      continue
    cmdline, cwd, err = identity(pid)
    rows.append(
      {
        "pid": pid,
        "name": names.get(pid, ""),
        "cmdline": "" if err else cmdline,
        "cwd": "" if err else cwd,
        "ports": ports[pid],
        "omega": False,
      }
    )
  return rows


def main(argv):
  parser = argparse.ArgumentParser(add_help=False)
  parser.add_argument("--port", type=int, default=0)
  parser.add_argument("--bin", default="")
  parser.add_argument("--table", default="")
  parser.add_argument("--netstat", default="")
  parser.add_argument("--list", action="store_true")
  ns = parser.parse_args(argv)

  if ns.table:
    rows = table_rows(ns.table)
  else:
    if not sys.platform.startswith("win"):
      sys.stderr.write("lane-rebuild: live enumeration is a Windows probe\n")
      return 1
    rows = live_rows(ns.netstat, ns.port)

  if ns.list:
    for row in sorted(rows, key=lambda r: r["pid"]):
      # The list is the omega process proof; a foreign listener is not one of them.
      if not row.get("omega", True):
        continue
      print("PROC\t%d\t%s\t%s" % (row["pid"], row["name"], row["cmdline"]))
    return 0

  seen = set()
  for row in rows:
    if ns.port not in row["ports"] or row["pid"] in seen:
      continue
    seen.add(row["pid"])
    img = image_of(row["cmdline"], row["cwd"])
    name = os.path.basename(norm(img)).lower() if img else (row["name"] or "").lower()
    evidence = "%s (%s), listener on :%d" % (
      row["name"] or "?",
      img or "image unreadable",
      ns.port,
    )
    if name in OMEGA_NAMES and under(ns.bin, img):
      print("LANE\t%d\t%s" % (row["pid"], evidence))
    else:
      print("OTHER\t%d\t%s" % (row["pid"], evidence))
  return 0


if __name__ == "__main__":
  sys.exit(main(sys.argv[1:]))
PY

probe="$staging/probe.py"

# The omega process list, as records the run proves against.
list_omega() {
  if [ -n "$table" ]; then
    "$py" "$(winpath "$probe")" --list --table "$(winpath "$table")"
  else
    "$py" "$(winpath "$probe")" --list --netstat "$(winpath "$staging/netstat.txt")"
  fi
}

lane_decision() {
  if [ -n "$table" ]; then
    "$py" "$(winpath "$probe")" --table "$(winpath "$table")" \
      --port "$port" --bin "$(winpath "$bin")"
  else
    MSYS_NO_PATHCONV=1 netstat -ano >"$staging/netstat.txt" 2>/dev/null || :
    "$py" "$(winpath "$probe")" --netstat "$(winpath "$staging/netstat.txt")" \
      --port "$port" --bin "$(winpath "$bin")"
  fi
}

# --- 1: the lane, named by its port and its folder, and nothing else ----------

if ! list_omega >"$staging/omega-before.txt"; then
  stop "the omega process list could not be read"
fi
if ! decision="$(lane_decision)"; then
  stop "the lane listener could not be read on :$port"
fi

lane_pid=""
lane_hits=0
other_pid=""
other_evidence=""
while IFS=$'\t' read -r kind pid evidence; do
  [ -n "${kind:-}" ] || continue
  case "$kind" in
  LANE)
    lane_hits=$((lane_hits + 1))
    lane_pid="$pid"
    lane_evidence="$evidence"
    ;;
  OTHER)
    other_pid="$pid"
    other_evidence="$evidence"
    ;;
  esac
done <<<"$decision"

[ "$lane_hits" -le 1 ] || stop "$lane_hits processes listen on :$port under $bin; refusing to pick one"
[ -z "$other_pid" ] || stop "port :$port is held by pid $other_pid, which is not the lane image under $bin: $other_evidence"

if [ -n "$lane_pid" ]; then
  if [ -n "$table" ]; then
    say 1 "stop (fixture): pid $lane_pid $lane_evidence"
  else
    if ! out="$(MSYS_NO_PATHCONV=1 taskkill /F /PID "$lane_pid" 2>&1)"; then
      stop "the lane process $lane_pid did not stop: $(printf '%s' "$out" | tr -d '\r' | head -1)"
    fi
    say 1 "stop: pid $lane_pid $lane_evidence"
    n=0
    while [ "$n" -lt 30 ]; do
      held="$(MSYS_NO_PATHCONV=1 netstat -ano 2>/dev/null |
        awk -v want=":$port" '$1 == "TCP" && $2 ~ (want "$") && $4 == "LISTENING" { print $5; exit }')"
      [ -z "$held" ] && break
      sleep 1
      n=$((n + 1))
    done
    [ -z "$held" ] || stop "port :$port is still held by pid $held after the lane stopped; bin/ is untouched and the lane is down"
  fi
else
  say 1 "stop: no listener on :$port, the lane is not running"
fi

# --- 2 and 3: both programs, into the throwaway folder ------------------------

# The icon group is a PE resource object beside the package sources, and *.syso is
# gitignored: a fresh worktree or CI checkout has none until the tool writes it, so
# regenerate it before the pair builds or both lane images ship faceless.
if ! (cd "$repo" && go run ./scripts/desktopicon -syso) >"$staging/icon.log" 2>&1; then
  note "$(tr -d '\r' <"$staging/icon.log" | tail -3)"
  stop "the icon resource object did not generate; bin/ is untouched and the lane is down"
fi

build_image() { # build_image <out> <ldflags>
  local out=$1
  shift
  if ! (cd "$repo" && go build -ldflags "$*" -o "$out" ./cmd/omega) >"$staging/build.log" 2>&1; then
    note "$(tr -d '\r' <"$staging/build.log" | tail -3)"
    return 1
  fi
  [ -s "$out" ] || return 1
}

staged_window="$staging/omega.exe"
staged_twin="$staging/omega.com"

build_image "$staged_window" "-H=windowsgui -X main.omegaVersion=$version" ||
  stop "the window program did not build; bin/ is untouched and the lane is down"
say 2 "build window: $staged_window"

build_image "$staged_twin" "-X main.omegaVersion=$version" ||
  stop "the console twin did not build; bin/ is untouched and the lane is down"
say 3 "build console: $staged_twin"

# --- 4: the kind check, before anything in bin/ is touched --------------------

restart_old_lane() {
  if [ -n "$table" ]; then
    echo "restart (fixture): schtasks /run /tn $task"
    return 0
  fi
  MSYS_NO_PATHCONV=1 schtasks /run /tn "$task" >/dev/null 2>&1 ||
    echo "restart: schtasks /run /tn $task failed"
}

check_failed() {
  echo "4/7 check: $*"
  # The lane only gets a restart when this run stopped it: a lane that was down
  # stays down, and the caller reads why.
  [ -n "$lane_pid" ] && restart_old_lane
  stop "$*"
}

if ! window_kind="$(cd "$repo" && go run ./scripts/desktopicon -subsystem "$(winpath "$staged_window")" 2>&1)"; then
  check_failed "the window program is not a GUI-subsystem image: $(printf '%s' "$window_kind" | tr -d '\r' | head -1)"
fi
note "$(printf '%s' "$window_kind" | tr -d '\r' | head -1)"

if ! twin_kind="$(cd "$repo" && go run ./scripts/desktopicon -console "$(winpath "$staged_twin")" 2>&1)"; then
  check_failed "the console twin is not a console-subsystem image: $(printf '%s' "$twin_kind" | tr -d '\r' | head -1)"
fi
note "$(printf '%s' "$twin_kind" | tr -d '\r' | head -1)"

if ! window_icons="$(cd "$repo" && go run ./scripts/desktopicon -check "$(winpath "$staged_window")" 2>&1)"; then
  check_failed "the window program carries no icon mark: $(printf '%s' "$window_icons" | tr -d '\r' | head -1)"
fi
note "$(printf '%s' "$window_icons" | tr -d '\r' | head -1)"

if ! twin_icons="$(cd "$repo" && go run ./scripts/desktopicon -check "$(winpath "$staged_twin")" 2>&1)"; then
  check_failed "the console twin carries no icon mark: $(printf '%s' "$twin_icons" | tr -d '\r' | head -1)"
fi
note "$(printf '%s' "$twin_icons" | tr -d '\r' | head -1)"

for pair in "window program:$staged_window" "console twin:$staged_twin"; do
  label="${pair%%:*}"
  image="${pair#*:}"
  if ! printed="$("$image" --version 2>&1)"; then
    check_failed "the $label does not run (--version exited non-zero)"
  fi
  printed="$(printf '%s' "$printed" | tr -d '\r' | head -1)"
  [ "$printed" = "omega $version" ] ||
    check_failed "the $label prints \"$printed\", the checkout gives \"omega $version\""
done
say 4 "check: both images carry their subsystem and icon group and print omega $version"

# --- 5: the swap -------------------------------------------------------------
#
# A running image cannot be overwritten on Windows, but it can be renamed. The
# desktop application keeps bin/omega.exe mapped while the lane is rebuilt, so the
# old image moves aside, the new one lands in its place, and the old name is
# removed once no process holds it any more.

stamp="$(date +%Y%m%d%H%M%S)-$$"

replace_one() { # replace_one <new> <dst>
  local new=$1 dst=$2 old
  old="$dst.old.$stamp"
  rm -f "$dst".old.* 2>/dev/null || true
  if [ ! -e "$dst" ]; then
    cp "$new" "$dst" && cmp -s "$new" "$dst"
    return
  fi
  if mv "$dst" "$old" 2>/dev/null; then
    if cp "$new" "$dst" 2>/dev/null && cmp -s "$new" "$dst"; then
      rm -f "$old" 2>/dev/null || true
      return 0
    fi
    mv "$old" "$dst" 2>/dev/null || true
    return 1
  fi
  cp -f "$new" "$dst" 2>/dev/null && cmp -s "$new" "$dst"
}

replace_one "$staged_window" "$bin/omega.exe" ||
  stop "$bin/omega.exe could not be replaced (is another process holding it?); the lane is down"
replace_one "$staged_twin" "$bin/omega.com" ||
  stop "$bin/omega.com could not be replaced (is another process holding it?); the lane is down"
say 5 "replace: $bin/omega.exe, $bin/omega.com"

# --- 6: the scheduled task starts the lane -----------------------------------

if [ -n "$table" ]; then
  say 6 "start (fixture): schtasks /run /tn $task"
else
  if ! out="$(MSYS_NO_PATHCONV=1 schtasks /run /tn "$task" 2>&1)"; then
    stop "the scheduled task $task did not start: $(printf '%s' "$out" | tr -d '\r' | head -1)"
  fi
  say 6 "start: schtasks /run /tn $task"
fi

# --- 7: the lane answers, at the version the checkout gives ------------------

deadline=$((SECONDS + health_wait))
served=""
while [ "$SECONDS" -lt "$deadline" ]; do
  if body="$(curl -fsS --max-time 3 "$health_url" 2>/dev/null)" && [ -n "$body" ]; then
    served="$(
      printf '%s' "$body" | "$py" -c 'import json, sys
try:
    print((json.load(sys.stdin) or {}).get("version", ""))
except Exception:
    print("")'
    )"
    [ -n "$served" ] && break
  fi
  sleep 1
done
[ -n "$served" ] || stop "the lane did not answer $health_url within ${health_wait}s"
[ "$served" = "$version" ] || stop "the lane serves $served, the checkout gives $version"
say 7 "health: $health_url answers version $served"

# --- the proof: every other omega process is still running --------------------

if ! list_omega >"$staging/omega-after.txt"; then
  stop "the omega process list could not be read after the run"
fi
kept=0
gone=0
while IFS=$'\t' read -r kind pid name cmdline; do
  [ "${kind:-}" = "PROC" ] || continue
  [ "$pid" = "$lane_pid" ] && continue
  if awk -F'\t' -v want="$pid" '$1 == "PROC" && $2 == want { found = 1 } END { exit !found }' \
    "$staging/omega-after.txt"; then
    kept=$((kept + 1))
  else
    gone=$((gone + 1))
    note "gone: pid $pid $name $cmdline"
  fi
done <"$staging/omega-before.txt"

[ "$gone" -eq 0 ] || stop "$gone other omega process(es) stopped during the run"
echo "keep: $kept other omega process(es) still running"
echo "done"
exit 0
