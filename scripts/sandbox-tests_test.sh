#!/usr/bin/env bash
# sandbox-tests_test.sh - the sandbox runner's own shape checks.
#
# The runner is a host mode (stage, launch, collect) and a guest mode (run the gates,
# write the receipt) in one PowerShell script, and three properties decide whether a
# battery it reports can be trusted. Each is exercised through the real script:
#
#   A  host mode refuses what it cannot test. A missing worktree, a tree that is not an
#      omega checkout, and an unknown gate are exit 2 BEFORE anything is staged, so the
#      bench folder stays empty and no sandbox opens.
#   B  a gate failure is a failure. A guest spec whose second gate exits 7 gives a
#      nonzero exit and a receipt with ok=false and that exit code.
#   C  the receipt lands in the mapped folder and is machine-readable. receipt.json
#      parses with a plain JSON reader and names every gate, its exit code, its log
#      file and its log tail.
#
# Run: bash scripts/sandbox-tests_test.sh
# Requires: powershell.exe and python3 - the Windows lane. Elsewhere it prints SKIP,
# like the other Windows-only witnesses in this tree.

set -uo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PS1="$HERE/sandbox-tests.ps1"

pass=0
fail=0
ok() { pass=$((pass + 1)); }
bad() { fail=$((fail + 1)); echo "FAIL: $1" >&2; }

if ! command -v powershell.exe >/dev/null 2>&1; then
  echo "SKIP: no powershell.exe (this test covers the Windows sandbox door)"
  exit 0
fi
if ! command -v python3 >/dev/null 2>&1; then
  echo "SKIP: no python3 (the receipt is read as JSON here)"
  exit 0
fi

TMP="$(mktemp -d "${TMPDIR:-/tmp}/sandbox-tests.XXXXXX")"
trap 'rm -rf "$TMP"' EXIT

win() { cygpath -m "$1"; }
run_ps() { powershell.exe -NoProfile -ExecutionPolicy Bypass -File "$(win "$PS1")" "$@"; }

# receipt_checks <receipt> <out dir> <names csv> <exits csv> <true|false>
receipt_checks() {
  local line
  while IFS= read -r line; do
    case "$line" in
      PASS*) ok ;;
      FAIL*) bad "receipt: ${line#FAIL }" ;;
    esac
  done < <(python3 - "$@" <<'PY'
import json, os, sys

receipt, outdir = sys.argv[1], sys.argv[2]
names = sys.argv[3].split(",")
exits = [int(x) for x in sys.argv[4].split(",")]
want_ok = sys.argv[5] == "true"


def check(name, cond, detail=""):
    print(("PASS " if cond else "FAIL ") + name + (": " + detail if detail and not cond else ""))


try:
    doc = json.load(open(receipt, encoding="utf-8"))
except (OSError, ValueError) as exc:
    print("FAIL receipt parses as JSON: %s" % exc)
    raise SystemExit(0)

check("schema", doc.get("schema") == "omega-sandbox-tests/v1", str(doc.get("schema")))
check("ok flag", doc.get("ok") is want_ok, str(doc.get("ok")))
gates = doc.get("gates") or []
check("gate names", [g.get("name") for g in gates] == names, str([g.get("name") for g in gates]))
check("gate exit codes", [g.get("exit_code") for g in gates] == exits, str([g.get("exit_code") for g in gates]))
for gate in gates:
    log = os.path.join(outdir, str(gate.get("log") or ""))
    check("gate %s log file" % gate.get("name"), os.path.isfile(log), log)
    tail = gate.get("tail")
    check("gate %s log tail" % gate.get("name"), isinstance(tail, list) and len(tail) > 0, repr(tail)[:80])
PY
  )
}

# ---- A: host mode refuses before staging ----------------------------------

out="$(run_ps -Worktree "$(win "$TMP/missing")" -BenchRoot "$(win "$TMP/bench-missing")" 2>&1)"
rc=$?
[ "$rc" = 2 ] && ok || bad "missing worktree: exit $rc, expected 2 (output: $out)"
case "$out" in
  *"no worktree at"*) ok ;;
  *) bad "missing worktree: the refusal does not name it (output: $out)" ;;
esac
[ ! -e "$TMP/bench-missing" ] && ok || bad "missing worktree: the host staged into the bench folder anyway"

