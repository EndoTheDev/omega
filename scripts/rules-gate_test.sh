#!/usr/bin/env bash
set -uo pipefail

# rules-gate_test.sh - fixture and census tests for scripts/rules-gate.sh.
# Run: bash scripts/rules-gate_test.sh
#
# Two halves: a scratch fixture tree proves the four shapes, the three verdict
# lines and the summary arithmetic; the committed seed table is pinned row by
# row so a later edit cannot silently drop a census rule or a shape bucket.

HERE="$(cd "$(dirname "$0")" && pwd)"
GATE="$HERE/rules-gate.sh"
TABLE="$HERE/rules.table.tsv"

pass=0
fail=0
ok() { pass=$((pass + 1)); }
bad() { fail=$((fail + 1)); echo "FAIL: $1" >&2; }

root="$(mktemp -d "${TMPDIR:-/tmp}/rules-gate.XXXXXX")" || {
  echo "rules-gate_test: mktemp -d failed under '${TMPDIR:-/tmp}'" >&2
  exit 1
}
trap 'rm -rf "$root"' EXIT

mkdir -p "$root/tree"
printf 'clean line\n' >"$root/tree/fresh.txt"
printf 'stale_marker here\n' >"$root/tree/marker.txt"

# Fixture rows: 6 clean, 4 stale, 3 skips (a missing repo path, an absent
# hermes root, and one row the engine cannot mechanize).
cat >"$root/fixture.tsv" <<'TSV'
c1	repo	repo-grep	tree/fresh.txt	clean	clean grep row
c2	repo	file-exists	tree/fresh.txt	-	clean exists row
c3	repo	lint-text	tree/fresh.txt	clean	clean fixed row
c4	repo	repo-grep	tree	!absent_token	clean absence row
c5	repo	file-exists	tree/fresh.txt	!absent_token	clean content row
c6	repo	file-exists	tree/*.txt	-	clean glob row
s1	repo	repo-grep	tree	!stale_marker	stale grep row
s2	repo	file-exists	tree/absent.txt	-	stale exists row
s3	repo	lint-regex	tree/*.txt	^never_present$	stale regex row
s4	repo	file-exists	tree/marker.txt	!stale_marker	stale content row
k1	repo	repo-grep	nope/missing.txt	token	missing path row
k2	none	-	-	not mechanizable this pass	unmechanized row
k3	hermes	file-exists	anything.txt	-	absent hermes root row
TSV

out="$(RULES_ROOT="$root" RULES_TABLE="$root/fixture.tsv" \
  RULES_HERMES_ROOT="$root/no-hermes" RULES_VAULT_ROOT="$root/no-vault" \
  bash "$GATE" 2>&1)"
rc=$?

[ "$rc" -eq 0 ] && ok || bad "fixture run: expected exit 0 with warnings present, got $rc"

# the three stale rows warn
for id in s1 s2 s3 s4; do
  grep -q "RULE WARNING $id " <<<"$out" && ok || bad "stale row $id did not warn"
done
# the six clean rows read OK
for id in c1 c2 c3 c4 c5 c6; do
  grep -q "RULE OK $id" <<<"$out" && ok || bad "clean row $id did not read OK"
done
# skips: a missing repo path, an absent hermes root, an unmechanized row
grep -q "RULE SKIP k1 path absent: nope/missing.txt" <<<"$out" && ok \
  || bad "missing path row did not skip with its path in the reason"
grep -q "RULE SKIP k2 " <<<"$out" && ok || bad "target=none row did not skip"
grep -q "RULE SKIP k3 " <<<"$out" && ok || bad "absent hermes root row did not skip"

# summary arithmetic matches the fixture row count
summary="$(grep '^RULE SUMMARY ' <<<"$out")"
rows="$(grep -cv '^#' "$root/fixture.tsv")"
nok=$(sed -n 's/.*ok=\([0-9]*\).*/\1/p' <<<"$summary")
nwarn=$(sed -n 's/.*warning=\([0-9]*\).*/\1/p' <<<"$summary")
nskip=$(sed -n 's/.*skip=\([0-9]*\).*/\1/p' <<<"$summary")
[ -n "$nok" ] && [ -n "$nwarn" ] && [ -n "$nskip" ] && ok \
  || bad "summary line unreadable: '$summary'"
