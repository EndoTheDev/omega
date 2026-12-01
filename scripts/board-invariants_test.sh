#!/usr/bin/env bash
set -uo pipefail

# board-invariants_test.sh - fixture proofs for scripts/board-invariants.sh.
# Run: bash scripts/board-invariants_test.sh
#
# Every case builds a synthetic board store in a temp dir and drives the SUT
# with BOARD_DB + BOARD_HOME, so no live board is read and no live row is at
# risk. What is pinned:
#
#   - the receipt contract: one line per rule, always 41, the seed id set,
#     one summary line whose counts add up, exit 0 even when warnings fire;
#   - each rule class in both directions: a fixture that MUST WARN and one
#     that MUST stay OK (a check that cannot fire is not a check);
#   - the degradation law: an absent store, a locked store, and a store
#     missing a table or an optional column read SKIP, never a false OK;
#   - read-only: the fixture hash is unchanged by a run, the connection is
#     opened mode=ro, and the script carries no write verb.

SUT="$(cd "$(dirname "$0")" && pwd)/board-invariants.sh"
TMP="$(mktemp -d)"
TMP="$(cd "$TMP" && { pwd -W 2>/dev/null || pwd; })"
trap 'rm -rf "$TMP"' EXIT

BUILD="$TMP/build.py"
pass=0
fail=0
ok() { pass=$((pass + 1)); }
bad() { fail=$((fail + 1)); echo "FAIL: $1"; }

for candidate in python3 python; do
  if command -v "$candidate" >/dev/null 2>&1; then PY=$candidate; break; fi
done
if [ -z "${PY:-}" ]; then
  echo "board-invariants_test: SKIP (no python3/python on PATH)"
  exit 0
fi

cat >"$BUILD" <<'PY'
import os
import sqlite3
import sys
import time

OUT = sys.argv[1]
NOW = int(time.time())

SCHEMA = """
CREATE TABLE tasks (
  id TEXT PRIMARY KEY, title TEXT NOT NULL, body TEXT, assignee TEXT,
  status TEXT NOT NULL, priority INTEGER DEFAULT 0, created_by TEXT,
  created_at INTEGER NOT NULL, started_at INTEGER, completed_at INTEGER,
  workspace_kind TEXT NOT NULL DEFAULT 'scratch', workspace_path TEXT,
  branch_name TEXT, claim_lock TEXT, claim_expires INTEGER,
  result TEXT, idempotency_key TEXT, consecutive_failures INTEGER NOT NULL DEFAULT 0,
  last_heartbeat_at INTEGER);
CREATE TABLE task_runs (
  id INTEGER PRIMARY KEY AUTOINCREMENT, task_id TEXT NOT NULL, profile TEXT,
  status TEXT NOT NULL, claim_lock TEXT, claim_expires INTEGER,
  last_heartbeat_at INTEGER, started_at INTEGER NOT NULL, ended_at INTEGER,
  outcome TEXT, summary TEXT, metadata TEXT, error TEXT);
CREATE TABLE task_comments (
  id INTEGER PRIMARY KEY AUTOINCREMENT, task_id TEXT NOT NULL,
  author TEXT NOT NULL, body TEXT NOT NULL, created_at INTEGER NOT NULL);
CREATE TABLE task_events (
  id INTEGER PRIMARY KEY AUTOINCREMENT, task_id TEXT NOT NULL, run_id INTEGER,
  kind TEXT NOT NULL, payload TEXT, created_at INTEGER NOT NULL);
CREATE TABLE task_links (parent_id TEXT NOT NULL, child_id TEXT NOT NULL,
  PRIMARY KEY (parent_id, child_id));
CREATE TABLE kanban_notify_subs (
  task_id TEXT NOT NULL, platform TEXT NOT NULL, chat_id TEXT NOT NULL,
  thread_id TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL,
  PRIMARY KEY (task_id, platform, chat_id, thread_id));
"""


