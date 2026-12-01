#!/usr/bin/env bash
set -uo pipefail

# rules-liveness_test.sh - fixture and census tests for scripts/rules-liveness.sh.
# Run: bash scripts/rules-liveness_test.sh
#
# A synthetic hermes root, dev checkout and git repo prove every verdict the
# pass can print; the committed table is pinned row by row so a later edit
# cannot silently drop a census row or a probe.

HERE="$(cd "$(dirname "$0")" && pwd)"
LIVE="$HERE/rules-liveness.sh"

pass=0
fail=0
ok() { pass=$((pass + 1)); }
bad() { fail=$((fail + 1)); echo "FAIL: $1" >&2; }

root="$(mktemp -d "${TMPDIR:-/tmp}/rules-liveness.XXXXXX")" || {
  echo "rules-liveness_test: mktemp -d failed under '${TMPDIR:-/tmp}'" >&2
  exit 1
}
trap 'rm -rf "$root"' EXIT
# python and git cannot open an MSYS /tmp path, so the fixtures live at a
# native path.
root="$(cd "$root" && pwd -W 2>/dev/null || pwd)"

TOTAL=99

# stamp <seconds-ago>: an ISO 8601 tick header timestamp.
stamp() {
  local ago=$1
  date -d "@$(($(date +%s) - ago))" '+%Y-%m-%dT%H:%M:%S%z' 2>/dev/null ||
    date -r "$(($(date +%s) - ago))" '+%Y-%m-%dT%H:%M:%S%z'
}

hermes="$root/hermes"
mkdir -p "$hermes/cron" "$hermes/profiles/bob/cron" \
  "$hermes/kanban/boards/project-omega/logs" \
  "$hermes/skills/devops/factory/references"
: >"$hermes/kanban/boards/project-omega/kanban.db"
cat >"$hermes/skills/devops/factory/references/heartbeat-nightly-watchdog.md" <<'MD'
The watchdog reads logs/factory-tick.log and speaks when the newest tick header
is older than 40 minutes.
MD
printf '==== %s tick\nbody\n==== end\n' "$(stamp 300)" \
  >"$hermes/kanban/boards/project-omega/logs/factory-tick.log"

# The four law-named jobs: one clean, one with a single-character prompt, one
# that dropped the factory skill, one disabled.
cat >"$hermes/cron/jobs.json" <<'JSON'
{"jobs": [
  {"id": "663f72e532a0", "name": "omega-nightly-watchdog", "prompt": "read the law and run it", "skills": ["factory"], "enabled": true},
  {"id": "9e0ed45f4660", "name": "omega-factory", "prompt": "tick the board", "skills": [], "enabled": true},
  {"id": "437c3c649235", "name": "omega-release-driver", "prompt": "drive the release", "skills": ["factory"], "enabled": false},
  {"id": "f18267b9d914", "name": "omega-triage", "prompt": "x", "skills": ["factory"], "enabled": true},
  {"id": "script1", "name": "docker-stack-doc", "prompt": "", "skills": [], "enabled": true, "no_agent": true, "script": "gen.py"}
]}
JSON
cat >"$hermes/profiles/bob/cron/jobs.json" <<'JSON'
{"jobs": [
  {"id": "bob-extra", "name": "bob-lane", "prompt": "a whole law, not a flag", "skills": ["factory"], "enabled": true}
]}
JSON

dev="$root/dev"
mkdir -p "$dev/bin"
: >"$dev/bin/omega.exe"
: >"$dev/bin/omega.log"

repo="$root/repo"
mkdir -p "$repo"
git -C "$repo" init -q
git -C "$repo" symbolic-ref HEAD refs/heads/dev
: >"$repo/first.txt"
git -C "$repo" add first.txt
GIT_AUTHOR_NAME=fixture GIT_AUTHOR_EMAIL=fixture@example.com \
  GIT_COMMITTER_NAME=fixture GIT_COMMITTER_EMAIL=fixture@example.com \
  git -C "$repo" commit -q -m "first"
git -C "$repo" branch -f master HEAD
git -C "$repo" update-ref refs/remotes/origin/dev HEAD
git -C "$repo" update-ref refs/remotes/origin/master HEAD

run() {
  LIVENESS_ROOT="$repo" LIVENESS_HERMES_ROOT="$hermes" LIVENESS_DEV_ROOT="$dev" \
    LIVENESS_HTTP_TIMEOUT=1 LIVENESS_LANE_URL="http://127.0.0.1:1/health" \
    LIVENESS_BUNDLE_URL="http://127.0.0.1:1" bash "$LIVE" 2>&1
}