mkdir -p "$TMP/plain"
out="$(run_ps -Worktree "$(win "$TMP/plain")" -BenchRoot "$(win "$TMP/bench-plain")" 2>&1)"
rc=$?
[ "$rc" = 2 ] && ok || bad "not a checkout: exit $rc, expected 2 (output: $out)"
case "$out" in
  *"not an omega checkout"*) ok ;;
  *) bad "not a checkout: the refusal does not name go.mod (output: $out)" ;;
esac

mkdir -p "$TMP/tree" "$TMP/bench-gates"
printf 'module sandbox-test\n' >"$TMP/tree/go.mod"
out="$(run_ps -Worktree "$(win "$TMP/tree")" -BenchRoot "$(win "$TMP/bench-gates")" -Gates go-vet,nope 2>&1)"
rc=$?
[ "$rc" = 2 ] && ok || bad "unknown gate: exit $rc, expected 2 (output: $out)"
case "$out" in
  *"unknown gate 'nope'"*) ok ;;
  *) bad "unknown gate: the refusal does not name it (output: $out)" ;;
esac
[ ! -e "$TMP/bench-gates/sandbox-tests" ] && ok \
  || bad "unknown gate: staging began before the gate list was validated"

# ---- B/C: guest mode, a red gate and its receipt -------------------------

BENCH="$TMP/bench-guest"
OUT_RED="$BENCH/out/red"
mkdir -p "$BENCH/sandbox-tests" "$OUT_RED"
cat >"$BENCH/sandbox-tests/pending.json" <<EOF
{
  "schema": "omega-sandbox-tests/v1",
  "run": "red",
  "worktree": "C:/omega",
  "head": "0123456789abcdef",
  "dirty_files": 0,
  "tree": "$(win "$TMP/tree")",
  "out": "$(win "$OUT_RED")",
  "gates": [
    { "name": "ok", "file": "cmd.exe", "args": ["/c", "exit", "0"], "dir": "" },
    { "name": "red", "file": "cmd.exe", "args": ["/c", "exit", "7"], "dir": "" }
  ]
}
EOF
out="$(run_ps -Guest -SpecFile "$(win "$BENCH/sandbox-tests/pending.json")" 2>&1)"
rc=$?
[ "$rc" = 1 ] && ok || bad "red gate: guest exit $rc, expected 1 (output: $out)"
case "$out" in
  *"exit 7"*) ok ;;
  *) bad "red gate: the transcript does not name the failing exit code (output: $out)" ;;
esac
receipt_checks "$(win "$OUT_RED/receipt.json")" "$(win "$OUT_RED")" "ok,red" "0,7" false

# ---- C: the all-green shape, and the smoke handover when no spec is pending

OUT_GREEN="$BENCH/out/green"
mkdir -p "$OUT_GREEN"
cat >"$BENCH/sandbox-tests/green.json" <<EOF
{
  "schema": "omega-sandbox-tests/v1",
  "run": "green",
  "worktree": "C:/omega",
  "head": "0123456789abcdef",
  "dirty_files": 0,
  "tree": "$(win "$TMP/tree")",
  "out": "$(win "$OUT_GREEN")",
  "gates": [
    { "name": "only", "file": "cmd.exe", "args": ["/c", "exit", "0"], "dir": "" }
  ]
}
EOF
out="$(run_ps -Guest -SpecFile "$(win "$BENCH/sandbox-tests/green.json")" 2>&1)"
rc=$?
[ "$rc" = 0 ] && ok || bad "green gate: guest exit $rc, expected 0 (output: $out)"
receipt_checks "$(win "$OUT_GREEN/receipt.json")" "$(win "$OUT_GREEN")" "only" "0" true

BENCH_SMOKE="$TMP/bench-smoke"
mkdir -p "$BENCH_SMOKE/sandbox-tests"
cat >"$BENCH_SMOKE/sandbox-smoke.ps1" <<'EOF'
Set-Content -Path (Join-Path $PSScriptRoot 'smoke-ran.txt') -Value 'smoke'
exit 0
EOF
out="$(run_ps -Guest -SpecFile "$(win "$BENCH_SMOKE/sandbox-tests/pending.json")" 2>&1)"
rc=$?
[ "$rc" = 0 ] && ok || bad "no spec: guest exit $rc, expected 0 (output: $out)"
[ -f "$BENCH_SMOKE/smoke-ran.txt" ] && ok \
  || bad "no spec: the guest did not hand over to sandbox-smoke.ps1 (output: $out)"

echo "sandbox-tests_test: $pass ok, $fail fail"
[ "$fail" -eq 0 ]