def db(name, tasks=(), runs=(), comments=(), events=(), subs=()):
    path = os.path.join(OUT, name + ".db")
    if os.path.exists(path):
        os.remove(path)
    con = sqlite3.connect(path)
    con.executescript(SCHEMA)
    for t in tasks:
        cols = dict({
            "id": t["id"], "title": t.get("title", "card " + t["id"]),
            "body": t.get("body", ""), "assignee": "cody",
            "status": t.get("status", "done"), "created_at": NOW - 86400,
            "completed_at": t.get("completed_at", NOW - 3600),
            "workspace_kind": t.get("kind", "scratch"),
            "workspace_path": t.get("path"), "branch_name": t.get("branch"),
            "claim_lock": t.get("claim_lock"),
            "claim_expires": t.get("claim_expires"),
            "idempotency_key": t.get("idem"),
            "last_heartbeat_at": NOW - 60,
        })
        cols.update(t.get("cols", {}))
        names = sorted(cols)
        con.execute("INSERT INTO tasks (%s) VALUES (%s)" % (
            ", ".join(names), ", ".join("?" * len(names))),
            [cols[n] for n in names])
    for r in runs:
        con.execute("INSERT INTO task_runs (task_id, profile, status, started_at,"
                    " ended_at, outcome, summary, last_heartbeat_at)"
                    " VALUES (?,?,?,?,?,?,?,?)",
                    (r["task"], r.get("profile", "cody"), r.get("status", "done"),
                     NOW - 3600, NOW - 3000, r.get("outcome", "completed"),
                     r.get("summary"), NOW - 60))
    for c in comments:
        con.execute("INSERT INTO task_comments (task_id, author, body, created_at)"
                    " VALUES (?,?,?,?)",
                    (c["task"], c.get("author", "bob"), c["body"], c.get("at", NOW - 3600)))
    for e in events:
        con.execute("INSERT INTO task_events (task_id, kind, created_at) VALUES (?,?,?)",
                    (e["task"], e["kind"], e["at"]))
    for s in subs:
        con.execute("INSERT INTO kanban_notify_subs (task_id, platform, chat_id,"
                    " created_at) VALUES (?,?,?,?)", (s, "local", "c1", NOW - 600))
    con.commit()
    con.close()


def home(name, jobs):
    root = os.path.join(OUT, name)
    os.makedirs(os.path.join(root, "cron"), exist_ok=True)
    for profile in ("bob", "cody", "vera"):
        d = os.path.join(root, "profiles", profile)
        os.makedirs(d, exist_ok=True)
        with open(os.path.join(d, "profile.yaml"), "w", encoding="utf-8") as fh:
            fh.write("name: %s\n" % profile)
    if jobs is not None:
        import json
        with open(os.path.join(root, "cron", "jobs.json"), "w", encoding="utf-8") as fh:
            json.dump({"jobs": jobs}, fh)
    return root


def job(name, kind="interval", minutes=15, prompt=None, enabled=True):
    if kind == "cron":
        schedule = {"kind": "cron", "expr": minutes, "display": minutes}
    else:
        schedule = {"kind": "interval", "minutes": minutes,
                    "display": "every %dm" % minutes}
    return {"name": name, "schedule": schedule, "enabled": enabled,
            "prompt": prompt if prompt is not None else
            "Run the omega loop exactly as the factory skill specifies."}


FULL = [job("omega-factory"), job("omega-release-driver", minutes=30),
        job("omega-triage", kind="cron", minutes="0 11 * * *"),
        job("omega-nightly-watchdog", kind="cron", minutes="0 10 * * *")]

home("home_full", FULL)
home("home_none", None)
home("home_partial", [job("omega-factory")])
home("home_lawbad", [job("omega-factory", prompt="x" * 900),
                     job("omega-release-driver"), job("omega-triage", kind="cron",
                                                     minutes="0 11 * * *"),
                     job("omega-nightly-watchdog", kind="cron", minutes="0 10 * * *")])

db("clean")
db("rounds_bad", tasks=[{"id": "t_00000bad"}],
   runs=[{"task": "t_00000bad", "status": "review", "outcome": "review_requested"}] * 4)