has() { grep -qF -- "$1" <<<"$out" && ok || bad "$2 (missing line: $1)"; }

# --- run A: every probe reads its fixture -----------------------------------

out="$(run)"
rc=$?
[ "$rc" -eq 0 ] && ok || bad "fixture run: advisory exit must be 0, got $rc"

has "LIVE WARNING env-cron-prompt" "the single-character prompt warn"
has "f18267b9d914 (1 char)" "the single-character prompt is named with its length"
has "LIVE WARNING env-cron-skill" "the dropped factory skill warn"
has "9e0ed45f4660 skills: none" "the job that lost the factory skill is named"
! grep -qF 'script1 ' <<<"$out" && ok \
  || bad "a script job with no prompt read as a short-prompt drift"
has "LIVE WARNING 387" "the disabled law job warn"
has "LIVE OK env-watchdog-law" "the watchdog law file reads OK"
has "LIVE OK env-watchdog-liveness" "the watchdog liveness line reads OK"
has "LIVE OK env-board-db" "the board DB reads OK"
has "LIVE OK env-tick-log" "the tick log reads OK"
has "LIVE OK env-dev-binary" "the dev lane binary reads OK"
has "LIVE OK env-dev-log" "the dev lane log reads OK"
has "LIVE OK 160 tick log entry per pass" "a fresh tick header reads OK"
has "LIVE OK 169 " "master within dev history reads OK"
has "LIVE OK 407 " "the duplicated ancestry row reads OK"
has "LIVE OK 491 " "the caselaw ancestry row reads OK"
has "LIVE OK 273 " "dev equal to origin/dev reads OK"
has "LIVE SKIP 199 no answer from" "an unserved lane port skips, never OK"
has "LIVE SKIP 527 no answer from" "an unserved bundle path skips, never OK"
has "LIVE SKIP 125 manual probe-port-binding:" "a manual row skips with its census shape and note"

summary="$(grep '^LIVE SUMMARY ' <<<"$out")"
nok=$(sed -n 's/.*ok=\([0-9]*\).*/\1/p' <<<"$summary")
nwarn=$(sed -n 's/.*warning=\([0-9]*\).*/\1/p' <<<"$summary")
nskip=$(sed -n 's/.*skip=\([0-9]*\).*/\1/p' <<<"$summary")
[ -n "$nok" ] && [ -n "$nwarn" ] && [ -n "$nskip" ] && ok \
  || bad "summary line unreadable: '$summary'"
[ $((nok + nwarn + nskip)) -eq "$TOTAL" ] && ok \
  || bad "summary does not add up: ok=$nok warning=$nwarn skip=$nskip total=$TOTAL"
[ "$nwarn" -eq 3 ] && ok || bad "run A expected 3 warnings, got $nwarn"
verdicts="$(grep -c '^LIVE ' <<<"$out")"
[ "$verdicts" -eq "$((TOTAL + 1))" ] && ok \
  || bad "run A printed $verdicts LIVE lines, expected $((TOTAL + 1)) (one per row plus the summary)"

# --- run B: the teeth --------------------------------------------------------

rm -f "$hermes/skills/devops/factory/references/heartbeat-nightly-watchdog.md"
printf '==== %s tick\nbody\n==== end\n' "$(stamp 5400)" \
  >"$hermes/kanban/boards/project-omega/logs/factory-tick.log"
: >"$repo/second.txt"
git -C "$repo" add second.txt
GIT_AUTHOR_NAME=fixture GIT_AUTHOR_EMAIL=fixture@example.com \
  GIT_COMMITTER_NAME=fixture GIT_COMMITTER_EMAIL=fixture@example.com \
  git -C "$repo" commit -q -m "second"
# the binary row reads bin/omega*, so the lane home loses both candidates
rm -f "$dev/bin/omega.exe" "$dev/bin/omega.log"

out="$(run)"
rc=$?
[ "$rc" -eq 0 ] && ok || bad "mutated run: advisory exit must be 0, got $rc"
has "LIVE WARNING env-watchdog-law the watchdog law file exists missing:" \
  "a missing law file warns"
has "LIVE SKIP env-watchdog-liveness law file absent:" \
  "the liveness line skips when its law file is gone"
has "LIVE WARNING 160 tick log entry per pass" "a stale tick header warns"
has "min old (window 40)" "the stale tick detail names its age and window"
has "LIVE WARNING 273 local dev equals origin dev" "an unpushed dev commit warns"
has "ahead of origin/dev (unpushed)" "the unpushed detail names the ref count"
has "LIVE WARNING env-dev-binary the dev lane binary exists missing: bin/omega*" \
  "a missing lane binary warns with the glob it looked for"

