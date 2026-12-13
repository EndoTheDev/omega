#!/usr/bin/env bash
set -uo pipefail

# agents-rule-length_test.sh - the teeth of scripts/agents-rule-length.py.
# Run: bash scripts/agents-rule-length_test.sh
# The shipped AGENTS.md passes. A 51-word rule exits 1 with one line. A long
# "- " line inside a fenced block is not a rule. A table row is not a rule.
# A missing path exits 2 with one clear line, never a traceback.

HERE="$(cd "$(dirname "$0")" && pwd)"
# A native interpreter cannot open an MSYS /d/... path, so hand it the native
# spelling of the two files it must read. POSIX hosts pass the path through.
native_path() { (cd "$1" 2>/dev/null && pwd -W 2>/dev/null) || printf '%s\n' "$1"; }
SUT="$(native_path "$HERE")/agents-rule-length.py"
AGENTS="$(native_path "$HERE/..")/AGENTS.md"

# The interpreter is discovered the way rules-liveness.sh does it, so the check
# runs on the CI runner (python3) and on this host (python).
PY=""
for cand in "${AGENTS_RULE_LENGTH_PYTHON:-}" python3 python; do
	[ -n "$cand" ] || continue
	if command -v "$cand" >/dev/null 2>&1; then
		PY="$(command -v "$cand")"
		break
	fi
done
if [ -z "$PY" ]; then
	echo "agents-rule-length_test: no python3 and no python on PATH" >&2
	exit 1
fi

pass=0
fail=0
ok() { pass=$((pass + 1)); }
bad() { fail=$((fail + 1)); echo "FAIL: $1" >&2; }

# A native interpreter cannot open an MSYS /tmp path, so the fixtures live at a
# native path.
root="$(mktemp -d "${TMPDIR:-/tmp}/rule-length.XXXXXX")" || {
	echo "agents-rule-length_test: mktemp -d failed under '${TMPDIR:-/tmp}'" >&2
	exit 1
}
trap 'rm -rf "$root"' EXIT
root="$(cd "$root" && pwd -W 2>/dev/null || pwd)"

# words <n>: n synthetic words, space separated
words() {
	local i out=""
	for i in $(seq 1 "$1"); do out="$out w$i"; done
	printf '%s' "${out# }"
}

# --- the shipped file passes -------------------------------------------------
OUT="$("$PY" "$SUT" "$AGENTS" 2>&1)"
RC=$?
[ "$RC" -eq 0 ] && ok || bad "the shipped AGENTS.md must pass, exit $RC: $OUT"
grep -qE 'agents-rule-length: [0-9]+ rules, 0 above the limit of 50 words' <<<"$OUT" \
	&& ok || bad "the summary line is wrong: $OUT"

# --- a 51-word rule fails ----------------------------------------------------
fx="$root/one.md"
printf '%s\n' "# rules" > "$fx"
printf -- '- **Too long.** %s\n' "$(words 49)" >> "$fx"
OUT="$("$PY" "$SUT" "$fx" 2>&1)"
RC=$?
[ "$RC" -eq 1 ] && ok || bad "a 51-word rule must exit 1, got $RC: $OUT"
grep -qF '51 words (limit 50)' <<<"$OUT" && ok || bad "the failing rule must name its word count: $OUT"
[ "$(grep -c 'words (limit' <<<"$OUT")" -eq 1 ] && ok || bad "one failure line per rule expected: $OUT"

# --- a fenced block is not a rule -------------------------------------------
fx="$root/fence.md"
printf '%s\n' "# rules" > "$fx"
printf '%s\n' '```bash' >> "$fx"
printf -- '- %s\n' "$(words 60)" >> "$fx"
printf '%s\n' '```' >> "$fx"
OUT="$("$PY" "$SUT" "$fx" 2>&1)"
RC=$?
[ "$RC" -eq 0 ] && ok || bad "a long line inside a fence must not fail, exit $RC: $OUT"
grep -qF '0 rules, 0 above the limit' <<<"$OUT" && ok || bad "a fenced line must not count as a rule: $OUT"

# --- a table row is not a rule ---------------------------------------------
fx="$root/table.md"
printf '%s\n' "# rules" > "$fx"
printf '| %s |\n' "$(words 60)" >> "$fx"
OUT="$("$PY" "$SUT" "$fx" 2>&1)"
RC=$?
[ "$RC" -eq 0 ] && ok || bad "a long table row must not fail, exit $RC: $OUT"

# --- --max overrides the limit ---------------------------------------------
fx="$root/short.md"
printf -- '- %s\n' "$(words 6)" > "$fx"
OUT="$("$PY" "$SUT" "$fx" --max 5 2>&1)"
RC=$?
[ "$RC" -eq 1 ] && ok || bad "--max 5 must fail a 6-word rule, got $RC: $OUT"
OUT="$("$PY" "$SUT" --max 6 "$fx" 2>&1)"
RC=$?
[ "$RC" -eq 0 ] && ok || bad "--max 6 must pass a 6-word rule, got $RC: $OUT"

# --- a missing path exits 2 with one line and no traceback ------------------
OUT="$("$PY" "$SUT" "$root/no-such-file.md" 2>&1)"
RC=$?
[ "$RC" -eq 2 ] && ok || bad "a missing path must exit 2, got $RC: $OUT"
[ "$(grep -c . <<<"$OUT")" -eq 1 ] && ok || bad "a missing path must print one line: $OUT"
grep -qF 'cannot read' <<<"$OUT" && ok || bad "the missing path must be named: $OUT"
grep -qF 'Traceback' <<<"$OUT" && bad "a missing path must never raise a traceback: $OUT" || ok

echo
echo "agents-rule-length_test: $pass ok, $fail fail"
[ "$fail" -eq 0 ]