db("rounds_ok", tasks=[{"id": "t_00000bad"}],
   runs=[{"task": "t_00000bad", "status": "review", "outcome": "review_requested"}] * 3)
db("tags_bad", tasks=[{"id": "t_00000bad"}],
   comments=[{"task": "t_00000bad", "body": "Critical: the lock leaks on the error path."}])
db("tags_ok", tasks=[{"id": "t_00000bad"}],
   comments=[{"task": "t_00000bad", "body": "Important: the lock leaks.\nNit: name it."},
             {"task": "t_00000bad", "body": "Pre-existing: the retry is unbounded."}])
db("dupfind_bad", tasks=[{"id": "t_00000bad"}],
   comments=[{"task": "t_00000bad",
              "body": "Nit: the lock is never released on the error path."},
             {"task": "t_00000bad",
              "body": "Nit: the lock is never released on the error path."}])
db("dupfind_ok", tasks=[{"id": "t_00000bad"}],
   comments=[{"task": "t_00000bad", "body": "Nit: the lock is never released here."},
             {"task": "t_00000bad", "body": "Nit: the retry budget is unbounded."}])
db("running3", tasks=[{"id": "t_%08d" % n, "status": "running", "kind": "worktree",
                       "path": "D:/Code/omega/.worktrees/t_%08d" % n,
                       "branch": "wt/t_%08d" % n} for n in (1, 2, 3)])
db("running_nofields", tasks=[{"id": "t_00000bad", "status": "running",
                               "kind": "worktree", "path": "D:/Code/omega"}])
db("enum_bad", tasks=[{"id": "t_00000bad", "status": "ready", "kind": "sandbox"}])
db("overlap_bad", tasks=[{"id": "t_00000a1", "status": "ready",
                          "body": "FILES: scripts/a.sh .github/workflows/ci.yml"},
                         {"id": "t_00000a2", "status": "ready",
                          "body": "FILES: scripts/b.sh .github/workflows/ci.yml"}])
db("overlap_ok", tasks=[{"id": "t_00000a1", "status": "ready",
                         "body": "FILES: scripts/a.sh"},
                        {"id": "t_00000a2", "status": "ready",
                         "body": "FILES: scripts/b.sh"}])
db("rb_bad", tasks=[{"id": "t_00000bad", "status": "ready", "kind": "worktree",
                     "title": "review: the gate round"}])
db("rb_ok", tasks=[{"id": "t_00000bad", "status": "ready", "kind": "scratch",
                    "title": "review: the gate round",
                    "body": "Reviews card t_00000abc."}])
db("report_bad", tasks=[{"id": "t_00000bad", "status": "ready", "kind": "worktree",
                         "body": "REPORT-ONLY: no diff expected."}])
db("report_ok", tasks=[{"id": "t_00000bad", "status": "ready", "kind": "scratch",
                        "body": "REPORT-ONLY: no diff expected."}])
db("seat_bad", tasks=[{"id": "t_00000bad", "status": "ready",
                       "body": "VERIFY: alice runs the suite."}])
db("seat_ok", tasks=[{"id": "t_00000bad", "status": "ready",
                      "body": "VERIFY: cody runs the suite."}])
db("repark_bad", tasks=[{"id": "t_00000bad", "status": "done"}],
   comments=[{"task": "t_00000bad", "body": "DESIGN SETTLED: option B.",
              "at": NOW - 4000}],
   events=[{"task": "t_00000bad", "kind": "promoted", "at": NOW - 3000}])
db("repark_ok", tasks=[{"id": "t_00000bad", "status": "done"}],
   comments=[{"task": "t_00000bad", "body": "DESIGN SETTLED: option B.",
              "at": NOW - 4000}],
   events=[{"task": "t_00000bad", "kind": "completed", "at": NOW - 3000}])
db("claim_bad", tasks=[{"id": "t_00000bad", "status": "done",
                        "body": "DESIGN SETTLED: option B.",
                        "claim_lock": "winbtw:1", "claim_expires": NOW + 3600}])