# --- run C: a host that holds none of this state ----------------------------

out="$(LIVENESS_ROOT="$root/no-checkout" LIVENESS_HERMES_ROOT="$root/no-hermes" \
  LIVENESS_DEV_ROOT="$root/no-dev" LIVENESS_HTTP_TIMEOUT=1 \
  LIVENESS_LANE_URL="http://127.0.0.1:1/health" LIVENESS_BUNDLE_URL="http://127.0.0.1:1" \
  bash "$LIVE" 2>&1)"
rc=$?
[ "$rc" -eq 0 ] && ok || bad "absent-root run: advisory exit must be 0, got $rc"
! grep -q '^LIVE OK' <<<"$out" && ok || bad "an absent root produced a false OK"
[ "$(grep -c '^LIVE SKIP' <<<"$out")" -eq "$TOTAL" ] && ok \
  || bad "an absent root did not skip every row: $(grep -c '^LIVE SKIP' <<<"$out")"
has "LIVE SKIP env-board-db hermes state root absent on this host:" \
  "the hermes rows skip with the absent-root reason"
has "LIVE SKIP env-dev-binary dev checkout absent on this host:" \
  "the dev rows skip with the absent-root reason"
has "LIVE SKIP 169 no git checkout at" "the git rows skip without a checkout"
grep -q '^LIVE SUMMARY ok=0 warning=0 skip=99$' <<<"$out" && ok \
  || bad "the absent-root summary should read ok=0 warning=0 skip=99"

# --- the committed table: structure, census, probes --------------------------

table="$(mktemp "$root/table.XXXXXX")" || bad "mktemp for the extracted table failed"
awk '/^LIVE_ROWS$/{inside=0} inside{print} /^done <<.LIVE_ROWS.$/{inside=1}' "$LIVE" >"$table"

rows="$(grep -c . "$table")"
[ "$rows" -eq "$TOTAL" ] && ok || bad "the table holds $rows rows, expected $TOTAL"

badrows="$(awk -F'\t' 'NF != 8 { print NR": "NF }' "$table")"
[ -z "$badrows" ] && ok || bad "table rows without 8 tab fields: $badrows"

dupids="$(awk -F'\t' '{ print $1 }' "$table" | sort | uniq -d)"
[ -z "$dupids" ] && ok || bad "duplicate table ids: $dupids"

env_rows="$(awk -F'\t' '$2 == "env"' "$table" | wc -l | tr -d ' ')"
census_rows="$(awk -F'\t' '$2 != "env"' "$table" | wc -l | tr -d ' ')"
[ "$env_rows" -eq 8 ] && ok || bad "env rows: $env_rows, expected 8"
[ "$census_rows" -eq 91 ] && ok || bad "census rows: $census_rows, expected 91"

corpora="$(awk -F'\t' '$2 != "env" { n[$2]++ } END { printf "%d/%d/%d", n["factory"], n["vault"], n["profile"] }' "$table")"
[ "$corpora" = "53/35/3" ] && ok || bad "census corpus split drifted: $corpora (expected 53/35/3)"

shapes="$(awk -F'\t' '$2 != "env" { n[$4]++ } END { printf "%d/%d/%d/%d/%d", n["probe-board-state"], n["probe-log"], n["probe-process"], n["probe-git-ancestry"], n["probe-git"] }' "$table")"
[ "$shapes" = "9/4/3/3/3" ] && ok || bad "census shape split drifted: $shapes (expected 9/4/3/3/3)"

badprobe="$(awk -F'\t' '$6 != "-" && $6 !~ /^(cron-prompt|cron-skill|cron-state|law-file|law-line|hermes-path|dev-path|tick-fresh|git-ancestry|git-sync|lane-health|http-bundle)$/ { print $1": "$6 }' "$table")"
[ -z "$badprobe" ] && ok || bad "rows naming an unknown probe: $badprobe"

nosubject="$(awk -F'\t' '$6 != "-" && $6 != "cron-prompt" && $7 == "-" { print $1 }' "$table")"
[ -z "$nosubject" ] && ok || bad "probe rows without a subject: $nosubject"

mechanized="$(awk -F'\t' '$2 != "env" && $6 != "-"' "$table" | wc -l | tr -d ' ')"
[ "$mechanized" -eq 8 ] && ok || bad "mechanized census rows: $mechanized, expected 8"

echo
echo "rules-liveness_test: $pass ok, $fail fail"
[ "$fail" -eq 0 ]
