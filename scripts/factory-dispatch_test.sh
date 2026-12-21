#!/usr/bin/env bash
set -uo pipefail

# factory-dispatch_test.sh - runnable checks for scripts/factory-dispatch.sh.
# Run: bash scripts/factory-dispatch_test.sh
# T1 pins the empty-RUNNING kill: the class-law RC loop must survive a zero
# running board under set -euo pipefail (proven live 2026-10-24: the guard
# died silently, exit 1, no verdicts, whenever no card was running).
# Every seed board carries the FULL tasks shape the guard reads today
# (worker_pid + last_heartbeat_at, guard bug #14's running-snapshot mirror
# rule; assignee, the eligibility scan's read): a narrower fixture table made
# every DB read die 'no such column' and red 26 checks that had nothing to do
# with the change under test. sqlex widens a LEGACY seed with the assignee
# column and assigns its rows, so an existing case keeps testing its own
# subject; a case that needs the UNASSIGNED shape declares the column itself.
# T16 pins the dry-run's PAIR VERDICT - the head set's pairing law, stated
# outright so the tick's --max decision is mechanical (go+go at running=0 is
# the live miss it was written for).
#
# T2 is a live dry-run smoke against the REAL resolved board (local only:
# skipped when the resolution refuses - no board DB at all, e.g. CI runners;
# that refusal itself must be loud and nonzero).
# T5-T8 pass GUARD through the ENVIRONMENT into `bash -c` (proven live
# 2026-11-05 on winbtw/bash 5.3: the `'"'"` quote dance inside the -cstring
# generated unexpected-EOF and the sourced functions never existed).
# DB access everywhere is the python sqlite3 module: the sqlite3 CLI is
# absent on win fleet hosts (proven live 2026-11-05 on winbtw). Fake-home
# fixtures pass MIXED (C:/...) paths to any python consumer - a windows
# python cannot read MSYS /tmp paths, so cygpath -m bridges (POSIX hosts pass
# through). PATH is the opposite seam: MSYS bash does not search a C:/ entry,
# so every stub DIRECTORY rides posixpath (cygpath -u) - spelled natively it
# is invisible and the host's REAL hermes answers the dispatch. Every guard
# call clears the ambient hermes env and pins HERMES_KANBAN_HOME to the
# fixture: a profile-routed host (HERMES_HOME set) must never leak the REAL
# board into a test run.
#
# Runtime: one guard call is ~0.2s on Linux and ~15s on a Windows host (each
# board read starts a fresh native python), so a Windows run is ~18 minutes and
# prints NOTHING until the summary unless a check fails. An empty capture at a
# 300s timeout is that slowness, not a hang.

GUARD="$(cd "$(dirname "$0")" && pwd)/factory-dispatch.sh"

# ---- SANDBOX CONFIG OPT-IN (card t_0303d69d) --------------------------------
# The guard now REFUSES to dispatch when it cannot name its cap (one
# `CONFIG CAP READ FAILED:` line, exit 3) instead of silently defaulting, and
# every fixture home below is a throwaway tree with no hermes config at all.
# FD_ALLOW_MISSING_CONFIG=1 is the guard's own sandbox/CI hook - it keeps the
# documented floor of 2 for a home that carries no config - so the whole suite
# declares it once here. It covers an ABSENT file only; an existing config with
# a bad or missing knob still refuses. The refusal path itself is pinned by T27,
# which clears the variable per call.
export FD_ALLOW_MISSING_CONFIG=1

# ---- TIP CI VERDICT SEAM (card t_a78c6f3a) ---------------------------------
# The guard reads the dev tip's CI verdict through $FD_GH (default `gh`). Every
# leg below runs against whatever checkout the suite sits in, and on a fleet
# host that checkout is the REAL repo with an authenticated gh - a live query
# per pass would be slow, network-bound and not the subject. So the suite pins
# a name that is not on PATH: no gh => verdict unknown => proceed, loudly. T29
# points FD_GH at its own stub, which is where the verdict is exercised.
FD_GH_PIN='__fd_no_gh_for_tests__'
export FD_GH="$FD_GH_PIN"

# ---- FENCE ROOT (card t_8ff31265) ------------------------------------------
# Every LIVE pass ends in `hermes kanban dispatch` behind the FENCE STAMP: the
# guard cds to `dirname "$0"/..` and refuses to dispatch at all (exit 1,
# "FENCE STAMP MISSING: <root>/bin/shims/git absent") unless THAT tree carries
# an executable bin/shims/git.
#
# That is why this suite used to be location-sensitive, and the mechanism was
# never stub-hermes PATH resolution: a copy of `scripts/factory-dispatch.sh` in
# a scratch dir makes the guard root the scratch dir's PARENT - a tree with no
# bin/shims - so the fence refused before the stub `hermes` on PATH was ever
# consulted, and 23 live-leg assertions (T9/T10/T11/T13/T19/T20) red as if the
# clamp or the claimable gate had regressed. The reviewer law forbids mutating
# the worktree under review, so a reviewer ALWAYS runs from a scratch copy and
# ALWAYS read that false red (vera, review of t_42ff3dad, 2026-11-13).
#
# The shim is a checkout artifact: only a checkout can satisfy the stamp. So a
# scratch copy gets a STAGED root - the same guard bytes at <stage>/scripts/
# factory-dispatch.sh with a real bin/shims/git beside them - and the live legs
# run the file under test exactly as a checkout would. A checkout that has LOST
# its shim is the opposite case (a guard regression), so that stays a hard red.
GUARD_ROOT="$(cd "$(dirname "$GUARD")/.." && pwd)"
stage_fence_root() {  # $1 = guard path -> copy of it inside a fence-shaped root
  local src="$1" stg real
  stg=$(mktemp -d) || return 1
  mkdir -p "$stg/scripts" "$stg/bin/shims" || return 1
  cp "$src" "$stg/scripts/factory-dispatch.sh" || return 1
  # The door table is the guard's data file: a staged root without it classifies
  # nothing and every door case reds as a guard regression.
  [ -f "$(dirname "$src")/oneway-paths.txt" ] \
    && cp "$(dirname "$src")/oneway-paths.txt" "$stg/scripts/oneway-paths.txt"
  real=$(command -v git || true)
  # An absolute real-git path, never a bare `git`: the guard prepends this dir
  # to PATH for the dispatch call, so a bare name would re-enter this shim.
  {
    echo '#!/usr/bin/env bash'
    echo '# staged fence shim (test harness, card t_8ff31265): the guard only'
    echo '# requires an executable bin/shims/git to stamp a live dispatch pass.'
    if [ -n "$real" ]; then printf 'exec "%s" "$@"\n' "$real"; else echo 'exit 0'; fi
  } >"$stg/bin/shims/git" || return 1
  chmod +x "$stg/bin/shims/git" || return 1
  printf '%s' "$stg/scripts/factory-dispatch.sh"
}
if [ ! -x "$GUARD_ROOT/bin/shims/git" ]; then
  # A REAL omega checkout that carries this suite's own guard but lost the shim
  # is a guard regression, not a location artifact: name it and stop, never
  # stage a fake fence over a broken checkout.
  if [ -e "$GUARD_ROOT/.git" ] && [ -f "$GUARD_ROOT/scripts/factory-dispatch.sh" ]; then
    echo "factory-dispatch_test: bin/shims/git is MISSING from the checkout at $GUARD_ROOT - every live pass refuses to dispatch without the fence stamp, so this is a guard regression, not an environment gap" >&2
    exit 2
  fi
  STAGED_GUARD=$(stage_fence_root "$GUARD") \
    || { echo "factory-dispatch_test: cannot stage a fence root for $GUARD - the guard root $GUARD_ROOT has no bin/shims/git and no staging dir could be made" >&2; exit 2; }
  echo "fence: $GUARD_ROOT has no bin/shims/git (not an omega checkout) - live legs run a staged copy at ${STAGED_GUARD%/*} (same guard bytes, the stamp's own shim beside them)"
  trap 'rm -rf "${STAGED_GUARD%/scripts/factory-dispatch.sh}"' EXIT
  GUARD="$STAGED_GUARD"
fi

pass=0
fail=0
ok() { pass=$((pass + 1)); }
bad() { fail=$((fail + 1)); echo "FAIL: $1" >&2; }

# --- the pin: no line here may pipe a writer into an early-exit grep --------
# `printf '%s' "$OUT" | grep -q` under pipefail hands back the WRITER's
# SIGPIPE when grep leaves at the first match, so a needle that IS present
# reads as missing - and the negated form reads it as absent, which is a false
# green that hides a defect. A herestring has no writer, so grep's early exit
# costs nothing. This file scans its own live lines; comments may name the
# shape, so they are skipped.
_PIN_SHAPE='\|[[:space:]]*grep[[:space:]]+-[a-zA-Z]*q'
_PIN_SELF="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/$(basename "${BASH_SOURCE[0]}")"
_pin_hits="$(grep -vE '^[[:space:]]*#' "$_PIN_SELF" | grep -nE "$_PIN_SHAPE" || true)"
[ -z "$_pin_hits" ] && ok \
	|| bad "PIN: an assertion pipes a writer into grep -q (SIGPIPE under pipefail): $_pin_hits"
_PIN_TOKEN='|'
_pin_sample="  printf '%s\\n' \"\$OUT\" $_PIN_TOKEN grep -qxF -- \"\$1\""
grep -qE "$_PIN_SHAPE" <<<"$_pin_sample" && ok \
	|| bad "PIN: the detector no longer sees the pre-fix pipe shape"


PY=$(command -v python3 || command -v python)
[ -n "$PY" ] || { echo "factory-dispatch_test: no python on PATH (boards are queried through the python sqlite3 module)" >&2; exit 1; }
# The happy path is silent until the summary, and a Windows host needs ~18
# minutes to get there (one native python per board read). Say it once, so an
# empty capture at a short timeout is not misread as a hang.
echo "factory-dispatch_test: running, silent until the summary (~0.2s per guard call on Linux, ~15s on Windows - ~18 min total)" >&2
mixpath() { cygpath -m "$1" 2>/dev/null || printf '%s' "$1"; }
# Stub dirs on PATH must stay POSIX. MSYS bash does not search a `C:/...` PATH
# entry, so a native-temp fixture hands the guard an invisible stub and the
# REAL hermes on the host answers the dispatch instead - silent wrong answers,
# not an error. mixpath's native spelling is for python consumers only.
posixpath() { cygpath -u "$1" 2>/dev/null || printf '%s' "$1"; }
# onboard_rows <comment-log>: the rows whose body is the ONBOARDING law. A
# one-way card also carries a DOOR stamp comment, so these assertions read the
# onboarding rows by body, never by count.
onboard_rows() { awk -F'\t' '$2 ~ /^Load skill worker-onboarding/ { print $1 "\t" $2 }' "$1" 2>/dev/null; }
# same reader the guard itself uses (scripts/factory-dispatch.sh DBPY)
DBPY='
import sqlite3, sys
sys.stdout.reconfigure(newline="\n")   # windows: no \r\n row translation
path, mode, sql = sys.argv[1], sys.argv[2], sys.argv[3]
what = "write" if mode == "x" else "read"
try:
    con = sqlite3.connect(path, timeout=10)
except sqlite3.Error as exc:
    sys.stderr.write("DB open failed: %s\n" % exc)
    sys.exit(3)
try:
    if mode == "x":
        con.execute(sql)
        con.commit()
    else:
        for row in con.execute(sql):
            sys.stdout.write("|".join("" if v is None else str(v) for v in row) + "\n")
except sqlite3.Error as exc:
    sys.stderr.write("DB %s failed: %s\n" % (what, exc))
    sys.exit(3)
finally:
    con.close()