db("claim_ok", tasks=[{"id": "t_00000bad", "status": "done",
                       "body": "DESIGN SETTLED: option B.",
                       "claim_lock": "winbtw:1", "claim_expires": NOW - 3600}])
db("recorded_bad", tasks=[{"id": "t_00000bad", "status": "ready",
                           "body": "DESIGN SETTLED: option B."}])
db("branch_bad", tasks=[{"id": "t_1111cafe"}],
   runs=[{"task": "t_1111cafe",
          "summary": "landed on wt/t_0000beef, own work wt/t_1111cafe"}])
db("branch_ok", tasks=[{"id": "t_1111cafe"}],
   runs=[{"task": "t_1111cafe",
          "summary": "landed on wt/t_1111cafe, provenance wt/t_0000beef"}])
db("imagery_bad", tasks=[{"id": "t_00000bad", "status": "done",
                          "body": "FILES: webui/app/components/ui/Panel.vue",
                          "completed_at": NOW - 3600}])
db("imagery_ok", tasks=[{"id": "t_00000bad", "status": "done",
                         "body": "FILES: webui/app/components/ui/Panel.vue",
                         "completed_at": NOW - 3600}],
   comments=[{"task": "t_00000bad", "body": "screenshot: /tmp/panel.png"}])
db("perf_bad", tasks=[{"id": "t_00000bad", "status": "done",
                       "title": "perf: the list render"}])
db("perf_ok", tasks=[{"id": "t_00000bad", "status": "done",
                      "title": "perf: the list render"}],
   comments=[{"task": "t_00000bad", "body": "budget held: 12ms of 16ms."}])
db("spec_bad", tasks=[{"id": "t_00000bad", "status": "ready",
                       "body": "FILES: webui/app/components/ui/Panel.vue"}])
db("spec_ok", tasks=[{"id": "t_00000bad", "status": "ready",
                      "body": "FILES: webui/app/components/ui/Panel.vue\n"
                              "ACCEPTANCE: the panel closes on escape."}])
db("subs_bad", tasks=[{"id": "t_00000bad"}], subs=["t_00000bad"])
db("dupid_bad", tasks=[{"id": "t_00000a1", "idem": "k1"},
                       {"id": "t_00000a2", "idem": "k1"}])
db("dupid_ok", tasks=[{"id": "t_00000a1", "idem": "k1"},
                      {"id": "t_00000a2", "idem": "k2"}])
db("bench_bad", tasks=[{"id": "t_00000bad", "status": "ready",
                        "title": "bench: linux container smoke"}])
db("bench_ok", tasks=[{"id": "t_00000bad", "status": "done",
                       "title": "bench: linux container smoke"}])
db("badschema")
open(os.path.join(OUT, "empty.db"), "wb").close()

# a store whose task_runs table is gone: the schema rule warns, dependents skip
path = os.path.join(OUT, "notables.db")
con = sqlite3.connect(path)
con.executescript(SCHEMA)
con.execute("DROP TABLE task_runs")
con.commit()
con.close()

# a heartbeat written in milliseconds: not epoch seconds
db("stamp_bad", tasks=[{"id": "t_00000bad", "cols": {"last_heartbeat_at": NOW * 1000}}])

# a store whose tasks table lacks the optional completed_at column: the
# imagery and perf rules cannot tell a recent close from history, so they
# must SKIP rather than skip every done card and call the result OK
SHORT = SCHEMA.replace(
    "created_at INTEGER NOT NULL, started_at INTEGER, completed_at INTEGER,",
    "created_at INTEGER NOT NULL, started_at INTEGER,")
assert SHORT != SCHEMA, "column-short schema did not strip completed_at"
path = os.path.join(OUT, "no_completed.db")
con = sqlite3.connect(path)
con.executescript(SHORT)
con.execute("INSERT INTO tasks (id, title, body, status, workspace_kind,"
            " created_at) VALUES (?,?,?,?,?,?)",
            ("t_00000bad", "perf: the list render",
             "FILES: webui/app/components/ui/Panel.vue", "done", "scratch",
             NOW - 86400))