[ $((nok + nwarn + nskip)) -eq "$rows" ] && ok \
  || bad "summary does not add up: ok=$nok warning=$nwarn skip=$nskip rows=$rows"
[ "$nok" -eq 6 ] && [ "$nwarn" -eq 4 ] && [ "$nskip" -eq 3 ] && ok \
  || bad "per-verdict counts wrong: ok=$nok warning=$nwarn skip=$nskip"

# strict mode is the phase-2 opt-in: warnings turn the exit code
strict_rc=0
RULES_STRICT=1 RULES_ROOT="$root" RULES_TABLE="$root/fixture.tsv" \
  RULES_HERMES_ROOT="$root/no-hermes" bash "$GATE" >/dev/null 2>&1 || strict_rc=$?
[ "$strict_rc" -eq 1 ] && ok || bad "RULES_STRICT did not turn warnings into exit 1 (rc=$strict_rc)"

# the run summary table lands in GITHUB_STEP_SUMMARY
sumfile="$root/summary.md"
RULES_ROOT="$root" RULES_TABLE="$root/fixture.tsv" RULES_HERMES_ROOT="$root/no-hermes" \
  GITHUB_STEP_SUMMARY="$sumfile" bash "$GATE" >/dev/null 2>&1
[ -f "$sumfile" ] && grep -q 'Rules gate' "$sumfile" && grep -q 'RULE SUMMARY' "$sumfile" \
  && grep -qE '\| s1 \|' "$sumfile" && ok \
  || bad "the markdown summary table is missing or incomplete"

# --- the committed seed table: structure, census, arithmetic ----------------

data_rows="$(grep -cv '^#' "$TABLE")"
[ "$data_rows" -eq 107 ] && ok || bad "seed table has $data_rows data rows, expected 107"

badfields="$(awk -F'\t' '!/^#/ && NF != 6 { print NR": "NF }' "$TABLE")"
[ -z "$badfields" ] && ok || bad "seed rows without 6 tab fields: $badfields"

badtarget="$(awk -F'\t' '!/^#/ && $2 !~ /^(repo|hermes|vault|none)$/ { print NR": "$2 }' "$TABLE")"
[ -z "$badtarget" ] && ok || bad "seed rows with an unknown target: $badtarget"

badshape="$(awk -F'\t' '!/^#/ && $3 !~ /^(repo-grep|lint-regex|lint-text|file-exists)$/ { print NR": "$3 }' "$TABLE")"
[ -z "$badshape" ] && ok || bad "seed rows with an unknown shape: $badshape"

dupids="$(awk -F'\t' '!/^#/ { print $1 }' "$TABLE" | sort | uniq -d)"
[ -z "$dupids" ] && ok || bad "duplicate seed ids: $dupids"

census="$(awk -F'\t' '!/^#/ { n[$3]++ } END { printf "%d/%d/%d/%d", n["repo-grep"], n["lint-text"], n["file-exists"], n["lint-regex"] }' "$TABLE")"
[ "$census" = "62/18/14/13" ] && ok || bad "census shape split drifted: $census (expected 62/18/14/13)"

# the real table always runs to completion and always adds up
realout="$(RULES_TABLE="$TABLE" RULES_HERMES_ROOT="$root/no-hermes" \
  RULES_VAULT_ROOT="$root/no-vault" bash "$GATE" 2>&1)"
real_rc=$?
[ "$real_rc" -eq 0 ] && ok || bad "the real seed table did not exit 0 (rc=$real_rc)"
real_summary="$(grep '^RULE SUMMARY ' <<<"$realout")"
rk=$(sed -n 's/.*ok=\([0-9]*\).*/\1/p' <<<"$real_summary")
rw=$(sed -n 's/.*warning=\([0-9]*\).*/\1/p' <<<"$real_summary")
rs=$(sed -n 's/.*skip=\([0-9]*\).*/\1/p' <<<"$real_summary")
[ $((rk + rw + rs)) -eq 107 ] && ok \
  || bad "the real run does not cover all 107 rows: '$real_summary'"

echo
echo "rules-gate_test: $pass ok, $fail fail"
[ "$fail" -eq 0 ]