'
sqlex() {  # multi-statement fixture seed (executescript)
  "$PY" -c '
import sqlite3, sys
con = sqlite3.connect(sys.argv[1], timeout=10)
con.executescript(sys.argv[2])
# Every fixture carries the tasks shape the guard reads TODAY - that law is at
# the top of this file, and the assignee column joined it with the eligibility
# scan. A LEGACY seed (one written before that column existed) gets the column
# here, and every row it seeded is assigned, so the case under test stays the
# subject and the spawner-eligibility gate reads the same on every fixture. A
# seed that declares `assignee` itself keeps every value it wrote - that is how
# a case opts into the UNASSIGNED shape (T33).
cols = {r[1] for r in con.execute("PRAGMA table_info(tasks)")}
if cols and "assignee" not in cols:
    con.execute("ALTER TABLE tasks ADD COLUMN assignee TEXT")
    con.execute("UPDATE tasks SET assignee = ?", ("fixture-worker",))
con.commit()
' "$1" "$2"; }
sql() { "$PY" -c "$DBPY" "$1" q "$2"; }

# T1: the RC-loop shape with an empty RUNNING array must not kill the shell.
out=$(bash -c '
set -euo pipefail
RUNNING=()
RC=$(for r in "${RUNNING[@]:-}"; do [ -n "$r" ] && echo go || true; done | sort -u | tr "\n" ",")
echo "RC=[$RC]"
' 2>&1)
rc=$?
[ "$rc" -eq 0 ] && ok || bad "T1: empty RUNNING array killed the RC loop (exit $rc) - the || true guard is gone"
grep -q 'RC=\[' <<<"$out" && ok || bad "T1: expected RC= line, got: $out"

# T2 (local only): dry-run on the REAL resolved board must exit 0 with
# output - a silent empty run is the empty-RUNNING kill signature. No board
# DB anywhere must refuse LOUDLY (nonzero exit) - the old bug printed
# verdicts from empty lists with exit 0.
out=$(HERMES_HOME= HERMES_KANBAN_HOME= HERMES_KANBAN_DB= HERMES_KANBAN_BOARD= bash "$GUARD" --dry-run 2>&1)
rc=$?
if grep -q "board DB not found" <<<"$out"; then
  [ "$rc" -ne 0 ] && ok || bad "T2: missing live board refused with exit 0 - the silent-empty signature"
  echo "T2: skipped (no live board DB resolved; refusal was loud, exit $rc)"
elif grep -q "CONFIG CAP READ FAILED:" <<<"$out"; then
  # A runner home can resolve a board and still carry no hermes config: the cap
  # read refuses (card t_0303d69d). Loud and nonzero is the law here too.
  [ "$rc" -ne 0 ] && ok || bad "T2: an unreadable cap refused with exit 0"
  echo "T2: skipped (a board resolved but the cap read refused loudly, exit $rc)"
else
  [ "$rc" -eq 0 ] && ok || bad "T2: dry-run exited $rc (expected 0)"
  [ -n "$out" ] && ok || bad "T2: dry-run printed nothing (exit $rc) - the empty-RUNNING kill signature"
fi

# T3 (local + CI): guard bug #4 - review-park SQL. A review-state card
# gets the dispatch-hold sentinel ONLY when its lock is free; a foreign
# sentinel (design-hold) survives; unpark restores NULL, never ''.
T3DB=$(mktemp); T3DB_N=$(mixpath "$T3DB")
sqlex "$T3DB_N" "CREATE TABLE tasks(id TEXT, status TEXT, claim_lock TEXT);
INSERT INTO tasks VALUES('t_rev_free','review',NULL);
INSERT INTO tasks VALUES('t_rev_held','review','pibtw:design-hold');
INSERT INTO tasks VALUES('t_ready1','ready',NULL);"
sqlex "$T3DB_N" "UPDATE tasks SET claim_lock='pibtw:dispatch-hold' WHERE id='t_rev_free' AND (claim_lock IS NULL OR claim_lock='');"
l=$(sql "$T3DB_N" "SELECT claim_lock FROM tasks WHERE id='t_rev_free';")
[ "$l" = "pibtw:dispatch-hold" ] && ok || bad "T3: free review card not parked (claim_lock='$l')"
l=$(sql "$T3DB_N" "SELECT claim_lock FROM tasks WHERE id='t_rev_held';")
[ "$l" = "pibtw:design-hold" ] && ok || bad "T3: park overwrote a foreign sentinel ('$l')"
sqlex "$T3DB_N" "UPDATE tasks SET claim_lock=NULL WHERE id='t_rev_free' AND claim_lock='pibtw:dispatch-hold';"
l=$(sql "$T3DB_N" "SELECT claim_lock IS NULL FROM tasks WHERE id='t_rev_free';")
[ "$l" = "1" ] && ok || bad "T3: unpark left claim_lock='$l' (must restore NULL, never '')"
rm -f "$T3DB"

# T4 (local + CI): guard bug #5 - the candidate sort must be priority
# first (DESC, higher = more urgent), ties oldest-first.
T4DB=$(mktemp); T4DB_N=$(mixpath "$T4DB")
sqlex "$T4DB_N" "CREATE TABLE tasks(id TEXT, status TEXT, claim_lock TEXT, priority INTEGER DEFAULT 0, created_at TEXT);
INSERT INTO tasks VALUES('t_old_low','ready',NULL,0,'2026-10-01');
INSERT INTO tasks VALUES('t_mid_arc','ready',NULL,5,'2026-10-20');
INSERT INTO tasks VALUES('t_new_urgent','ready',NULL,10,'2026-10-26');
INSERT INTO tasks VALUES('t_newer_low','ready',NULL,0,'2026-10-27');"
order=$(sql "$T4DB_N" "SELECT id FROM tasks WHERE status='ready' ORDER BY priority DESC, created_at;")
[ "$order" = "t_new_urgent
t_mid_arc
t_old_low
t_newer_low" ] && ok || bad "T4: priority sort wrong - got: $order"
rm -f "$T4DB"

# T5 (local + CI): guard bug #6 - brace-list FILES surfaces. A FILES line
# like `harness/{cron,memory}/` must expand to every member before token
# extraction (proven live 2026-10-26: it collapsed to a bare modules/
# token and the guard read a harness/cron collision false-legal). The
# eval gate admits path chars only; metachar lines pass through raw.
# Also pins the bash 5.3 =~ shape: the regex must ride an UNQUOTED var -
# a quoted RHS is literal in 5.3 and matches nothing.
tok=$(GUARD="$GUARD" bash -c '
source <(sed -n "/^move_paths()/,/^}/p; /^tokens_of()/,/^}/p" "$GUARD")
printf "FILES: harness/{cron,memory,delegate}/\nplain harness/x/ text\ncmd;bad {a,b}\n" | tokens_of
' 2>/dev/null)
[ "$(printf "%s\n" "$tok" | grep -c "^harness/")" = "4" ] \
	&& ok || bad "T5: brace list emitted $(printf "%s\n" "$tok" | grep -c "^harness/") tokens, expected 4 (got: $tok)"
grep -q "^harness/cron/" <<<"$tok" && ok || bad "T5: harness/cron/ missing from expansion"
grep -q "^harness/delegate/" <<<"$tok" && ok || bad "T5: harness/delegate/ missing from expansion"
grep -q "cmd;bad" <<<"$tok" && bad "T5: metachar line was eval-expanded (gate failed)" || ok

# T6 (local + CI): guard bug #7 - move-shaped lines. A move line names the
# card's WHOLE write surface, including source paths the rooted prefix scan
# can never see (proven live 2026-10-28: t_7e47d18f "webui/ -> engine/webui/"
# spawned beside the running webui settings card; verdicts read them disjoint).
# Prose arrows and the literal "moves X to Y" phrase must stay silent.
tok=$(GUARD="$GUARD" bash -c '
source <(sed -n "/^move_paths()/,/^}/p; /^tokens_of()/,/^}/p" "$GUARD")
printf "%s\n" \
  "shell ring move: webui/ -> webui/, http_channel/ -> api/" \
  "moves agent/ ai/ tui/ webui/ + docs + CI paths" \
  "harness/{cron,memory}/ dissolves into core/" \
  "an arrow (\`->\`, \`=>\`) in prose with no paths" \
  | tokens_of
' 2>/dev/null)
for want in "webui/" "http_channel/" "api/" \
            "agent/" "ai/" "tui/" "harness/cron/" "harness/memory/" "core/"; do
  grep -qx "$want" <<<"$tok" && ok || bad "T6: move token '$want' missing (got: $tok)"
done
grep -q "arrow" <<<"$tok" && bad "T6: prose arrow line leaked tokens" || ok

# T7 (local + CI): the collision itself - a move source token collides with a
# running card's edited webui file under the existing prefix-overlap law.
rc=$(GUARD="$GUARD" bash -c '
source <(sed -n "/^move_paths()/,/^}/p; /^tokens_of()/,/^}/p; /^overlaps()/,/^}/p" "$GUARD")
ctok=$(mktemp); rtok=$(mktemp)
printf "engine ring move: webui/ -> engine/webui/\n" | tokens_of >"$ctok"
printf "webui/app/components/settings/groups.svelte\n" >"$rtok"
overlaps "$ctok" "$rtok"; r=$?
rm -f "$ctok" "$rtok"; exit $r
' 2>/dev/null; echo $?)
[ "$rc" = "0" ] && ok || bad "T7: move source webui/ did NOT collide with webui/app/ edit (rc=$rc)"

# T8 (local + CI): FILES-override + move law. A FILES line naming only move
# TARGETS must still surface the SOURCES from the body - the exact t_7e47d18f
# shape (FILES: engine/..., body says the sources).
rc=$(GUARD="$GUARD" bash -c '
source <(sed -n "/^move_paths()/,/^}/p; /^tokens_of()/,/^}/p" "$GUARD")
files="FILES: engine/webui/"
body="$files
engine ring move: webui/ -> engine/webui/"
grep -qx "webui/" <<<"$({ tokens_of <<<"$files"; move_paths <<<"$body"; })" >/dev/null 2>&1
echo $?
' 2>/dev/null)
[ "$rc" = "0" ] && ok || bad "T8: FILES-only-target move card lost its source surface (rc=$rc)"

# T9 (local + CI): end-to-end on a FAKE board, no real dispatch. Pins both
# fixes of the night: (a) the t_7e47d18f shape - FILES line naming only move
# TARGETS - collides with a running move card whose body names the sources
# ("webui/ -> engine/webui/"); (b) the handoff report - re-read running AFTER
# the stub dispatch, report delta, flag over-run (guard bug #8). Board sits
# under the hermes home given via HERMES_KANBAN_HOME, active through
# <root>/kanban/current - the resolution the live tick rides.
FDHOME=$(mktemp -d); FDHOME_N=$(mixpath "$FDHOME")
mkdir -p "$FDHOME/kanban/boards/project-omega" "$FDHOME/bin"
printf 'project-omega\n' >"$FDHOME/kanban/current"
FDB_N="$FDHOME_N/kanban/boards/project-omega/kanban.db"
sqlex "$FDB_N" "CREATE TABLE tasks(id TEXT, status TEXT, title TEXT DEFAULT '', body TEXT DEFAULT '',
  claim_lock TEXT, claim_expires INTEGER, priority INTEGER DEFAULT 0, created_at TEXT,
  worker_pid INTEGER, last_heartbeat_at INTEGER);
CREATE TABLE task_comments(id INTEGER PRIMARY KEY AUTOINCREMENT, task_id TEXT NOT NULL,
  author TEXT NOT NULL, body TEXT NOT NULL, created_at INTEGER NOT NULL);
INSERT INTO tasks VALUES('t_move','running','engine ring move','engine ring move: webui/ -> engine/webui/','pibtw:1',NULL,0,'2026-10-28T01:00',NULL,NULL);
INSERT INTO tasks VALUES('t_cand','ready','engine ring move implement','FILES: engine/webui/
engine ring move: webui/ -> engine/webui/',NULL,0,5,'2026-10-28T02:00',NULL,NULL);"
cat >"$FDHOME/bin/hermes" <<'EOF'
#!/usr/bin/env bash
# comment calls (card t_f6d15b7f: the SPAWNER posts the onboarding law) are
# RECORDED and never re-enter the dispatch behavior below - this stub replays
# its spawn SQL on every invocation, so a comment treated as a dispatch would
# turn one pass into five.
if [ "${1:-} ${2:-}" = "kanban comment" ]; then
  printf '%s\t%s\n' "${3:-}" "${4:-}" >>"${HERMES_STUB_COMMENTS:-/dev/null}"
  exit 0
fi
py=$(command -v python3 || command -v python)
exec "$py" - "$HERMES_STUB_DB" <<'PYEOF'
import sqlite3, sys
# stub dispatch: mimic inner behavior - release_stale_claims drops an expired
# running card to ready, then spawn MORE cards than the guard requested.
con = sqlite3.connect(sys.argv[1], timeout=10)
for s in (
    "UPDATE tasks SET status='ready', claim_lock=NULL WHERE id='t_move';",
    # 11 values: the fixture's legacy seed is widened with the assignee column
    # (sqlex), and a positional VALUES list must cover every column.
    "INSERT INTO tasks VALUES('t_new1','running','x','',NULL,NULL,0,'2026-10-28T03:00',NULL,NULL,'fixture-worker');",
    "INSERT INTO tasks VALUES('t_new2','running','x','',NULL,NULL,0,'2026-10-28T03:01',NULL,NULL,'fixture-worker');",
    "INSERT INTO tasks VALUES('t_new3','running','x','',NULL,NULL,0,'2026-10-28T03:02',NULL,NULL,'fixture-worker');",
    "INSERT INTO tasks VALUES('t_new4','running','x','',NULL,NULL,0,'2026-10-28T03:03',NULL,NULL,'fixture-worker');",
):
    con.execute(s)
con.commit()
print("Spawned: 4 (t_new1 t_new2 t_new3 t_new4)")
PYEOF
EOF
chmod +x "$FDHOME/bin/hermes"
T9COMMENTS="$FDHOME/comments.log"; : >"$T9COMMENTS"
out=$(HOME="$FDHOME" HERMES_HOME= HERMES_KANBAN_HOME="$FDHOME_N" HERMES_KANBAN_DB= PATH="$(posixpath "$FDHOME/bin"):$PATH" HERMES_STUB_DB="$FDB_N" bash "$GUARD" --dry-run 2>&1)
rc=$?
[ "$rc" -eq 0 ] && ok || bad "T9: dry-run exited $rc"
grep -q "^hold: t_cand" <<<"$out" && ok || bad "T9: move card did not hold the webui candidate (out: $out)"
grep -q "dry-run: no dispatch" <<<"$out" && ok || bad "T9: dry-run dispatched (out: $out)"
out=$(HOME="$FDHOME" HERMES_HOME= HERMES_KANBAN_HOME="$FDHOME_N" HERMES_KANBAN_DB= PATH="$(posixpath "$FDHOME/bin"):$PATH" HERMES_STUB_DB="$FDB_N" HERMES_STUB_COMMENTS="$T9COMMENTS" bash "$GUARD" 2>&1)
rc=$?
[ "$rc" -eq 0 ] && ok || bad "T9: dispatch pass exited $rc (out: $out)"
grep -q "wanted <=2 running (snapshot 1 + slots 1)" <<<"$out" && ok || bad "T9: handoff line wrong (out: $out)"
grep -q "after: 4 (delta 3 since snapshot)" <<<"$out" && ok || bad "T9: post-call re-read wrong (out: $out)"
grep -q "over-run" <<<"$out" && ok || bad "T9: over-run not reported (out: $out)"
# The spawner owns the onboarding law now (card t_f6d15b7f): the four cards the
# stub really spawned are onboarded in the SAME pass, and the receipt says so.
grep -qF 'Onboarded: 4 (t_new1 t_new2 t_new3 t_new4)' <<<"$out" \
	&& ok || bad "T9: the spawn receipt did not answer Spawned: 4 with Onboarded: 4 (out: $out)"
[ "$(onboard_rows "$T9COMMENTS" | wc -l)" = "4" ] && ok || bad "T9: expected 4 onboarding comments, got $(wc -l <"$T9COMMENTS")"
[ "$(onboard_rows "$T9COMMENTS" | cut -f1 | sort -u | tr '\n' ' ')" = "t_new1 t_new2 t_new3 t_new4 " ] \
	&& ok || bad "T9: the comments did not land on the spawned cards (got: $(cut -f1 "$T9COMMENTS" | tr '\n' ' '))"
l=$(sql "$FDB_N" "SELECT claim_lock IS NULL FROM tasks WHERE id='t_cand';")
[ "$l" = "1" ] && ok || bad "T9: unpark left t_cand locked ('$l')"
rm -rf "$FDHOME"

# T10 (local + CI): guard bug #10 (proven live 2026-10-28) - the explicit
# --max N path never set SLOTS, so the handoff echo died under set -u AFTER
# the spawn ("SLOTS: unbound variable", exit 1, every later line skipped).
# Same stub shape as T9, one running card, --max 2: the pass must exit 0 and
# report the true slot count (2 - 1 = 1).
FDHOME=$(mktemp -d); FDHOME_N=$(mixpath "$FDHOME")
mkdir -p "$FDHOME/kanban/boards/project-omega" "$FDHOME/bin"
printf 'project-omega\n' >"$FDHOME/kanban/current"
FDB_N="$FDHOME_N/kanban/boards/project-omega/kanban.db"
sqlex "$FDB_N" "CREATE TABLE tasks(id TEXT, status TEXT, title TEXT DEFAULT '', body TEXT DEFAULT '',
  claim_lock TEXT, claim_expires INTEGER, priority INTEGER DEFAULT 0, created_at TEXT,
  worker_pid INTEGER, last_heartbeat_at INTEGER);
INSERT INTO tasks VALUES('t_go','running','nm purity','FILES: scripts/nm-purity.sh','pibtw:1',NULL,0,'2026-10-28T01:00',NULL,NULL);
INSERT INTO tasks VALUES('t_web','ready','webui fix','FILES: engine/webui/',NULL,0,5,'2026-10-28T02:00',NULL,NULL);"
cat >"$FDHOME/bin/hermes" <<'EOF'
#!/usr/bin/env bash
echo "Spawned: 1 (t_web)"
EOF
chmod +x "$FDHOME/bin/hermes"
out=$(HOME="$FDHOME" HERMES_HOME= HERMES_KANBAN_HOME="$FDHOME_N" HERMES_KANBAN_DB= PATH="$(posixpath "$FDHOME/bin"):$PATH" bash "$GUARD" --max 2 2>&1)
rc=$?
[ "$rc" -eq 0 ] && ok || bad "T10: --max 2 pass exited $rc - SLOTS unset on the explicit path (out: $out)"
grep -q "wanted <=2 running (snapshot 1 + slots 1)" <<<"$out" && ok || bad "T10: handoff line wrong (out: $out)"
rm -rf "$FDHOME"

# T11 (local + CI): guard bug #11 - the dispatch sweep must not lift NAMED
# hold locks. recompute_ready (kanban_db.py:2035) runs on every inner
# dispatch and promotes todo/blocked cards whose parents are all done -
# a parentless card satisfies that vacuously, deliberate SQL parks carry
# no sticky kanban_block event, so every pass flipped parked holds
# (blocked + claim_lock='pibtw:v0.14.0-hold') to ready and the tick
# re-parked them (proven live 2026-10-29/30, t_55a3fc4b/t_95c91f9c).
# The stub mimics recompute_ready exactly. Pinned here: a dry-run never
# flips the parked card; a real pass flips AND the guard re-parks both
# named holds (lock intact); a pid-shaped lock is NOT re-parked (the
# restore fires on named holds only - pid claims stay sweep-reapable).
FDHOME=$(mktemp -d); FDHOME_N=$(mixpath "$FDHOME")
mkdir -p "$FDHOME/kanban/boards/project-omega" "$FDHOME/bin"
printf 'project-omega\n' >"$FDHOME/kanban/current"
FDB_N="$FDHOME_N/kanban/boards/project-omega/kanban.db"
sqlex "$FDB_N" "CREATE TABLE tasks(id TEXT, status TEXT, title TEXT DEFAULT '', body TEXT DEFAULT '',
  claim_lock TEXT, claim_expires INTEGER, priority INTEGER DEFAULT 0, created_at TEXT,
  worker_pid INTEGER, last_heartbeat_at INTEGER);
INSERT INTO tasks VALUES('t_run','running','go bits','pure go bits','pibtw:1',NULL,0,'2026-10-30T01:00',NULL,NULL);
INSERT INTO tasks VALUES('t_cand','ready','webui candidate','FILES: engine/webui/app/',NULL,NULL,0,'2026-10-30T02:00',NULL,NULL);
INSERT INTO tasks VALUES('t_hold','blocked','terminal module hold','design gate','pibtw:v0.14.0-hold',NULL,0,'2026-10-29T01:00',NULL,NULL);
INSERT INTO tasks VALUES('t_hold2','blocked','browser module hold','design gate','pibtw:design-hold',NULL,0,'2026-10-29T01:01',NULL,NULL);
INSERT INTO tasks VALUES('t_pid','blocked','stale-shape card','x','pibtw:4242',NULL,0,'2026-10-29T01:02',NULL,NULL);"
cat >"$FDHOME/bin/hermes" <<'EOF'
#!/usr/bin/env bash
py=$(command -v python3 || command -v python)
exec "$py" - "$HERMES_STUB_DB" <<'PYEOF'
import sqlite3, sys
# stub: mimic recompute_ready - parentless non-sticky todo/blocked cards
# go ready regardless of claim_lock (proven live behavior).
con = sqlite3.connect(sys.argv[1], timeout=10)
con.execute("UPDATE tasks SET status='ready' WHERE status IN ('todo','blocked');")
con.commit()
print("Spawned: 0")
PYEOF
EOF
chmod +x "$FDHOME/bin/hermes"
out=$(HOME="$FDHOME" HERMES_HOME= HERMES_KANBAN_HOME="$FDHOME_N" HERMES_KANBAN_DB= PATH="$(posixpath "$FDHOME/bin"):$PATH" HERMES_STUB_DB="$FDB_N" bash "$GUARD" --dry-run 2>&1)
rc=$?
[ "$rc" -eq 0 ] && ok || bad "T11: dry-run exited $rc (out: $out)"
s=$(sql "$FDB_N" "SELECT status FROM tasks WHERE id='t_hold';")
[ "$s" = "blocked" ] && ok || bad "T11: dry-run flipped the parked hold (t_hold status=$s)"
out=$(HOME="$FDHOME" HERMES_HOME= HERMES_KANBAN_HOME="$FDHOME_N" HERMES_KANBAN_DB= PATH="$(posixpath "$FDHOME/bin"):$PATH" HERMES_STUB_DB="$FDB_N" bash "$GUARD" 2>&1)
rc=$?
[ "$rc" -eq 0 ] && ok || bad "T11: dispatch pass exited $rc (out: $out)"
grep -q "re-parked: t_hold (ready -> blocked, named hold lifted by the dispatch sweep)" <<<"$out" \
	&& ok || bad "T11: t_hold not re-parked (out: $out)"
sh2=$(sql "$FDB_N" "SELECT id||' '||status||' '||claim_lock FROM tasks WHERE id IN ('t_hold','t_hold2') ORDER BY id;")
[ "$sh2" = "t_hold blocked pibtw:v0.14.0-hold
t_hold2 blocked pibtw:design-hold" ] \
	&& ok || bad "T11: parked shape wrong after pass (got: $sh2)"
s=$(sql "$FDB_N" "SELECT status FROM tasks WHERE id='t_pid';")
[ "$s" = "ready" ] && ok || bad "T11: pid-shaped lock was re-parked ($s) - restore overreached"
rm -rf "$FDHOME"

# T12 (local + CI): guard bug #12 - the cap is the LIVE config knob
# kanban.max_in_progress_per_profile, not a hardcode (CAP=4 drifted from
# the law: the config said 2, the guard could spawn past the sanctioned
# concurrency). Pinned here: sandbox home with the key -> CAP reads it;
# key absent or file absent -> floor 2 (card t_0303d69d: reachable only
# through the suite's FD_ALLOW_MISSING_CONFIG=1 opt-in, and loudly - see
# T27 for the refusal that a LIVE home gets); --max overrides the config.
# The config is read from the resolved ROOT (<hermes-home>/config.yaml -
# the LIVE config the tick reads), never a $HOME/.hermes hardcode.
CFHOME=$(mktemp -d); CFHOME_N=$(mixpath "$CFHOME")
mkdir -p "$CFHOME/kanban/boards/project-omega" "$CFHOME/bin"
printf 'project-omega\n' >"$CFHOME/kanban/current"
CFB_N="$CFHOME_N/kanban/boards/project-omega/kanban.db"
sqlex "$CFB_N" "CREATE TABLE tasks(id TEXT, status TEXT, title TEXT DEFAULT '', body TEXT DEFAULT '',
  claim_lock TEXT, claim_expires INTEGER, priority INTEGER DEFAULT 0, created_at TEXT,
  worker_pid INTEGER, last_heartbeat_at INTEGER);"
out=$(HOME="$CFHOME" HERMES_HOME= HERMES_KANBAN_HOME="$CFHOME_N" HERMES_KANBAN_DB= PATH="$(posixpath "$CFHOME/bin"):$PATH" bash "$GUARD" --dry-run 2>&1)
grep -q "cap=2" <<<"$out" && ok || bad "T12: no config file -> cap must fall back to 2 (out: $out)"
printf 'kanban:\n  max_in_progress_per_profile: 4\n' >"$CFHOME/config.yaml"
out=$(HOME="$CFHOME" HERMES_HOME= HERMES_KANBAN_HOME="$CFHOME_N" HERMES_KANBAN_DB= PATH="$(posixpath "$CFHOME/bin"):$PATH" bash "$GUARD" --dry-run 2>&1)
grep -q "cap=4" <<<"$out" && ok || bad "T12: config knob not read (out: $out)"
out=$(HOME="$CFHOME" HERMES_HOME= HERMES_KANBAN_HOME="$CFHOME_N" HERMES_KANBAN_DB= PATH="$(posixpath "$CFHOME/bin"):$PATH" bash "$GUARD" --dry-run --max 1 2>&1)
grep -q "cap=1" <<<"$out" && ok || bad "T12: --max must override the config cap (out: $out)"
rm -rf "$CFHOME"

# T13 (local + CI): guard bug #13 (proven live 2026-10-31) - the pre-pass
# snapshot recorded a drifted hold VERBATIM. A card that reached pass
# start ALREADY drifted (status='ready' + named hold, promoted by a
# recompute_ready OUTSIDE the guard: crashed tick, bare kanban CLI call)
# was snapshotted as ready; the restore saw ready->ready = no drift, and
# the park stayed laundered across every later pass (proven live:
# promote events kept firing on t_55a3fc4b/t_95c91f9c after bug #11's
# fix). Pinned here: BOTH drifting shapes (v0.14.0-style hold and
# design-hold) at pass start in READY -> the snapshot parks them and
# names the normalization; the stub recompute_ready flips them again;
# the restore re-parks; final shape blocked + locks intact.
FDHOME=$(mktemp -d); FDHOME_N=$(mixpath "$FDHOME")
mkdir -p "$FDHOME/kanban/boards/project-omega" "$FDHOME/bin"
printf 'project-omega\n' >"$FDHOME/kanban/current"
DRB_N="$FDHOME_N/kanban/boards/project-omega/kanban.db"
sqlex "$DRB_N" "CREATE TABLE tasks(id TEXT, status TEXT, title TEXT DEFAULT '', body TEXT DEFAULT '',
  claim_lock TEXT, claim_expires INTEGER, priority INTEGER DEFAULT 0, created_at TEXT,
  worker_pid INTEGER, last_heartbeat_at INTEGER);
INSERT INTO tasks VALUES('t_drun','running','go bits','pure go bits','pibtw:1',NULL,0,'2026-10-31T01:00',NULL,NULL);
INSERT INTO tasks VALUES('t_dready','ready','legal filler','filler','' ,NULL,0,'2026-10-30T00:30',NULL,NULL);
INSERT INTO tasks VALUES('t_drift14','ready','terminal module hold','design gate','pibtw:v0.14.0-hold',NULL,0,'2026-10-30T01:00',NULL,NULL);
INSERT INTO tasks VALUES('t_driftde','ready','browser module hold','design gate','pibtw:design-hold',NULL,0,'2026-10-30T01:01',NULL,NULL);"
cat >"$FDHOME/bin/hermes" <<'EOF'
#!/usr/bin/env bash
py=$(command -v python3 || command -v python)
exec "$py" - "$HERMES_STUB_DB" <<'PYEOF'
import sqlite3, sys
# stub: mimic recompute_ready - parentless non-sticky todo/blocked cards
# go ready regardless of claim_lock (proven live behavior).
con = sqlite3.connect(sys.argv[1], timeout=10)
con.execute("UPDATE tasks SET status='ready' WHERE status IN ('todo','blocked');")
con.commit()
print("Spawned: 0")
PYEOF
EOF
chmod +x "$FDHOME/bin/hermes"
out=$(HOME="$FDHOME" HERMES_HOME= HERMES_KANBAN_HOME="$FDHOME_N" HERMES_KANBAN_DB= PATH="$(posixpath "$FDHOME/bin"):$PATH" HERMES_STUB_DB="$DRB_N" bash "$GUARD" --dry-run 2>&1)
rc=$?
[ "$rc" -eq 0 ] && ok || bad "T13: dry-run exited $rc (out: $out)"
s=$(sql "$DRB_N" "SELECT count(*) FROM tasks WHERE status='ready' AND coalesce(claim_lock,'') != '';")
[ "$s" = "2" ] && ok || bad "T13: dry-run flipped the drifted holds (ready-with-hold count: $s)"
out=$(HOME="$FDHOME" HERMES_HOME= HERMES_KANBAN_HOME="$FDHOME_N" HERMES_KANBAN_DB= PATH="$(posixpath "$FDHOME/bin"):$PATH" HERMES_STUB_DB="$DRB_N" bash "$GUARD" 2>&1)
rc=$?
[ "$rc" -eq 0 ] && ok || bad "T13: dispatch pass exited $rc (out: $out)"
grep -q "hold-drift normalized: t_drift14 (ready -> blocked" <<<"$out" \
	&& ok || bad "T13: v0.14.0 drift not normalized at snapshot (out: $out)"
grep -q "hold-drift normalized: t_driftde (ready -> blocked" <<<"$out" \
	&& ok || bad "T13: design-hold drift not normalized at snapshot (out: $out)"
grep -q "re-parked: t_drift14 (ready -> blocked" <<<"$out" \
	&& ok || bad "T13: re-promoted hold not re-parked by the restore (out: $out)"
sh13=$(sql "$DRB_N" "SELECT id||'|'||status||'|'||claim_lock FROM tasks WHERE id LIKE 't_drift%' ORDER BY id;")
[ "$sh13" = "t_drift14|blocked|pibtw:v0.14.0-hold
t_driftde|blocked|pibtw:design-hold" ] \
	&& ok || bad "T13: parked shape wrong after pass (got: $sh13)"
rm -rf "$FDHOME"

# T14 (local + CI): strict arg validation - unknown flags, malformed
# --max values and bare --help must die BEFORE any state is touched.
# Proven live 2026-11-02: `factory-dispatch.sh --help` printed the
# verdicts and then EXECUTED a real dispatch (Spawned: 1, run 871) - the
# parse loop had no default-reject branch. Pinned here: every refusal
# exits 2 (help: 0), usage text prints, and ZERO dispatch side effects
# occur: the stub hermes logs every invocation and the fake board keeps
# its exact status/lock shape. Legal invocations (bare pass, --max N,
# dry-run) stay covered by T9/T10/T12.
FDHOME=$(mktemp -d); FDHOME_N=$(mixpath "$FDHOME")
mkdir -p "$FDHOME/kanban/boards/project-omega" "$FDHOME/bin"
printf 'project-omega\n' >"$FDHOME/kanban/current"
AVB_N="$FDHOME_N/kanban/boards/project-omega/kanban.db"
sqlex "$AVB_N" "CREATE TABLE tasks(id TEXT, status TEXT, title TEXT DEFAULT '', body TEXT DEFAULT '',
  claim_lock TEXT, claim_expires INTEGER, priority INTEGER DEFAULT 0, created_at TEXT,
  worker_pid INTEGER, last_heartbeat_at INTEGER);
INSERT INTO tasks VALUES('t_cand','ready','webui fix','FILES: engine/webui/',NULL,0,0,'2026-11-01T01:00',NULL,NULL);"
cat >"$FDHOME/bin/hermes" <<'EOF'
#!/usr/bin/env bash
echo "[STUB CALLED] $*" >>"${HERMES_STUB_LOG:?}"   # ANY invocation = side effect
echo "Spawned: 1"
EOF
chmod +x "$FDHOME/bin/hermes"
SNAP0=$(sql "$AVB_N" "SELECT id||' '||status||' '||coalesce(claim_lock,'') FROM tasks;")
stub_log="$FDHOME/stub-calls.log"; : >"$stub_log"
no_side_effect() {  # rc, stub log, board shape all match refusal law
  local rc="$1" want="$2" msg="$3" log rcnt
  log=$(cat "$stub_log" 2>/dev/null || echo MISSING)
  rcnt=$(sql "$AVB_N" "SELECT count(*) FROM tasks WHERE status='running';")
  s=$(sql "$AVB_N" "SELECT id||' '||status||' '||coalesce(claim_lock,'') FROM tasks;")
  [ "$s" = "$SNAP0" ] || bad "$msg: board shape drifted ('$s' != '$SNAP0')"
  [ "$rcnt" = "0" ] || bad "$msg: a card entered running (spawn side effect)"
  [ "$log" = "" ] || bad "$msg: stub hermes invoked ('${log:-MISSING}')"
  [ "$rc" = "$want" ] || bad "$msg: exit $rc (expected $want)"
}
out=$(HOME="$FDHOME" HERMES_HOME= HERMES_KANBAN_HOME="$FDHOME_N" HERMES_KANBAN_DB= PATH="$(posixpath "$FDHOME/bin"):$PATH" HERMES_STUB_LOG="$stub_log" bash "$GUARD" --help 2>&1); rc=$?
[ "$rc" = "0" ] || bad "T14: --help exited $rc (expected 0)"
grep -q "collision-aware dispatch" <<<"$out" || bad "T14: --help printed no usage (out: $out)"
no_side_effect "$rc" 0 "T14 --help"
out=$(HOME="$FDHOME" HERMES_HOME= HERMES_KANBAN_HOME="$FDHOME_N" HERMES_KANBAN_DB= PATH="$(posixpath "$FDHOME/bin"):$PATH" HERMES_STUB_LOG="$stub_log" bash "$GUARD" -h 2>&1); rc=$?
[ "$rc" = "0" ] || bad "T14: -h exited $rc (expected 0)"
no_side_effect "$rc" 0 "T14 -h"
out=$(HOME="$FDHOME" HERMES_HOME= HERMES_KANBAN_HOME="$FDHOME_N" HERMES_KANBAN_DB= PATH="$(posixpath "$FDHOME/bin"):$PATH" HERMES_STUB_LOG="$stub_log" bash "$GUARD" --typo 2>&1); rc=$?
grep -q "unknown argument: --typo" <<<"$out" || bad "T14: --typo message wrong (out: $out)"
grep -q "collision-aware dispatch" <<<"$out" || bad "T14: --typo printed no usage"
no_side_effect "$rc" 2 "T14 --typo"
out=$(HOME="$FDHOME" HERMES_HOME= HERMES_KANBAN_HOME="$FDHOME_N" HERMES_KANBAN_DB= PATH="$(posixpath "$FDHOME/bin"):$PATH" HERMES_STUB_LOG="$stub_log" bash "$GUARD" --max 2>&1); rc=$?
grep -q -- "--max needs a value" <<<"$out" || bad "T14: valueless --max message wrong (out: $out)"
no_side_effect "$rc" 2 "T14 --max missing value"
out=$(HOME="$FDHOME" HERMES_HOME= HERMES_KANBAN_HOME="$FDHOME_N" HERMES_KANBAN_DB= PATH="$(posixpath "$FDHOME/bin"):$PATH" HERMES_STUB_LOG="$stub_log" bash "$GUARD" --max abc 2>&1); rc=$?
grep -q -- "--max must be a positive integer" <<<"$out" || bad "T14: non-integer --max message wrong (out: $out)"
no_side_effect "$rc" 2 "T14 --max abc"
out=$(HOME="$FDHOME" HERMES_HOME= HERMES_KANBAN_HOME="$FDHOME_N" HERMES_KANBAN_DB= PATH="$(posixpath "$FDHOME/bin"):$PATH" HERMES_STUB_LOG="$stub_log" bash "$GUARD" --max 0 2>&1); rc=$?
no_side_effect "$rc" 2 "T14 --max 0"
rm -rf "$FDHOME"

# T15 (local + CI): home resolution + loud refusal (2026-11-05 card). A
# POSIX-style home WITHOUT a kanban dir plus a LOCALAPPDATA-style home WITH
# a populated project-omega board: the guard must pick the populated one
# (the CLI's platform-default chain - env vars first, then LOCALAPPDATA,
# then POSIX $HOME), resolve the named board through <root>/kanban/current,
# and resolve a profile-shaped HERMES_HOME (<root>/profiles/<name>) to its
# ROOT. When NEITHER home carries a board, the refusal is LOUD (exit 3) -
# the old bug printed verdicts computed from EMPTY lists with exit 0.
FDHOME=$(mktemp -d); FDHOME_N=$(mixpath "$FDHOME")
mkdir -p "$FDHOME/posixhome/.hermes"          # POSIX-style home: no kanban inside
mkdir -p "$FDHOME/app/hermes/kanban/boards/project-omega"
mkdir -p "$FDHOME/empty"                      # LOCALAPPDATA-style home: no hermes dir
mkdir -p "$FDHOME/rooth/hermes/kanban/boards/project-omega" \
         "$FDHOME/rooth/hermes/profiles/w1"   # a profile-shaped HERMES_HOME
ADB_N="$FDHOME_N/app/hermes/kanban/boards/project-omega/kanban.db"
sqlex "$ADB_N" "CREATE TABLE tasks(id TEXT, status TEXT, title TEXT DEFAULT '', body TEXT DEFAULT '',
  claim_lock TEXT, claim_expires INTEGER, priority INTEGER DEFAULT 0, created_at TEXT,
  worker_pid INTEGER, last_heartbeat_at INTEGER);
INSERT INTO tasks VALUES('t_pop','ready','populated candidate','FILES: engine/webui/',NULL,0,0,'2026-11-05T01:00',NULL,NULL);"
printf 'project-omega\n' >"$FDHOME/app/hermes/kanban/current"
PDB_N="$FDHOME_N/rooth/hermes/kanban/boards/project-omega/kanban.db"
sqlex "$PDB_N" "CREATE TABLE tasks(id TEXT, status TEXT, title TEXT DEFAULT '', body TEXT DEFAULT '',
  claim_lock TEXT, claim_expires INTEGER, priority INTEGER DEFAULT 0, created_at TEXT,
  worker_pid INTEGER, last_heartbeat_at INTEGER);
INSERT INTO tasks VALUES('t_prof','ready','profile-root candidate','FILES: engine/webui/',NULL,0,0,'2026-11-05T01:00',NULL,NULL);"
printf 'project-omega\n' >"$FDHOME/rooth/hermes/kanban/current"

# T15a: POSIX home empty + LOCALAPPDATA home populated -> picks the populated one
out=$(HOME="$FDHOME/posixhome" LOCALAPPDATA="$FDHOME_N/app" HERMES_HOME= HERMES_KANBAN_HOME= HERMES_KANBAN_DB= HERMES_KANBAN_BOARD= bash "$GUARD" --dry-run 2>&1)
rc=$?
[ "$rc" -eq 0 ] && ok || bad "T15a: dry-run on the populated LOCALAPPDATA-style home exited $rc (out: $out)"
grep -q "legal: t_pop" <<<"$out" && ok || bad "T15a: populated board not picked (out: $out)"
grep -q "command not found" <<<"$out" && bad "T15a: shell-level command failure leaked (out: $out)" || ok

# T15b: NEITHER home carries a board -> loud refusal, never empty-list verdicts
out=$(HOME="$FDHOME/posixhome" LOCALAPPDATA="$FDHOME_N/empty" HERMES_HOME= HERMES_KANBAN_HOME= HERMES_KANBAN_DB= HERMES_KANBAN_BOARD= bash "$GUARD" --dry-run 2>&1)
rc=$?
[ "$rc" -eq 3 ] && ok || bad "T15b: missing board DB refused with exit $rc (expected 3)"
grep -q "board DB not found" <<<"$out" && ok || bad "T15b: refusal was not loud (out: $out)"
grep -qE "^(hold|legal):" <<<"$out" && bad "T15b: verdicts printed from EMPTY lists (out: $out)" || ok

# T15c: a profile-shaped HERMES_HOME (<root>/profiles/<name>) names its ROOT
out=$(HOME="$FDHOME/posixhome" LOCALAPPDATA="$FDHOME_N/app" HERMES_HOME="$FDHOME_N/rooth/hermes/profiles/w1" HERMES_KANBAN_HOME= HERMES_KANBAN_DB= HERMES_KANBAN_BOARD= bash "$GUARD" --dry-run 2>&1)
rc=$?
[ "$rc" -eq 0 ] && ok || bad "T15c: profile-shaped HERMES_HOME dry-run exited $rc (out: $out)"
grep -q "legal: t_prof" <<<"$out" && ok || bad "T15c: profile-shaped HERMES_HOME did not resolve to its ROOT board (out: $out)"
rm -rf "$FDHOME"

# T16 (local + CI): the PAIR VERDICT - the dry-run states the pairing law for
# the would-spawn head set (first SLOTS ready/unclaimed cards in dispatch
# order, SLOTS = cap - running). The live miss this pins (tick 2026-11-07
# 15:36): running=0, TWO go head cards, `--max 2` - every candidate read
# legal against the empty running set, the pass spawned a Go+Go pair the law
# forbids. Per-candidate verdicts can never answer the --max question; the
# pair line must. Shapes pinned: forbidden go+go at running=0 (the exact
# miss, cap-derived and --max paths), sanctioned go+webui and webui+webui
# with disjoint FILES, forbidden same-file, single candidate, empty board,
# and the class-list containment law over a multi-element running class list
# (docs,go,webui) - the go candidate must hold even though the running go
# card exposes NO surface tokens (the unconditional class leg).
PAIRRUN() {  # $1 = seed SQL, rest = extra guard args; prints the dry-run
  local seed="$1" home db out
  shift
  home=$(mktemp -d)
  mkdir -p "$home/kanban/boards/project-omega"
  printf 'project-omega\n' >"$home/kanban/current"
  # PAIR_CONFIG declares the seats for the case (the trio cases need cap 3).
  if [ -n "${PAIR_CONFIG:-}" ]; then printf '%s\n' "$PAIR_CONFIG" >"$home/config.yaml"; fi
  db="$(mixpath "$home")/kanban/boards/project-omega/kanban.db"
  sqlex "$db" "CREATE TABLE tasks(id TEXT, status TEXT, title TEXT DEFAULT '', body TEXT DEFAULT '',
  claim_lock TEXT, claim_expires INTEGER, priority INTEGER DEFAULT 0, created_at TEXT,
  worker_pid INTEGER, last_heartbeat_at INTEGER);
$seed"
  out=$(HOME="$home" HERMES_HOME= HERMES_KANBAN_HOME="$(mixpath "$home")" HERMES_KANBAN_DB= HERMES_KANBAN_BOARD= \
    bash "$GUARD" --dry-run "$@" 2>&1)
  rm -rf "$home"
  printf '%s' "$out"
}
GO1="INSERT INTO tasks VALUES('t_go1','ready','go one','FILES: scripts/factory-dispatch.sh',NULL,NULL,5,'2026-11-07T15:00',NULL,NULL);"
GO2="INSERT INTO tasks VALUES('t_go2','ready','go two','FILES: harness/cron/runner.go',NULL,NULL,5,'2026-11-07T15:01',NULL,NULL);"
WEB="INSERT INTO tasks VALUES('t_web','ready','webui one','FILES: engine/webui/app/pages/x.vue',NULL,NULL,5,'2026-11-07T15:02',NULL,NULL);"

# T16a: running=0, go+go at the head, cap 2 - SANCTIONED since the 2026-11-10
# ruling when the surfaces are provably disjoint (go1 and go2 name unrelated
# files, so both go legal and the pair is sanctioned).
out=$(PAIRRUN "$GO1
$GO2")
grep -qF 'pair: sanctioned (t_go1 t_go2, classes go+go, FILES disjoint)' <<<"$out" \
	&& ok || bad "T16a: disjoint go+go head not sanctioned (out: $out)"
grep -q "^legal: t_go2" <<<"$out" \
	&& ok || bad "T16a: disjoint go+go - t_go2 should be legal (out: $out)"
grep -q "^legal: t_go1" <<<"$out" \
	&& ok || bad "T16a: t_go1 should stay legal (out: $out)"

# T16a2: go+go sharing a file - the same-pass leg HOLDS the second card, so the
# pair line (legal head only) reports the single card that will actually spawn.
# The class law itself is asserted above by T16a; here the hold is the proof.
out=$(PAIRRUN "$GO1
INSERT INTO tasks VALUES('t_go3','ready','go three','FILES: scripts/factory-dispatch.sh',NULL,NULL,5,'2026-11-07T15:01',NULL,NULL);")
grep -q "^hold: t_go3" <<<"$out" \
	&& ok || bad "T16a2: the same-pass leg did not hold t_go3 (out: $out)"
grep -qF 'pair: sanctioned (t_go1, single would-spawn candidate)' <<<"$out" \
	&& ok || bad "T16a2: held card leaked into the pair verdict (out: $out)"

# T16a3: a HELD candidate must not poison the pair verdict. Dispatch order puts
# t_go1 (legal) then t_go3 (held, collides with t_go1) then t_web (legal): two
# slots are free and both legal cards can spawn, so the pair line must name
# them, not the card the pass already held. Live shape 2026-11-10: the old raw
# head read `forbidden` here and the tick dispatched ONE worker instead of two.
out=$(PAIRRUN "$GO1
INSERT INTO tasks VALUES('t_go3','ready','go three','FILES: scripts/factory-dispatch.sh',NULL,NULL,5,'2026-11-07T15:01',NULL,NULL);
$WEB")
grep -qF 'pair: sanctioned (t_go1 t_web, classes go+webui, FILES disjoint)' <<<"$out" \
	&& ok || bad "T16a3: held candidate poisoned the legal pair (out: $out)"
grep -q "held this pass" <<<"$out" \
	&& bad "T16a3: held-this-pass caveat must be dead (out: $out)" || ok

# T16b: sanctioned go+webui (the only sanctioned mixed pair), disjoint FILES.
out=$(PAIRRUN "$GO1
$WEB")
grep -qF 'pair: sanctioned (t_go1 t_web, classes go+webui, FILES disjoint)' <<<"$out" \
	&& ok || bad "T16b: go+webui head not sanctioned (out: $out)"

# T16c: sanctioned webui+webui, disjoint FILES (class must not forbid it).
out=$(PAIRRUN "INSERT INTO tasks VALUES('t_w1','ready','webui one','FILES: engine/webui/app/pages/a.vue',NULL,NULL,5,'2026-11-07T15:00',NULL,NULL);
INSERT INTO tasks VALUES('t_w2','ready','webui two','FILES: engine/webui/test/b.test.ts',NULL,NULL,5,'2026-11-07T15:01',NULL,NULL);")
grep -qF 'pair: sanctioned (t_w1 t_w2, classes webui+webui, FILES disjoint)' <<<"$out" \
	&& ok || bad "T16c: webui+webui with disjoint FILES not sanctioned (out: $out)"

# T16d: same-file collision - two webui candidates naming the same file. The
# per-candidate leg holds t_d2, so only t_d1 can spawn and the pair line (legal
# head) names one card. The collision law is proven by the hold itself.
out=$(PAIRRUN "INSERT INTO tasks VALUES('t_d1','ready','webui one','FILES: engine/webui/app/components/dock.vue',NULL,NULL,5,'2026-11-07T15:00',NULL,NULL);
INSERT INTO tasks VALUES('t_d2','ready','webui two','FILES: engine/webui/app/components/dock.vue',NULL,NULL,5,'2026-11-07T15:01',NULL,NULL);")
grep -q "^hold: t_d2  (same-file: webui/app/components/dock.vue" <<<"$out" \
	&& ok || bad "T16d: same-file collision did not hold t_d2 (out: $out)"
grep -qF 'pair: sanctioned (t_d1, single would-spawn candidate)' <<<"$out" \
	&& ok || bad "T16d: held card leaked into the pair verdict (out: $out)"

# T16d2: a bench-only surface under scripts/bench/. Before the root cleanup the
# bench image lived in a root docker folder, which sat outside the rooted scan,
# so a card whose writes all live there produced ZERO tokens on both sides - the empty
# token set can never overlap, which is the same false-legal class the engine/
# miss recorded above. The running card is webui-class on purpose: a go-class
# sibling would hold on the class leg alone (unprovable go pair) and hide
# whether the bench token exists at all, so the hold below is the surface leg.
# The docs candidate is the control - it proves the bench token holds, not a
# blanket surface.
out=$(PAIRRUN "INSERT INTO tasks VALUES('t_dockrun','running','image bump','FILES: webui/app/pages/dock.vue scripts/bench/Dockerfile.test','pibtw:1',NULL,5,'2026-12-01T10:00',NULL,NULL);
INSERT INTO tasks VALUES('t_dockcand','ready','image tag','FILES: scripts/bench/Dockerfile.test',NULL,NULL,5,'2026-12-01T10:01',NULL,NULL);
INSERT INTO tasks VALUES('t_doccand','ready','docs touch','FILES: docs/cli.md',NULL,NULL,5,'2026-12-01T10:02',NULL,NULL);")
grep -qF 'hold: t_dockcand  (same-file: scripts/bench/Dockerfile.test)' <<<"$out" \
	&& ok || bad "T16d2: a scripts/bench FILES line produced no token - the candidate held nothing beside a running bench write (out: $out)"
grep -q "^legal: t_dockcand" <<<"$out" \
	&& bad "T16d2: the bench candidate leaked as legal (out: $out)" || ok
grep -q "^legal: t_doccand" <<<"$out" \
	&& ok || bad "T16d2: the docs candidate must stay legal - the bench token is what holds, not a blanket surface (out: $out)"

# T16e: a single head slot forms no pair - sanctioned, and it names the card.
out=$(PAIRRUN "$GO1")
grep -qF 'pair: sanctioned (t_go1, single would-spawn candidate)' <<<"$out" \
	&& ok || bad "T16e: single-candidate head not sanctioned (out: $out)"

# T16f: --max 1 -> SLOTS 1 -> one head slot, so the same two go cards are not
# a pair this pass (the --max decision is what the line exists to inform).
out=$(PAIRRUN "$GO1
$GO2" --max 1)
grep -qF 'pair: sanctioned (t_go1, single would-spawn candidate)' <<<"$out" \
	&& ok || bad "T16f: --max 1 head must be a single slot (out: $out)"
grep -q "cap=1" <<<"$out" && ok || bad "T16f: --max did not set the cap (out: $out)"

# T16g: --max 2 on the SAME board reaches two slots - the explicit path must
# run the same slot math as the cap path. Disjoint go+go is sanctioned since
# the 2026-11-10 ruling, so the verdict is sanctioned on BOTH paths.
out=$(PAIRRUN "$GO1
$GO2" --max 2)
grep -qF 'pair: sanctioned (t_go1 t_go2, classes go+go, FILES disjoint)' <<<"$out" \
	&& ok || bad "T16g: --max 2 disjoint go+go head not sanctioned (out: $out)"

# T16h: empty board - the line still prints, never a silent absence (an
# empty verdict section must be distinguishable from a blind computation).
out=$(PAIRRUN "SELECT 1;")
grep -qF 'pair: sanctioned (none, empty would-spawn set)' <<<"$out" \
	&& ok || bad "T16h: empty board printed no pair verdict (out: $out)"

# T16i: class-list containment + the unconditional class leg. Three running
# cards (docs, go, webui) make RC='docs,go,webui,': the go candidate must
# hold even though the running go card exposes NO surface tokens (the gate
# that read it legal live, tick 2026-11-07 18:36). SLOTS = 2 - 3 < 0 -> 0.
out=$(PAIRRUN "INSERT INTO tasks VALUES('t_rdoc','running','doc bits','FILES: docs/cli.md','pibtw:1',NULL,5,'2026-11-07T14:00',NULL,NULL);
INSERT INTO tasks VALUES('t_rgo','running','go bits','pure go bits','pibtw:2',NULL,5,'2026-11-07T14:01',NULL,NULL);
INSERT INTO tasks VALUES('t_rweb','running','webui bits','FILES: engine/webui/app/','pibtw:3',NULL,5,'2026-11-07T14:02',NULL,NULL);
INSERT INTO tasks VALUES('t_cgo','ready','go candidate','FILES: cmd/omega/loop.go',NULL,NULL,5,'2026-11-07T15:00',NULL,NULL);
INSERT INTO tasks VALUES('t_cdoc','ready','doc candidate','FILES: docs/other.md',NULL,NULL,5,'2026-11-07T15:01',NULL,NULL);")
grep -qF 'hold: t_cgo  (go-class beside go with unproven surface: running=[docs,go,webui,]' <<<"$out" \
	&& ok || bad "T16i: go candidate beside a token-less running go card not held (out: $out)"
grep -q "^legal: t_cdoc" <<<"$out" \
	&& ok || bad "T16i: doc candidate should stay legal - a FILES: docs/ card must class docs, not go (out: $out)"
grep -qF 'pair: sanctioned (none, empty would-spawn set)' <<<"$out" \
	&& ok || bad "T16i: running > cap must give zero head slots (out: $out)"

# T17 (local + CI): a card with NO `FILES:` line is UNPROVABLE, not precise
# (card t_2d0d48ac, live 2026-11-11). The old guard read the ABSENCE as proof:
# candidate_tokens() fell back to the whole body prose, imprecise_surface()
# inspected the FILES line only, found nothing bare and answered "precise", so
# a card that declares no write surface at all got the EASIEST pairing -
# t_cfc2aa58 (no FILES line, BLOCKED) was spawned beside the webui card
# t_b5784de3 as `pair: sanctioned ... FILES disjoint` on a surface nobody
# proved. Pinned shapes: (T17a) the incident - a no-FILES card beside a legal
# card reads forbidden and the reason NAMES the missing line, while the
# no-FILES card stays legal on its own (the prose fallback still serves a
# SINGLE dispatch); (T17b) the go+go leg holds the pair and names the card
# that must grow a FILES line; (T17c) the boundary - `FILES:` with no value
# declares nothing either; (T17d) the CONTROL - the same fixture with a real
# FILES line still pairs, so the rule is the absent line, never a blanket
# pair ban (the sanctioned shapes stay green: T16a/T16b/T16c/T16d/T16g).
NF_WEB="INSERT INTO tasks VALUES('t_nofiles','ready','webui tweak','the fix lands in webui/app/pages/y.vue and its test',NULL,NULL,5,'2026-11-07T14:00',NULL,NULL);"
NF_GO="INSERT INTO tasks VALUES('t_nfgo','ready','cron wake entry','the cron runner in harness/cron/runner.go drops its wake entry',NULL,NULL,5,'2026-11-07T14:00',NULL,NULL);"

# T17a: no FILES line beside a legal webui card -> forbidden pair, named reason.
out=$(PAIRRUN "$NF_WEB
$WEB")
grep -q "^legal: t_nofiles" <<<"$out" \
	&& ok || bad "T17a: a no-FILES card must stay legal alone - the prose fallback serves single dispatch, only the pair is forbidden (out: $out)"
grep -qF 'pair: forbidden (t_nofiles t_web, no FILES: line on t_nofiles - unprovable surface, never a pair)' <<<"$out" \
	&& ok || bad "T17a: no FILES line is unprovable, not precise - the pair was not forbidden / reason did not name the missing line (out: $out)"

# T17b: the go+go leg - the no-FILES go card makes the pair unprovable, and the
# hold names it (same-pass leg: t_nfgo went legal first, t_gofl follows it).
out=$(PAIRRUN "$NF_GO
INSERT INTO tasks VALUES('t_gofl','ready','memory store','FILES: harness/memory/store.go',NULL,NULL,5,'2026-11-11T05:01',NULL,NULL);")
grep -q "^legal: t_nfgo" <<<"$out" \
	&& ok || bad "T17b: no-FILES go card should stay legal alone (out: $out)"
grep -q "^hold: t_gofl  (go-class beside go with unproven surface" <<<"$out" \
	&& ok || bad "T17b: no FILES line is unprovable, not precise - the go pair was not held (out: $out)"
grep -qF 'absent FILES: line is unprovable, never precise: same-pass t_nfgo' <<<"$out" \
	&& ok || bad "T17b: the hold reason did not name the FILES-less card (out: $out)"

# T17c: the boundary - a `FILES:` line with NO value declares no surface either.
out=$(PAIRRUN "INSERT INTO tasks VALUES('t_empty','ready','empty surface','FILES:',NULL,NULL,5,'2026-11-07T14:00',NULL,NULL);
$WEB")
grep -qF 'pair: forbidden (t_empty t_web, no FILES: line on t_empty - unprovable surface, never a pair)' <<<"$out" \
	&& ok || bad "T17c: an EMPTY FILES line must read absent, not precise (out: $out)"

# T17d: CONTROL - the same two-card fixture with a real FILES line still pairs.
out=$(PAIRRUN "INSERT INTO tasks VALUES('t_precise','ready','webui tweak','FILES: webui/app/pages/y.vue',NULL,NULL,5,'2026-11-07T14:00',NULL,NULL);
$WEB")
grep -qF 'pair: sanctioned (t_precise t_web, classes webui+webui, FILES disjoint)' <<<"$out" \
	&& ok || bad "T17d: a declared FILES surface must still pair - the rule is the ABSENT line, not a pair ban (out: $out)"

# T18 (local + CI): the PROSE legs of class_of() match on WORD BOUNDARIES (card
# t_64255dca, tagged during the t_2d0d48ac review). The webui leg grepped
# "webui\|webui\|nuxt\|spa" - a bare `spa` alternative is a SUBSTRING, and it
# matches "di+spa+tch" and "space". This factory's card prose says "dispatch"
# constantly, so ANY FILES-less card mentioning a dispatch classed webui
# whatever its real surface (that is why the t_2d0d48ac incident pair reported
# `classes webui+webui`). Class feeds the go+go hold legs, so the misclass let
# a go-shaped FILES-less candidate skip the class-leg hold beside a running go
# card. Pinned shapes: (T18a) the dispatch fixture classes go, "space" classes
# go, and the TRUE hits still class webui (engine/webui prose, nuxt.config.ts,
# the word SPA) while docs prose stays docs - no over-tightening; (T18b) the
# harm itself - a FILES-less dispatch card beside a RUNNING go card must HOLD
# (pre-change the same fixture read `legal: t_dispatch`, the class leg skipped);
# (T18c) the PRE-change prose body pinned verbatim still answers webui for that
# very row, so the fixture is the exact red this fix removes rather than a
# shape that happens to pass.
T18DB=$(mktemp); T18DB_N=$(mixpath "$T18DB")
sqlex "$T18DB_N" "CREATE TABLE tasks(id TEXT, status TEXT, title TEXT DEFAULT '', body TEXT DEFAULT '',
  claim_lock TEXT, claim_expires INTEGER, priority INTEGER DEFAULT 0, created_at TEXT,
  worker_pid INTEGER, last_heartbeat_at INTEGER);
INSERT INTO tasks VALUES('t_dispatch','ready','dispatch guard sweep','the dispatch pass prints verdicts for the oldest ready card','',NULL,5,'2026-11-11T05:00',NULL,NULL);
INSERT INTO tasks VALUES('t_space','ready','free space check','disk space on the pi host','',NULL,5,'2026-11-11T05:01',NULL,NULL);
INSERT INTO tasks VALUES('t_webprose','ready','dock tweak','the engine/webui dock pane and its nuxt route','',NULL,5,'2026-11-11T05:02',NULL,NULL);
INSERT INTO tasks VALUES('t_spaprose','ready','spa tweak','the spa dock pane','',NULL,5,'2026-11-11T05:03',NULL,NULL);
INSERT INTO tasks VALUES('t_docsprose','ready','doc pass','documentation tidy-up in docs/cli.md','',NULL,5,'2026-11-11T05:04',NULL,NULL);"
# claim_lock '' rather than NULL: class_of() reads the row, claim state is
# irrelevant here, and the dry-run shapes below use their own NULL fixtures.
T18SED="/^DBPY='/,/^'/p; /^dbq()/,/^}/p; /^class_of()/,/^}/p"
out=$(DB="$T18DB_N" PY="$PY" GUARD="$GUARD" SEDEXPR="$T18SED" bash -c '
source <(sed -n "$SEDEXPR" "$GUARD")
# the PRE-change prose body, pinned verbatim: the old legs grepped bare
# substrings and had the doubled "webui\|webui" alternative.
class_of_old() {
  local t
  t=$(dbq "SELECT lower(title||char(32)||body) FROM tasks WHERE id='"'"'$1'"'"';")
  if grep -q "docs/\|documentation" <<<"$t" && ! grep -q "webui" <<<"$t"; then echo docs
  elif grep -q "webui\|webui\|nuxt\|spa" <<<"$t"; then echo webui
  else echo go; fi
}
for id in t_dispatch t_space t_webprose t_spaprose t_docsprose; do
  printf "new %s=%s\n" "$id" "$(class_of "$id")"
done
printf "old t_dispatch=%s\n" "$(class_of_old t_dispatch)"
printf "old t_space=%s\n" "$(class_of_old t_space)"
' 2>&1)
grep -qx "new t_dispatch=go" <<<"$out" \
	&& ok || bad "T18a: a FILES-less card whose prose says 'dispatch' must class go, not webui (out: $out)"
grep -qx "new t_space=go" <<<"$out" \
	&& ok || bad "T18a: 'space' must not class webui either - bare spa is a substring (out: $out)"
grep -qx "new t_webprose=webui" <<<"$out" \
	&& ok || bad "T18a: TRUE webui prose (engine/webui + nuxt) must still class webui (out: $out)"
grep -qx "new t_spaprose=webui" <<<"$out" \
	&& ok || bad "T18a: the word SPA must still class webui - word boundaries, not a removal (out: $out)"
grep -qx "new t_docsprose=docs" <<<"$out" \
	&& ok || bad "T18a: docs prose must still class docs (out: $out)"
grep -qx "old t_dispatch=webui" <<<"$out" \
	&& ok || bad "T18c: the pinned PRE-change prose body no longer reds on the fixture - the shape is not the bug (out: $out)"
grep -qx "old t_space=webui" <<<"$out" \
	&& ok || bad "T18c: the pinned PRE-change body must still misclass 'space' (out: $out)"
rm -f "$T18DB"

# T18b: the harm leg - a FILES-less 'dispatch' candidate beside a RUNNING go
# card. Pre-change the misclass made it webui, so the go-class hold never fired
# and the card read `legal: t_dispatch` (probe receipt on the card). Post-change
# it classes go and holds on the unproven surface, naming itself.
out=$(PAIRRUN "INSERT INTO tasks VALUES('t_rgo','running','cron bits','FILES: harness/cron/runner.go','pibtw:1',NULL,5,'2026-11-11T04:00',NULL,NULL);
INSERT INTO tasks VALUES('t_dispatch','ready','dispatch guard sweep','the dispatcher picks the oldest ready card; this card declares no files line',NULL,NULL,5,'2026-11-11T05:00',NULL,NULL);")
grep -q "^hold: t_dispatch  (go-class beside go with unproven surface" <<<"$out" \
	&& ok || bad "T18b: a FILES-less dispatch card beside a running go card must class go and hold - not skip the class leg as webui (out: $out)"
grep -qF "[absent FILES: line is unprovable, never precise: candidate t_dispatch]" <<<"$out" \
	&& ok || bad "T18b: the hold reason must name the FILES-less candidate (out: $out)"
grep -q "^legal: t_dispatch" <<<"$out" \
	&& bad "T18b: the candidate leaked as legal - the webui misclass is still in the prose leg (out: $out)" || ok

# T19 pins the CLAMP (card t_8a1a46e1): a LIVE `--max N` (N>1) must OBEY the
# pair verdict the dry-run prints, not assume the caller read it. On 2026-11-11
# a tick batched the dry-run and the real dispatch into one terminal call, so
# `pair: forbidden` printed and the real `--max 2` spawned both cards anyway
# (surfaces happened to be disjoint - luck, not law). Shapes pinned: (T19a) a
# forbidden head set with --max 2 hands the inner dispatcher --max 1, spawns
# exactly ONE card, and says so in a loud `clamp:` line naming the ids it
# declined to pair; (T19b) the CONTROL - a sanctioned pair still gets --max 2
# and two spawns; (T19c) a dry-run prints the verdict and NO clamp (the clamp
# never touches dry-run output, and a dry-run never spawns); (T19d) --max 1 is
# already single, so no clamp line (the clamp is for N>1 only).
#
# T19 helper: a LIVE pass against a fake board with a STUB inner dispatcher.
# The stub records the --max it was handed and spawns exactly that many ready
# cards, so the assertions read the real spawn count the pass would produce.
# The stub is found through PATH, and the guard calls bare `hermes` - the
# PATH entry must be POSIX (cygpath -u): a C:/ entry is split at the drive
# colon by MSYS and never resolves, which would silently hand the call to the
# REAL hermes (it refuses in a worker context), reding the log assertion.
# That is a SEPARATE trap from the suite's location sensitivity: a live pass
# also needs the fence stamp at the guard's OWN root (bin/shims/git), which the
# preflight at the top of this file stages for a scratch copy. Both conditions
# hold before any live leg runs, so a `calls: 0` here is a real guard finding.
SPAWN_BASE=$(mktemp -d)
SPAWN_BASE_N=$(mixpath "$SPAWN_BASE")
SPAWN_BASE_U=$(cygpath -u "$SPAWN_BASE" 2>/dev/null || printf '%s' "$SPAWN_BASE")
sphome() { printf '%s' "$SPAWN_BASE/$1"; }
spdb()   { printf '%s' "$SPAWN_BASE_N/$1/kanban/boards/project-omega/kanban.db"; }
splog()  { printf '%s' "$SPAWN_BASE_N/$1/args.log"; }
# spcomment: the onboarding comment calls this case's stub received (card
# t_f6d15b7f) - a SEPARATE file from splog, so the `--max` assertions keep
# reading exactly one dispatch line per pass.
spcomment() { printf '%s' "$SPAWN_BASE_N/$1/comments.log"; }
SPAWNRUN() {  # $1 = case tag (names its board dir), $2 = seed SQL, rest = guard args
  local tag="$1" seed="$2" home hn hu
  shift 2
  home=$(sphome "$tag")
  rm -rf "$home"; mkdir -p "$home/kanban/boards/project-omega" "$home/bin"
  hn=$(mixpath "$home")
  hu="$SPAWN_BASE_U/$tag"
  printf 'project-omega\n' >"$home/kanban/current"
  # SPAWN_CONFIG writes the home's config.yaml for the case: the factory seats
  # come from kanban.max_in_progress_per_profile, so a trio case must declare 3
  # (the knob is still 2 on the live lanes until the config flip lands).
  if [ -n "${SPAWN_CONFIG:-}" ]; then printf '%s\n' "$SPAWN_CONFIG" >"$home/config.yaml"; fi
  : >"$(splog "$tag")"
  : >"$(spcomment "$tag")"
  sqlex "$(spdb "$tag")" "CREATE TABLE tasks(id TEXT, status TEXT, title TEXT DEFAULT '', body TEXT DEFAULT '',
  claim_lock TEXT, claim_expires INTEGER, priority INTEGER DEFAULT 0, created_at TEXT,
  worker_pid INTEGER, last_heartbeat_at INTEGER);
CREATE TABLE task_comments(id INTEGER PRIMARY KEY AUTOINCREMENT, task_id TEXT NOT NULL,
  author TEXT NOT NULL, body TEXT NOT NULL, created_at INTEGER NOT NULL);
$seed"
  cat >"$home/bin/hermes" <<'STUB_EOF'
#!/usr/bin/env bash
# comment calls (card t_f6d15b7f: the SPAWNER posts the onboarding law) are
# recorded on their own log and never re-enter the dispatch math below, so the
# `--max` line this stub writes stays one per pass.
if [ "${1:-} ${2:-}" = "kanban comment" ]; then
  printf '%s\t%s\n' "${3:-}" "${4:-}" >>"${HERMES_STUB_COMMENTS:-/dev/null}"
  exit 0
fi
py=$(command -v python3 || command -v python)
exec "$py" - "$HERMES_STUB_DB" "$HERMES_STUB_LOG" "$@" <<'PYEOF'
import sqlite3, sys
db, log = sys.argv[1], sys.argv[2]
args = sys.argv[3:]
mx = int(args[args.index("--max") + 1]) if "--max" in args else 0
open(log, "a", newline="").write(" ".join(args) + "\n")  # newline="": no CRLF translation
con = sqlite3.connect(db, timeout=10)
order = "ORDER BY priority DESC, created_at"
# --max is a TOTAL concurrency cap (running + spawns), exactly as the real
# inner reads it: _tick_spawn_budget subtracts the post-reclaim running count,
# so the stub must too or a case with a running card would spawn past the ask
# and its assertion would blame the guard for the stub's arithmetic.
running = con.execute("SELECT COUNT(*) FROM tasks WHERE status='running'").fetchone()[0]
room = max(mx - running, 0)
# The assignee gate is the spawner's own: dispatch_once skips a ready row with
# no assignee (`Skipped (unassigned)`) rather than assigning it, so a stub that
# spawned one would let a guard verdict disagree with this count unnoticed.
rows = [r[0] for r in con.execute(
    "SELECT id FROM tasks WHERE status='ready' AND claim_lock IS NULL "
    "AND assignee IS NOT NULL AND assignee != '' " + order)]
# the review lane: dispatch_once claims `status='review' AND claim_lock IS
# NULL` through claim_review_task (review -> running), sharing the same budget
# after the ready lane. Mirrored here so a review-only board's spawn is real.
revs = [r[0] for r in con.execute(
    "SELECT id FROM tasks WHERE status='review' AND claim_lock IS NULL " + order)]
take = rows[:room]
rev_take = revs[:max(room - len(take), 0)]
for cid in take:
    con.execute("UPDATE tasks SET status='running', claim_lock='pibtw:9', worker_pid=1 WHERE id=?", (cid,))
for cid in rev_take:
    con.execute("UPDATE tasks SET status='running', claim_lock='pibtw:9', worker_pid=1 WHERE id=?", (cid,))
con.commit()
print("Spawned: %d (%s)" % (len(take) + len(rev_take), " ".join(take + rev_take)))
PYEOF
STUB_EOF
  chmod +x "$home/bin/hermes"
  out=$(HOME="$home" HERMES_HOME= HERMES_KANBAN_HOME="$hn" HERMES_KANBAN_DB= HERMES_KANBAN_BOARD= \
    PATH="$hu/bin:$PATH" HERMES_STUB_DB="$(spdb "$tag")" HERMES_STUB_LOG="$(splog "$tag")" \
    HERMES_STUB_COMMENTS="$(spcomment "$tag")" \
    bash "$GUARD" "$@" 2>&1)
  printf '%s' "$out"
}

# T19a: forbidden head set (no-FILES card beside a legal webui card) under a
# LIVE --max 2 -> the clamp fires, ONE spawn, and the ids it declined to pair.
out=$(SPAWNRUN clamp-forbidden "$NF_WEB
$WEB" --max 2)
grep -qF 'pair: forbidden (t_nofiles t_web, no FILES: line on t_nofiles - unprovable surface, never a pair)' <<<"$out" \
	&& ok || bad "T19a: fixture no longer reads forbidden - the clamp case is not testing the clamp (out: $out)"
grep -qF 'clamp: --max 2 -> 1 (pair: forbidden - no FILES: line on t_nofiles - unprovable surface, never a pair) - declined to pair: t_nofiles t_web' <<<"$out" \
	&& ok || bad "T19a: a forbidden head pair did not clamp --max 2, or the clamp line lost its reason/ids (out: $out)"
grep -qxF 'kanban dispatch --max 1' "$(splog clamp-forbidden)" \
	&& ok || bad "T19a: the inner dispatcher was not handed --max 1 (got: $(tr '\n' ';' <"$(splog clamp-forbidden)"))"
grep -qF 'Spawned: 1 (t_nofiles)' <<<"$out" \
	&& ok || bad "T19a: exactly ONE card must spawn under the clamp (out: $out)"
# The spawn verdict path answers Spawned with Onboarded (card t_f6d15b7f): the
# clamped pass posts the law to the one card it spawned, and the stub records it.
grep -qF 'Onboarded: 1 (t_nofiles)' <<<"$out" \
	&& ok || bad "T19a: the clamped pass did not onboard the card it spawned (out: $out)"
[ "$(onboard_rows "$(spcomment clamp-forbidden)" | cut -f1)" = "t_nofiles" ] \
	&& ok || bad "T19a: the onboarding comment missed t_nofiles (got: $(cut -f1 "$(spcomment clamp-forbidden)" | tr '\n' ' '))"
nrun=$(sql "$(spdb clamp-forbidden)" "SELECT COUNT(*) FROM tasks WHERE status='running';")
[ "$nrun" = "1" ] && ok || bad "T19a: $nrun cards running after a clamped pass (expected 1)"

# T19b: CONTROL - the same LIVE path with a SANCTIONED pair (disjoint go+go)
# still passes --max 2 through and spawns two. The clamp must not be a blanket.
out=$(SPAWNRUN clamp-sanctioned "$GO1
$GO2" --max 2)
grep -qF 'pair: sanctioned (t_go1 t_go2, classes go+go, FILES disjoint)' <<<"$out" \
	&& ok || bad "T19b: control fixture is not a sanctioned pair any more (out: $out)"
grep -q "clamp:" <<<"$out" \
	&& bad "T19b: a sanctioned pair was clamped - the clamp must obey the verdict, not ban pairs (out: $out)" || ok
grep -qxF 'kanban dispatch --max 2' "$(splog clamp-sanctioned)" \
	&& ok || bad "T19b: a sanctioned pair did not pass --max 2 through (got: $(tr '\n' ';' <"$(splog clamp-sanctioned)"))"
nrun=$(sql "$(spdb clamp-sanctioned)" "SELECT COUNT(*) FROM tasks WHERE status='running';")
[ "$nrun" = "2" ] && ok || bad "T19b: $nrun cards running after a sanctioned pair (expected 2)"

# T19c: DRY-RUN is untouched - the verdict prints, the clamp never does, and
# nothing dispatches (ticks and tests read this output; it stays byte-stable).
out=$(PAIRRUN "$NF_WEB
$WEB" --max 2)
grep -qF 'pair: forbidden (t_nofiles t_web' <<<"$out" \
	&& ok || bad "T19c: dry-run lost its pair verdict (out: $out)"
grep -q "clamp:" <<<"$out" \
	&& bad "T19c: dry-run printed a clamp line - the clamp must sit BELOW the dry exit (out: $out)" || ok
grep -q "dry-run: no dispatch" <<<"$out" \
	&& ok || bad "T19c: dry-run dispatched (out: $out)"

# T19d: --max 1 needs no clamp - the request is already single, so the line
# stays silent (N>1 is the condition, never a blanket on every forbidden pass).
out=$(SPAWNRUN max1 "$NF_WEB
$WEB" --max 1)
grep -q "clamp:" <<<"$out" \
	&& bad "T19d: --max 1 is already single - no clamp line expected (out: $out)" || ok
grep -qxF 'kanban dispatch --max 1' "$(splog max1)" \
	&& ok || bad "T19d: --max 1 pass did not hand --max 1 through (got: $(tr '\n' ';' <"$(splog max1)"))"
# T19e: the clamp also covers a BARE pass (no --max): the guard computes its
# own slot count there and it can equal 2, so an unclamped bare pass would keep
# the hole open behind the "always pass an explicit --max" ritual this card
# exists to delete.
out=$(SPAWNRUN clamp-bare "$NF_WEB
$WEB")
grep -qF 'clamp: wanted 2 -> 1 (pair: forbidden' <<<"$out" \
	&& ok || bad "T19e: a bare pass against a forbidden head set did not clamp (out: $out)"
grep -qxF 'kanban dispatch --max 1' "$(splog clamp-bare)" \
	&& ok || bad "T19e: the bare pass was not clamped to --max 1 (got: $(tr '\n' ';' <"$(splog clamp-bare)"))"
nrun=$(sql "$(spdb clamp-bare)" "SELECT COUNT(*) FROM tasks WHERE status='running';")
[ "$nrun" = "1" ] && ok || bad "T19e: $nrun cards running after a bare clamped pass (expected 1)"

# T20 (local + CI): the CLAIMABLE-WORK GATE (card t_3b13064e, 2026-11-11). The
# pass used to gate the inner `hermes kanban dispatch` on a READY card alone,
# but the inner claims two lanes: dispatch_once enumerates
# `status='review' AND claim_lock IS NULL` and claims it through
# claim_review_task (review -> running). So on a quiet board - every worker
# handed off together, ready queue empty, the review lane holding the only
# work - the pass printed `no dispatch` and the reviews could never spawn from
# it (probed live 2026-11-11 08:19: two cards sat in review with running=0 and
# the inner dispatcher never got the call). Shapes pinned: (T20a) a
# review-only board opens the gate, the stub inner dispatcher is called ONCE
# and the review row really spawns (review -> running); (T20b) CONTROL - a
# board with no claimable work at all stays a no-op, never a pointless call;
# (T20c) CONTROL - a review card carrying a NAMED lock is invisible to the
# inner claim filter, so it does not open the gate; (T20d) the dry-run must
# name the review candidate it would spawn (a dry-run reporting 0 while the
# live pass spawns one is the verdict-beside-the-action failure this factory
# already closed on the pair clamp).
REV_SEED="INSERT INTO tasks VALUES('t_rev','review','review handoff','the review of the batch',NULL,NULL,5,'2026-11-11T08:00',NULL,NULL);"

# T20a: ONE review card, zero ready, zero running -> the dispatcher IS called,
# once, and the review spawns.
out=$(SPAWNRUN review-only "$REV_SEED")
grep -qF 'review candidates: 1 unclaimed (t_rev)' <<<"$out" \
	&& ok || bad "T20a: a review-only board must name its review candidate (out: $out)"
ncalls=$(grep -c . "$(splog review-only)" || true)
[ "$ncalls" = "1" ] && ok || bad "T20a: the inner dispatcher must be called EXACTLY once (calls: $ncalls, log: $(tr '\n' ';' <"$(splog review-only)"))"
grep -qE '^kanban dispatch --max [0-9]+$' "$(splog review-only)" \
	&& ok || bad "T20a: the inner call lost its shape (log: $(tr '\n' ';' <"$(splog review-only)"))"
grep -qF 'Spawned: 1 (t_rev)' <<<"$out" \
	&& ok || bad "T20a: the review row did not spawn (out: $out)"
s=$(sql "$(spdb review-only)" "SELECT status FROM tasks WHERE id='t_rev';")
[ "$s" = "running" ] && ok || bad "T20a: review card status is '$s' after the pass (expected running - claim_review_task flips review -> running)"
grep -q "no dispatch" <<<"$out" \
	&& bad "T20a: the pass took the no-dispatch branch on a review-only board (out: $out)" || ok

# T20b: CONTROL - zero ready AND zero review: no claimable work, no call. A
# pass with nothing to claim must stay a no-op, not a pointless invocation.
out=$(SPAWNRUN empty-board "SELECT 1;")
ncalls=$(grep -c . "$(splog empty-board)" || true)
[ "$ncalls" = "0" ] && ok || bad "T20b: an empty board made $ncalls inner dispatch call(s) - expected none (log: $(tr '\n' ';' <"$(splog empty-board)"))"
grep -qF 'no dispatch (running=0/cap=2, claimable=0)' <<<"$out" \
	&& ok || bad "T20b: the empty-board line must state the reason (out: $out)"
grep -qF 'review candidates: 0 unclaimed' <<<"$out" \
	&& ok || bad "T20b: the empty board must still print the review count (out: $out)"

# T20c: CONTROL - a review card with a NAMED lock is not claimable: the inner
# filter is `claim_lock IS NULL`, so the gate must stay shut. The lock is
# deliberately NOT `...-hold`: the guard's bug #13 leg normalizes ANY
# `pibtw:%-hold` card to blocked before the gate, which would make this case
# pass for the wrong reason (and prove nothing about the claim filter).
out=$(SPAWNRUN review-locked "INSERT INTO tasks VALUES('t_revl','review','parked review','the review waits on the design gate','pibtw:review-park',NULL,5,'2026-11-11T08:00',NULL,NULL);")
ncalls=$(grep -c . "$(splog review-locked)" || true)
[ "$ncalls" = "0" ] && ok || bad "T20c: a locked review card opened the gate ($ncalls call(s)) - the inner filter is claim_lock IS NULL (log: $(tr '\n' ';' <"$(splog review-locked)"))"
grep -qF 'review candidates: 0 unclaimed' <<<"$out" \
	&& ok || bad "T20c: a locked review card counted as a review candidate (out: $out)"
grep -qF 'no dispatch (running=0/cap=2, claimable=0)' <<<"$out" \
	&& ok || bad "T20c: the locked-review board must report no claimable work (out: $out)"
s=$(sql "$(spdb review-locked)" "SELECT status||'|'||claim_lock FROM tasks WHERE id='t_revl';")
[ "$s" = "review|pibtw:review-park" ] && ok || bad "T20c: the locked review card changed shape ('$s')"

# T20d: the DRY-RUN names the review candidate it would spawn - the live pass
# in T20a spawned one, so a dry-run reporting zero would lie about it.
out=$(PAIRRUN "$REV_SEED")
grep -qF 'review candidates: 1 unclaimed (t_rev)' <<<"$out" \
	&& ok || bad "T20d: dry-run did not name the review candidate (out: $out)"
grep -qF 'pair: sanctioned (none, empty would-spawn set)' <<<"$out" \
	&& ok || bad "T20d: a review row must not enter the pair accounting (out: $out)"
grep -q "dry-run: no dispatch" <<<"$out" \
	&& ok || bad "T20d: dry-run dispatched (out: $out)"
rm -rf "$SPAWN_BASE"

# T21 (local + CI): the RUNNING path shares the candidate precedence (card
# t_42ff3dad, 2026-11-12). surface_of_card() read the running card's WHOLE body
# prose, so a card whose curated FILES: line is disjoint from a sibling's but
# whose CONTEXT prose cites the sibling's DIRECTORY claimed that directory the
# moment it started running, and the sibling went `hold: ... (same-file)`. The
# same pair read `sanctioned` while both cards were ready (live receipt: the
# 19:39 tick sanctioned t_4bcea3dd+t_2daae1aa, the 19:52 tick - with
# t_4bcea3dd running - held t_2daae1aa on the bare token `webui/app/`, which
# its prose merely cited; neither card wrote a file the other wrote). A cap
# slot idled for the whole run, and the pair verdict depended on RUN STATE -
# the one thing the machine verdict law assumes cannot happen.
#
# The fixture needs REAL worktree diffs, so the guard under test runs from a
# THROWAWAY git repo (the guard cd's to <script>/..): wt/t_cite carries a diff
# on scripts/embed-lane.sh, wt/t_intrude a diff INSIDE the sibling's directory.
# Shapes pinned:
#   T21a  the incident - t_cite (FILES scripts/*, prose cites webui/app/) is
#         spawnable and t_web is LEGAL both before and after t_cite starts
#         running: the pair decision must not read the run state.
#   T21b  the conservative direction, DIFF leg - a running card whose FILES
#         line is disjoint but whose worktree diff really writes into the
#         sibling's directory still holds it (the union cannot be used to
#         defeat the same-file law).
#   T21c  the conservative direction, FILES leg - a running card that DECLARES
#         the sibling's directory holds it with no diff at all.
#   T21d  the prose fallback survives - a running card with NO FILES: line is
#         still guarded by its prose (that is the only surface the guard has),
#         and a FILES-less card with no branch yet must not kill the pass.
T21REPO=$(mktemp -d); T21HOME=$(mktemp -d)
mkdir -p "$T21REPO/scripts"
cp "$GUARD" "$T21REPO/scripts/factory-dispatch.sh"
GITC() { git -c user.name=t -c user.email=t@t "$@" >/dev/null 2>&1; }
(
  cd "$T21REPO" || exit 3
  git init -q -b dev . || exit 3
  printf '.worktrees/\n' >.gitignore
  printf '#!/usr/bin/env bash\n: baseline\n' >scripts/embed-lane.sh
  GITC add -A; GITC commit -qm init
  GITC checkout -q -b wt/t_cite
  printf '#!/usr/bin/env bash\necho cite\n' >scripts/embed-lane.sh
  GITC add -A; GITC commit -qm cite
  GITC checkout -q dev
  GITC checkout -q -b wt/t_intrude
  mkdir -p webui/app/components/ui
  printf '<template><div/></template>\n' >webui/app/components/ui/BandSelect.vue
  GITC add -A; GITC commit -qm intrude
  GITC checkout -q dev
) || bad "T21: the throwaway fixture repo could not be built"
mkdir -p "$T21HOME/kanban/boards/project-omega" \
         "$T21REPO/.worktrees/t_cite" "$T21REPO/.worktrees/t_intrude" \
         "$T21REPO/.worktrees/t_filerun" "$T21REPO/.worktrees/t_nofiles"
printf 'project-omega\n' >"$T21HOME/kanban/current"
T21DB_N="$(mixpath "$T21HOME")/kanban/boards/project-omega/kanban.db"
# The prose cites the DIRECTORY (bare `webui/app/` token) exactly like the live
# card did; tokens_of turns it into the prefix token that held the sibling.
T21_CITE_BODY="FILES: scripts/embed-lane.sh scripts/embed-lane_test.sh
CONTEXT: which roots get bundled - under webui/app/ the generated panel
manifest (webui/app/composables/module-panels.generated.ts) decides what ships.
DO: touch scripts/embed-lane.sh"
sqlex "$T21DB_N" "CREATE TABLE tasks(id TEXT, status TEXT, title TEXT DEFAULT '', body TEXT DEFAULT '',
  claim_lock TEXT, claim_expires INTEGER, priority INTEGER DEFAULT 0, created_at TEXT,
  worker_pid INTEGER, last_heartbeat_at INTEGER);
INSERT INTO tasks VALUES('t_cite','ready','bundle roots','$T21_CITE_BODY',NULL,NULL,5,'2026-11-12T19:00',NULL,NULL);
INSERT INTO tasks VALUES('t_web','ready','band select','FILES: webui/app/components/ui/BandSelect.vue',NULL,NULL,5,'2026-11-12T19:01',NULL,NULL);
INSERT INTO tasks VALUES('t_intrude','blocked','intruder','FILES: scripts/other.sh',NULL,NULL,5,'2026-11-12T19:02',NULL,NULL);
INSERT INTO tasks VALUES('t_filerun','blocked','declared sibling dir','FILES: webui/app/components/ui/',NULL,NULL,5,'2026-11-12T19:03',NULL,NULL);
INSERT INTO tasks VALUES('t_nofiles','blocked','prose only','CONTEXT: the guard reads webui/app/ roots while deciding',NULL,NULL,5,'2026-11-12T19:04',NULL,NULL);"
T21STATE() {  # $1 = id to leave RUNNING ('' -> t_cite ready); t_web is the sibling
  sqlex "$T21DB_N" "UPDATE tasks SET status='blocked', claim_lock=NULL
WHERE id IN ('t_cite','t_intrude','t_filerun','t_nofiles');
UPDATE tasks SET status='ready', claim_lock=NULL WHERE id='t_web';"
  case "$1" in
    '') sqlex "$T21DB_N" "UPDATE tasks SET status='ready' WHERE id='t_cite';" ;;
    *)  sqlex "$T21DB_N" "UPDATE tasks SET status='running' WHERE id='$1';" ;;
  esac
}
T21RUN() {  # $1 = running id ('' = none) -> guard output on the fixture board
  T21STATE "$1"
  ( cd "$T21REPO" && HOME="$T21HOME" HERMES_HOME= HERMES_KANBAN_HOME="$(mixpath "$T21HOME")" \
      HERMES_KANBAN_DB= HERMES_KANBAN_BOARD= bash scripts/factory-dispatch.sh --dry-run 2>&1 )
}

# T21a: running=none and running=t_cite must agree that t_web may spawn.
out0=$(T21RUN "")
grep -q "^legal: t_cite" <<<"$out0" \
	&& ok || bad "T21a: t_cite should be legal while ready (out: $out0)"
grep -q "^legal: t_web" <<<"$out0" \
	&& ok || bad "T21a: t_web should be legal beside the ready t_cite (out: $out0)"
grep -qF 'pair: sanctioned (t_cite t_web, classes go+webui, FILES disjoint)' <<<"$out0" \
	&& ok || bad "T21a: the disjoint pair was not sanctioned while both are ready (out: $out0)"
out1=$(T21RUN t_cite)
grep -q "^hold: t_web" <<<"$out1" \
	&& bad "T21a: t_web HELD once t_cite started running - the pair verdict read the run state; the running card's prose must not claim a directory its FILES: line never named (out: $out1)" \
	|| ok
grep -q "^legal: t_web" <<<"$out1" \
	&& ok || bad "T21a: t_web should stay legal once t_cite is running (out: $out1)"
grep -qF 'pair: sanctioned (t_web, single would-spawn candidate)' <<<"$out1" \
	&& ok || bad "T21a: the pair verdict flipped with the run state (out: $out1)"

# T21b: DIFF leg - t_intrude declares scripts/other.sh but its branch really
# writes webui/app/components/ui/BandSelect.vue. The union must hold t_web.
out=$(T21RUN t_intrude)
grep -q "^hold: t_web  (same-file: webui/app/components/ui/BandSelect.vue" <<<"$out" \
	&& ok || bad "T21b: a running card whose DIFF writes the sibling's file must still hold it (out: $out)"

# T21c: FILES leg - t_filerun declares the sibling's directory and has no diff.
out=$(T21RUN t_filerun)
grep -q "^hold: t_web" <<<"$out" \
	&& ok || bad "T21c: a running card that DECLARES the sibling's directory must hold it (out: $out)"

# T21d: FILES-less running card - prose is the only surface it has (and it has
# no branch yet, so the diff probe fails; the pass must not die on that).
out=$(T21RUN t_nofiles); rc=$?
[ "$rc" -eq 0 ] && ok || bad "T21d: a FILES-less running card with no branch killed the pass (exit $rc, out: $out)"
grep -q "^hold: t_web" <<<"$out" \
	&& ok || bad "T21d: the prose fallback was lost - a FILES-less running card must still hold the sibling (out: $out)"
rm -rf "$T21REPO" "$T21HOME"

# T22 (local + CI): the CORPSE readout (card t_534d58c5, 2026-11-13). Cards
# died mid-pass leaving the pass log reading `running: t_x` for a process that
# was already gone - the death only existed as a traceback nobody had named.
# The readout must fire for a running card whose registered worker pid is
# PROVABLY gone, must stay SILENT for a live pid, and must never fire on a
# refused probe (the first live run of this readout printed a corpse for two
# LIVE cards because tasklist refused `//FI`; a false corpse is worse than no
# readout). It is also read-only: the card keeps its cap slot and its status.
#
# THE FIXTURE PROVES THE DEATH THROUGH THE GUARD'S OWN PROBE (card t_c3a2a830,
# 2026-11-15). This block redded 2 of 164 in a loaded full-suite run while it
# passed 5/5 standalone, because it assumed kill+wait leaves the winpid reading
# GONE the instant it returns. On a loaded host it does not have to: tasklist
# can still answer for that pid for a moment (reap lag), refuse a single call,
# or the freed pid can be recycled onto somebody else's process - and the
# readout is CORRECT to stay silent on every one of those (an unproven death is
# not a corpse). So the fixture re-rolls a victim and polls `pid_state` until it
# answers GONE, retries the readout only while that proof still holds, and the
# gate assertions name a probe that never settles instead of blaming the readout
# for the silence its own law prescribes.
# The probe is the GUARD'S OWN (same idiom as T23b's class_of extract): a copy
# here would let the fixture and the readout disagree about the same pid, which
# is the whole failure this block exists to catch.
source <(sed -n '/^pid_state()/,/^}/p' "$GUARD")
command -v pid_state >/dev/null 2>&1 || {
  echo "factory-dispatch_test: the guard's pid_state() no longer extracts from $GUARD - the corpse fixture and the readout must share ONE probe, so a renamed or reshaped probe is a guard regression, not a test gap" >&2
  exit 2
}
# t22_state <pid> <want> <poll_ms>: the guard-probe verdict, polled up to
# poll_ms and printed whatever it is. One refused call under load is retried -
# it must not read as a verdict - and the LAST answer is what the caller judges.
t22_state() {
  local pid="$1" want="$2" budget="${3:-5000}" waited=0 st=unknown
  while :; do
    st=$(pid_state "$pid")
    [ "$st" = "$want" ] && break
    [ "$waited" -ge "$budget" ] && break
    sleep 0.2; waited=$((waited + 200))
  done
  printf '%s' "$st"
}
# t22_dead_pid -> "<last probe verdict>|<pid>". kill+wait reaps the MSYS job, so
# the winpid is polled for GONE: 1s of ALIVE means the freed pid came back as
# somebody else's process (re-roll, never wait on it), and 5s of anything else
# means the host cannot prove a death at all (re-roll). Five victims, then give
# up and let the gate assertion report the last verdict.
t22_dead_pid() {
  local attempt v wp al waited st
  st=unknown
  for attempt in 1 2 3 4 5; do
    sleep 60 & v=$!
    wp=$(cat "/proc/$v/winpid" 2>/dev/null || echo "$v")
    kill "$v" 2>/dev/null || true
    wait "$v" 2>/dev/null || true
    al=0; waited=0
    while :; do
      st=$(pid_state "$wp")
      if [ "$st" = gone ]; then printf 'gone|%s' "$wp"; return 0; fi
      if [ "$st" = alive ]; then al=$((al + 200)); else al=0; fi
      [ "$al" -ge 1000 ] && break
      [ "$waited" -ge 5000 ] && break
      sleep 0.2; waited=$((waited + 200))
    done
  done
  printf '%s|' "$st"
  return 1
}
T22REPO=$(mktemp -d); T22HOME=$(mktemp -d)
mkdir -p "$T22REPO/scripts" "$T22HOME/kanban/boards/project-omega"
cp "$GUARD" "$T22REPO/scripts/factory-dispatch.sh"
printf 'project-omega\n' >"$T22HOME/kanban/current"
T22DB_N="$(mixpath "$T22HOME")/kanban/boards/project-omega/kanban.db"
# A live pid the host can prove (this test shell) and a pid the guard's own
# probe proves GONE. An unprovable victim seeds NULL: the readout skips a card
# with no registered pid (its law), so the assertions below judge nothing rather
# than judge a lie - the two gate lines carry the diagnosis.
LIVE_PID=$(cat /proc/$$/winpid 2>/dev/null || echo $$)
T22V=$(t22_dead_pid) || true
T22_LAST_STATE=${T22V%%|*}
VICTIM_PID=${T22V#*|}
T22NOW=$(date +%s)
sqlex "$T22DB_N" "CREATE TABLE tasks(id TEXT, status TEXT, title TEXT DEFAULT '', body TEXT DEFAULT '',
  claim_lock TEXT, claim_expires INTEGER, priority INTEGER DEFAULT 0, created_at TEXT,
  worker_pid INTEGER, last_heartbeat_at INTEGER, current_run_id INTEGER);
CREATE TABLE task_runs(id INTEGER PRIMARY KEY, task_id TEXT, profile TEXT, status TEXT);
INSERT INTO task_runs VALUES(4242,'t_dead','cody','running');
INSERT INTO task_runs VALUES(4243,'t_alive','vera','running');
INSERT INTO tasks VALUES('t_dead','running','dead worker','FILES: scripts/x.sh',NULL,$((T22NOW + 900)),5,'2026-11-12T19:00',${VICTIM_PID:-NULL},$((T22NOW - 45)),4242);
INSERT INTO tasks VALUES('t_alive','running','live worker','FILES: scripts/y.sh',NULL,$((T22NOW + 900)),5,'2026-11-12T19:01',$LIVE_PID,$((T22NOW - 5)),4243);"
T22RUN() { ( cd "$T22REPO" && HOME="$T22HOME" HERMES_HOME= HERMES_KANBAN_HOME="$(mixpath "$T22HOME")" \
    HERMES_KANBAN_DB= HERMES_KANBAN_BOARD= bash scripts/factory-dispatch.sh --dry-run 2>&1 ); }
# The gates FIRST: the corpse assertion only means something over a PROVEN
# death, and the silence assertion only over a pid the host proves LIVE.
[ "$T22_LAST_STATE" = gone ] && ok \
	|| bad "T22a-probe: the guard's own probe never answered GONE for the fixture's victim pid (last verdict: '$T22_LAST_STATE' over five roll-kill-wait victims) - reap lag, a refused tasklist call and a recycled pid all leave the readout silent BY LAW, so a red on the corpse line below would be judging that law, not the readout"
T22_LIVE_STATE=$(t22_state "$LIVE_PID" alive 5000)
[ "$T22_LIVE_STATE" = alive ] && ok \
	|| bad "T22b-probe: the fixture's live pid $LIVE_PID never read ALIVE through the guard's own probe (last verdict: '$T22_LIVE_STATE') - a silent readout on a pid the host cannot prove live proves nothing"
# The readout itself. A missing corpse line is retried ONLY while the death is
# still proven: under load one tasklist call inside the guard can refuse, and
# the readout is right to stay silent then. A pid that reads ALIVE now was
# recycled, so there is nothing left to retry.
T22ATTEMPT=0
while :; do
  T22ATTEMPT=$((T22ATTEMPT + 1))
  out=$(T22RUN); rc=$?
  grep -q "corpse: t_dead run 4242 (cody) worker pid $VICTIM_PID is GONE" <<<"$out" && break
  [ "$T22ATTEMPT" -lt 3 ] || break
  [ "$(pid_state "$VICTIM_PID")" = gone ] || break
done
[ "$rc" -eq 0 ] && ok || bad "T22: the corpse readout killed the pass (exit $rc, out: $out)"
grep -q "corpse: t_dead run 4242 (cody) worker pid $VICTIM_PID is GONE" <<<"$out" \
	&& ok || bad "T22a: a running card with a dead worker pid printed no corpse line (out: $out)"
grep -qF "last tool calls in" <<<"$out" \
	&& ok || bad "T22a: the corpse line named no corpse source (out: $out)"
grep -q "corpse: t_alive" <<<"$out" \
	&& bad "T22b: a LIVE worker pid read as a corpse - a false corpse makes every later corpse line untrustworthy (out: $out)" \
	|| ok
s=$(sql "$T22DB_N" "SELECT status||'|'||coalesce(worker_pid,0)||'|'||current_run_id FROM tasks WHERE id='t_dead';")
[ "$s" = "running|$VICTIM_PID|4242" ] && ok || bad "T22c: the readout MUTATED the dead card ('$s', expected 'running|${VICTIM_PID:-<no provable victim>}|4242') - it must be read-only"
rm -rf "$T22REPO" "$T22HOME"

# T23 (local + CI): EVERY `FILES:` line is the write surface (card t_5389fd95,
# live miss 2026-11-13 23:41). The guard read only the FIRST `FILES:` line, so
# a card minted one-path-per-line under-declared its surface: the 5-card batch
# that night read `legal: t_20fd8745` / `legal: t_d04a1c80` while both named
# webui/app/app.vue on a LATER line - a file running t_81d0901b owned - and one
# free slot would have co-spawned a card into an active-file collision. The
# single-line shape (whitespace-separated paths) stays the documented
# contract; this read is defensive. Shapes pinned: (T23a) the token on the
# SECOND FILES line holds the candidate beside a running card that owns it -
# pre-change that fixture reads `legal:` (the exact live miss); (T23b) class_of
# reads the FULL declared surface - a docs path first, a .vue path second
# classes webui, not docs, while a docs+docs split still classes docs (no
# label leak into the go leg); (T23c) imprecise_surface is a union too - a
# bare-dir token on line 2 keeps a go pair forbidden; (T23d) files_line_absent
# is a union - a bare `FILES:` line followed by one carrying paths is NOT
# absent, so that pair stays sanctioned.

# T23a: the live shape - running webui card owns webui/app/app.vue, candidate
# names docs/webui.md on line 1 and the owned file on line 2.
out=$(PAIRRUN "INSERT INTO tasks VALUES('t_rweb','running','dock pane','FILES: webui/app/app.vue','pibtw:1',NULL,5,'2026-11-13T22:00',NULL,NULL);
INSERT INTO tasks VALUES('t_multi','ready','menubar + dock','FILES: docs/webui.md
FILES: webui/app/app.vue',NULL,NULL,5,'2026-11-13T23:17',NULL,NULL);")
grep -qF 'hold: t_multi  (same-file: webui/app/app.vue)' <<<"$out" \
	&& ok || bad "T23a: a token on the SECOND FILES line did not hold the candidate - the union read is missing (out: $out)"
grep -q "^legal: t_multi" <<<"$out" \
	&& bad "T23a: the candidate leaked as legal - lines 2..N are still invisible to the hold verdict (out: $out)" || ok

# T23b: class_of on the full surface. Direct assertion (same extract T18 uses):
# a docs FILES line first, a .vue line second, must class webui.
T23DB=$(mktemp); T23DB_N=$(mixpath "$T23DB")
sqlex "$T23DB_N" "CREATE TABLE tasks(id TEXT, status TEXT, title TEXT DEFAULT '', body TEXT DEFAULT '',
  claim_lock TEXT, claim_expires INTEGER, priority INTEGER DEFAULT 0, created_at TEXT,
  worker_pid INTEGER, last_heartbeat_at INTEGER);
INSERT INTO tasks VALUES('t_multiclass','ready','menubar + dock','FILES: docs/cli.md
FILES: webui/app/app.vue','',NULL,5,'2026-11-13T23:17',NULL,NULL);
INSERT INTO tasks VALUES('t_multidocs','ready','doc pair','FILES: docs/cli.md
FILES: docs/configuration.md','',NULL,5,'2026-11-13T23:18',NULL,NULL);
INSERT INTO tasks VALUES('t_singledocs','ready','doc one','FILES: docs/cli.md','',NULL,5,'2026-11-13T23:19',NULL,NULL);"
T23SED="/^DBPY='/,/^'/p; /^dbq()/,/^}/p; /^class_of()/,/^}/p"
out=$(DB="$T23DB_N" PY="$PY" GUARD="$GUARD" SEDEXPR="$T23SED" bash -c '
source <(sed -n "$SEDEXPR" "$GUARD")
for id in t_multiclass t_multidocs t_singledocs; do
  printf "%s=%s\n" "$id" "$(class_of "$id")"
done
' 2>&1)
grep -qx "t_multiclass=webui" <<<"$out" \
	&& ok || bad "T23b: a .vue path on the SECOND FILES line must class webui, not docs (out: $out)"
grep -qx "t_multidocs=docs" <<<"$out" \
	&& ok || bad "T23b: a docs+docs split must still class docs - the joined labels must not leak a non-docs token into the go leg (out: $out)"
grep -qx "t_singledocs=docs" <<<"$out" \
	&& ok || bad "T23b: the documented single-line docs shape drifted (out: $out)"
rm -f "$T23DB"

# T23c: a bare-dir token on line 2 keeps the go pair unprovable.
out=$(PAIRRUN "INSERT INTO tasks VALUES('t_rgo23','running','store work','FILES: scripts/other.sh','pibtw:1',NULL,5,'2026-11-13T22:00',NULL,NULL);
INSERT INTO tasks VALUES('t_multibare','ready','memory store','FILES: harness/memory/store.go
FILES: agent',NULL,NULL,5,'2026-11-13T23:17',NULL,NULL);")
grep -q "^hold: t_multibare  (go-class beside go with unproven surface" <<<"$out" \
	&& ok || bad "T23c: a bare-dir token on the SECOND FILES line did not make the surface unprovable - the go pair was sanctioned on a split surface (out: $out)"

# T23d: a bare `FILES:` line plus one carrying paths is NOT absent.
out=$(PAIRRUN "INSERT INTO tasks VALUES('t_split','ready','split declaration','FILES:
FILES: docs/cli.md',NULL,NULL,5,'2026-11-13T23:17',NULL,NULL);
INSERT INTO tasks VALUES('t_doc2','ready','doc two','FILES: docs/other.md',NULL,NULL,5,'2026-11-13T23:18',NULL,NULL);")
grep -qF 'pair: sanctioned (t_split t_doc2, classes docs+docs, FILES disjoint)' <<<"$out" \
	&& ok || bad "T23d: a bare FILES line beside one carrying paths read ABSENT - the union read is missing (out: $out)"

# T24 (0.17.3 make-over): the tick SELF-HEALS its own configured board.
# The worker shells carry HERMES_KANBAN_BOARD (the card's own board) in the
# ambient env, and it OUTRANKS the pointer file in the resolution chain - so
# every leg below clears it, or the fixture would heal the real board name
# instead of the one it seeded.
# Three legs on a fake home whose <root>/kanban/current names a board whose
# DB is GONE:
#   (a) a live pass recreates it through `hermes kanban boards create` and
#       says so in the pass report - never a silent fallback to the default
#       board (the old chain settled on <root>/kanban.db and dispatched on
#       somebody else's queue);
#   (b) a DRY pass writes NOTHING, names what a live pass would recreate,
#       and still refuses loudly (no verdicts from an absent board);
#   (c) the default board heals the same way through `hermes kanban init`.
FDHOME=$(mktemp -d); FDHOME_N=$(mixpath "$FDHOME")
mkdir -p "$FDHOME/kanban/boards" "$FDHOME/bin"
printf 'gone-board\n' >"$FDHOME/kanban/current"
# the default board's DB DOES exist: the silent-fallback bug needed a
# fallback target to land on
sqlex "$FDHOME_N/kanban.db" "CREATE TABLE tasks(id TEXT, status TEXT, title TEXT DEFAULT '', body TEXT DEFAULT '',
  claim_lock TEXT, claim_expires INTEGER, priority INTEGER DEFAULT 0, created_at TEXT,
  worker_pid INTEGER, last_heartbeat_at INTEGER);"
cat >"$FDHOME/bin/hermes" <<'EOF'
#!/usr/bin/env bash
# stub: `kanban boards create <slug>` (the self-heal) and `kanban dispatch`
log="${HERMES_STUB_LOG:?}"
echo "$*" >>"$log"
if [ "$1" = kanban ] && [ "$2" = boards ] && [ "$3" = create ]; then
  mkdir -p "$HERMES_KANBAN_HOME/kanban/boards/$4"
  py=$(command -v python3 || command -v python)
  exec "$py" -c '
import sqlite3, sys
con = sqlite3.connect(sys.argv[1], timeout=10)
con.execute("""CREATE TABLE tasks(id TEXT, status TEXT, title TEXT DEFAULT "", body TEXT DEFAULT "",
  claim_lock TEXT, claim_expires INTEGER, priority INTEGER DEFAULT 0, created_at TEXT,
  worker_pid INTEGER, last_heartbeat_at INTEGER, assignee TEXT)""")
con.commit(); con.close()' "$HERMES_KANBAN_HOME/kanban/boards/$4/kanban.db"
fi
if [ "$1" = kanban ] && [ "$2" = init ]; then
  py=$(command -v python3 || command -v python)
  exec "$py" -c '
import sqlite3, sys
con = sqlite3.connect(sys.argv[1], timeout=10)
con.execute("""CREATE TABLE tasks(id TEXT, status TEXT, title TEXT DEFAULT "", body TEXT DEFAULT "",
  claim_lock TEXT, claim_expires INTEGER, priority INTEGER DEFAULT 0, created_at TEXT,
  worker_pid INTEGER, last_heartbeat_at INTEGER, assignee TEXT)""")
con.commit(); con.close()' "$HERMES_KANBAN_HOME/kanban.db"
fi
echo "Spawned: 0"
EOF
chmod +x "$FDHOME/bin/hermes"
stub_log="$FDHOME/stub-calls.log"; : >"$stub_log"

# (a) live pass heals the named board, reports it, and reads THAT board
out=$(HOME="$FDHOME" HERMES_HOME= HERMES_KANBAN_HOME="$FDHOME_N" HERMES_KANBAN_DB= HERMES_KANBAN_BOARD= \
  PATH="$(posixpath "$FDHOME/bin"):$PATH" HERMES_STUB_LOG="$stub_log" bash "$GUARD" 2>&1)
rc=$?
[ "$rc" -eq 0 ] && ok || bad "T24a: the healing pass exited $rc (out: $out)"
grep -q "self-heal: board 'gone-board' was missing - recreated" <<<"$out" \
  && ok || bad "T24a: the self-heal was SILENT - no pass-report line (out: $out)"
[ -f "$FDHOME/kanban/boards/gone-board/kanban.db" ] \
  && ok || bad "T24a: the configured board was not recreated"
grep -q "boards create gone-board" "$stub_log" \
  && ok || bad "T24a: the heal did not go through \`hermes kanban boards create\` (stub log: $(cat "$stub_log"))"

# (b) a dry pass writes nothing and says what a live pass would do
rm -rf "$FDHOME/kanban/boards/gone-board"; : >"$stub_log"
out=$(HOME="$FDHOME" HERMES_HOME= HERMES_KANBAN_HOME="$FDHOME_N" HERMES_KANBAN_DB= HERMES_KANBAN_BOARD= \
  PATH="$(posixpath "$FDHOME/bin"):$PATH" HERMES_STUB_LOG="$stub_log" bash "$GUARD" --dry-run 2>&1)
rc=$?
[ "$rc" -ne 0 ] && ok || bad "T24b: a dry pass on a missing board exited 0 - verdicts from an absent board"
grep -q "self-heal: board 'gone-board' is missing - a live pass recreates it" <<<"$out" \
  && ok || bad "T24b: the dry run did not name the would-be heal (out: $out)"
[ ! -f "$FDHOME/kanban/boards/gone-board/kanban.db" ] \
  && ok || bad "T24b: a dry run WROTE a board - dry-run means no writes"
[ ! -s "$stub_log" ] \
  && ok || bad "T24b: a dry run invoked hermes ($(cat "$stub_log"))"
grep -q "board DB not found" <<<"$out" \
  && ok || bad "T24b: the missing board did not refuse loudly (out: $out)"

# (c) the DEFAULT board heals through `hermes kanban init`
rm -f "$FDHOME/kanban/current" "$FDHOME/kanban.db"; : >"$stub_log"
out=$(HOME="$FDHOME" HERMES_HOME= HERMES_KANBAN_HOME="$FDHOME_N" HERMES_KANBAN_DB= HERMES_KANBAN_BOARD= \
  PATH="$(posixpath "$FDHOME/bin"):$PATH" HERMES_STUB_LOG="$stub_log" bash "$GUARD" 2>&1)
rc=$?
[ "$rc" -eq 0 ] && ok || bad "T24c: the default-board healing pass exited $rc (out: $out)"
grep -q "self-heal: board 'default' was missing - recreated" <<<"$out" \
  && ok || bad "T24c: the default board heal was silent (out: $out)"
[ -f "$FDHOME/kanban.db" ] && ok || bad "T24c: the default board DB was not recreated"
grep -q "kanban init" "$stub_log" \
  && ok || bad "T24c: the default heal did not go through \`hermes kanban init\` (stub log: $(cat "$stub_log"))"

# (d) a PINNED db is the caller's file: never created, always refused
out=$(HOME="$FDHOME" HERMES_HOME= HERMES_KANBAN_HOME="$FDHOME_N" HERMES_KANBAN_DB="$FDHOME_N/pinned.db" HERMES_KANBAN_BOARD= \
  PATH="$(posixpath "$FDHOME/bin"):$PATH" HERMES_STUB_LOG="$stub_log" bash "$GUARD" 2>&1)
rc=$?
[ "$rc" -ne 0 ] && ok || bad "T24d: a missing PINNED db exited 0"
[ ! -f "$FDHOME/pinned.db" ] && ok || bad "T24d: the tick created a pinned db (the pin means read exactly this)"
rm -rf "$FDHOME"

# T25 (local + CI): the IMPL-SEAT CLAMP follows the 2+1 law (HIS ruling
# 2026-11-17 evening). It NARROWS the 2026-11-15 3+1 ruling after three
# persist-seam waves in one evening (20:46, 21:11, 21:46 - the third with ZERO
# tick-side load): three concurrent workers running gate suites stall the
# gateway's worker.persist receipts, and the serialized option trades one
# implementation seat for a seam that never sees its failure shape.
#
# TWO implementation seats + ONE review lane = 3 concurrent runs max. The
# review lane's own hard cap of 1 is UNTOUCHED (T26). The guard's
# pair-disjointness machinery is untouched too: pairs stay legal on the same
# proof. What changed is the WIDTH of the head set - a would-be TRIO is now an
# OVER-CAP shape, not a verdict: the seat math hands the head the largest pair
# the seats can fund, the pair verdict decides that pair, and every legal card
# left without a slot is named by the `impl lane over-cap:` line. Shapes pinned:
#   T25a  a config knob of 3 cannot buy a third implementation seat - the seats
#         line states the clamp, the head holds a PAIR, and the third legal
#         card is named over-cap (dry-run);
#   T25b  the LIVE pass with that knob spawns TWO, never three, and the third
#         card is left `ready` with a free lock (a capacity hold never leaks);
#   T25c  an explicit `--max 3` is clamped the same way, LOUDLY - both the
#         seats line and the `clamp: --max 3 -> 2 (factory seats: ...)` line -
#         and the inner dispatcher is handed --max 2;
#   T25d  a would-be trio whose head PAIR is forbidden clamps the pass to ONE
#         card, naming the clamp AND the ids it declined;
#   T25e  one implementation card already running leaves ONE seat, so exactly
#         one more spawns and the two legal leftovers are named over-cap (the
#         seat math, not a "2 spawns per pass" rule);
#   T25f  a config knob of 4 is clamped to 2, loudly.
TRIOCFG='kanban:
  max_in_progress_per_profile: 3'
TRIG1="INSERT INTO tasks VALUES('t_tg1','ready','go one','FILES: scripts/factory-dispatch.sh',NULL,NULL,5,'2026-11-15T09:00',NULL,NULL);"
TRIG2="INSERT INTO tasks VALUES('t_tg2','ready','go two','FILES: harness/cron/runner.go',NULL,NULL,5,'2026-11-15T09:01',NULL,NULL);"
TRIG3="INSERT INTO tasks VALUES('t_tg3','ready','go three','FILES: cmd/omega/loop.go',NULL,NULL,5,'2026-11-15T09:02',NULL,NULL);"
SEATS_NOTE='seats: config cap 3 > 2 - implementation seats clamped to 2 (2 implementation + 1 review = 3 max)'

# T25a: dry-run, cap 3 in the config, three disjoint go cards, nothing running.
# The factory has TWO seats, so the head is a pair and the third card is refused
# as an over-cap shape - named, never dropped in silence.
PAIR_CONFIG="$TRIOCFG"
out=$(PAIRRUN "$TRIG1
$TRIG2
$TRIG3")
PAIR_CONFIG=""
grep -qF "$SEATS_NOTE" <<<"$out" \
	&& ok || bad "T25a: a config cap of 3 must be clamped to 2 implementation seats, loudly (out: $out)"
grep -qF 'impl lane: live=0 cap=2 - room: 2' <<<"$out" \
	&& ok || bad "T25a: the implementation-seat state line did not report the 2-seat lane (out: $out)"
grep -qF 'pair: sanctioned (t_tg1 t_tg2, classes go+go, FILES disjoint)' <<<"$out" \
	&& ok || bad "T25a: the head set must be the largest PAIR the seats can fund (out: $out)"
grep -qF 'impl lane over-cap: t_tg3 - legal, but no implementation slot this pass (2 head slot(s), 0 of 2 seats live)' <<<"$out" \
	&& ok || bad "T25a: the third disjoint card must be named as over-cap (out: $out)"
grep -q "^trio: " <<<"$out" \
	&& bad "T25a: a trio verdict still exists - the third implementation seat is gone (out: $out)" || ok
grep -qF 'dry-run: no dispatch' <<<"$out" \
	&& ok || bad "T25a: the dry-run dispatched (out: $out)"

# T25b: the LIVE pass - two spawn, the third is refused and LEFT READY (the
# clamp is a capacity decision for the pass, never a park that outlives it).
SPAWN_BASE=$(mktemp -d); SPAWN_BASE_N=$(mixpath "$SPAWN_BASE")
SPAWN_BASE_U=$(cygpath -u "$SPAWN_BASE" 2>/dev/null || printf '%s' "$SPAWN_BASE")
SPAWN_CONFIG="$TRIOCFG"
out=$(SPAWNRUN impl-clamp-live "$TRIG1
$TRIG2
$TRIG3")
grep -qF "$SEATS_NOTE" <<<"$out" \
	&& ok || bad "T25b: the live pass lost the seats clamp line (out: $out)"
grep -q "clamp:" <<<"$out" \
	&& bad "T25b: a sanctioned pair was clamped - the seats already bounded the head (out: $out)" || ok
grep -qxF 'kanban dispatch --max 2' "$(splog impl-clamp-live)" \
	&& ok || bad "T25b: the inner dispatcher must be handed --max 2, never 3 (got: $(tr '\n' ';' <"$(splog impl-clamp-live)"))"
grep -qF 'Spawned: 2 (t_tg1 t_tg2)' <<<"$out" \
	&& ok || bad "T25b: exactly two implementation cards may spawn under the 2+1 law (out: $out)"
s=$(sql "$(spdb impl-clamp-live)" "SELECT status||'|'||coalesce(claim_lock,'NULL') FROM tasks WHERE id='t_tg3';")
[ "$s" = "ready|NULL" ] && ok || bad "T25b: the refused third card changed shape ('$s') - it must stay ready with a free lock"

# T25c: an explicit --max 3 is the CALLER asking for a third run: clamped to the
# seats, loudly, on BOTH lines (seats + the factory-seats clamp), inner --max 2.
out=$(SPAWNRUN impl-clamp-max3 "$TRIG1
$TRIG2
$TRIG3" --max 3)
grep -qF 'seats: --max 3 > 2 - implementation seats clamped to 2 (2 implementation + 1 review = 3 max)' <<<"$out" \
	&& ok || bad "T25c: --max 3 must name the caller as the clamped source (out: $out)"
grep -qF 'clamp: --max 3 -> 2 (factory seats: 2 implementation + 1 review = 3 max)' <<<"$out" \
	&& ok || bad "T25c: the seats clamp must be stated as a clamp line with the ids' arithmetic (out: $out)"
grep -qxF 'kanban dispatch --max 2' "$(splog impl-clamp-max3)" \
	&& ok || bad "T25c: --max 3 must reach the inner as --max 2 (got: $(tr '\n' ';' <"$(splog impl-clamp-max3)"))"
grep -qF 'Spawned: 2 (t_tg1 t_tg2)' <<<"$out" \
	&& ok || bad "T25c: --max 3 may not spawn three implementation cards (out: $out)"
SPAWN_CONFIG=""

# T25d: the head PAIR is forbidden (a FILES-less member) -> the pass clamps to
# ONE card, naming both the clamp and the ids it declined; the legal third card
# that never got a slot is named too.
SPAWN_CONFIG="$TRIOCFG"
out=$(SPAWNRUN impl-clamp-forbidden "INSERT INTO tasks VALUES('t_tnf','ready','webui tweak','the fix lands in webui/app/pages/y.vue and its test',NULL,NULL,5,'2026-11-15T09:00',NULL,NULL);
$TRIG1
INSERT INTO tasks VALUES('t_tw1','ready','webui one','FILES: webui/app/pages/a.vue',NULL,NULL,5,'2026-11-15T09:02',NULL,NULL);")
grep -qF 'pair: forbidden (t_tnf t_tg1, no FILES: line on t_tnf - unprovable surface, never a pair)' <<<"$out" \
	&& ok || bad "T25d: a FILES-less head member must forbid the pair and be named (out: $out)"
grep -qF 'clamp: wanted 2 -> 1 (pair: forbidden - no FILES: line on t_tnf - unprovable surface, never a pair) - declined to pair: t_tnf t_tg1' <<<"$out" \
	&& ok || bad "T25d: the clamp line lost the pair reason or the declined ids (out: $out)"
grep -qF 'impl lane over-cap: t_tw1 - legal, but no implementation slot this pass' <<<"$out" \
	&& ok || bad "T25d: the unslotted legal card was not named (out: $out)"
grep -qxF 'kanban dispatch --max 1' "$(splog impl-clamp-forbidden)" \
	&& ok || bad "T25d: a forbidden head pair must reach the inner as --max 1 (got: $(tr '\n' ';' <"$(splog impl-clamp-forbidden)"))"
grep -qF 'Spawned: 1 (t_tnf)' <<<"$out" \
	&& ok || bad "T25d: exactly one card may spawn under the clamped pair (out: $out)"
SPAWN_CONFIG=""

# T25e: one implementation card already running -> IMPL_ROOM 1, so exactly ONE
# of the three legal cards spawns and the two leftovers are named over-cap.
SPAWN_CONFIG="$TRIOCFG"
out=$(SPAWNRUN impl-seat-math "INSERT INTO tasks VALUES('t_trun','running','docs bits','FILES: docs/running.md','pibtw:5',NULL,5,'2026-11-15T08:00',NULL,NULL);
$TRIG1
$TRIG2
$TRIG3")
grep -qF 'impl lane: live=1 (t_trun) cap=2 - room: 1' <<<"$out" \
	&& ok || bad "T25e: the seat state line must report ONE free implementation seat (out: $out)"
grep -qF 'pair: sanctioned (t_tg1, single would-spawn candidate)' <<<"$out" \
	&& ok || bad "T25e: with one card running the head holds one slot (out: $out)"
grep -qF 'impl lane over-cap: t_tg2 t_tg3 - legal, but no implementation slot this pass (1 head slot(s), 1 of 2 seats live)' <<<"$out" \
	&& ok || bad "T25e: both legal leftovers must be named over-cap (out: $out)"
grep -qxF 'kanban dispatch --max 2' "$(splog impl-seat-math)" \
	&& ok || bad "T25e: running=1 + one slot must hand --max 2 (got: $(tr '\n' ';' <"$(splog impl-seat-math)"))"
grep -qF 'Spawned: 1 (t_tg1)' <<<"$out" \
	&& ok || bad "T25e: exactly one card may spawn beside the running one (out: $out)"
nrun=$(sql "$(spdb impl-seat-math)" "SELECT COUNT(*) FROM tasks WHERE status='running';")
[ "$nrun" = "2" ] && ok || bad "T25e: $nrun cards running (expected 2: the running one + one spawn)"
SPAWN_CONFIG=""

# T25f: the knob cannot buy a third seat - clamped to 2, said out loud.
PAIR_CONFIG='kanban:
  max_in_progress_per_profile: 4'
out=$(PAIRRUN "$TRIG1
$TRIG2
$TRIG3")
PAIR_CONFIG=""
grep -qF 'seats: config cap 4 > 2 - implementation seats clamped to 2 (2 implementation + 1 review = 3 max)' <<<"$out" \
	&& ok || bad "T25f: a config cap of 4 must be clamped to 2 implementation seats, loudly (out: $out)"
grep -qF 'pair: sanctioned (t_tg1 t_tg2, classes go+go, FILES disjoint)' <<<"$out" \
	&& ok || bad "T25f: the pair verdict must still govern at the clamped seat count (out: $out)"
grep -qF 'impl lane over-cap: t_tg3' <<<"$out" \
	&& ok || bad "T25f: the third card must still be named over-cap (out: $out)"
rm -rf "$SPAWN_BASE"; SPAWN_CONFIG=""
PAIR_CONFIG=""

# T26 (local + CI): the REVIEW-LANE CAP - 2 implementation seats + 1 review
# lane = 3 concurrent runs maximum (the 2+1 law of 2026-11-17; the lane cap
# itself is unchanged since the 2026-11-15 ruling). vera runs at most ONE
# review at a time, and the guard enforces it by PARKING the second review
# candidate (the review lane's claim filter is `claim_lock IS NULL`), never by
# printing a verdict beside the action.
# A live review run is only provable from the board: a running card whose
# CURRENT run was opened by claim_review_task carries a `claimed` event with
# source_status="review" (kanban_db.py:2236). The fixtures therefore carry the
# full tasks shape (current_run_id) plus task_events - the same witness
# _retry_status_for_run reads.
# Shapes pinned:
#   T26a  a second review while one is live -> HELD (dry-run names the hold);
#   T26b  the LIVE pass proves the enforcement: the ready card spawns, the
#         held review row is still `review` with a free lock afterwards, and
#         the inner dispatcher is budgeted around the reserved seat;
#   T26c  the lane is RELEASED by the finish, not by a timer: flip the live
#         review run to done and the waiting review spawns on the next pass;
#   T26d  two waiting reviews with a free lane -> exactly ONE spawns, the
#         other is parked for the pass and released with a NULL lock.
SPAWN_BASE=$(mktemp -d); SPAWN_BASE_N=$(mixpath "$SPAWN_BASE")
SPAWN_BASE_U=$(cygpath -u "$SPAWN_BASE" 2>/dev/null || printf '%s' "$SPAWN_BASE")
REVDDL="ALTER TABLE tasks ADD COLUMN current_run_id INTEGER;
CREATE TABLE task_events(id INTEGER PRIMARY KEY AUTOINCREMENT, task_id TEXT, run_id INTEGER, kind TEXT, payload TEXT, created_at INTEGER);"
REVRUN() {  # $1 tag, $2 seed, $3 config, rest = guard args -> guard output
  local tag="$1" seed="$2" cfg="$3"
  shift 3
  SPAWN_CONFIG="$cfg" SPAWNRUN "$tag" "$REVDDL
$seed" "$@"
}
REV_LIVE="INSERT INTO tasks(id,status,title,body,claim_lock,claim_expires,priority,created_at,worker_pid,last_heartbeat_at,current_run_id)
VALUES('t_rvr','running','review in flight','a review is running','pibtw:777',NULL,5,'2026-11-15T10:00',NULL,NULL,777);
INSERT INTO task_events(task_id,run_id,kind,payload,created_at)
VALUES('t_rvr',777,'claimed','{\"lock\": \"pibtw:777\", \"expires\": 0, \"run_id\": 777, \"source_status\": \"review\"}',0);"
REV_WAIT="INSERT INTO tasks(id,status,title,body,claim_lock,claim_expires,priority,created_at,worker_pid,last_heartbeat_at,current_run_id)
VALUES('t_rev2','review','waiting review','the review of the batch',NULL,NULL,5,'2026-11-15T10:05',NULL,NULL,NULL);"
REV_READY="INSERT INTO tasks(id,status,title,body,claim_lock,claim_expires,priority,created_at,worker_pid,last_heartbeat_at,current_run_id)
VALUES('t_w1','ready','webui one','FILES: webui/app/pages/a.vue',NULL,NULL,5,'2026-11-15T10:06',NULL,NULL,NULL);"

# T26a: dry-run - the live review run holds the lane and the hold is NAMED.
out=$(REVRUN rev-hold-dry "$REV_LIVE
$REV_WAIT
$REV_READY" "" --dry-run)
grep -qF 'review candidates: 1 unclaimed (t_rev2)' <<<"$out" \
	&& ok || bad "T26a: the waiting review was not counted (out: $out)"
grep -qF 'review lane: live=1 (t_rvr) cap=1 - a second review is HELD (2 implementation + 1 review = 3 max)' <<<"$out" \
	&& ok || bad "T26a: the review-lane state line did not report the live run / the cap (out: $out)"
grep -qF 'review lane hold: t_rev2 (live review run (t_rvr) - one review at a time)' <<<"$out" \
	&& ok || bad "T26a: the held review was not named with its reason (out: $out)"
grep -q "dry-run: no dispatch" <<<"$out" \
	&& ok || bad "T26a: the dry-run dispatched (out: $out)"

# T26b: LIVE - the ready card spawns, the held review does NOT, and it is
# released afterwards. This is the enforcement leg: the inner dispatcher was
# called (so the hold, not the claimable gate, is what protected the lane).
out=$(REVRUN rev-hold-live "$REV_LIVE
$REV_WAIT
$REV_READY" "")
grep -qxF 'kanban dispatch --max 2' "$(splog rev-hold-live)" \
	&& ok || bad "T26b: with one review running and one impl seat free the inner must be handed --max 2 (got: $(tr '\n' ';' <"$(splog rev-hold-live)"))"
grep -qF 'Spawned: 1 (t_w1)' <<<"$out" \
	&& ok || bad "T26b: the ready card must spawn and the held review must not (out: $out)"
s=$(sql "$(spdb rev-hold-live)" "SELECT status||'|'||coalesce(claim_lock,'NULL') FROM tasks WHERE id='t_rev2';")
[ "$s" = "review|NULL" ] && ok || bad "T26b: the held review row changed shape ('$s') - it must stay review with a FREE lock after the pass"

# T26c: the finish releases the lane - no timer, no manual unlock. The board
# carries the FINISHED review run (status done, its claimed event still saying
# source_status=review): the lane is held by a LIVE run only, so the waiting
# review spawns on this very pass.
REV_DONE="INSERT INTO tasks(id,status,title,body,claim_lock,claim_expires,priority,created_at,worker_pid,last_heartbeat_at,current_run_id)
VALUES('t_rvr','done','finished review','the review finished','pibtw:777',NULL,5,'2026-11-15T10:00',NULL,NULL,777);
INSERT INTO task_events(task_id,run_id,kind,payload,created_at)
VALUES('t_rvr',777,'claimed','{\"lock\": \"pibtw:777\", \"expires\": 0, \"run_id\": 777, \"source_status\": \"review\"}',0);"
out=$(REVRUN rev-release "$REV_DONE
$REV_WAIT" "")
grep -qF 'review lane: live=0 cap=1 - spawn: t_rev2' <<<"$out" \
	&& ok || bad "T26c: a finished review run must free the lane and name the spawnable review (out: $out)"
grep -qF 'Spawned: 1 (t_rev2)' <<<"$out" \
	&& ok || bad "T26c: the waiting review must spawn once the lane is free (out: $out)"
s=$(sql "$(spdb rev-release)" "SELECT status FROM tasks WHERE id='t_rev2';")
[ "$s" = "running" ] && ok || bad "T26c: the released review is '$s' (expected running - claim_review_task flips review -> running)"

# T26d: two waiting reviews, free lane -> ONE spawns, the other holds for the pass
# and is released with a NULL lock (never stranded behind the sentinel).
out=$(REVRUN rev-two "INSERT INTO tasks(id,status,title,body,claim_lock,claim_expires,priority,created_at,worker_pid,last_heartbeat_at,current_run_id)
VALUES('t_rev1','review','first review','the first review',NULL,NULL,5,'2026-11-15T10:04',NULL,NULL,NULL);
$REV_WAIT" "")
grep -qF 'review lane: live=0 cap=1 - spawn: t_rev1' <<<"$out" \
	&& ok || bad "T26d: the free lane must name exactly one spawnable review (out: $out)"
grep -qF 'review lane hold: t_rev2 (lane cap 1 - only t_rev1 may claim a review this pass)' <<<"$out" \
	&& ok || bad "T26d: the second review was not held for the pass (out: $out)"
grep -qF 'Spawned: 1 (t_rev1)' <<<"$out" \
	&& ok || bad "T26d: exactly ONE review may claim in a pass (out: $out)"
s=$(sql "$(spdb rev-two)" "SELECT status||'|'||coalesce(claim_lock,'NULL') FROM tasks WHERE id='t_rev2';")
[ "$s" = "review|NULL" ] && ok || bad "T26d: the held review must be released to review|NULL after the pass ('$s')"
rm -rf "$SPAWN_BASE"

# T27 (local + CI): the CAP READ NEVER DEFAULTS (card t_0303d69d). The pre-fix
# reader answered "" for every failure (`[ -f "$f" ] || return 0`) and the
# caller's `case "" -> CAP=2` turned "the cap could not be read" into "the cap is
# 2" with no word anywhere; the seats line then printed `config cap N` even when
# N was the CALLER's --max, so a lost read and an override were the same text.
# Live receipt (2026-11-17 03:03 vs 03:07, same shell, same cwd, no config edit):
# the dry-run printed `seats: 3 implementation + 1 review = 4 max (config cap 3)`
# and the `--max 1` pass printed `seats: 1 implementation + 1 review = 2 max
# (config cap 1)` - both reads returned 3, so the label was the lie and a seat
# was lost chasing it. The guard's law now: a pass that cannot name its cap does
# not dispatch, and a pass that can NAME it says where from.
# Shapes pinned:
#   T27a  a resolved home with a board but NO config -> REFUSE: exit 3, one
#         `CONFIG CAP READ FAILED:` line naming root + file, no verdicts, the
#         inner dispatcher never called, the board untouched;
#   T27b  the same read refuses a --dry-run (it sits before any verdict prints);
#   T27c  the success path NAMES its evidence - `config: cap 3 from <file>` and
#         a seats line carrying the config cap;
#   T27d  --max is named as the CALLER's number, never as a config cap - the
#         exact text the ticket misread;
#   T27e  the sandbox opt-in still reaches the floor of 2, LOUDLY
#         (`CONFIG CAP DEFAULTED:`);
#   T27f  an EXISTING config without the knob is drift -> refuse even with the
#         opt-in set (the hook covers an absent file, never a bad one);
#   T27g  a non-positive or non-numeric knob value -> refuse;
#   T27h  a bogus ROOT (a pinned DB under a home that is not a directory) ->
#         refuse and name the root it could not read;
#   T27i  the reader-block audit's other silent read: an EXISTING board pointer
#         that is not a readable file refuses, never a silent default-board
#         fallback.
CAPBASE=$(mktemp -d); CAPBASE_N=$(mixpath "$CAPBASE")
CAPBASE_U=$(cygpath -u "$CAPBASE" 2>/dev/null || printf '%s' "$CAPBASE")
capfixture() {  # $1 = case tag: a home with a board, one ready card, a logging stub hermes
  local tag="$1" home
  home="$CAPBASE/$tag"
  mkdir -p "$home/kanban/boards/project-omega" "$home/bin"
  printf 'project-omega\n' >"$home/kanban/current"
  sqlex "$CAPBASE_N/$tag/kanban/boards/project-omega/kanban.db" "
CREATE TABLE tasks(id TEXT, status TEXT, title TEXT DEFAULT '', body TEXT DEFAULT '',
  claim_lock TEXT, claim_expires INTEGER, priority INTEGER DEFAULT 0, created_at TEXT,
  worker_pid INTEGER, last_heartbeat_at INTEGER);
INSERT INTO tasks VALUES('t_cap','ready','webui fix','FILES: webui/app/pages/a.vue',NULL,NULL,5,'2026-11-16T20:00',NULL,NULL);"
  cat >"$home/bin/hermes" <<'EOF'
#!/usr/bin/env bash
echo "[STUB CALLED] $*" >>"${HERMES_STUB_LOG:?}"   # ANY invocation = a spawn side effect
echo "Spawned: 0"
EOF
  chmod +x "$home/bin/hermes"
}
CAPRUN() {  # $1 = case tag, rest = guard args; sets OUT (stdout+stderr) and CAPRC
  # Never `out=$(CAPRUN ...)`: a command substitution is a SUBSHELL, so CAPRC
  # would vanish and `set -u` would red on the caller (proven in this suite's
  # first T27 run).
  local tag="$1"
  shift
  : >"$CAPBASE_N/$tag/calls.log"
  HOME="$CAPBASE/$tag" HERMES_HOME= HERMES_KANBAN_HOME="$CAPBASE_N/$tag" \
    HERMES_KANBAN_DB= HERMES_KANBAN_BOARD= FD_ALLOW_MISSING_CONFIG="${CAPOPT:-}" \
    PATH="$CAPBASE_U/$tag/bin:$PATH" HERMES_STUB_LOG="$CAPBASE_N/$tag/calls.log" \
    bash "$GUARD" "$@" >"$CAPBASE_N/$tag/out.log" 2>&1
  CAPRC=$?
  OUT=$(cat "$CAPBASE_N/$tag/out.log")
}
CAPOPT=""

# T27a: no config at all -> the pass REFUSES, names root + file, dispatches nothing.
capfixture no-config
CAPRUN no-config; rc=$CAPRC; out=$OUT
[ "$rc" -eq 3 ] && ok || bad "T27a: a home with no config must refuse with exit 3 (got $rc, out: $out)"
grep -qF "CONFIG CAP READ FAILED: '$CAPBASE_N/no-config/config.yaml' is absent (root '$CAPBASE_N/no-config')" <<<"$out" \
	&& ok || bad "T27a: the refusal did not name the root and the file it tried (out: $out)"
grep -qE "^(legal|hold):" <<<"$out" \
	&& bad "T27a: verdicts printed on a refused pass (out: $out)" || ok
grep -q "Spawned" <<<"$out" && bad "T27a: the refused pass spawned (out: $out)" || ok
[ ! -s "$CAPBASE_N/no-config/calls.log" ] && ok \
	|| bad "T27a: the inner dispatcher was invoked by a refused pass ($(cat "$CAPBASE_N/no-config/calls.log"))"
s=$(sql "$CAPBASE_N/no-config/kanban/boards/project-omega/kanban.db" "SELECT status||'|'||coalesce(claim_lock,'NULL') FROM tasks WHERE id='t_cap';")
[ "$s" = "ready|NULL" ] && ok || bad "T27a: the refused pass touched the card ('$s')"

# T27b: the dry-run path refuses identically - the read sits BEFORE the verdicts,
# so a dry-run can never report a cap it did not read.
CAPRUN no-config --dry-run; rc=$CAPRC; out=$OUT
[ "$rc" -eq 3 ] && ok || bad "T27b: a dry-run on an unreadable cap must refuse with exit 3 (got $rc, out: $out)"
grep -qF "CONFIG CAP READ FAILED:" <<<"$out" \
	&& ok || bad "T27b: the dry-run refusal is not greppable (out: $out)"
grep -q "cap=" <<<"$out" \
	&& bad "T27b: a refused dry-run printed a cap (out: $out)" || ok

# T27c: the success path names the file and the cap.
capfixture with-config
printf 'kanban:\n  max_in_progress_per_profile: 2\n' >"$CAPBASE/with-config/config.yaml"
CAPRUN with-config --dry-run; rc=$CAPRC; out=$OUT
[ "$rc" -eq 0 ] && ok || bad "T27c: a readable cap must not refuse (exit $rc, out: $out)"
grep -qF "config: cap 2 from $CAPBASE_N/with-config/config.yaml" <<<"$out" \
	&& ok || bad "T27c: the pass did not name the file it read the cap from (out: $out)"
grep -qF 'seats: 2 implementation + 1 review = 3 max (config cap 2)' <<<"$out" \
	&& ok || bad "T27c: the seats line lost the config cap (out: $out)"
grep -q "cap=2" <<<"$out" && ok || bad "T27c: the dry-run cap is wrong (out: $out)"

# T27d: --max is the CALLER's number - named as such, never as `config cap`.
CAPRUN with-config --max 1 --dry-run; rc=$CAPRC; out=$OUT
[ "$rc" -eq 0 ] && ok || bad "T27d: a --max pass exited $rc (out: $out)"
grep -qF "config: cap 2 from $CAPBASE_N/with-config/config.yaml (--max 1 overrides this pass)" <<<"$out" \
	&& ok || bad "T27d: the config line dropped the config value or the override (out: $out)"
grep -qF 'seats: 1 implementation + 1 review = 2 max (--max 1)' <<<"$out" \
	&& ok || bad "T27d: the seats line must name --max as the source (out: $out)"
grep -q "config cap 1" <<<"$out" \
	&& bad "T27d: a --max pass still calls the caller's number a config cap - the exact text the ticket misread (out: $out)" || ok

# T27e: the sandbox opt-in reaches the floor of 2 - LOUDLY, never silently.
capfixture optin
CAPOPT=1
CAPRUN optin --dry-run; rc=$CAPRC; out=$OUT
CAPOPT=""
[ "$rc" -eq 0 ] && ok || bad "T27e: the sandbox opt-in must keep the floor reachable (exit $rc, out: $out)"
grep -qF "CONFIG CAP DEFAULTED: '$CAPBASE_N/optin/config.yaml' is absent (FD_ALLOW_MISSING_CONFIG=1)" <<<"$out" \
	&& ok || bad "T27e: the sandbox floor was taken SILENTLY (out: $out)"
grep -qF "config: cap 2 from <absent: $CAPBASE_N/optin/config.yaml> (sandbox floor, FD_ALLOW_MISSING_CONFIG=1)" <<<"$out" \
	&& ok || bad "T27e: the log claimed a file it never read - the floor must name its own absence (out: $out)"
grep -q "cap=2" <<<"$out" && ok || bad "T27e: the documented floor is 2 (out: $out)"

# T27f: an EXISTING config with no knob is drift - refuses even with the opt-in.
capfixture drift
printf 'provider:\n  model_name: glm-5.3\n' >"$CAPBASE/drift/config.yaml"
CAPOPT=1
CAPRUN drift --dry-run; rc=$CAPRC; out=$OUT
CAPOPT=""
[ "$rc" -eq 3 ] && ok || bad "T27f: a config without the knob must refuse even with the opt-in (exit $rc, out: $out)"
grep -qF "carries no usable kanban.max_in_progress_per_profile" <<<"$out" \
	&& ok || bad "T27f: the drift refusal did not name the missing knob (out: $out)"

# T27g: a non-positive or non-numeric knob value is drift too.
for bad_val in 0 three; do
  capfixture "bad-$bad_val"
  printf 'kanban:\n  max_in_progress_per_profile: %s\n' "$bad_val" >"$CAPBASE/bad-$bad_val/config.yaml"
  CAPRUN "bad-$bad_val" --dry-run; rc=$CAPRC; out=$OUT
  [ "$rc" -eq 3 ] && ok || bad "T27g: a knob value of '$bad_val' must refuse (exit $rc, out: $out)"
  grep -qF "CONFIG CAP READ FAILED:" <<<"$out" \
	&& ok || bad "T27g: the '$bad_val' refusal is not greppable (out: $out)"
done

# T27h: a bogus ROOT (pinned DB under a home that is not a directory).
out=$(HOME="$CAPBASE" HERMES_HOME= HERMES_KANBAN_HOME="$CAPBASE_N/no-such-home" \
  HERMES_KANBAN_DB="$CAPBASE_N/no-config/kanban/boards/project-omega/kanban.db" HERMES_KANBAN_BOARD= \
  FD_ALLOW_MISSING_CONFIG= bash "$GUARD" --dry-run 2>&1); rc=$?
[ "$rc" -eq 3 ] && ok || bad "T27h: a bogus ROOT must refuse (exit $rc, out: $out)"
grep -qF "CONFIG CAP READ FAILED: root '$CAPBASE_N/no-such-home' is not a directory" <<<"$out" \
	&& ok || bad "T27h: the refusal did not name the root it could not read (out: $out)"

# T27i: an EXISTING board pointer that is not a readable file refuses - the old
# `cat ... 2>/dev/null || true` settled on the DEFAULT board in silence.
capfixture pointer
printf 'kanban:\n  max_in_progress_per_profile: 3\n' >"$CAPBASE/pointer/config.yaml"
rm -f "$CAPBASE/pointer/kanban/current"
mkdir "$CAPBASE/pointer/kanban/current"
CAPRUN pointer --dry-run; rc=$CAPRC; out=$OUT
[ "$rc" -eq 3 ] && ok || bad "T27i: a broken board pointer must refuse (exit $rc, out: $out)"
grep -qF "board pointer '$CAPBASE_N/pointer/kanban/current' exists but is not a readable file" <<<"$out" \
	&& ok || bad "T27i: the pointer refusal did not name the file (out: $out)"
grep -qF "refusing to fall back to the default board" <<<"$out" \
	&& ok || bad "T27i: the pointer refusal did not say why the fallback is refused (out: $out)"
rm -rf "$CAPBASE"

# T28 (local + CI): the SPAWNER posts the onboarding law (card t_f6d15b7f).
# The hermes spawner never posts it (AS-IS, 2026-11-13) and NO-UPSTREAM forbids
# raising it; the tick's fallback hand-post lands a minute later, which a
# resumed or fast-completing worker can outrun. So the pass that owns the spawn
# posts the law itself, on the verdict path. Pinned: (T28a) a spawned card is
# onboarded in the same pass, with the STANDING text byte-for-byte and the id
# named in the receipt; (T28b) a card whose LATEST comment is already that text
# is skipped - no duplicate (the tick's fallback and this pass read one law);
# (T28c) a card whose latest comment is something else still gets the law, and
# the read is by `id`, not by the newest-looking body.
#
# ONBOARD_LIT is deliberately a COPY of the guard's text: the fallback sweep
# compares byte equality, so an edit on one side only must red here rather than
# silently produce two different onboarding comments for the same law.
SPAWN_BASE=$(mktemp -d); SPAWN_BASE_N=$(mixpath "$SPAWN_BASE")
SPAWN_BASE_U=$(cygpath -u "$SPAWN_BASE" 2>/dev/null || printf '%s' "$SPAWN_BASE")
ONBOARD_LIT='Load skill worker-onboarding at run start - you are one of up to 2 concurrent workers. A file named in the FILES: line of another card is not yours to edit: post "SAME-FILE: <path> overlaps card <other_id> - stopped, needs serial order" and finish the rest. When your card is done, request review with --reviewer vera (rule 7).'
T28CARD="INSERT INTO tasks VALUES('t_law','ready','onboard me','FILES: scripts/factory-dispatch.sh',NULL,NULL,5,'2026-11-18T12:00',NULL,NULL);"
out=$(SPAWNRUN onboard-fresh "$T28CARD" --max 1)
grep -qF 'Spawned: 1 (t_law)' <<<"$out" \
	&& ok || bad "T28a: the fixture did not spawn (out: $out)"
grep -qF 'Onboarded: 1 (t_law)' <<<"$out" \
	&& ok || bad "T28a: a spawned card was NOT onboarded beside its Spawned line (out: $out)"
[ "$(onboard_rows "$(spcomment onboard-fresh)" | cut -f1)" = "t_law" ] \
	&& ok || bad "T28a: the onboard comment did not land on t_law (got: $(cut -f1 "$(spcomment onboard-fresh)" | tr '\n' ' '))"
[ "$(onboard_rows "$(spcomment onboard-fresh)" | cut -f2)" = "$ONBOARD_LIT" ] \
	&& ok || bad "T28a: the posted body is not the standing onboarding text (got: $(cut -f2 "$(spcomment onboard-fresh)"))"

# T28b: the tick already hand-posted the law (it is the card's LATEST comment,
# after an older unrelated note) -> no duplicate, and the pass says it skipped.
out=$(SPAWNRUN onboard-dup "$T28CARD
INSERT INTO task_comments(task_id,author,body,created_at) VALUES('t_law','user','unrelated earlier note',1794900000);
INSERT INTO task_comments(task_id,author,body,created_at) VALUES('t_law','user','$ONBOARD_LIT',1794900060);" --max 1)
grep -qF 'Spawned: 1 (t_law)' <<<"$out" \
	&& ok || bad "T28b: the fixture did not spawn - the duplicate guard is untested (out: $out)"
grep -qF 'Onboarded: 0' <<<"$out" \
	&& ok || bad "T28b: a card already carrying the law was counted as onboarded (out: $out)"
grep -qF 'onboard: t_law skipped - its latest comment is already the standing onboarding text' <<<"$out" \
	&& ok || bad "T28b: the skip is silent - the pass must name the card it left alone (out: $out)"
[ -z "$(onboard_rows "$(spcomment onboard-dup)")" ] \
	&& ok || bad "T28b: a DUPLICATE onboarding comment was posted (got: $(cut -f1 "$(spcomment onboard-dup)" | tr '\n' ' '))"

# T28c: the law sits EARLIER in the thread (a reply came after it) -> the latest
# comment is not the law, so the spawn is onboarded again. The read is `ORDER BY
# id DESC`: created_at is second-granular and both rows here share a second.
out=$(SPAWNRUN onboard-other "$T28CARD
INSERT INTO task_comments(task_id,author,body,created_at) VALUES('t_law','user','$ONBOARD_LIT',1794900000);
INSERT INTO task_comments(task_id,author,body,created_at) VALUES('t_law','user','a human reply landed after the law',1794900000);" --max 1)
grep -qF 'Onboarded: 1 (t_law)' <<<"$out" \
	&& ok || bad "T28c: a card whose latest comment is NOT the law must be onboarded (out: $out)"
[ "$(onboard_rows "$(spcomment onboard-other)" | wc -l)" = "1" ] \
	&& ok || bad "T28c: expected exactly one onboarding comment (got: $(cat "$(spcomment onboard-other)"))"
[ "$(sql "$(spdb onboard-other)" "SELECT count(*) FROM task_comments WHERE task_id='t_law';")" = "2" ] \
	&& ok || bad "T28c: the pass rewrote the card's thread (expected the 2 seeded rows, nothing else)"
rm -rf "$SPAWN_BASE"

# T29 (local + CI): the tip-CI check (card t_a78c6f3a). The merge gate moved to
# CI, so the dispatcher reads the dev tip's ci.yml run BEFORE spawning - the
# UNION of its job rows (`test` and the browser leg): red or in flight HOLDS
# the pass (no local-green landings pile onto an unproven tip), green or absent
# proceeds, and an unreadable verdict (no gh) proceeds LOUDLY. The gh binary is
# the $FD_GH seam; the stub answers the two calls the check makes - `run list
# --commit <sha>` (the run id) and `run view <id> --json jobs` (the job rows
# after --jq, exactly what real gh prints) - and logs each invocation.
#
# The verdict needs a checkout with a `dev` ref at the GUARD ROOT, so these
# legs run against a second staged fence root (the suite's own guard bytes
# with a real repo beside them); the shared root is restored after.
TIPBASE=$(mktemp -d); TIPBASE_N=$(mixpath "$TIPBASE")
TIPSEED="INSERT INTO tasks VALUES('t_tip','ready','tip card','FILES: scripts/factory-dispatch.sh',NULL,NULL,5,'2026-11-22T12:00',NULL,NULL);"
GHTIP="$TIPBASE_N/gh"
cat >"$TIPBASE/gh" <<'GHSTUB'
#!/usr/bin/env bash
printf '%s\n' "$*" >>"${GH_STUB_LOG:-/dev/null}"
# GH_STUB_FAIL names the call that must FAIL the way a TLS timeout does: the
# binary exits nonzero with no output at all - the three-state classifier has
# to tell that apart from GitHub answering "no runs".
case "${1:-} ${2:-}" in
  'run list') [ "${GH_STUB_FAIL:-}" = list ] && exit 1
              printf '%s\n' "${GH_STUB_LIST:-}" ;;
  'run view') [ "${GH_STUB_FAIL:-}" = view ] && exit 1
              printf '%s\n' "${GH_STUB_JOBS:-}" ;;
  'run rerun') [ "${GH_STUB_FAIL:-}" = rerun ] && exit 1
              exit 0 ;;
  *) exit 1 ;;
esac
GHSTUB
chmod +x "$TIPBASE/gh"
TIPGUARD=$(stage_fence_root "$GUARD")
TIPROOT="${TIPGUARD%/scripts/factory-dispatch.sh}"
TIPROOT_N=$(mixpath "$TIPROOT")
git -C "$TIPROOT_N" init -q
git -C "$TIPROOT_N" config user.email t@t
git -C "$TIPROOT_N" config user.name t
git -C "$TIPROOT_N" add -A
git -C "$TIPROOT_N" commit -qm base
git -C "$TIPROOT_N" branch -M dev
TIPSHOW=$(git -C "$TIPROOT_N" rev-parse dev)
# The stub prints what the guard's --jq already reduced: attempt, name, status,
# step count, conclusion.
JOB_RED="$(printf '1\tJourneys regression (CI-owned: the merge gate)\tcompleted\t4\tfailure')"
JOB_DONE="$(printf '1\tJourneys regression (CI-owned: the merge gate)\tcompleted\t5\tsuccess')"
JOB_RUN="$(printf '1\tJourneys regression (CI-owned: the merge gate)\tin_progress\t0\t')"
# The union legs below add the OTHER ci.yml job (`test`, the tree leg) and a
# third job that is not part of the merge gate at all, one row each.
JOB_TEST_FAIL="$(printf '1\ttest\tcompleted\t4\tfailure')"
JOB_TEST_OK="$(printf '1\ttest\tcompleted\t4\tsuccess')"
JOB_TEST_RUN="$(printf '1\ttest\tin_progress\t0\t')"
JOB_SOAK_RED="$(printf '1\tpost-merge soak\tcompleted\t2\tfailure')"
# A starved leg: the runner never acquired the job (cancelled, zero steps).
JOB_STARVED="$(printf '1\ttest (macos-latest)\tcompleted\t0\tcancelled')"
tip_at_attempt() { printf '%s\t%s' "$1" "${2#*$'\t'}"; }
gh_rerun_calls() {
  grep -c '^run rerun 12345 --failed$' "$GH_STUB_LOG" 2>/dev/null || true
}
GUARD_SAVED="$GUARD"
GUARD="$TIPGUARD"
export FD_GH="$GHTIP"
export GH_STUB_LOG="$TIPBASE/calls.log"

# T29a: red verdict -> HOLD, nothing spawns, and the dry-run says it first.
GH_STUB_LIST=12345; GH_STUB_JOBS="$JOB_RED"; export GH_STUB_LIST GH_STUB_JOBS
out=$(SPAWNRUN tip-red "$TIPSEED" --dry-run)
grep -qF "tip CI: red - dev ${TIPSHOW:0:12}" <<<"$out" \
	&& ok || bad "T29a: the dry-run must read the tip's verdict (out: $out)"
grep -qF 'tip CI: HOLD' <<<"$out" \
	&& ok || bad "T29a: a red tip must print the hold (out: $out)"
out=$(SPAWNRUN tip-red "$TIPSEED" --max 1)
grep -qF 'no dispatch (tip CI red' <<<"$out" \
	&& ok || bad "T29a: a red tip must refuse the dispatch and name the reason (out: $out)"
grep -qF 'Spawned' <<<"$out" && bad "T29a: a card spawned onto a CI-red tip (out: $out)" || ok
[ ! -s "$(splog tip-red)" ] || bad "T29a: the inner dispatcher was invoked on a held pass"

# T29b: the job is still running -> HOLD (the verdict is unknown, not green).
GH_STUB_LIST=12345; GH_STUB_JOBS="$JOB_RUN"; export GH_STUB_LIST GH_STUB_JOBS
out=$(SPAWNRUN tip-run "$TIPSEED" --max 1)
grep -qF 'tip CI: inflight' <<<"$out" \
	&& ok || bad "T29b: an in-flight run must read as inflight (out: $out)"
grep -qF 'Spawned' <<<"$out" && bad "T29b: a card spawned while the tip's verdict was in flight (out: $out)" || ok

# T29c: green -> the pass proceeds and spawns.
GH_STUB_LIST=12345; GH_STUB_JOBS="$JOB_DONE"; export GH_STUB_LIST GH_STUB_JOBS
out=$(SPAWNRUN tip-green "$TIPSEED" --max 1)
grep -qF "tip CI: green - dev ${TIPSHOW:0:12}" <<<"$out" \
	&& ok || bad "T29c: a green tip must read green (out: $out)"
grep -qF 'Spawned: 1 (t_tip)' <<<"$out" \
	&& ok || bad "T29c: a green tip must NOT block the spawn (out: $out)"
grep -qF 'HOLD' <<<"$out" && bad "T29c: a green tip printed a hold (out: $out)" || ok

# T29d: no run for that sha (a docs-only push, or a job-less workflow) -> absent.
GH_STUB_LIST=""; export GH_STUB_LIST
out=$(SPAWNRUN tip-absent "$TIPSEED" --max 1)
grep -qF 'tip CI: absent' <<<"$out" \
	&& ok || bad "T29d: no run must read absent, not hold (out: $out)"
grep -qF 'Spawned: 1 (t_tip)' <<<"$out" \
	&& ok || bad "T29d: an absent verdict must proceed (out: $out)"

# T29e: no gh on PATH -> proceeds LOUDLY (a missing tool never freezes the factory).
export FD_GH="$FD_GH_PIN"
out=$(SPAWNRUN tip-nogh "$TIPSEED" --max 1)
grep -qF 'tip CI: unknown' <<<"$out" \
	&& ok || bad "T29e: a missing gh must read unknown, out loud (out: $out)"
grep -qF 'Spawned: 1 (t_tip)' <<<"$out" \
	&& ok || bad "T29e: a missing gh must not block the factory (out: $out)"

# T29f (the ratchet pin, card t_274ba60b): THE UNION. The verdict once matched
# the `Journeys regression` row and returned, so the `test` job - go vet, go
# test and the shell suites - was invisible to the gate. Live receipts: runs
# 45498514231 (da0e0809) and 45514708548 (d024f8aa65) carried a RED `test` job
# and the guard printed `tip CI: green`. This leg is that exact shape and must
# stay red forever.
export FD_GH="$GHTIP"
GH_STUB_LIST=12345; GH_STUB_JOBS="$(printf '%s\n%s' "$JOB_TEST_FAIL" "$JOB_DONE")"
export GH_STUB_LIST GH_STUB_JOBS
out=$(SPAWNRUN tip-union-red "$TIPSEED" --dry-run)
grep -qF "tip CI: red - dev ${TIPSHOW:0:12}" <<<"$out" \
	&& ok || bad "T29f: a RED test job beside a green journeys job must read red (out: $out)"
grep -qF '"test" failure' <<<"$out" \
	&& ok || bad "T29f: the red verdict must name the failing job (out: $out)"
grep -qF 'tip CI: HOLD' <<<"$out" \
	&& ok || bad "T29f: a red union must print the hold (out: $out)"
out=$(SPAWNRUN tip-union-red "$TIPSEED" --max 1)
grep -qF 'no dispatch (tip CI red' <<<"$out" \
	&& ok || bad "T29f: a red union must refuse the dispatch (out: $out)"
grep -qF 'Spawned' <<<"$out" && bad "T29f: a card spawned onto a tip whose tree leg is red (out: $out)" || ok
[ ! -s "$(splog tip-union-red)" ] || bad "T29f: the inner dispatcher was invoked on a held union pass"

# T29g: the tree leg still running -> inflight, held. The union reads EVERY
# row, so a jobs list whose first row is green cannot hide a queued second row.
GH_STUB_JOBS="$(printf '%s\n%s' "$JOB_TEST_RUN" "$JOB_DONE")"; export GH_STUB_JOBS
out=$(SPAWNRUN tip-union-run "$TIPSEED" --max 1)
grep -qF 'tip CI: inflight' <<<"$out" \
	&& ok || bad "T29g: an in-progress tree job beside a green journeys job must read inflight (out: $out)"
grep -qF 'tip CI: HOLD' <<<"$out" \
	&& ok || bad "T29g: an inflight union must print the hold (out: $out)"
grep -qF 'Spawned' <<<"$out" && bad "T29g: a card spawned while a tip job was still running (out: $out)" || ok

# T29h: both ci.yml jobs green -> green, and the why NAMES both (a green that
# names one job would be the old single-job read wearing a union label).
GH_STUB_JOBS="$(printf '%s\n%s' "$JOB_TEST_OK" "$JOB_DONE")"; export GH_STUB_JOBS
out=$(SPAWNRUN tip-union-green "$TIPSEED" --max 1)
grep -qF "tip CI: green - dev ${TIPSHOW:0:12}" <<<"$out" \
	&& ok || bad "T29h: both jobs green must read green (out: $out)"
grep -qF 'all 2 job(s) green: "test" success, "Journeys regression (CI-owned: the merge gate)" success' <<<"$out" \
	&& ok || bad "T29h: the green why must name every job the verdict read (out: $out)"
grep -qF 'Spawned: 1 (t_tip)' <<<"$out" \
	&& ok || bad "T29h: a green union must NOT block the spawn (out: $out)"

# T29i: a declared exclusion is skipped AND printed. The set is empty in the
# script today; FD_TIP_CI_EXCLUSIONS is the suite's seam for proving the
# machinery (never set by a live pass).
export FD_TIP_CI_EXCLUSIONS='post-merge soak|post-merge soak, not a merge gate'
GH_STUB_JOBS="$(printf '%s\n%s\n%s' "$JOB_TEST_OK" "$JOB_DONE" "$JOB_SOAK_RED")"; export GH_STUB_JOBS
out=$(SPAWNRUN tip-union-excl "$TIPSEED" --max 1)
grep -qF 'tip CI: green' <<<"$out" \
	&& ok || bad "T29i: a declared-excluded red job must not hold the pass (out: $out)"
grep -qF 'excluded: "post-merge soak" (post-merge soak, not a merge gate)' <<<"$out" \
	&& ok || bad "T29i: an excluded job must be PRINTED with its reason (out: $out)"
unset FD_TIP_CI_EXCLUSIONS

# T29j: the same red job, NOT declared -> red. Exclusion is opt-in; the default
# never widens to "unknown jobs are advisory".
GH_STUB_JOBS="$(printf '%s\n%s\n%s' "$JOB_TEST_OK" "$JOB_DONE" "$JOB_SOAK_RED")"; export GH_STUB_JOBS
out=$(SPAWNRUN tip-union-unexcl "$TIPSEED" --max 1)
grep -qF 'tip CI: red' <<<"$out" \
	&& ok || bad "T29j: an undeclared red job must read red - every job gates by default (out: $out)"
grep -qF '"post-merge soak" failure' <<<"$out" \
	&& ok || bad "T29j: the red verdict must name the undeclared job (out: $out)"
grep -qF 'Spawned' <<<"$out" && bad "T29j: a card spawned past an undeclared red job (out: $out)" || ok

# T29k (card t_73dde187): a STARVED leg. A completed job the runner never
# acquired (cancelled, zero steps) judged nothing; when it is the only
# non-success row at attempt 1 the guard reruns the failed job ONCE and reads
# green-pending, so the pass proceeds like a green tip with no hold.
GH_STUB_FAIL=""
GH_STUB_LIST=12345
GH_STUB_JOBS="$(printf '%s\n%s\n%s' "$JOB_TEST_OK" "$JOB_DONE" "$JOB_STARVED")"
export GH_STUB_LIST GH_STUB_JOBS GH_STUB_FAIL
: >"$GH_STUB_LOG"
out=$(SPAWNRUN tip-starved "$TIPSEED" --max 1)
grep -qF "tip CI: green-pending - dev ${TIPSHOW:0:12}" <<<"$out" \
	&& ok || bad "T29k: a cancelled-only starved leg must read green-pending (out: $out)"
grep -qF '"test (macos-latest)" cancelled with 0 steps at attempt 1 (run 12345)' <<<"$out" \
	&& ok || bad "T29k: the green-pending line must name the starved leg and the run (out: $out)"
grep -qF 'run rerun 12345 --failed' <<<"$out" \
	&& ok || bad "T29k: the green-pending line must name the retry (out: $out)"
grep -qF 'HOLD' <<<"$out" && bad "T29k: green-pending printed a hold (out: $out)" || ok
grep -qF 'tip CI: red' <<<"$out" && bad "T29k: green-pending also read red (out: $out)" || ok
grep -qF 'Spawned: 1 (t_tip)' <<<"$out" \
	&& ok || bad "T29k: green-pending must proceed like a green tip and spawn (out: $out)"
grep -qxF 'kanban dispatch --max 1' "$(splog tip-starved)" \
	&& ok || bad "T29k: the inner dispatcher was not invoked on a green-pending pass (log: $(tr '\n' ';' <"$(splog tip-starved)"))"
nrerun=$(gh_rerun_calls)
[ "$nrerun" = "1" ] && ok || bad "T29k: expected exactly one gh run rerun call (calls: $nrerun, log: $(tr '\n' ';' <"$GH_STUB_LOG"))"

# T29l: the same starved row at attempt 2 -> plain red. The one rerun per run
# is spent, so a runner that starves twice cannot loop the guard.
GH_STUB_JOBS="$(printf '%s\n%s\n%s' "$(tip_at_attempt 2 "$JOB_TEST_OK")" "$(tip_at_attempt 2 "$JOB_DONE")" "$(tip_at_attempt 2 "$JOB_STARVED")")"
export GH_STUB_JOBS
: >"$GH_STUB_LOG"
out=$(SPAWNRUN tip-starved-a2 "$TIPSEED" --max 1)
grep -qF "tip CI: red - dev ${TIPSHOW:0:12}" <<<"$out" \
	&& ok || bad "T29l: a starved leg at attempt 2 must read red (out: $out)"
grep -qF 'tip CI: HOLD' <<<"$out" \
	&& ok || bad "T29l: a starved leg at attempt 2 must print the hold (out: $out)"
grep -qF 'Spawned' <<<"$out" && bad "T29l: a card spawned onto an attempt-2 starved tip (out: $out)" || ok
nrerun=$(gh_rerun_calls)
[ "$nrerun" = "0" ] && ok || bad "T29l: attempt 2 must not rerun (calls: $nrerun, log: $(tr '\n' ';' <"$GH_STUB_LOG"))"
[ ! -s "$(splog tip-starved-a2)" ] || bad "T29l: the inner dispatcher was invoked on a held pass"

# T29m: a failed job that executed steps is a judged red and never reruns.
GH_STUB_JOBS="$(printf '%s\n%s' "$JOB_TEST_FAIL" "$JOB_DONE")"
export GH_STUB_JOBS
: >"$GH_STUB_LOG"
out=$(SPAWNRUN tip-judged-red "$TIPSEED" --max 1)
grep -qF 'tip CI: red' <<<"$out" \
	&& ok || bad "T29m: a failed job with steps must read red (out: $out)"
grep -qF '"test" failure' <<<"$out" \
	&& ok || bad "T29m: the red verdict must name the failed job (out: $out)"
grep -qF 'tip CI: HOLD' <<<"$out" \
	&& ok || bad "T29m: a judged red must print the hold (out: $out)"
grep -qF 'Spawned' <<<"$out" && bad "T29m: a card spawned onto a judged red tip (out: $out)" || ok
nrerun=$(gh_rerun_calls)
[ "$nrerun" = "0" ] && ok || bad "T29m: a judged red job must not rerun (calls: $nrerun, log: $(tr '\n' ';' <"$GH_STUB_LOG"))"

# T29n: a starved leg beside a judged red is still red - one failed job with
# steps keeps the hold and the rerun is never asked for.
GH_STUB_JOBS="$(printf '%s\n%s\n%s\n%s' "$JOB_TEST_OK" "$JOB_DONE" "$JOB_STARVED" "$JOB_TEST_FAIL")"
export GH_STUB_JOBS
: >"$GH_STUB_LOG"
out=$(SPAWNRUN tip-starved-and-red "$TIPSEED" --max 1)
grep -qF 'tip CI: red' <<<"$out" \
	&& ok || bad "T29n: a starved leg beside a judged red must read red (out: $out)"
grep -qF '"test" failure' <<<"$out" \
	&& ok || bad "T29n: the red verdict must name the failed job (out: $out)"
grep -qF 'tip CI: HOLD' <<<"$out" \
	&& ok || bad "T29n: a mixed red must print the hold (out: $out)"
grep -qF 'Spawned' <<<"$out" && bad "T29n: a card spawned onto a mixed red tip (out: $out)" || ok
nrerun=$(gh_rerun_calls)
[ "$nrerun" = "0" ] && ok || bad "T29n: a mixed starved+failed run must not rerun (calls: $nrerun, log: $(tr '\n' ';' <"$GH_STUB_LOG"))"

# T29o: the rerun command itself fails -> red and the hold stands; a failed
# retry is never swallowed into green-pending.
GH_STUB_FAIL=rerun
GH_STUB_JOBS="$(printf '%s\n%s\n%s' "$JOB_TEST_OK" "$JOB_DONE" "$JOB_STARVED")"
export GH_STUB_JOBS GH_STUB_FAIL
: >"$GH_STUB_LOG"
out=$(SPAWNRUN tip-rerun-fail "$TIPSEED" --max 1)
grep -qF "tip CI: red - dev ${TIPSHOW:0:12}" <<<"$out" \
	&& ok || bad "T29o: a failed rerun must read red (out: $out)"
grep -qF 'tip CI: HOLD' <<<"$out" \
	&& ok || bad "T29o: a failed rerun must print the hold (out: $out)"
grep -qF 'run rerun 12345 --failed failed (rc=1)' <<<"$out" \
	&& ok || bad "T29o: a failed rerun must print its failure line (out: $out)"
grep -qF 'Spawned' <<<"$out" && bad "T29o: a card spawned past a failed rerun (out: $out)" || ok
nrerun=$(gh_rerun_calls)
[ "$nrerun" = "1" ] && ok || bad "T29o: the failed rerun must be attempted exactly once (calls: $nrerun, log: $(tr '\n' ';' <"$GH_STUB_LOG"))"
GH_STUB_FAIL=""
# T30: the verdict has THREE states, not two. `absent` is
# GitHub ANSWERING with no run, so the guard may stand down. A read that never
# reached GitHub - curl exit nonzero, the bounded timeout firing, a body gh
# cannot parse - is `unknown`: it proceeds with a WARN line of its own. The two
# used to collapse into `absent`, and a live TLS-timeout pass printed
# `tip CI: absent` over a RED tip and silently turned the guard off.
export FD_GH="$GHTIP"
GH_STUB_LIST=12345; GH_STUB_JOBS="$JOB_RED"; GH_STUB_FAIL=list
export GH_STUB_LIST GH_STUB_JOBS GH_STUB_FAIL
out=$(SPAWNRUN tip-readfail "$TIPSEED" --max 1)
grep -qF 'tip CI: unknown - dev' <<<"$out" \
	&& ok || bad "T30a: a failed run-list read must classify unknown (out: $out)"
grep -qF 'tip CI: absent' <<<"$out" \
	&& bad "T30a: a failed read printed absent - the guard switched itself off (out: $out)" || ok
grep -qF 'tip CI: WARN' <<<"$out" \
	&& ok || bad "T30a: an unknown verdict must warn LOUDLY (out: $out)"
grep -qF 'Spawned: 1 (t_tip)' <<<"$out" \
	&& ok || bad "T30a: unknown proceeds - a failed read must not freeze the factory (out: $out)"
out=$(SPAWNRUN tip-readfail-dry "$TIPSEED" --dry-run)
{ grep -qF 'tip CI: unknown - dev' <<<"$out" && grep -qF 'tip CI: WARN' <<<"$out"; } \
	&& ok || bad "T30a: the DRY-RUN must carry the unknown state and its warning too (out: $out)"

# T30b: the JOBS read failing is unknown too, and names the read that failed -
# an empty jobs answer used to be the only unknown shape, so a hard failure and
# a job-less run read the same.
GH_STUB_FAIL=view; export GH_STUB_FAIL
out=$(SPAWNRUN tip-viewfail "$TIPSEED" --max 1)
grep -qF 'run view 12345 failed' <<<"$out" \
	&& ok || bad "T30b: a failed run-view must name the read that failed (out: $out)"
grep -qF 'tip CI: WARN' <<<"$out" \
	&& ok || bad "T30b: a failed jobs read must warn LOUDLY (out: $out)"
grep -qF 'tip CI: absent' <<<"$out" \
	&& bad "T30b: a failed jobs read printed absent (out: $out)" || ok
grep -qF 'Spawned: 1 (t_tip)' <<<"$out" \
	&& ok || bad "T30b: unknown proceeds (out: $out)"

# T30c: CONTROL - a CLEAN read that genuinely finds no run stays absent and
# must NOT warn: the warning is for "we could not ask GitHub", never for
# "GitHub said no run".
GH_STUB_LIST=""; GH_STUB_FAIL=""; export GH_STUB_LIST GH_STUB_FAIL
out=$(SPAWNRUN tip-absent2 "$TIPSEED" --max 1)
grep -qF 'tip CI: absent' <<<"$out" \
	&& ok || bad "T30c: a clean empty read must stay absent (out: $out)"
grep -qF 'tip CI: WARN' <<<"$out" \
	&& bad "T30c: absent printed the unknown-state warning (out: $out)" || ok

# T31: the hold's FIX-FORWARD DOOR. A red tip used to hold
# the very card that fixes the red recipe (proven live 2026-11-24: recipe 103
# red held t_bbd3d3d0 at the spawn door until an operator landing cleared the
# tip by hand). The door is NARROW: only a card whose DECLARED `FILES:`
# surface is entirely inside the door's classes - a journey recipe, a shell
# test suite under scripts/, or the fixture data such a suite owns - spawns
# under the hold; runtime bytes, mixed surfaces and undeclared surfaces all
# keep the hold.
RECSEED="INSERT INTO tasks VALUES('t_rec','ready','recipe fix','FILES: scripts/journeys/recipes/103_clear_grade.sh',NULL,NULL,9,'2026-11-22T12:00',NULL,NULL);
INSERT INTO tasks VALUES('t_rt','ready','runtime card','FILES: modules/kanban/store.go',NULL,NULL,5,'2026-11-22T12:01',NULL,NULL);
INSERT INTO tasks VALUES('t_rev','review','review card','FILES: docs/x.md',NULL,NULL,5,'2026-11-22T12:02',NULL,NULL);"
GH_STUB_LIST=12345; GH_STUB_JOBS="$JOB_RED"; GH_STUB_FAIL=""
export GH_STUB_LIST GH_STUB_JOBS GH_STUB_FAIL
out=$(SPAWNRUN tip-door "$RECSEED" --dry-run)
doorline=$(grep -F 'fix-forward door OPEN' <<<"$out")
grep -qF 'tip CI: HOLD' <<<"$out" \
	&& ok || bad "T31a: a red tip must still say HOLD (out: $out)"
grep -qF 'spawn set under the hold: t_rec' <<<"$doorline" \
	&& ok || bad "T31a: the recipe-only card must be in the dry-run's spawn set (out: $out)"
grep -qE 'spawn set under the hold: [^ ]*t_rt' <<<"$doorline" \
	&& bad "T31a: the runtime card entered the spawn set (door line: $doorline)" || ok
grep -qF 'held: t_rt' <<<"$doorline" \
	&& ok || bad "T31a: the door line must name the card it keeps held (door line: $doorline)"

# T31b: the LIVE door pass spawns EXACTLY the recipe-only card, hands the
# inner a budget that funds that one card, and leaves the runtime card and the
# review row where they were.
out=$(SPAWNRUN tip-door-live "$RECSEED" --max 2)
grep -qF 'Spawned: 1 (t_rec)' <<<"$out" \
	&& ok || bad "T31b: a red tip must spawn exactly the recipe-only card (out: $out)"
grep -qF 'tip CI: fix-forward dispatch' <<<"$out" \
	&& ok || bad "T31b: the door pass must say it dispatched under the hold (out: $out)"
grep -qxF 'kanban dispatch --max 1' "$(splog tip-door-live)" \
	&& ok || bad "T31b: the door pass must budget one card, not --max 2 (got: $(tr '\n' ';' <"$(splog tip-door-live)"))"
[ "$(sql "$(spdb tip-door-live)" "SELECT count(*) FROM tasks WHERE status='running';")" = "1" ] \
	&& ok || bad "T31b: more than one card spawned under the hold (out: $out)"
[ "$(sql "$(spdb tip-door-live)" "SELECT status FROM tasks WHERE id='t_rt';")" = "ready" ] \
	&& ok || bad "T31b: the runtime card did not stay held (status: $(sql "$(spdb tip-door-live)" "SELECT status FROM tasks WHERE id='t_rt';"))"
[ "$(sql "$(spdb tip-door-live)" "SELECT status FROM tasks WHERE id='t_rev';")" = "review" ] \
	&& ok || bad "T31b: a product-surface review row spawned under the door - the review lane was not held (status: $(sql "$(spdb tip-door-live)" "SELECT status FROM tasks WHERE id='t_rev';"))"

# T31c: CONTROLS - the door refuses every broader class. A runtime-only card,
# a MIXED surface (recipe + runtime bytes) and an undeclared surface whose
# prose names a recipe all keep the hold.
out=$(SPAWNRUN tip-door-rt "INSERT INTO tasks VALUES('t_rt','ready','runtime card','FILES: modules/kanban/store.go',NULL,NULL,5,'2026-11-22T12:00',NULL,NULL);" --dry-run)
grep -qF 'fix-forward door CLOSED' <<<"$out" \
	&& ok || bad "T31c: a runtime-only board must read door CLOSED (out: $out)"
out=$(SPAWNRUN tip-door-mix "INSERT INTO tasks VALUES('t_mix','ready','mix','FILES: scripts/journeys/recipes/103.sh modules/foo/bar.go',NULL,NULL,5,'2026-11-22T12:00',NULL,NULL);" --dry-run)
grep -qF 'fix-forward door CLOSED' <<<"$out" \
	&& ok || bad "T31c: a MIXED surface (recipe + runtime bytes) must keep the hold (out: $out)"
out=$(SPAWNRUN tip-door-nofiles "INSERT INTO tasks VALUES('t_nf','ready','nofiles','the fix lands in scripts/journeys/recipes/103_x.sh',NULL,NULL,5,'2026-11-22T12:00',NULL,NULL);" --dry-run)
grep -qF 'fix-forward door CLOSED' <<<"$out" \
	&& ok || bad "T31c: an undeclared surface is unprovable - the prose must never open the door (out: $out)"
out=$(SPAWNRUN tip-door-rt-live "INSERT INTO tasks VALUES('t_rt','ready','runtime card','FILES: modules/kanban/store.go',NULL,NULL,5,'2026-11-22T12:00',NULL,NULL);" --max 1)
grep -qF 'Spawned' <<<"$out" \
	&& bad "T31c: a runtime-only card spawned on a red tip (out: $out)" || ok
grep -qF 'no dispatch (tip CI red' <<<"$out" \
	&& ok || bad "T31c: the closed door must read as the plain hold (out: $out)"

# T31d: the door covers the TIP hold ALONE. Two go cards sharing one recipe file
# on a red tip: the higher-priority one takes the head slot and the second is
# held by the same-pass go-beside-go law - an INDEPENDENT capacity hold. The
# door used to name that claim-locked card as "released past the hold" while the
# inner could claim nothing (door OPEN + Spawned: 0, byte-identical every pass -
# a livelock wearing the door's badge, and the exact deadlock class this card
# exists to kill). It must read door CLOSED, name the locked card, and spawn
# nothing.
LOCKSEED="INSERT INTO tasks VALUES('t_mix','ready','mix','FILES: scripts/journeys/recipes/103.sh modules/foo/bar.go',NULL,NULL,9,'2026-11-22T12:00',NULL,NULL);
INSERT INTO tasks VALUES('t_rec2','ready','recipe fix too','FILES: scripts/journeys/recipes/103.sh',NULL,NULL,5,'2026-11-22T12:01',NULL,NULL);"
GH_STUB_LIST=12345; GH_STUB_JOBS="$JOB_RED"; GH_STUB_FAIL=""
export GH_STUB_LIST GH_STUB_JOBS GH_STUB_FAIL
out=$(SPAWNRUN tip-door-locked "$LOCKSEED" --dry-run)
grep -qF 'hold: t_rec2' <<<"$out" \
	&& ok || bad "T31d: fixture no longer reproduces the independent hold - the leg tests nothing (out: $out)"
grep -qF 'fix-forward door OPEN' <<<"$out" \
	&& bad "T31d: a claim-locked recipe card was announced as released past the hold (out: $out)" || ok
grep -qF 'fix-forward door CLOSED - fix-forward card(s) held by an independent lock this pass: t_rec2' <<<"$out" \
	&& ok || bad "T31d: the door must read CLOSED and name the independently held recipe card (out: $out)"
out=$(SPAWNRUN tip-door-locked-live "$LOCKSEED" --max 2)
grep -qF 'Spawned' <<<"$out" \
	&& bad "T31d: a card spawned under a door that released nothing (out: $out)" || ok
grep -qF 'released past the hold' <<<"$out" \
	&& bad "T31d: the pass claimed a release it did not perform (out: $out)" || ok
[ "$(sql "$(spdb tip-door-locked-live)" "SELECT count(*) FROM tasks WHERE status='ready';")" = "2" ] \
	&& ok || bad "T31d: the held board did not stay fully ready (statuses: $(sql "$(spdb tip-door-locked-live)" "SELECT id||'='||status||' ' FROM tasks;" | tr -d '\n'))"

# T31e: the door's ANNOUNCEMENT must name exactly what it releases. Three
# recipe-only cards, a verdict cap of ONE: the door's spawn set is the first
# card only, the other two are named over-cap, and the inner may not claim them.
# The echo once sliced to FIXN while the spawn path unlocked the whole set, so a
# different recipe card could spawn than the one announced.
FIX3SEED="INSERT INTO tasks VALUES('t_r1','ready','recipe one','FILES: scripts/journeys/recipes/101.sh',NULL,NULL,9,'2026-11-22T12:00',NULL,NULL);
INSERT INTO tasks VALUES('t_r2','ready','recipe two','FILES: scripts/journeys/recipes/102.sh',NULL,NULL,8,'2026-11-22T12:01',NULL,NULL);
INSERT INTO tasks VALUES('t_r3','ready','recipe three','FILES: scripts/journeys/recipes/103.sh',NULL,NULL,7,'2026-11-22T12:02',NULL,NULL);"
out=$(SPAWNRUN tip-door-cap "$FIX3SEED" --max 1 --dry-run)
doorline=$(grep -F 'fix-forward door OPEN' <<<"$out")
grep -qF 'spawn set under the hold: t_r1 - over cap: t_r2 t_r3' <<<"$doorline" \
	&& ok || bad "T31e: a capped door must name the one spawn and the cards it left over cap (door line: $doorline)"
out=$(SPAWNRUN tip-door-cap-live "$FIX3SEED" --max 1)
grep -qF 'Spawned: 1 (t_r1)' <<<"$out" \
	&& ok || bad "T31e: the capped door must spawn exactly the card it announced (out: $out)"

# T31f: the door covers the TIP hold alone, PAIR-DECLINE leg. The pair verdict
# can forbid a pair on cards the candidate loop passed (an absent-FILES docs card
# beside a recipe card fires neither the go-beside-go leg nor the same-file leg),
# and the decline park runs AFTER the door block decides. The door used to
# announce the declined recipe card as "released past the hold" while that park
# claim-locked it - door OPEN + Spawned: 0, byte-identical every pass. Pinned:
# the declined card is excluded from FIXFWD, named as declined, nothing spawns,
# both cards stay ready, the next pass repeats identically - and a CONTROL shows
# the exclusion is narrow, not a blanket refusal: a second recipe-only candidate
# takes the one sanctioned slot.
DECLSEED="INSERT INTO tasks VALUES('t_doc','ready','docs prose','Update the docs/pipeline.md prose only. No FILES line.',NULL,NULL,9,'2026-11-22T12:00',NULL,NULL);
INSERT INTO tasks VALUES('t_rec3','ready','recipe fix','FILES: scripts/journeys/recipes/103.sh',NULL,NULL,5,'2026-11-22T12:01',NULL,NULL);"
GH_STUB_LIST=12345; GH_STUB_JOBS="$JOB_RED"; GH_STUB_FAIL=""
export GH_STUB_LIST GH_STUB_JOBS GH_STUB_FAIL
out=$(SPAWNRUN tip-door-declined "$DECLSEED" --dry-run)
grep -qF 'pair: forbidden' <<<"$out" \
	&& ok || bad "T31f: fixture no longer reproduces the pair-decline - the leg tests nothing (out: $out)"
grep -qF 'fix-forward door OPEN' <<<"$out" \
	&& bad "T31f: a pair-declined recipe card was announced as released past the hold (out: $out)" || ok
grep -qF 'fix-forward door CLOSED - fix-forward card(s) declined by the pair verdict this pass: t_rec3' <<<"$out" \
	&& ok || bad "T31f: the door must read CLOSED and name the pair-declined recipe card (out: $out)"
grep -qF 'released past the hold' <<<"$out" \
	&& bad "T31f: the dry-run claimed a release the decline park forbids (out: $out)" || ok
out=$(SPAWNRUN tip-door-declined-live "$DECLSEED" --max 2)
grep -qF 'Spawned' <<<"$out" \
	&& bad "T31f: a card spawned under a door that released nothing (out: $out)" || ok
grep -qF 'released past the hold' <<<"$out" \
	&& bad "T31f: the live pass claimed a release it did not perform (out: $out)" || ok
[ "$(sql "$(spdb tip-door-declined-live)" "SELECT count(*) FROM tasks WHERE status='ready';")" = "2" ] \
	&& ok || bad "T31f: the declined board did not stay fully ready (statuses: $(sql "$(spdb tip-door-declined-live)" "SELECT id||'='||status||' ' FROM tasks;" | tr -d '\n'))"
out2=$(SPAWNRUN tip-door-declined-live2 "$DECLSEED" --max 2)
[ "$(grep -E 'pair:|fix-forward|no dispatch' <<<"$out")" = "$(grep -E 'pair:|fix-forward|no dispatch' <<<"$out2")" ] \
	&& ok || bad "T31f: the next pass did not repeat identically - the door is back to a livelock (pass1: $(grep -E 'fix-forward|no dispatch' <<<"$out" | tr '\n' ';') pass2: $(grep -E 'fix-forward|no dispatch' <<<"$out2" | tr '\n' ';'))"
DECL2SEED="INSERT INTO tasks VALUES('t_doc','ready','docs prose','Update the docs/pipeline.md prose only. No FILES line.',NULL,NULL,9,'2026-11-22T12:00',NULL,NULL);
INSERT INTO tasks VALUES('t_rec3','ready','recipe fix','FILES: scripts/journeys/recipes/103.sh',NULL,NULL,5,'2026-11-22T12:01',NULL,NULL);
INSERT INTO tasks VALUES('t_rec4','ready','recipe fix two','FILES: scripts/journeys/recipes/104.sh',NULL,NULL,4,'2026-11-22T12:02',NULL,NULL);"
out=$(SPAWNRUN tip-door-declined-next "$DECL2SEED" --dry-run)
grep -qF 'fix-forward door OPEN - spawn set under the hold: t_rec4 - held: t_doc - declined: t_rec3' <<<"$out" \
	&& ok || bad "T31f: a lower recipe-only candidate must take the one sanctioned slot and the declined card must be named as declined (out: $out)"
out=$(SPAWNRUN tip-door-declined-next-live "$DECL2SEED" --max 2)
grep -qF 'Spawned: 1 (t_rec4)' <<<"$out" \
	&& ok || bad "T31f: the pass spawned something other than the one card it announced (out: $out)"

# T31g: the door's TEST class. A stale test pin reds the tip from a surface no
# product card can touch, and while the hold stands no worker can spawn to fix
# it - so a test-only red waited on an operator landing. Pinned: a ready card
# whose whole declared surface is a shell test suite under scripts/ is eligible
# (the dry-run names it, the live pass spawns exactly it).
TSTSEED="INSERT INTO tasks VALUES('t_tst','ready','stale pin fix','FILES: scripts/desktop-package_test.sh',NULL,NULL,9,'2026-12-01T22:40',NULL,NULL);"
GH_STUB_LIST=12345; GH_STUB_JOBS="$JOB_RED"; GH_STUB_FAIL=""
export GH_STUB_LIST GH_STUB_JOBS GH_STUB_FAIL
out=$(SPAWNRUN tip-door-testfile "$TSTSEED" --dry-run)
doorline=$(grep -F 'fix-forward door OPEN' <<<"$out")
grep -qF 'tip CI: HOLD' <<<"$out" \
	&& ok || bad "T31g: a red tip must still say HOLD (out: $out)"
grep -qF 'spawn set under the hold: t_tst' <<<"$doorline" \
	&& ok || bad "T31g: a *_test.sh card must be in the dry-run's spawn set (out: $out)"
out=$(SPAWNRUN tip-door-testfile-live "$TSTSEED" --max 1)
grep -qF 'Spawned: 1 (t_tst)' <<<"$out" \
	&& ok || bad "T31g: a red tip must spawn the test-only card the door released (out: $out)"

# T31h: the fixture half of the test class - a suite's own fixture bytes cannot
# cause a red any more than the suite can, so they ride the same door.
FXSEED="INSERT INTO tasks VALUES('t_fx','ready','pin fixture fix','FILES: scripts/gate-deps_testdata/bad.txt',NULL,NULL,9,'2026-12-01T22:41',NULL,NULL);"
out=$(SPAWNRUN tip-door-fixture "$FXSEED" --dry-run)
grep -q 'fix-forward door OPEN' <<<"$out" \
	&& ok || bad "T31h: a *_testdata/ fixture card must be door-eligible (out: $out)"
grep -qF 'spawn set under the hold: t_fx' <<<"$out" \
	&& ok || bad "T31h: the fixture card must be in the spawn set (out: $out)"

# T31i: the NEAR MISS - an ordinary script under scripts/ is not a test,
# whatever its directory. The widened pattern must not swallow it.
RTSEED="INSERT INTO tasks VALUES('t_scr','ready','runtime script','FILES: scripts/embed-lane.sh',NULL,NULL,9,'2026-12-01T22:42',NULL,NULL);"
out=$(SPAWNRUN tip-door-runtime-script "$RTSEED" --dry-run)
grep -qF 'fix-forward door CLOSED' <<<"$out" \
	&& ok || bad "T31i: a runtime script under scripts/ must keep the hold (out: $out)"

# T31j: MIXED - one test file beside one runtime file is a runtime card. The
# door releases whole cards, never paths.
MIXTSEED="INSERT INTO tasks VALUES('t_mixt','ready','mixed fix','FILES: scripts/desktop-package_test.sh modules/kanban/store.go',NULL,NULL,9,'2026-12-01T22:43',NULL,NULL);"
out=$(SPAWNRUN tip-door-test-mixed "$MIXTSEED" --dry-run)
grep -qF 'fix-forward door CLOSED' <<<"$out" \
	&& ok || bad "T31j: a test file beside a runtime file must keep the hold (out: $out)"

# T31k: TRAVERSAL - a runtime path wearing a class prefix. '..' is a segment,
# not a class, and the door is a path-class test, so it keeps the hold.
TRVSEED="INSERT INTO tasks VALUES('t_trv','ready','spoofed surface','FILES: scripts/../modules/kanban/x_test.sh',NULL,NULL,9,'2026-12-01T22:44',NULL,NULL);"
out=$(SPAWNRUN tip-door-traversal "$TRVSEED" --dry-run)
grep -qF 'fix-forward door CLOSED' <<<"$out" \
	&& ok || bad "T31k: a '..' segment must not earn the door's class prefix (out: $out)"

# T32: the door's REVIEW end. The door used to release a recipe-only SPAWN only:
# a recipe fix the hold allowed to start became invisible to its own exemption
# the moment it FINISHED into `review`, because a held pass parks the review lane
# whole - so the red it fixes could clear only by an operator merge (three
# firings, each operator-landed). The SAME narrow test now reads a review row's
# own declared FILES: surface: a recipe-only row spawns under the hold, a
# product-surface row does not, and a green tip is untouched.
REVDOOR_SEED="INSERT INTO tasks VALUES('t_rec','review','recipe fix','FILES: scripts/journeys/recipes/103_clear_grade.sh',NULL,NULL,9,'2026-11-22T12:00',NULL,NULL);
INSERT INTO tasks VALUES('t_rt','ready','runtime card','FILES: modules/kanban/store.go',NULL,NULL,5,'2026-11-22T12:01',NULL,NULL);"
GH_STUB_LIST=12345; GH_STUB_JOBS="$JOB_RED"; GH_STUB_FAIL=""
export GH_STUB_LIST GH_STUB_JOBS GH_STUB_FAIL
out=$(SPAWNRUN tip-door-rev "$REVDOOR_SEED" --dry-run)
doorline=$(grep -F 'fix-forward door OPEN' <<<"$out")
grep -qF 'tip CI: HOLD' <<<"$out" \
	&& ok || bad "T32a: the review door must not hide the hold (out: $out)"
grep -qF 'spawn set under the hold: none' <<<"$doorline" \
	&& ok || bad "T32a: no ready card is recipe-only, so the ready set must read none (door line: $doorline)"
grep -qF -- '- review release: t_rec' <<<"$doorline" \
	&& ok || bad "T32a: the recipe-only review row must be named as the release (door line: $doorline)"
grep -qF -- '- review held:' <<<"$doorline" \
	&& bad "T32a: the released review row was also named held (door line: $doorline)" || ok
out=$(SPAWNRUN tip-door-rev-live "$REVDOOR_SEED" --max 2)
grep -qF 'Spawned: 1 (t_rec)' <<<"$out" \
	&& ok || bad "T32a: a held pass must spawn exactly the recipe-only review row (out: $out)"
grep -qxF 'kanban dispatch --max 1' "$(splog tip-door-rev-live)" \
	&& ok || bad "T32a: the review door must budget one run (got: $(tr '\n' ';' <"$(splog tip-door-rev-live)"))"
[ "$(sql "$(spdb tip-door-rev-live)" "SELECT status FROM tasks WHERE id='t_rec';")" = "running" ] \
	&& ok || bad "T32a: the recipe-only review row did not spawn (status: $(sql "$(spdb tip-door-rev-live)" "SELECT status FROM tasks WHERE id='t_rec';"))"
[ "$(sql "$(spdb tip-door-rev-live)" "SELECT status FROM tasks WHERE id='t_rt';")" = "ready" ] \
	&& ok || bad "T32a: the runtime ready card did not stay held (status: $(sql "$(spdb tip-door-rev-live)" "SELECT status FROM tasks WHERE id='t_rt';"))"

# T32b: NEGATIVE CONTROL - the case that must not move. A review row whose
# declared surface is product bytes keeps the hold, exactly like a product ready
# card: a red caused by product bytes still needs an operator or a green tip.
REVPROD_SEED="INSERT INTO tasks VALUES('t_revp','review','product fix','FILES: modules/kanban/store.go',NULL,NULL,9,'2026-11-22T12:00',NULL,NULL);
INSERT INTO tasks VALUES('t_rt','ready','runtime card','FILES: modules/kanban/board.go',NULL,NULL,5,'2026-11-22T12:01',NULL,NULL);"
out=$(SPAWNRUN tip-door-rev-prod "$REVPROD_SEED" --max 2)
grep -qF 'fix-forward door CLOSED' <<<"$out" \
	&& ok || bad "T32b: a PRODUCT-surface review row must keep the door CLOSED (out: $out)"
grep -qF 'Spawned' <<<"$out" \
	&& bad "T32b: a product-surface review row spawned under the hold (out: $out)" || ok
grep -qF 'no dispatch (tip CI red' <<<"$out" \
	&& ok || bad "T32b: the closed door must read as the plain hold (out: $out)"
[ "$(sql "$(spdb tip-door-rev-prod)" "SELECT status FROM tasks WHERE id='t_revp';")" = "review" ] \
	&& ok || bad "T32b: the product review row left the review lane (status: $(sql "$(spdb tip-door-rev-prod)" "SELECT status FROM tasks WHERE id='t_revp';"))"
[ "$(sql "$(spdb tip-door-rev-prod)" "SELECT status FROM tasks WHERE id='t_rt';")" = "ready" ] \
	&& ok || bad "T32b: the product ready card left the ready lane (status: $(sql "$(spdb tip-door-rev-prod)" "SELECT status FROM tasks WHERE id='t_rt';"))"

# T32c: both ends at once - the door line names BOTH sets (ready spawn and review
# release) and the seat math still bounds the pass: one implementation card plus
# the one review seat, never a wider ask.
BOTHSEED="INSERT INTO tasks VALUES('t_recr','review','recipe review','FILES: scripts/journeys/recipes/104.sh',NULL,NULL,8,'2026-11-22T12:00',NULL,NULL);
INSERT INTO tasks VALUES('t_rec','ready','recipe fix','FILES: scripts/journeys/recipes/103.sh',NULL,NULL,9,'2026-11-22T12:01',NULL,NULL);
INSERT INTO tasks VALUES('t_rt','ready','runtime card','FILES: modules/kanban/store.go',NULL,NULL,5,'2026-11-22T12:02',NULL,NULL);"
out=$(SPAWNRUN tip-door-both "$BOTHSEED" --max 2 --dry-run)
doorline=$(grep -F 'fix-forward door OPEN' <<<"$out")
grep -qF 'spawn set under the hold: t_rec' <<<"$doorline" \
	&& ok || bad "T32c: the ready recipe card must be in the spawn set (door line: $doorline)"
grep -qF -- '- review release: t_recr' <<<"$doorline" \
	&& ok || bad "T32c: the door line must name the review set beside the ready set (door line: $doorline)"
grep -qF -- '- held: t_rt' <<<"$doorline" \
	&& ok || bad "T32c: the runtime ready card must still be named held (door line: $doorline)"
out=$(SPAWNRUN tip-door-both-live "$BOTHSEED" --max 2)
grep -qF 'Spawned: 2 (t_rec t_recr)' <<<"$out" \
	&& ok || bad "T32c: the two-ended door must spawn the one ready card and the one review row (out: $out)"
grep -qxF 'kanban dispatch --max 2' "$(splog tip-door-both-live)" \
	&& ok || bad "T32c: the two-ended ask must budget two runs (got: $(tr '\n' ';' <"$(splog tip-door-both-live)"))"

# T32d: the GREEN tip is untouched. No door line, and the review lane still
# spawns its one row exactly as before this change.
GREENREV_SEED="INSERT INTO tasks VALUES('t_revp','review','review handoff','FILES: modules/kanban/store.go',NULL,NULL,5,'2026-11-22T12:00',NULL,NULL);"
GH_STUB_JOBS="$JOB_DONE"; export GH_STUB_JOBS
out=$(SPAWNRUN tip-green-rev "$GREENREV_SEED" --max 2)
grep -qF 'tip CI: green' <<<"$out" \
	&& ok || bad "T32d: the fixture no longer reads a green tip (out: $out)"
grep -qF 'fix-forward' <<<"$out" \
	&& bad "T32d: the door must stay silent on a green tip (out: $out)" || ok
grep -qF 'review lane: live=0 cap=1 - spawn: t_revp' <<<"$out" \
	&& ok || bad "T32d: the green review lane selection changed (out: $out)"
grep -qF 'Spawned: 1 (t_revp)' <<<"$out" \
	&& ok || bad "T32d: the green pass must spawn the review row exactly as before (out: $out)"
GH_STUB_JOBS="$JOB_RED"; export GH_STUB_JOBS

# T32e: the lane cap must not jail the row the door released. A product review
# row ranks first (the lane's own pick) and a recipe-only row ranks second, so
# the lane-cap park covers the recipe row; the door must subtract its own
# release from that park, or it announces and funds a spawn the sentinel lock
# makes unclaimable - door OPEN beside Spawned: 0, the livelock the door exists
# to end. The product row keeps the hold and the released row spawns.
LANESEED="INSERT INTO tasks VALUES('t_revp','review','product fix','FILES: modules/kanban/store.go',NULL,NULL,9,'2026-11-22T12:00',NULL,NULL);
INSERT INTO tasks VALUES('t_recr','review','recipe review','FILES: scripts/journeys/recipes/104.sh',NULL,NULL,8,'2026-11-22T12:01',NULL,NULL);"
out=$(SPAWNRUN tip-door-rev-lane "$LANESEED" --dry-run)
doorline=$(grep -F 'fix-forward door OPEN' <<<"$out")
grep -qF -- '- review release: t_recr' <<<"$doorline" \
	&& ok || bad "T32e: the recipe row behind the lane cap must be the release (door line: $doorline)"
grep -qF -- '- review held: t_revp' <<<"$doorline" \
	&& ok || bad "T32e: the product row must be named held (door line: $doorline)"
out=$(SPAWNRUN tip-door-rev-lane-live "$LANESEED" --max 2)
grep -qF 'Spawned: 1 (t_recr)' <<<"$out" \
	&& ok || bad "T32e: the announced row was claim-locked by the lane-cap park - the door announced a spawn it cannot perform (out: $out)"
[ "$(sql "$(spdb tip-door-rev-lane-live)" "SELECT status FROM tasks WHERE id='t_revp';")" = "review" ] \
	&& ok || bad "T32e: the product review row left the review lane (status: $(sql "$(spdb tip-door-rev-lane-live)" "SELECT status FROM tasks WHERE id='t_revp';"))"

# T33 (card t_9dce506b): a ready card with NO assignee is INELIGIBLE, not
# legal. `hermes kanban dispatch` skips it (`Skipped (unassigned)`) because
# assignment is authoring, and the guard disagreed with it twice in one
# afternoon (2026-11-30 17:45 and 18:14: both cards printed `legal:`, the pair
# verdict counted them, the real pass spawned neither). A guard-legal card the
# spawner never takes also inflates the candidate set the pair verdict and the
# cap math read, which is how a "sanctioned pair" gets a leg that never starts.
#
# The seed DECLARES `assignee` itself, so sqlex leaves its values alone (the
# legacy-seed widening in sqlex is what every other fixture rides). The bare
# card RANKS FIRST (priority 6 over 5) so the case proves the ineligible line
# lands in dispatch order and that the card takes no head slot. Against the old
# guard this reds twice: `legal: t_bare` prints, and the pair verdict names two
# cards.
ELIG_SEED="ALTER TABLE tasks ADD COLUMN assignee TEXT;
INSERT INTO tasks(id,status,title,body,claim_lock,claim_expires,priority,created_at,worker_pid,last_heartbeat_at,assignee)
  VALUES('t_bare','ready','unassigned candidate','FILES: harness/cron/runner.go',NULL,NULL,6,'2026-11-30T18:00',NULL,NULL,NULL);
INSERT INTO tasks(id,status,title,body,claim_lock,claim_expires,priority,created_at,worker_pid,last_heartbeat_at,assignee)
  VALUES('t_assigned','ready','assigned candidate','FILES: scripts/factory-dispatch.sh',NULL,NULL,5,'2026-11-30T18:01',NULL,NULL,'cody');"
GH_STUB_JOBS="$JOB_RED"; export GH_STUB_JOBS
out=$(SPAWNRUN elig-unassigned "$ELIG_SEED" --dry-run)
grep -qF 'candidates: 2 ready, unclaimed' <<<"$out" \
	&& ok || bad "T33a: the queue count must still name both ready cards (out: $out)"
grep -qF 'ineligible: t_bare  no assignee - the spawner skips unassigned (assignment is authoring, not a mechanical repair)' <<<"$out" \
	&& ok || bad "T33a: an unassigned ready card must print the ineligible line (out: $out)"
grep -q "legal: t_bare" <<<"$out" \
	&& bad "T33a: an unassigned ready card was called legal - the spawner skips it (out: $out)" || ok
grep -q "^legal: t_assigned" <<<"$out" \
	&& ok || bad "T33a: the assigned card must stay legal (out: $out)"
grep -qF 'pair: sanctioned (t_assigned, single would-spawn candidate)' <<<"$out" \
	&& ok || bad "T33a: the pair verdict must name the one spawnable card (out: $out)"
[ "$(sql "$(spdb elig-unassigned)" "SELECT count(*) FROM tasks WHERE id='t_bare' AND assignee IS NULL;")" = "1" ] \
	&& ok || bad "T33a: the guard WROTE an assignee - assignment is authoring, not a mechanical repair"

# T33b: the CAP MATH and the spawn agree with the verdict. Two slots asked for
# (--max 2), one eligible card: the pass must budget ONE run, not two, and the
# inner must spawn only the assigned card (its stub mirrors the assignee gate).
GH_STUB_JOBS="$JOB_DONE"; export GH_STUB_JOBS
out=$(SPAWNRUN elig-unassigned-live "$ELIG_SEED" --max 2)
grep -qF 'Spawned: 1 (t_assigned)' <<<"$out" \
	&& ok || bad "T33b: only the assigned card may spawn (out: $out)"
grep -qxF 'kanban dispatch --max 1' "$(splog elig-unassigned-live)" \
	&& ok || bad "T33b: --max 2 over one eligible card must budget one run (got: $(tr '\n' ';' <"$(splog elig-unassigned-live)"))"

# T33c: the fix-forward door is a SPAWN door - an unassigned recipe-only card
# can never spawn, so the red-tip hold must not open for it, and the pass says
# which card it left out rather than reading "no ready card at all".
GH_STUB_JOBS="$JOB_RED"; export GH_STUB_JOBS
RBARE_SEED="ALTER TABLE tasks ADD COLUMN assignee TEXT;
INSERT INTO tasks(id,status,title,body,claim_lock,claim_expires,priority,created_at,worker_pid,last_heartbeat_at,assignee)
  VALUES('t_rbare','ready','recipe fix','FILES: scripts/journeys/recipes/103.sh',NULL,NULL,9,'2026-11-30T18:05',NULL,NULL,NULL);"
out=$(SPAWNRUN tip-door-unassigned "$RBARE_SEED" --dry-run)
grep -qF 'tip CI: HOLD' <<<"$out" \
	&& ok || bad "T33c: the fixture no longer reads a red tip (out: $out)"
grep -q 'fix-forward door OPEN' <<<"$out" \
	&& bad "T33c: the door released an unassigned card the spawner skips (out: $out)" || ok
grep -qF 'unassigned ready card(s) cannot spawn this pass: t_rbare' <<<"$out" \
	&& ok || bad "T33c: the held door must name the unassigned card it left out (out: $out)"

# T36: the door's SECOND opening. The release driver cuts the card that cures a
# red leg with the title prefix `gate red:`; the surface test held that card
# too, so a red leg could deadlock its own fix - nothing spawned until the fix
# landed by hand. The gate-red door reads the TITLE: the admission prints per
# card, the build seat opens ONE cure at a time, and every lock the surface door
# honours still outranks it.
#
# T36a: two gate-red cards on RUNTIME surfaces under a red tip. The higher-
# priority one is admitted on its title alone, the admission line names it with
# its title, the second is named over the one-cure cap, and the live pass
# spawns exactly the admitted card. Against the pre-fix script this reds: no
# admission line, no spawn, both cards held.
GRSEED="INSERT INTO tasks VALUES('t_gr1','ready','gate red: hosted windows-latest leg - the cheap legs die on a path separator','FILES: modules/kanban/store.go',NULL,NULL,9,'2026-12-05T17:05',NULL,NULL);
INSERT INTO tasks VALUES('t_gr2','ready','gate red: the nightly purity rotation','FILES: harness/kanban/rest.go',NULL,NULL,8,'2026-12-05T17:06',NULL,NULL);"
GH_STUB_LIST=12345; GH_STUB_JOBS="$JOB_RED"; GH_STUB_FAIL=""
export GH_STUB_LIST GH_STUB_JOBS GH_STUB_FAIL
out=$(SPAWNRUN tip-door-gate-red "$GRSEED" --dry-run)
grep -qF 'tip CI: HOLD' <<<"$out" \
	&& ok || bad "T36a: the fixture no longer reads a red tip - the leg tests nothing (out: $out)"
grep -qF 'tip CI: red - gate-red card admitted: t_gr1 gate red: hosted windows-latest leg - the cheap legs die on a path separator' <<<"$out" \
	&& ok || bad "T36a: a gate-red card on a runtime surface must be admitted, with its title on the admission line (out: $out)"
[ "$(grep -cF 'gate-red card admitted' <<<"$out")" = "1" ] \
	&& ok || bad "T36a: the build seat opens ONE cure - $(grep -cF 'gate-red card admitted' <<<"$out") admissions printed (out: $out)"
grep -qF 'spawn set under the hold: t_gr1 - over cap: t_gr2' <<<"$out" \
	&& ok || bad "T36a: the second gate-red card must wait for the next pass and be named over the one-cure cap (out: $out)"
out=$(SPAWNRUN tip-door-gate-red-live "$GRSEED" --max 2)
grep -qF 'Spawned: 1 (t_gr1)' <<<"$out" \
	&& ok || bad "T36a: the live pass must spawn exactly the admitted card, not the pair (out: $out)"
grep -qF 'tip CI: fix-forward dispatch - 1 fix-forward card(s)' <<<"$out" \
	&& ok || bad "T36a: the door must report ONE released cure (out: $out)"
[ "$(sql "$(spdb tip-door-gate-red-live)" "SELECT status FROM tasks WHERE id='t_gr2';")" = "ready" ] \
	&& ok || bad "T36a: the over-cap gate-red card did not stay ready (status: $(sql "$(spdb tip-door-gate-red-live)" "SELECT status FROM tasks WHERE id='t_gr2';"))"

# T36b: CONTROL - the title IS the marker. The same runtime surface under an
# ordinary title keeps the hold and prints no admission line: a door that
# widened to "any card naming a runtime file" is the guard's off switch, not a
# door.
PLAINSEED="INSERT INTO tasks VALUES('t_plain','ready','windows leg fix','FILES: modules/kanban/store.go',NULL,NULL,9,'2026-12-05T17:07',NULL,NULL);"
out=$(SPAWNRUN tip-door-no-gate-red "$PLAINSEED" --dry-run)
grep -qF 'fix-forward door CLOSED' <<<"$out" \
	&& ok || bad "T36b: an ordinary card on a runtime surface must keep the hold (out: $out)"
grep -qF 'no eligible ready card declares a fix-forward FILES: surface or carries the gate-red title marker' <<<"$out" \
	&& ok || bad "T36b: the closed door must say both doors were read before it closed (out: $out)"
grep -qF 'gate-red card admitted' <<<"$out" \
	&& bad "T36b: an ordinary title earned the gate-red admission (out: $out)" || ok
out=$(SPAWNRUN tip-door-no-gate-red-live "$PLAINSEED" --max 1)
grep -qF 'Spawned' <<<"$out" \
	&& bad "T36b: the runtime card spawned on a red tip without the marker (out: $out)" || ok
grep -qF 'no dispatch (tip CI red' <<<"$out" \
	&& ok || bad "T36b: the closed door must read as the plain hold (out: $out)"

# T36c: the LOCK outranks the door. A gate-red card carrying a foreign claim
# lock (a design hold) is not a candidate at all - the dispatcher's claim
# filter never sees it - so it earns no admission while a free gate-red card
# beside it still does. Against the pre-fix script this reds on the free card's
# missing admission line, and it pins that the fix cannot open a locked card.
GRLOCKSEED="INSERT INTO tasks VALUES('t_grlock','ready','gate red: the locked cure','FILES: modules/kanban/store.go','pibtw:design-hold',NULL,9,'2026-12-05T17:08',NULL,NULL);
INSERT INTO tasks VALUES('t_grfree','ready','gate red: the free cure','FILES: modules/kanban/store.go',NULL,NULL,5,'2026-12-05T17:09',NULL,NULL);"
out=$(SPAWNRUN tip-door-gate-red-locked "$GRLOCKSEED" --dry-run)
grep -qF 'tip CI: red - gate-red card admitted: t_grfree gate red: the free cure' <<<"$out" \
	&& ok || bad "T36c: the free gate-red card must still be admitted (out: $out)"
grep -qF 'gate-red card admitted: t_grlock' <<<"$out" \
	&& bad "T36c: a claim-locked gate-red card was admitted - the lock guard lost to the door (out: $out)" || ok
grep -qE 'spawn set under the hold: t_grfree([[:space:]]|$)' <<<"$out" \
	&& ok || bad "T36c: the spawn set must name the free card alone (out: $out)"
out=$(SPAWNRUN tip-door-gate-red-locked-live "$GRLOCKSEED" --max 2)
grep -qF 'Spawned: 1 (t_grfree)' <<<"$out" \
	&& ok || bad "T36c: only the unlocked gate-red card may spawn (out: $out)"
[ "$(sql "$(spdb tip-door-gate-red-locked-live)" "SELECT claim_lock FROM tasks WHERE id='t_grlock';")" = "pibtw:design-hold" ] \
	&& ok || bad "T36c: the pass moved a foreign claim lock (lock: $(sql "$(spdb tip-door-gate-red-locked-live)" "SELECT claim_lock FROM tasks WHERE id='t_grlock';"))"
[ "$(sql "$(spdb tip-door-gate-red-locked-live)" "SELECT status FROM tasks WHERE id='t_grlock';")" != "running" ] \
	&& ok || bad "T36c: the locked gate-red card went running (status: $(sql "$(spdb tip-door-gate-red-locked-live)" "SELECT status FROM tasks WHERE id='t_grlock';"))"

# T37: the door's REVIEW end reads the SAME title exemption the spawn end reads.
# The release driver cuts a gate-red cure that may touch runtime bytes (the
# narrow-width cure named webui/app/composables/narrow.ts), and the review end
# used to admit only the recipe/test surface - so the cure could not be
# reviewed while the tip it cured was red, and the tip could not go green while
# the cure sat unreviewed. The title now opens both ends. Every other bound of
# the review release is untouched: ONE row per pass, no live review run, a free
# seat in BUDGET, and the REV read order.
#
# T37a: a gate-red review row on a RUNTIME surface under a red tip. The door
# opens on the review row, announces its own header, prints the admission with
# the card's title, and the plain review row beside it keeps the hold.
GRREV_SEED="INSERT INTO tasks VALUES('t_grrev','review','gate red: useNarrow returns the measured width','FILES: webui/app/composables/narrow.ts',NULL,NULL,9,'2026-12-08T20:35',NULL,NULL);
INSERT INTO tasks VALUES('t_revplain','review','plain handoff','FILES: modules/kanban/store.go',NULL,NULL,5,'2026-12-08T20:36',NULL,NULL);"
GH_STUB_LIST=12345; GH_STUB_JOBS="$JOB_RED"; GH_STUB_FAIL=""
export GH_STUB_LIST GH_STUB_JOBS GH_STUB_FAIL
out=$(SPAWNRUN tip-door-gate-red-rev "$GRREV_SEED" --dry-run)
grep -qF 'tip CI: HOLD' <<<"$out" \
	&& ok || bad "T37a: the fixture no longer reads a red tip - the leg tests nothing (out: $out)"
grep -qF 'tip CI: gate-red door OPEN (review row) - spawn set under the hold: none' <<<"$out" \
	&& ok || bad "T37a: a gate-red review row on a runtime surface must open the door on the review end (out: $out)"
grep -qF -- '- review release: t_grrev' <<<"$out" \
	&& ok || bad "T37a: the door line must name the gate-red review row as the release (out: $out)"
grep -qF -- '- review held: t_revplain' <<<"$out" \
	&& ok || bad "T37a: the plain review row must still be named held (out: $out)"
grep -qF 'tip CI: red - gate-red review admitted: t_grrev gate red: useNarrow returns the measured width' <<<"$out" \
	&& ok || bad "T37a: the review admission must print with the card's title (out: $out)"
[ "$(grep -cF 'gate-red review admitted' <<<"$out")" = "1" ] \
	&& ok || bad "T37a: the lane cap is ONE - $(grep -cF 'gate-red review admitted' <<<"$out") review admissions printed (out: $out)"
grep -qF 'gate-red review admitted: t_revplain' <<<"$out" \
	&& bad "T37a: a plain review row earned the gate-red review admission (out: $out)" || ok
out=$(SPAWNRUN tip-door-gate-red-rev-live "$GRREV_SEED" --max 2)
grep -qF 'Spawned: 1 (t_grrev)' <<<"$out" \
	&& ok || bad "T37a: a held pass must spawn exactly the gate-red review row (out: $out)"
grep -qxF 'kanban dispatch --max 1' "$(splog tip-door-gate-red-rev-live)" \
	&& ok || bad "T37a: the review door must budget one run (got: $(tr '\n' ';' <"$(splog tip-door-gate-red-rev-live)"))"
[ "$(sql "$(spdb tip-door-gate-red-rev-live)" "SELECT status FROM tasks WHERE id='t_grrev';")" = "running" ] \
	&& ok || bad "T37a: the gate-red review row did not spawn (status: $(sql "$(spdb tip-door-gate-red-rev-live)" "SELECT status FROM tasks WHERE id='t_grrev';"))"
[ "$(sql "$(spdb tip-door-gate-red-rev-live)" "SELECT status FROM tasks WHERE id='t_revplain';")" = "review" ] \
	&& ok || bad "T37a: the plain review row left the review lane (status: $(sql "$(spdb tip-door-gate-red-rev-live)" "SELECT status FROM tasks WHERE id='t_revplain';"))"

# T37b: the GREEN tip is untouched - the title marker buys the tip hold and
# nothing else, so the same row spawns by the review lane exactly as before and
# no door line prints.
GH_STUB_JOBS="$JOB_DONE"; export GH_STUB_JOBS
out=$(SPAWNRUN tip-green-gate-red-rev "$GRREV_SEED" --max 2)
grep -qF 'tip CI: green' <<<"$out" \
	&& ok || bad "T37b: the fixture no longer reads a green tip (out: $out)"
grep -qF 'fix-forward' <<<"$out" \
	&& bad "T37b: the door must stay silent on a green tip (out: $out)" || ok
grep -qF 'gate-red review admitted' <<<"$out" \
	&& bad "T37b: the gate-red admission printed on a green tip (out: $out)" || ok
grep -qF 'review lane: live=0 cap=1 - spawn: t_grrev' <<<"$out" \
	&& ok || bad "T37b: the green review lane selection changed (out: $out)"
grep -qF 'Spawned: 1 (t_grrev)' <<<"$out" \
	&& ok || bad "T37b: the green pass must spawn the gate-red review row exactly as before (out: $out)"
[ "$(sql "$(spdb tip-green-gate-red-rev)" "SELECT status FROM tasks WHERE id='t_revplain';")" = "review" ] \
	&& ok || bad "T37b: the lane cap must still hold the second review row (status: $(sql "$(spdb tip-green-gate-red-rev)" "SELECT status FROM tasks WHERE id='t_revplain';"))"

# T37c: NEGATIVE CONTROL - the case that must not move. The same runtime surface
# under an ordinary title keeps the hold on both ends, and the CLOSED line names
# the row it holds.
GH_STUB_JOBS="$JOB_RED"; export GH_STUB_JOBS
PLAINREV_SEED="INSERT INTO tasks VALUES('t_revplain','review','plain handoff','FILES: modules/kanban/store.go',NULL,NULL,9,'2026-12-08T20:36',NULL,NULL);"
out=$(SPAWNRUN tip-door-plain-rev "$PLAINREV_SEED" --dry-run)
grep -qF 'tip CI: HOLD' <<<"$out" \
	&& ok || bad "T37c: the fixture no longer reads a red tip (out: $out)"
grep -q 'fix-forward door OPEN' <<<"$out" \
	&& bad "T37c: a plain review row opened the door (out: $out)" || ok
grep -qF 'fix-forward door CLOSED' <<<"$out" \
	&& ok || bad "T37c: a plain runtime review row must keep the door CLOSED (out: $out)"
grep -qF -- '- review row(s) held: t_revplain' <<<"$out" \
	&& ok || bad "T37c: the CLOSED line must name the held review row (out: $out)"
grep -qF 'gate-red review admitted' <<<"$out" \
	&& bad "T37c: a plain review row earned the gate-red review admission (out: $out)" || ok
out=$(SPAWNRUN tip-door-plain-rev-live "$PLAINREV_SEED" --max 2)
grep -qF 'no dispatch (tip CI red' <<<"$out" \
	&& ok || bad "T37c: the closed door must read as the plain hold (out: $out)"
grep -qF 'Spawned' <<<"$out" \
	&& bad "T37c: the plain review row spawned under the hold (out: $out)" || ok
[ "$(sql "$(spdb tip-door-plain-rev-live)" "SELECT status FROM tasks WHERE id='t_revplain';")" = "review" ] \
	&& ok || bad "T37c: the plain review row left the review lane (status: $(sql "$(spdb tip-door-plain-rev-live)" "SELECT status FROM tasks WHERE id='t_revplain';"))"

# T37d: the review lane's own bounds outrank the title. A live review run holds
# the lane, and no free seat in BUDGET holds it too - the row is named held in
# both cases and no admission prints.
out=$(REVRUN tip-door-gate-red-rev-live-run "INSERT INTO tasks(id,status,title,body,claim_lock,claim_expires,priority,created_at,worker_pid,last_heartbeat_at,current_run_id)
VALUES('t_grrev','review','gate red: the narrow cure','FILES: webui/app/composables/narrow.ts',NULL,NULL,9,'2026-12-08T20:35',NULL,NULL,NULL);
$REV_LIVE" "" --dry-run)
grep -qF 'review lane: live=1 (t_rvr) cap=1' <<<"$out" \
	&& ok || bad "T37d: the fixture no longer reads a live review run (out: $out)"
grep -qF 'fix-forward door CLOSED' <<<"$out" \
	&& ok || bad "T37d: a live review run must keep the door CLOSED for the gate-red row (out: $out)"
grep -qF -- '- review row(s) held: t_grrev' <<<"$out" \
	&& ok || bad "T37d: the live review run must name the gate-red row held (out: $out)"
grep -qF 'gate-red review admitted' <<<"$out" \
	&& bad "T37d: the door announced a review a live run makes unclaimable (out: $out)" || ok
grep -qF 'gate-red door OPEN' <<<"$out" \
	&& bad "T37d: the door opened beside a live review run (out: $out)" || ok
out=$(REVRUN tip-door-gate-red-rev-budget "INSERT INTO tasks(id,status,title,body,claim_lock,claim_expires,priority,created_at,worker_pid,last_heartbeat_at,current_run_id)
VALUES('t_impl','running','an implementation','FILES: modules/kanban/store.go','pibtw:9',NULL,5,'2026-12-08T20:00',1,NULL,NULL);
INSERT INTO tasks(id,status,title,body,claim_lock,claim_expires,priority,created_at,worker_pid,last_heartbeat_at,current_run_id)
VALUES('t_grrev','review','gate red: the narrow cure','FILES: webui/app/composables/narrow.ts',NULL,NULL,9,'2026-12-08T20:35',NULL,NULL,NULL);" \
	"" --max 1 --dry-run)
grep -qF 'fix-forward door CLOSED' <<<"$out" \
	&& ok || bad "T37d: BUDGET 0 must keep the door CLOSED for the gate-red row (out: $out)"
grep -qF -- '- review row(s) held: t_grrev' <<<"$out" \
	&& ok || bad "T37d: BUDGET 0 must name the gate-red row held (out: $out)"
grep -qF 'gate-red review admitted' <<<"$out" \
	&& bad "T37d: the door announced a review with no seat to run it (out: $out)" || ok

# T38: the 30-MINUTE STALL ALARM. A review row nobody claimed
# and a done card whose branch never reached dev are both visible in the board
# every pass and neither used to produce a line: a review row can sit an hour on
# a red tip while every pass reports "no action", and a done card can sit
# unmerged for hours behind a ghost worktree. The alarm is a REPORT (it prints
# on a dry-run too and moves nothing) and a live pass posts ONE comment per card
# per episode, throttled inside the threshold so a long stall does not spam.
#
# The cases run against the TIP staged root: that repo is where the guard cds,
# so origin/dev and the branches below are the ancestry evidence. The stub
# `hermes` never moves a card (which is also the proof the scan writes nothing)
# and records `kanban comment` calls IN the board, so the guard's own
# idempotency read sees what a previous pass posted.
STALLBASE=$(mktemp -d)
STALL_G="$GUARD"
STALL_STAMP=$(git -C "$TIPROOT_N" rev-parse dev)
git -C "$TIPROOT_N" update-ref refs/remotes/origin/dev "$STALL_STAMP"
git -C "$TIPROOT_N" branch -f wt/t_stall_merged "$STALL_STAMP"
git -C "$TIPROOT_N" branch -f wt/t_stall_unmerged "$STALL_STAMP"
git -C "$TIPROOT_N" checkout -q wt/t_stall_unmerged
git -C "$TIPROOT_N" commit -q --allow-empty -m stall-unmerged
git -C "$TIPROOT_N" checkout -q dev
stall_db() { mixpath "$STALLBASE/$1/kanban/boards/project-omega/kanban.db"; }
stall_board() {  # tag, seed -> board with the full tasks shape + a recording stub
  local tag="$1" seed="$2" home db
  home="$STALLBASE/$tag"
  rm -rf "$home"; mkdir -p "$home/kanban/boards/project-omega" "$home/bin"
  printf 'project-omega\n' >"$home/kanban/current"
  db="$(mixpath "$home")/kanban/boards/project-omega/kanban.db"
  sqlex "$db" "CREATE TABLE tasks(id TEXT, status TEXT, title TEXT DEFAULT '', body TEXT DEFAULT '',
  claim_lock TEXT, claim_expires INTEGER, priority INTEGER DEFAULT 0, created_at TEXT,
  worker_pid INTEGER, last_heartbeat_at INTEGER, completed_at INTEGER, branch_name TEXT, current_run_id INTEGER);
CREATE TABLE task_comments(id INTEGER PRIMARY KEY AUTOINCREMENT, task_id TEXT NOT NULL,
  author TEXT NOT NULL, body TEXT NOT NULL, created_at INTEGER NOT NULL);
$seed"
  cat >"$home/bin/hermes" <<'STUB_EOF'
#!/usr/bin/env bash
if [ "${1:-} ${2:-}" = "kanban comment" ]; then
  py=$(command -v python3 || command -v python)
  exec "$py" - "$HERMES_STUB_DB" "${3:-}" "${4:-}" <<'PYEOF'
import sqlite3, sys, time
con = sqlite3.connect(sys.argv[1], timeout=10)
con.execute("INSERT INTO task_comments(task_id,author,body,created_at) VALUES(?,?,?,?)",
            (sys.argv[2], "guard", sys.argv[3], int(time.time())))
con.commit()
print("commented")
PYEOF
fi
echo "Spawned: 0"
STUB_EOF
  chmod +x "$home/bin/hermes"
}
stall_pass() {  # tag, rest = guard args
  local tag="$1"; shift
  local home="$STALLBASE/$tag"
  HOME="$home" HERMES_HOME= HERMES_KANBAN_HOME="$(mixpath "$home")" HERMES_KANBAN_DB= HERMES_KANBAN_BOARD= \
    PATH="$(posixpath "$home/bin"):$PATH" HERMES_STUB_DB="$(stall_db "$tag")" \
    bash "$STALL_G" "$@" 2>&1
}
stall_run() {  # tag, seed, rest = guard args
  local tag="$1" seed="$2"; shift 2
  stall_board "$tag" "$seed"
  stall_pass "$tag" "$@"
}
stall_escalations() { sql "$(stall_db "$1")" "SELECT count(*) FROM task_comments WHERE body LIKE 'ESCALATION STALL:%';"; }
STALL_COLS="id,status,title,body,claim_lock,claim_expires,priority,created_at,worker_pid,last_heartbeat_at,completed_at,branch_name,current_run_id"
STALL_REVIEW="INSERT INTO tasks($STALL_COLS)
VALUES('t_stallrev','review','a stalled review','the handoff nobody claimed',NULL,NULL,5,'2026-12-09T20:00',NULL,CAST(strftime('%s','now') AS INTEGER)-2700,NULL,NULL,NULL);"
STALL_FRESH="INSERT INTO tasks($STALL_COLS)
VALUES('t_freshrev','review','a fresh review','claimed two minutes ago',NULL,NULL,5,'2026-12-09T20:00',NULL,CAST(strftime('%s','now') AS INTEGER)-120,NULL,NULL,NULL);"
STALL_DONE="INSERT INTO tasks($STALL_COLS)
VALUES('t_stalldone','done','unlanded','the branch never reached dev',NULL,NULL,5,'2026-12-09T18:00',NULL,CAST(strftime('%s','now') AS INTEGER)-600,CAST(strftime('%s','now') AS INTEGER)-2700,'wt/t_stall_unmerged',NULL);
INSERT INTO tasks($STALL_COLS)
VALUES('t_stallmerged','done','landed','the branch is in origin/dev',NULL,NULL,5,'2026-12-09T18:01',NULL,CAST(strftime('%s','now') AS INTEGER)-600,CAST(strftime('%s','now') AS INTEGER)-2700,'wt/t_stall_merged',NULL);
INSERT INTO tasks($STALL_COLS)
VALUES('t_stallghost','done','ghost','the branch ref is gone',NULL,NULL,5,'2026-12-09T18:02',NULL,CAST(strftime('%s','now') AS INTEGER)-600,CAST(strftime('%s','now') AS INTEGER)-2700,'wt/t_stall_gone',NULL);"

# T38a: red tip + a review row whose heartbeat is 45 minutes old. The line
# names the id, the age and the red tip, the live pass posts exactly one
# comment naming the route, and the row is not moved (the alarm is a report).
GH_STUB_LIST=12345; GH_STUB_JOBS="$JOB_RED"; export GH_STUB_LIST GH_STUB_JOBS
out=$(stall_run stall-review-red "$STALL_REVIEW")
grep -qF 'tip CI: red' <<<"$out" \
	&& ok || bad "T38a: the fixture no longer reads a red tip - the leg tests nothing (out: $out)"
grep -qF 'ESCALATION STALL: t_stallrev unclaimed 45m on a red tip' <<<"$out" \
	&& ok || bad "T38a: a 45m-old review row on a red tip must be escalated, naming the id, 45m and the red tip (out: $out)"
[ "$(stall_escalations stall-review-red)" = "1" ] \
	&& ok || bad "T38a: expected 1 escalation comment, got $(stall_escalations stall-review-red)"
body=$(sql "$(stall_db stall-review-red)" "SELECT body FROM task_comments WHERE body LIKE 'ESCALATION STALL:%';")
case "$body" in
"ESCALATION STALL: t_stallrev unclaimed 45m on a red tip - main: "*) ok ;;
*) bad "T38a: the comment must name the card, the reason and the route (got: $body)" ;;
esac
[ "$(sql "$(stall_db stall-review-red)" "SELECT status||'|'||coalesce(claim_lock,'NULL') FROM tasks WHERE id='t_stallrev';")" = "review|NULL" ] \
	&& ok || bad "T38a: the alarm moved the review row - a report never writes a status or a claim"

# T38b: CONTROL - a review row two minutes old is the lane working, not a stall.
GH_STUB_JOBS="$JOB_DONE"; export GH_STUB_JOBS
out=$(stall_run stall-review-fresh "$STALL_FRESH")
grep -q 'ESCALATION STALL' <<<"$out" \
	&& bad "T38b: a 2-minute-old review row was escalated (out: $out)" || ok
[ "$(stall_escalations stall-review-fresh)" = "0" ] \
	&& ok || bad "T38b: a fresh review row took an escalation comment"

# T38c: done-unmerged. The branch not in origin/dev is escalated; the branch
# that IS an ancestor is silent; a branch ref that no longer resolves is silent
# too (positive evidence only - a ref deleted after a normal merge looks like a
# ghost, so it earns no line).
out=$(stall_run stall-done "$STALL_DONE")
grep -qF 'ESCALATION STALL: t_stalldone done-unmerged 45m' <<<"$out" \
	&& ok || bad "T38c: a done card whose branch is not in origin/dev must be escalated (out: $out)"
grep -q 'ESCALATION STALL: t_stallmerged' <<<"$out" \
	&& bad "T38c: a done card whose branch IS an ancestor of origin/dev was escalated (out: $out)" || ok
grep -q 'ESCALATION STALL: t_stallghost' <<<"$out" \
	&& bad "T38c: a done card whose branch ref is gone was escalated on a guess (out: $out)" || ok
[ "$(stall_escalations stall-done)" = "1" ] \
	&& ok || bad "T38c: expected 1 escalation comment, got $(stall_escalations stall-done)"
[ "$(sql "$(stall_db stall-done)" "SELECT count(*) FROM tasks WHERE status='done';")" = "3" ] \
	&& ok || bad "T38c: the alarm changed a card status - a report never writes one"

# T38d: --dry-run prints the line (the non-red wording here) and writes no
# comment.
out=$(stall_run stall-review-dry "$STALL_REVIEW" --dry-run)
grep -qF 'ESCALATION STALL: t_stallrev unclaimed 45m in review' <<<"$out" \
	&& ok || bad "T38d: a dry-run must print the stall line, with the non-red wording (out: $out)"
[ "$(stall_escalations stall-review-dry)" = "0" ] \
	&& ok || bad "T38d: a dry-run wrote an escalation comment"

# T38e: idempotence - a second pass one minute later re-reports the line but
# does not double the comment.
stall_board stall-review-idem "$STALL_REVIEW"
out=$(stall_pass stall-review-idem)
out2=$(stall_pass stall-review-idem)
grep -qF 'ESCALATION STALL: t_stallrev unclaimed 45m in review' <<<"$out2" \
	&& ok || bad "T38e: a still-stalled row must be re-reported every pass (out: $out2)"
[ "$(stall_escalations stall-review-idem)" = "1" ] \
	&& ok || bad "T38e: the second pass doubled the comment ($(stall_escalations stall-review-idem) rows)"
rm -rf "$STALLBASE"

GUARD="$GUARD_SAVED"
export FD_GH="$FD_GH_PIN"
unset GH_STUB_LIST GH_STUB_JOBS GH_STUB_LOG GH_STUB_FAIL
# T34 (local + CI): the bare "moves" keyword arms only its OWN clause. Before
# this fix the keyword armed a LINE-WIDE scan, so a prose sentence containing
# the word donated every path on the line, including paths that were neither a
# move source nor a target - and paths outside the rooted prefix list, which
# no other leg of tokens_of can see. An arrow or "dissolves into" still names
# its sides anywhere in its clause; a clause ends at ";", " - " or ". ".
#
# T34a: the harm shape - two sentences, one keyword, one unrelated path. The
# keyword clause names no path, so the move scan must emit nothing, and the
# neighbouring engine/ path (unwatched by the rooted scan) must not reach the
# card surface through tokens_of.
tok=$(GUARD="$GUARD" bash -c '
source <(sed -n "/^move_paths()/,/^}/p" "$GUARD")
printf "%s\n" "this card moves the chip; the status bar rides webui/app/app.vue" | move_paths
' 2>/dev/null)
grep -q "webui" <<<"$tok" \
	&& bad "T34a: a prose clause containing 'moves' donated the neighbouring webui path (got: $tok)" || ok
surf=$(GUARD="$GUARD" bash -c '
source <(sed -n "/^move_paths()/,/^}/p; /^tokens_of()/,/^}/p" "$GUARD")
printf "%s\n" "this card moves the chip; the status bar rides engine/dock/x.ts" | tokens_of
' 2>/dev/null)
grep -qx "engine/dock/x.ts" <<<"$surf" \
	&& bad "T34a: the neighbouring prose path joined the card surface through tokens_of (got: $surf)" || ok

# T34b: the regression guard - a TRUE move line still names both sides.
tok=$(GUARD="$GUARD" bash -c '
source <(sed -n "/^move_paths()/,/^}/p" "$GUARD")
printf "%s\n" "webui/ -> engine/webui/" | move_paths
' 2>/dev/null)
for want in "webui/" "engine/webui/"; do
	grep -qx "$want" <<<"$tok" && ok || bad "T34b: move side '$want' missing (got: $tok)"
done

# T34c: a bare source list after the keyword IS the clause - every member holds.
tok=$(GUARD="$GUARD" bash -c '
source <(sed -n "/^move_paths()/,/^}/p" "$GUARD")
printf "%s\n" "moves agent/ ai/ webui/" | move_paths
' 2>/dev/null)
for want in "agent/" "ai/" "webui/"; do
	grep -qx "$want" <<<"$tok" && ok || bad "T34c: keyword-list token '$want' missing (got: $tok)"
done

# T34d: an arrow clause followed by a prose sentence keeps its declared sides
# only - the trailing clause names no move, so its path is not a surface token.
tok=$(GUARD="$GUARD" bash -c '
source <(sed -n "/^move_paths()/,/^}/p" "$GUARD")
printf "%s\n" "webui/ -> engine/webui/ - the status bar rides tui/dock/x.ts" | move_paths
' 2>/dev/null)
for want in "webui/" "engine/webui/"; do
	grep -qx "$want" <<<"$tok" && ok || bad "T34d: arrow side '$want' missing (got: $tok)"
done
grep -q "tui/" <<<"$tok" \
	&& bad "T34d: the trailing prose clause donated its path (got: $tok)" || ok

# T34e: ambiguity still inflates - an arrow with an UNSEPARATED trailing path
# sits in the arrow's own clause, so the whole clause keeps holding its paths.
tok=$(GUARD="$GUARD" bash -c '
source <(sed -n "/^move_paths()/,/^}/p" "$GUARD")
printf "%s\n" "webui/ -> engine/webui/ the dock rides tui/dock/x.ts" | move_paths
' 2>/dev/null)
grep -qx "tui/dock/x.ts" <<<"$tok" \
	&& ok || bad "T34e: an unseparated ambiguous arrow clause must keep holding its paths (got: $tok)"

# T35 (local + CI): the one-way door - the review stage's class axis. The class
# is mechanical (the declared FILES: surface against scripts/oneway-paths.txt):
# the `door:` line names the class, the matched path and the receipts owed, a
# one-way card's `legal:` line carries them, and a live pass stamps the class on
# the card as a comment (idempotently). Boundary rules pinned here: a `_test.go`
# token never escalates, `scripts/*_test.sh` does, harness/store/index.go is
# two-way, no bare `api/` entry exists, and table order (not token order) decides
# the class when a surface hits two. A FILES-less card is unprovable unless it
# declares the ruled desk line; a declared class the surface contradicts is
# named, never silently obeyed.
DOORRUN() {  # $1 = seed SQL, rest = extra guard args; prints the dry-run
  local seed="$1" home db out
  shift
  home=$(mktemp -d)
  mkdir -p "$home/kanban/boards/project-omega"
  printf 'project-omega\n' >"$home/kanban/current"
  db="$(mixpath "$home")/kanban/boards/project-omega/kanban.db"
  sqlex "$db" "CREATE TABLE tasks(id TEXT, status TEXT, title TEXT DEFAULT '', body TEXT DEFAULT '',
  claim_lock TEXT, claim_expires INTEGER, priority INTEGER DEFAULT 0, created_at TEXT,
  worker_pid INTEGER, last_heartbeat_at INTEGER, assignee TEXT);
CREATE TABLE task_comments(id INTEGER PRIMARY KEY AUTOINCREMENT, task_id TEXT NOT NULL,
  author TEXT NOT NULL, body TEXT NOT NULL, created_at INTEGER NOT NULL);
$seed"
  out=$(HOME="$home" HERMES_HOME= HERMES_KANBAN_HOME="$(mixpath "$home")" HERMES_KANBAN_DB= HERMES_KANBAN_BOARD= \
    bash "$GUARD" --dry-run "$@" 2>&1)
  rm -rf "$home"
  printf '%s' "$out"
}
doorcard() {  # id title body created_at -> one ready/assigned seed row
  printf "INSERT INTO tasks VALUES('%s','ready','%s','%s',NULL,NULL,5,'%s',NULL,NULL,'fixture-worker');" \
    "$1" "$2" "$3" "$4"
}

# T35a: the pair the merge comment quotes - one escalated card, one clean card.
out=$(DOORRUN "$(doorcard t_dsf 'store touch' 'FILES: harness/store/jsonl.go' '2026-12-04T01:00')
$(doorcard t_ddocs 'docs touch' 'FILES: docs/cli.md' '2026-12-04T01:01')")
grep -qF 'door: t_dsf  one-way: store-format (harness/store/jsonl.go) - receipts-owed: fixture-boot-merge' <<<"$out" \
	&& ok || bad "T35a: store-format card not escalated (out: $out)"
grep -qF 'legal: t_dsf  (one-way: store-format; receipts-owed: fixture-boot-merge)' <<<"$out" \
	&& ok || bad "T35a: the legal line does not carry the class and receipts (out: $out)"
grep -qx 'legal: t_ddocs' <<<"$out" \
	&& ok || bad "T35a: a two-way card must keep the plain legal line (out: $out)"
grep -q 'door: t_ddocs' <<<"$out" \
	&& bad "T35a: a clean card took a door line (out: $out)" || ok

# T35b: the persisted row's shape lives in core/ - Ruling 2's function entries.
out=$(DOORRUN "$(doorcard t_dcore 'core vocab' 'FILES: core/messages.go' '2026-12-04T01:02')")
grep -qF 'door: t_dcore  one-way: store-format (core/messages.go)' <<<"$out" \
	&& ok || bad "T35b: core/messages.go did not escalate as store-format (out: $out)"

# T35c: a Go test token never escalates - a test cannot change what ships.
out=$(DOORRUN "$(doorcard t_dtest 'store test' 'FILES: harness/store/jsonl_test.go' '2026-12-04T01:03')")
grep -q 'door: t_dtest' <<<"$out" \
	&& bad "T35c: a _test.go surface took a door line (out: $out)" || ok
grep -qx 'legal: t_dtest' <<<"$out" && ok || bad "T35c: the test-only card is not a plain legal card (out: $out)"

# T35d: a changed spine TEST is a changed proof - scripts/*_test.sh escalates.
out=$(DOORRUN "$(doorcard t_dshtest 'spine test' 'FILES: scripts/oneway-paths_test.sh' '2026-12-04T01:04')")
grep -qF 'door: t_dshtest  one-way: funnel-spine (scripts/oneway-paths_test.sh)' <<<"$out" \
	&& ok || bad "T35d: scripts/*_test.sh did not escalate as funnel-spine (out: $out)"

# T35e: the derived index is two-way - the class must not swallow the package.
out=$(DOORRUN "$(doorcard t_didx 'store index' 'FILES: harness/store/index.go' '2026-12-04T01:05')")
grep -q 'door: t_didx' <<<"$out" \
	&& bad "T35e: harness/store/index.go escalated - the store class swallowed the package (out: $out)" || ok

# T35f: go.mod is the dependency floor, and table order (not token order) picks
# the class when a surface hits two: go.mod + a store file is store-format.
out=$(DOORRUN "$(doorcard t_ddep 'dep bump' 'FILES: go.mod' '2026-12-04T01:06')")
grep -qF 'door: t_ddep  one-way: dependency (go.mod) - receipts-owed: gomod-diff matrix' <<<"$out" \
	&& ok || bad "T35f: go.mod did not escalate as dependency (out: $out)"
out=$(DOORRUN "$(doorcard t_dprec 'both surfaces' 'FILES: go.mod harness/store/jsonl.go' '2026-12-04T01:07')")
grep -qF 'door: t_dprec  one-way: store-format' <<<"$out" \
	&& ok || bad "T35f: token order beat table order (out: $out)"

# T35g: api-shape names exact route files; there is no bare `api/` entry, so an
# unlisted api/ file is two-way.
out=$(DOORRUN "$(doorcard t_dapi 'route touch' 'FILES: agent/api/server.go' '2026-12-04T01:08')")
grep -qF 'door: t_dapi  one-way: api-shape (agent/api/server.go) - receipts-owed: route-diff compat-read' <<<"$out" \
	&& ok || bad "T35g: agent/api/server.go did not escalate as api-shape (out: $out)"
out=$(DOORRUN "$(doorcard t_dmid 'api helper' 'FILES: api/middleware.go' '2026-12-04T01:09')")
grep -q 'door: t_dmid' <<<"$out" \
	&& bad "T35g: an unlisted api/ file escalated - a bare api/ entry is back (out: $out)" || ok

# T35h: no FILES line = unprovable surface = one-way, receipts-owed a surface.
out=$(DOORRUN "$(doorcard t_dnof 'no surface' 'prose only, no declared surface' '2026-12-04T01:10')")
grep -qF 'door: t_dnof  one-way: unprovable (no FILES: line - the write surface is unprovable) - receipts-owed: files-surface' <<<"$out" \
	&& ok || bad "T35h: a FILES-less card was not escalated as unprovable (out: $out)"

# T35i: the ruled desk line - the one shape where an absent surface is a claim.
out=$(DOORRUN "$(doorcard t_ddesk 'desk card' 'DOOR: two-way - no repo code' '2026-12-04T01:11')")
grep -q 'door: t_ddesk' <<<"$out" \
	&& bad "T35i: the desk line did not resolve the absent surface (out: $out)" || ok

# T35j: an explicit two-way claim on a one-way surface is named, never obeyed.
out=$(DOORRUN "$(doorcard t_dclaim 'spine claim' 'FILES: scripts/train-pass.sh
DOOR: two-way' '2026-12-04T01:12')")
grep -qF 'door: t_dclaim  one-way: funnel-spine (scripts/train-pass.sh)' <<<"$out" \
	&& ok || bad "T35j: a declared two-way suppressed the surface class (out: $out)"
grep -qF '[declared two-way; the write surface decides]' <<<"$out" \
	&& ok || bad "T35j: the disagreement was not named (out: $out)"

# T35k: a declared one-way class on a clean surface still escalates (the safe
# direction), and the receipt list belongs to the declared class.
out=$(DOORRUN "$(doorcard t_ddecl 'declared door' 'FILES: docs/cli.md
DOOR: one-way security - the doc describes the auth flow' '2026-12-04T01:13')")
grep -qF 'door: t_ddecl  one-way: security (declared, and no security path on the declared surface) - receipts-owed: security-read' <<<"$out" \
	&& ok || bad "T35k: a declared one-way class on a clean surface was dropped (out: $out)"

# T35l: funnel-spine over .github/workflows/ owes the workflow run too.
out=$(DOORRUN "$(doorcard t_dwf 'workflow touch' 'FILES: .github/workflows/ci.yml' '2026-12-04T01:14')")
grep -qF 'door: t_dwf  one-way: funnel-spine (.github/workflows/ci.yml) - receipts-owed: dispatch-suite verdict-delta workflow-run' <<<"$out" \
	&& ok || bad "T35l: a workflows landing did not owe workflow-run (out: $out)"

# T35m: the live stamp - a one-way ready card carries its class as a comment,
# and a second pass does not double it.
FDHOME=$(mktemp -d); FDHOME_N=$(mixpath "$FDHOME")
mkdir -p "$FDHOME/kanban/boards/project-omega" "$FDHOME/bin"
printf 'project-omega\n' >"$FDHOME/kanban/current"
FDB_N="$FDHOME_N/kanban/boards/project-omega/kanban.db"
sqlex "$FDB_N" "CREATE TABLE tasks(id TEXT, status TEXT, title TEXT DEFAULT '', body TEXT DEFAULT '',
  claim_lock TEXT, claim_expires INTEGER, priority INTEGER DEFAULT 0, created_at TEXT,
  worker_pid INTEGER, last_heartbeat_at INTEGER, assignee TEXT);
CREATE TABLE task_comments(id INTEGER PRIMARY KEY AUTOINCREMENT, task_id TEXT NOT NULL,
  author TEXT NOT NULL, body TEXT NOT NULL, created_at INTEGER NOT NULL);
INSERT INTO tasks VALUES('t_dstamp','ready','store stamp','FILES: harness/store/blocks.go',NULL,NULL,5,'2026-12-04T02:00',NULL,NULL,'fixture-worker');"
cat >"$FDHOME/bin/hermes" <<'EOF'
#!/usr/bin/env bash
# `kanban comment` lands in the fixture's own comment table (the real CLI does
# too): the guard's idempotency read must see what the previous pass posted.
if [ "${1:-} ${2:-}" = "kanban comment" ]; then
  py=$(command -v python3 || command -v python)
  exec "$py" - "$HERMES_STUB_DB" "${3:-}" "${4:-}" <<'PYEOF'
import sqlite3, sys, time
con = sqlite3.connect(sys.argv[1], timeout=10)
con.execute("INSERT INTO task_comments(task_id,author,body,created_at) VALUES(?,?,?,?)",
            (sys.argv[2], "guard", sys.argv[3], int(time.time())))
con.commit()
print("commented")
PYEOF
fi
echo "Spawned: 0"
EOF
chmod +x "$FDHOME/bin/hermes"
out=$(HOME="$FDHOME" HERMES_HOME= HERMES_KANBAN_HOME="$FDHOME_N" HERMES_KANBAN_DB= PATH="$(posixpath "$FDHOME/bin"):$PATH" HERMES_STUB_DB="$FDB_N" bash "$GUARD" 2>&1)
rc=$?
[ "$rc" -eq 0 ] && ok || bad "T35m: the live pass exited $rc (out: $out)"
grep -qF 'door stamps: 1 one-way card(s) (t_dstamp)' <<<"$out" \
	&& ok || bad "T35m: the live pass did not stamp the one-way card (out: $out)"
n=$(sql "$FDB_N" "SELECT count(*) FROM task_comments WHERE task_id='t_dstamp';")
[ "$n" = "1" ] && ok || bad "T35m: expected 1 door comment, got $n"
body=$(sql "$FDB_N" "SELECT body FROM task_comments WHERE task_id='t_dstamp';")
case "$body" in
"DOOR: one-way store-format - harness/store/blocks.go"*"receipts-owed: fixture-boot-merge"*) ok ;;
*) bad "T35m: the stamp body is wrong (got: $body)" ;;
esac
out=$(HOME="$FDHOME" HERMES_HOME= HERMES_KANBAN_HOME="$FDHOME_N" HERMES_KANBAN_DB= PATH="$(posixpath "$FDHOME/bin"):$PATH" HERMES_STUB_DB="$FDB_N" bash "$GUARD" 2>&1)
grep -qF 'door: t_dstamp skipped - the card already carries the store-format stamp' <<<"$out" \
	&& ok || bad "T35m: the second pass did not skip the duplicate stamp (out: $out)"
n=$(sql "$FDB_N" "SELECT count(*) FROM task_comments WHERE task_id='t_dstamp';")
[ "$n" = "1" ] && ok || bad "T35m: the second pass doubled the door comment ($n)"
rm -rf "$FDHOME"

rm -rf "$TIPBASE" "${TIPROOT}"

echo
echo "factory-dispatch_test: $pass ok, $fail fail"
[ "$fail" -eq 0 ]