con.commit()
con.close()
PY

"$PY" "$BUILD" "$TMP" || { echo "FAIL: fixture build"; exit 1; }

HOME_FULL="$TMP/home_full"
RUN=("$SUT")

# run <db> <home> -> stdout in $OUT_TXT
run() {
  local db_path=$1 home_path=$2
  OUT_TXT="$(BOARD_DB="$db_path" BOARD_HOME="$home_path" bash "${RUN[@]}" 2>&1)"
  OUT_RC=$?
}

line_for() { printf '%s\n' "$OUT_TXT" | grep -E "^BOARD (OK|WARNING|SKIP) $1 " || true; }

expect_ok() {
  local label=${3:-$1}
  if line_for "$1" | grep -q '^BOARD OK'; then ok; else
    bad "$label: expected BOARD OK $1, got [$(line_for "$1")]"; fi
}
expect_warn() {
  local label=${3:-$1}
  if line_for "$1" | grep -q '^BOARD WARNING'; then ok; else
    bad "$label: expected BOARD WARNING $1, got [$(line_for "$1")]"; fi
}
expect_skip() {
  local label=${3:-$1}
  if line_for "$1" | grep -q '^BOARD SKIP'; then ok; else
    bad "$label: expected BOARD SKIP $1, got [$(line_for "$1")]"; fi
}
expect_no_warn() {
  if printf '%s\n' "$OUT_TXT" | grep -q '^BOARD WARNING'; then
    bad "$1: unexpected warning [$(printf '%s\n' "$OUT_TXT" | grep '^BOARD WARNING' | head -3)]"
  else ok; fi
}

# T0 - contract: 41 rule lines, the seed ids, one summary, exit 0
run "$TMP/clean.db" "$HOME_FULL"
RULE_LINES=$(printf '%s\n' "$OUT_TXT" | grep -cE '^BOARD (OK|WARNING|SKIP) [0-9]+ ')
[ "$RULE_LINES" = "41" ] && ok || bad "T0 expected 41 rule lines, got $RULE_LINES"
IDS=$(printf '%s\n' "$OUT_TXT" | grep -oE '^BOARD (OK|WARNING|SKIP) [0-9]+' | awk '{print $3}' | tr '\n' ' ')
EXPECT_IDS="142 143 144 173 189 190 191 192 194 206 212 213 215 216 218 223 226 250 251 258 266 272 277 278 279 288 289 290 291 293 298 300 347 388 473 474 475 492 643 852 95 "
[ "$IDS" = "$EXPECT_IDS" ] && ok || bad "T0 seed id set drifted: $IDS"
[ "$(printf '%s\n' "$OUT_TXT" | grep -c '^BOARD SUMMARY')" = "1" ] && ok \
  || bad "T0 expected exactly one summary line"
[ "$OUT_RC" = "0" ] && ok || bad "T0 expected exit 0, got $OUT_RC"
printf '%s\n' "$OUT_TXT" | grep -q '^BOARD SUMMARY 41 rules: 41 ok, 0 warning, 0 skip' && ok \
  || bad "T0 clean board should be 41 ok: [$(printf '%s\n' "$OUT_TXT" | grep SUMMARY)]"
expect_no_warn "T0 clean board"

# T1 - gate round cap
run "$TMP/rounds_bad.db" "$HOME_FULL"
expect_warn 142 "T1 four review rounds"
expect_warn 206 "T1 composite"
run "$TMP/rounds_ok.db" "$HOME_FULL"
expect_ok 142 "T1 three review rounds is the cap"
expect_ok 206 "T1 composite at cap"

# T2 - finding tag vocabulary
run "$TMP/tags_bad.db" "$HOME_FULL"
expect_warn 143 "T2 out-of-enum tag"
expect_warn 206 "T2 composite carries the tag rule"
run "$TMP/tags_ok.db" "$HOME_FULL"
expect_ok 143 "T2 enum tags pass"

# T3 - a finding repeated across comments
run "$TMP/dupfind_bad.db" "$HOME_FULL"
expect_warn 144 "T3 repeated finding text"
run "$TMP/dupfind_ok.db" "$HOME_FULL"
expect_ok 144 "T3 distinct findings pass"

# T4 - running cards per repo, and the running-worktree field pair
run "$TMP/running3.db" "$HOME_FULL"
expect_warn 173 "T4 three running in one repo"
expect_warn 492 "T4 dup row shares the cap"
expect_ok 250 "T4 a running worktree with fields is clean"
run "$TMP/running_nofields.db" "$HOME_FULL"
expect_warn 250 "T4 running worktree without branch/path"
expect_warn 298 "T4 dup row"
run "$TMP/overlap_ok.db" "$HOME_FULL"
expect_ok 173 "T4 two live non-running cards are not a running cap violation"

# T5 - workspace_kind enum
run "$TMP/enum_bad.db" "$HOME_FULL"
expect_warn 223 "T5 off-enum workspace_kind"

# T6 - FILES overlap across live cards
run "$TMP/overlap_bad.db" "$HOME_FULL"
expect_warn 226 "T6 shared FILES token"
expect_warn 300 "T6 dup row"
run "$TMP/overlap_ok.db" "$HOME_FULL"
expect_ok 226 "T6 disjoint FILES"
expect_ok 300 "T6 dup row clean"

# T7 - review-batch arrival shape
run "$TMP/rb_bad.db" "$HOME_FULL"
expect_warn 194 "T7 review card holding a worktree"
expect_warn 251 "T7 dup row"
run "$TMP/rb_ok.db" "$HOME_FULL"
expect_ok 194 "T7 scratch review card naming its target"

# T8 - report-only cards
run "$TMP/report_bad.db" "$HOME_FULL"
expect_warn 258 "T8 report-only card holding a workspace"
run "$TMP/report_ok.db" "$HOME_FULL"
expect_ok 258 "T8 report-only on scratch"

# T9 - VERIFY seat
run "$TMP/seat_bad.db" "$HOME_FULL"
expect_warn 266 "T9 VERIFY names a stranger"
expect_warn 347 "T9 dup row"
run "$TMP/seat_ok.db" "$HOME_FULL"
expect_ok 266 "T9 VERIFY names a real profile"

# T10 - settled cluster
run "$TMP/repark_bad.db" "$HOME_FULL"
expect_warn 218 "T10 settled card re-promoted"
expect_warn 277 "T10 dup row"
expect_warn 293 "T10 dup row"
run "$TMP/repark_ok.db" "$HOME_FULL"
expect_ok 218 "T10 settled card holds"
run "$TMP/claim_bad.db" "$HOME_FULL"
expect_warn 278 "T10 settled card holding a live claim"
run "$TMP/claim_ok.db" "$HOME_FULL"
expect_ok 278 "T10 expired claim is clear"
run "$TMP/recorded_bad.db" "$HOME_FULL"
expect_warn 279 "T10 settled marker on a live card with no ruling comment"
run "$TMP/clean.db" "$HOME_FULL"
expect_ok 279 "T10 no marker, nothing to record"

# T11 - own artifact before provenance
run "$TMP/branch_bad.db" "$HOME_FULL"
expect_warn 215 "T11 handoff leads with another card's branch"
expect_warn 290 "T11 dup row"
run "$TMP/branch_ok.db" "$HOME_FULL"
expect_ok 215 "T11 own branch leads"

# T12 - merge evidence: imagery and numbers
run "$TMP/imagery_bad.db" "$HOME_FULL"
expect_warn 212 "T12 webui card closed with no imagery"
expect_warn 288 "T12 dup row"
expect_warn 473 "T12 dup row"
expect_warn 475 "T12 dup row"
run "$TMP/imagery_ok.db" "$HOME_FULL"
expect_ok 212 "T12 imagery evidence present"
run "$TMP/perf_bad.db" "$HOME_FULL"
expect_warn 213 "T12 perf card with no number"
expect_warn 289 "T12 dup row"
run "$TMP/perf_ok.db" "$HOME_FULL"
expect_ok 213 "T12 perf card with a number"

# T13 - component card spec section
run "$TMP/spec_bad.db" "$HOME_FULL"
expect_warn 474 "T13 component card without an acceptance section"
run "$TMP/spec_ok.db" "$HOME_FULL"
expect_ok 474 "T13 component card with ACCEPTANCE"

# T14 - subscription rows
run "$TMP/subs_bad.db" "$HOME_FULL"
expect_warn 216 "T14 subscription rows present"
expect_warn 272 "T14 dup row"
expect_warn 291 "T14 dup row"

# T15 - cron registry facts
run "$TMP/clean.db" "$TMP/home_none"
expect_skip 189 "T15 no registry skips the tick fact"
expect_skip 192 "T15 no registry skips the watchdog fact"
expect_skip 388 "T15 no registry skips the prompt law"
run "$TMP/clean.db" "$TMP/home_partial"
expect_ok 189 "T15 tick registered"
expect_warn 190 "T15 release driver missing"
expect_warn 191 "T15 triage missing"
expect_warn 192 "T15 watchdog missing"
run "$TMP/clean.db" "$TMP/home_lawbad"
expect_warn 388 "T15 law wall inlined in a cron prompt"

# T16 - duplicated source ids
run "$TMP/dupid_bad.db" "$HOME_FULL"
expect_warn 643 "T16 duplicated idempotency key"
run "$TMP/dupid_ok.db" "$HOME_FULL"
expect_ok 643 "T16 distinct source ids"

# T17 - BENCH retired
run "$TMP/bench_bad.db" "$HOME_FULL"
expect_warn 852 "T17 queued bench card"
run "$TMP/bench_ok.db" "$HOME_FULL"
expect_ok 852 "T17 closed bench card is history"

# T18 - schema and the epoch format
run "$TMP/empty.db" "$HOME_FULL"
expect_warn 95 "T18 empty store fails the schema rule"
expect_skip 142 "T18 missing task_runs skips the round rule"
run "$TMP/notables.db" "$HOME_FULL"
expect_warn 95 "T18 missing task_runs is a schema warning"
expect_skip 142 "T18 missing task_runs skips the round rule"
expect_ok 173 "T18 a rule that needs only tasks still answers"
run "$TMP/stamp_bad.db" "$HOME_FULL"
expect_warn 95 "T18 millisecond heartbeat is not epoch seconds"

# T19 - an absent store reads SKIP on every row, never OK
run "$TMP/does-not-exist.db" "$HOME_FULL"
[ "$(printf '%s\n' "$OUT_TXT" | grep -c '^BOARD SKIP')" = "36" ] && ok \
  || bad "T19 absent store: expected 36 skips (the 5 home-only rules still answer)"
printf '%s\n' "$OUT_TXT" | grep -q '^BOARD WARNING' && bad "T19 absent store produced a warning" || ok
[ "$OUT_RC" = "0" ] && ok || bad "T19 absent store must still exit 0"

# T20 - a locked store reads SKIP, never OK
"$PY" - "$TMP/clean.db" <<'PY' &
import sqlite3, sys, time
con = sqlite3.connect(sys.argv[1], isolation_level=None, timeout=5)
con.execute("BEGIN EXCLUSIVE")
# a write is what escalates BEGIN EXCLUSIVE from RESERVED to EXCLUSIVE; without
# it readers still get through and the busy path is never exercised
con.execute("INSERT INTO task_comments (task_id, author, body, created_at)"
            " VALUES ('t_00000lock', 'holder', 'lock probe', 0)")
time.sleep(8)
con.execute("ROLLBACK")
con.close()
PY
HOLDER=$!
sleep 1
run "$TMP/clean.db" "$HOME_FULL"
expect_skip 142 "T20 locked store skips"
expect_skip 95 "T20 locked store skips the schema rule"
[ "$(printf '%s\n' "$OUT_TXT" | grep -c '^BOARD OK')" = "5" ] && ok \
  || bad "T20 locked store: only the 5 home-only rules may answer"
kill "$HOLDER" 2>/dev/null
wait "$HOLDER" 2>/dev/null

# T21 - read-only: the fixture is byte-identical after a run
BEFORE=$(sha256sum "$TMP/imagery_bad.db" | cut -d' ' -f1)
run "$TMP/imagery_bad.db" "$HOME_FULL"
AFTER=$(sha256sum "$TMP/imagery_bad.db" | cut -d' ' -f1)
[ "$BEFORE" = "$AFTER" ] && ok || bad "T21 the battery mutated the board store"
grep -q 'mode=ro' "$SUT" && ok || bad "T21 connection is not opened mode=ro"
grep -q 'PRAGMA query_only' "$SUT" && ok || bad "T21 query_only is not set"
if grep -qE 'mode=rw|mode=rwc|mode=memory' "$SUT"; then
  bad "T21 a writable connection mode appears in the script"
else ok; fi

# T22 - no write verb anywhere in the script
if grep -qEi '\b(insert into|update [a-z_]+ set|delete from|drop table|alter table|create table|vacuum|attach)\b' "$SUT"; then
  bad "T22 the script carries a write verb"
else ok; fi

# T23 - a failing check degrades to SKIP, never to OK
cat >"$TMP/broken.py" <<'PY'
import sqlite3, sys
con = sqlite3.connect(sys.argv[1])
con.execute("CREATE TABLE tasks (id TEXT PRIMARY KEY, title TEXT, status TEXT,"
            " body TEXT, workspace_kind TEXT, workspace_path TEXT, branch_name TEXT)")
con.commit()
con.close()
PY
"$PY" "$TMP/broken.py" "$TMP/thin.db"
run "$TMP/thin.db" "$HOME_FULL"
expect_skip 142 "T23 a store without task_runs cannot answer the round rule"
printf '%s\n' "$OUT_TXT" | grep -q '^BOARD WARNING 142' && bad "T23 skip became a warning" || ok

# T24 - every rule line names its check, so a typo in the table is loud
MISSING=$(printf '%s\n' "$OUT_TXT" | grep -c 'no implementation' || true)
[ "$MISSING" = "0" ] && ok || bad "T24 the rule table names an unimplemented check"

# T25 - no python anywhere: 41 SKIP lines and a summary, still exit 0
BASH_BIN=$(command -v bash)
mkdir -p "$TMP/nobin"
NOPY="$(PATH="$TMP/nobin" "$BASH_BIN" "$SUT" 2>&1)"
[ "$(printf '%s\n' "$NOPY" | grep -c '^BOARD SKIP')" = "41" ] && ok \
  || bad "T25 no-python run: expected 41 skips, got $(printf '%s\n' "$NOPY" | grep -c '^BOARD SKIP')"
printf '%s\n' "$NOPY" | grep -q '^BOARD SUMMARY 41 rules: 0 ok, 0 warning, 41 skip' && ok \
  || bad "T25 no-python summary shape: [$(printf '%s\n' "$NOPY" | grep SUMMARY)]"
printf '%s\n' "$NOPY" | grep -q 'no python3/python on PATH' && ok \
  || bad "T25 no-python reason is not named"

# T26 - a column-short store reads SKIP, never a vacuous OK
run "$TMP/no_completed.db" "$HOME_FULL"
expect_skip 212 "T26 tasks without completed_at skips the imagery rule"
expect_skip 288 "T26 dup row"
expect_skip 473 "T26 dup row"
expect_skip 475 "T26 dup row"
expect_skip 213 "T26 tasks without completed_at skips the perf rule"
expect_skip 289 "T26 dup row"
if printf '%s\n' "$OUT_TXT" | grep -qE '^BOARD (OK|WARNING) (212|213|288|289|473|475) '; then
  bad "T26 a done-card rule answered a store with no completed_at column"
else ok; fi

echo
echo "board-invariants_test: $pass ok, $fail fail"
[ "$fail" = "0" ] || exit 1
exit 0
