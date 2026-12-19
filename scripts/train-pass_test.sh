#!/usr/bin/env bash
set -uo pipefail

# train-pass_test.sh - scratch-repo tests for scripts/train-pass.sh and
# scripts/train-bisect.sh.
# Run: bash scripts/train-pass_test.sh
#
# The hermes CLI is a stub; the board is a fixture sqlite db carrying the
# few tables the train touches (same columns as the live schema). Gates
# are overridden with TRAIN_GATES_CMD - the real gate list is repo-shaped
# (go.mod / webui / journeys presence) and is exercised for real on
# every actual landing run against dev.

TRAIN="$(cd "$(dirname "$0")" && pwd)/train-pass.sh"
TRAIN_LIB="$(cd "$(dirname "$0")" && pwd)/lib-wt.sh"
BISECT="$(cd "$(dirname "$0")" && pwd)/train-bisect.sh"

pass=0
fail=0
ok() { pass=$((pass + 1)); }
badf() {
  fail=$((fail + 1))
  echo "FAIL: $1"
}

# ---- the board reader ---------------------------------------------------
# The sqlite3 CLI is absent on fleet Windows hosts (the same gap
# train-pass.sh and factory-dispatch.sh document for themselves), and this
# suite seeds every fixture board with it - so on such a host the whole
# suite reds "sqlite3: command not found" no matter what the train does.
# Ship the shim the scripts already carry inline: the python sqlite3 module
# behind the CLI's own argument shapes ([-readonly] [-separator S] <arg>...,
# statements also via stdin). The stub hermes below calls it too, so it must
# sit on PATH, not be a shell function.
# A PATH entry must be POSIX under MSYS: a C:/ entry is split at the colon.
# A native python cannot open an MSYS path either (/tmp/...), so the shim
# converts the db spelling once (cygpath -m) when the raw one does not open -
# the suite is honest under both TMPDIR shapes (round-1 review nit 1).
posix_path() {
  if command -v cygpath >/dev/null 2>&1; then cygpath -u "$1"; else printf '%s' "$1"; fi
}
# Fixture roots are consumed by NATIVE tools (git, python), which cannot open
# an MSYS /tmp/... path at all: mktemp under a POSIX TMPDIR made every fixture
# git init and file write fail, reding the whole suite (round-1 review nit 1).
native_mktemp() {
  local d
  d="$(mktemp -d)" || return 1
  if command -v cygpath >/dev/null 2>&1; then cygpath -m "$d"; else printf '%s' "$d"; fi
}
if ! command -v sqlite3 >/dev/null 2>&1; then
  SUITE_PY="$(command -v python || command -v python3 || true)"
  [ -n "$SUITE_PY" ] || {
    echo "train-pass_test: no board reader - neither the sqlite3 CLI nor python is present" >&2
    exit 1
  }
  SHIM_ROOT="$(native_mktemp)"
  SHIM_DIR="$(posix_path "$SHIM_ROOT")/bin"
  mkdir -p "$SHIM_DIR"
  cat >"$SHIM_DIR/sqlite3" <<SHIM
#!/usr/bin/env bash
exec "$SUITE_PY" -c '
import sqlite3, sys
args, sep, readonly = sys.argv[1:], "|", False
while args and args[0].startswith("-"):
    a = args.pop(0)
    if a == "-separator":
        sep = args.pop(0)
    elif a == "-readonly":
        readonly = True
db = args[0]
sql = " ".join(args[1:]) if len(args) > 1 else sys.stdin.read()
stmts, buf = [], ""
for line in sql.splitlines(True):
    buf += line
    if sqlite3.complete_statement(buf):
        stmts.append(buf)
        buf = ""
if buf.strip():
    stmts.append(buf)
try:
    con = sqlite3.connect(db, timeout=30)
except sqlite3.OperationalError:
    # A native python cannot open an MSYS path (/tmp/...): convert once and
    # retry, so the suite is honest under a POSIX TMPDIR too (round-1 nit).
    import subprocess
    fixed = ""
    try:
        conv = subprocess.run(["cygpath", "-m", db], capture_output=True, text=True)
        if conv.returncode == 0:
            fixed = conv.stdout.strip()
    except OSError:
        fixed = ""
    if not fixed:
        raise
    con = sqlite3.connect(fixed, timeout=30)
sys.stdout.reconfigure(newline="\n")
try:
    for stmt in stmts:
        cur = con.execute(stmt)
        if cur.description:
            for row in cur.fetchall():
                print(sep.join("" if v is None else str(v) for v in row))
    if not readonly:
        con.commit()
finally:
    con.close()
' "\$@"
SHIM
  chmod +x "$SHIM_DIR/sqlite3"
  PATH="$SHIM_DIR:$PATH"
  export PATH
fi

# ---- fixture scaffolding ------------------------------------------------

mk_harness() {
  HARNESS="$(native_mktemp)"
  REPO="$HARNESS/repo"
  mkdir -p "$HARNESS/mock" "$HARNESS/board"
  : >"$HARNESS/mock/hermes.log"
  cat >"$HARNESS/mock/hermes" <<'STUB'
#!/usr/bin/env bash
# stub hermes: `kanban comment <id> <body>` inserts verbatim into the
# fixture board (strike counting reads it, exactly like the real CLI's
# comment); `kanban create ...` / `kanban edit ...` log to hermes.log.
log="$(dirname "$0")/hermes.log"
echo "hermes $*" >>"$log"
all=("$@")
n=${#all[@]}
if [ "${all[1]}" = "comment" ] && [ "$n" -ge 4 ]; then
  id="${all[2]}"
  body="${all[$((n-1))]}"
  sqlite3 "$KANBAN_DB" "INSERT INTO task_comments(task_id,author,body,created_at)
    VALUES('$id','train','$(printf '%s' "$body" | sed "s/'/''/g")',123);"
fi
exit 0
STUB
  chmod +x "$HARNESS/mock/hermes"
  HERMES="$HARNESS/mock/hermes"
  export HERMES
  unset TRAIN_GATES_CMD TRAIN_JOURNEYS_CMD TRAIN_NO_PUSH HERMES_KANBAN_BOARD TRAIN_RECONCILER_ASSIGNEE
  unset TRAIN_CGO_PROBE_CMD
  # the env contract under test (card t_7acaa267): every leg states its own
  unset KANBAN_DB HERMES_KANBAN_DB HERMES_KANBAN_HOME HERMES_HOME TRAIN_CARD
  unset OMEGA_HOME OMEGA_BIN JOURNEY_BASE_URL JOURNEY_WITNESS
}

new_board() {  # new_board [<db path>] - default: the harness dir (explicit KANBAN_DB)
  KANBAN_DB="${1:-$HARNESS/board/kanban.db}"
  mkdir -p "$(dirname "$KANBAN_DB")"
  export KANBAN_DB
  sqlite3 "$KANBAN_DB" <<'SQL'
CREATE TABLE tasks (
  id TEXT PRIMARY KEY, title TEXT, body TEXT, assignee TEXT, status TEXT,
  completed_at INTEGER, claim_lock TEXT, claim_expires INTEGER, worker_pid INTEGER,
  current_run_id INTEGER, workspace_kind TEXT, workspace_path TEXT,
  branch_name TEXT, result TEXT);
CREATE TABLE task_links (parent_id TEXT, child_id TEXT);
CREATE TABLE task_comments (
  id INTEGER PRIMARY KEY AUTOINCREMENT, task_id TEXT NOT NULL,
  author TEXT NOT NULL, body TEXT NOT NULL, created_at INTEGER NOT NULL);
CREATE TABLE task_events (
  id INTEGER PRIMARY KEY AUTOINCREMENT, task_id TEXT NOT NULL, run_id INTEGER,
  kind TEXT NOT NULL, payload TEXT, created_at INTEGER NOT NULL);
SQL
}

new_repo() {
  git init -q "$REPO"
  git -C "$REPO" config user.email t@t
  git -C "$REPO" config user.name t
  # The live checkout ignores .worktrees/ (.gitignore:42), and the fixture must
  # too: without it every leg that puts a worktree or a husk at the card's
  # workspace path shows up as an untracked ".worktrees/" and the pass refuses
  # at its CLEAN-TREE precondition - before the free step under test ever runs
  # (S4b was green on that refusal, not on its dirty-worktree guard).
  printf '.worktrees/\n' >"$REPO/.gitignore"
  echo "shared unchanged" >"$REPO/shared.txt"
  echo "base" >"$REPO/base.txt"
  # The row-menu ratchet stub: the battery runs the tree pin before any push,
  # and a fixture carries no menu builders for the real pin to judge. The stub
  # witnesses the call and honours MENU_PIN_RC like the pin's own exit status.
  mkdir -p "$REPO/scripts"
  cat >"$REPO/scripts/menu-pin.sh" <<'MP'
#!/usr/bin/env bash
printf 'menu-pin %s\n' "$*" >>"${MENU_PIN_WITNESS:-/dev/null}"
exit "${MENU_PIN_RC:-0}"
MP
  chmod +x "$REPO/scripts/menu-pin.sh"
  # identity-purity.sh rides the train's identity law leg (b4fb8ce8); the mock
  # tree must stage it or the leg reads 127 and the batch un-lands. The real
  # script has its own suite (identity-purity_test.sh); here it only needs to exist.
  cat >"$REPO/scripts/identity-purity.sh" <<'IP'
#!/usr/bin/env bash
exit 0
IP
  chmod +x "$REPO/scripts/identity-purity.sh"
  # code-health.sh rides the per-merge ratchet leg (the deadcode + gocyclo
  # budgets); same staging rule as above - the real budgets have their own
  # suite.
  cat >"$REPO/scripts/code-health.sh" <<'CH'
#!/usr/bin/env bash
exit 0
CH
  chmod +x "$REPO/scripts/code-health.sh"
  git -C "$REPO" add -A
  git -C "$REPO" commit -qm "base"
  git -C "$REPO" branch -M dev
}

card_row() { # card_row <id> <branch> <completed_at> [<workspace_path>]
  local ws="${4:-}"
  sqlite3 "$KANBAN_DB" "INSERT INTO tasks(id,title,assignee,status,completed_at,branch_name,workspace_kind,workspace_path)
    VALUES('$1','Test card $1','cody','done',$3,'$2','worktree','$ws');"
}

run() {
  rc=0
  ( cd "$REPO" && "$TRAIN" "$@" >"$HARNESS/run.out" 2>&1 ) || rc=$?
}

bisect_run() {
  rc=0
  ( cd "$REPO" && "$BISECT" "$@" >"$HARNESS/run.out" 2>&1 ) || rc=$?
}

# The no-caller-env pass (card t_7acaa267): HOME carries no hermes home, the
# remapped windows live home sits under LOCALAPPDATA - the exact shape that
# used to die `board db not found` exit 2 before the queue.
run_nocaller_env() {
  rc=0
  mkdir -p "$HARNESS/home" "$HARNESS/app"
  ( cd "$REPO" && env -u KANBAN_DB -u HERMES_KANBAN_DB -u HERMES_KANBAN_HOME -u HERMES_HOME \
      -u OMEGA_HOME -u OMEGA_BIN -u JOURNEY_BASE_URL \
      HOME="$HARNESS/home" LOCALAPPDATA="$HARNESS/app" \
      "$TRAIN" "$@" >"$HARNESS/run.out" 2>&1 ) || rc=$?
}

# <ok|dead>: a train run whose lane health answer comes from a curl stub on
# PATH (no server, no port) - the journeys precondition's two branches.
run_with_lane() {
  rc=0
  ( cd "$REPO" && PATH="$STUBBIN:$PATH" STUB_LANE_HEALTH="$1" \
      "$TRAIN" --no-push >"$HARNESS/run.out" 2>&1 ) || rc=$?
}

# a fixture checkout that carries the journeys suite (the gate sees it)
fixture_journeys() {
  mkdir -p "$REPO/scripts/journeys"
  cat >"$REPO/scripts/journeys/run.sh" <<'JR'
#!/usr/bin/env bash
# fixture suite: witness the env + the argument vector the train handed it
if [ -n "${JOURNEY_WITNESS:-}" ]; then
  { printf 'ARGS=%s\n' "$*"
    printf 'OMEGA_HOME=%s\n' "${OMEGA_HOME:-unset}"
    printf 'OMEGA_BIN=%s\n' "${OMEGA_BIN:-unset}"
  } >"$JOURNEY_WITNESS"
fi
exit 0
JR
  chmod +x "$REPO/scripts/journeys/run.sh"
}

# ... plus a serving lane home at <checkout>/bin
fixture_lane_home() {
  mkdir -p "$REPO/bin/config"
  : >"$REPO/bin/config/config.yaml"
  printf '#!/bin/sh\nexit 0\n' >"$REPO/bin/omega"
  chmod +x "$REPO/bin/omega"
}

# a curl stub: `{"ok":true}` for a healthy lane, connection failure for a dead
lane_stub() {
  STUBBIN="$(posix_path "$HARNESS")/stubbin"
  mkdir -p "$STUBBIN"
  cat >"$STUBBIN/curl" <<'CURL'
#!/usr/bin/env bash
case "${STUB_LANE_HEALTH:-}" in
  ok) printf '{"ok":true}\n'; exit 0 ;;
  *) exit 7 ;;
esac
CURL
  chmod +x "$STUBBIN/curl"
}

# a rm stub that refuses the husk the way a HOLDER does (winbtw: "Device or
# resource busy" while a live session has the dir as its cwd). Every other
# call falls through to the real rm, so the landing is untouched.
held_stub() {
  HELDBIN="$(posix_path "$HARNESS")/heldbin"
  mkdir -p "$HELDBIN"
  HELD_REAL_RM="$(command -v rm)"
  cat >"$HELDBIN/rm" <<'RM'
#!/usr/bin/env bash
case "$*" in
  *t_held*) echo "rm: cannot remove 't_held': Device or resource busy" >&2; exit 1 ;;
esac
exec "$HELD_REAL_RM" "$@"
RM
  chmod +x "$HELDBIN/rm"
}

# a committed card branch: card_branch <task_id> <completed_at>
card_branch() {
  git -C "$REPO" checkout -q -b "wt/$1" dev
  echo "$1 work" >"$REPO/$1.txt"
  git -C "$REPO" add -A
  git -C "$REPO" commit -qm "feat(card): $1 work"
  git -C "$REPO" checkout -q dev
  card_row "$1" "wt/$1" "$2"
}

# a fixture repo that reaches the REAL go gate (no TRAIN_GATES_CMD): a
# go.mod, the dep-law stub the gate calls, and a mock `go` on PATH.
fixture_go_module() {
  printf 'module example.com/fixture\n\ngo 1.26\n' >"$REPO/go.mod"
  mkdir -p "$REPO/scripts"
  printf '#!/usr/bin/env bash\nexit 0\n' >"$REPO/scripts/gate-deps.sh"
  chmod +x "$REPO/scripts/gate-deps.sh"
  git -C "$REPO" add -A
  git -C "$REPO" commit -qm "test(fixture): go module + dep-law stub"
}

go_stub() {
  GOBIN_STUB="$(posix_path "$HARNESS")/gobin"
  mkdir -p "$GOBIN_STUB"
  : >"$HARNESS/mock/go.log"
  cat >"$GOBIN_STUB/go" <<'GO'
#!/usr/bin/env bash
# mock go: the only answers the gate's own argument shapes need. `list`
# names the module and one package; `test -race` exits GO_RACE_RC (a real
# race red); everything else is green. Every call is logged verbatim.
printf '%s\n' "$*" >>"$(dirname "$(dirname "$0")")/mock/go.log"
if [ "$1" = "list" ] && [ "$2" = "-m" ]; then
  printf 'example.com/fixture\n'
  exit 0
fi
if [ "$1" = "list" ]; then
  printf 'example.com/fixture\nexample.com/fixture/pkg\n'
  exit 0
fi
if [ "$1" = "test" ]; then
  case " $* " in
    *" -race "*) exit "${GO_RACE_RC:-0}" ;;
  esac
  exit 0
fi
exit 0
GO
  chmod +x "$GOBIN_STUB/go"
}

# a card branch whose landing touches a .go package (the race leg's subject)
go_card() { # go_card <task_id> <completed_at>
  git -C "$REPO" checkout -q -b "wt/$1" dev
  mkdir -p "$REPO/pkg"
  echo "package pkg" >"$REPO/pkg/x.go"
  git -C "$REPO" add -A
  git -C "$REPO" commit -qm "feat(card): $1 pkg work"
  git -C "$REPO" checkout -q dev
  card_row "$1" "wt/$1" "$2"
}

# a real gate run against the mock go: run_go_gate <race_rc>
run_go_gate() {
  rc=0
  ( cd "$REPO" && PATH="$GOBIN_STUB:$PATH" GO_RACE_RC="$1" \
      "$TRAIN" --no-push >"$HARNESS/run.out" 2>&1 ) || rc=$?
}

status_of() { sqlite3 "$KANBAN_DB" "SELECT status FROM tasks WHERE id='$1';"; }

echo "== S1: clean rebase -> land + marker"
ok

mk_harness
new_board
new_repo
git -C "$REPO" checkout -q -b wt/t_cardA
echo "cardA work" >"$REPO/cardA.txt"
git -C "$REPO" add -A
git -C "$REPO" commit -qm "feat(card): cardA work"
git -C "$REPO" checkout -q dev
echo "dev moves" >>"$REPO/shared.txt"
git -C "$REPO" add -A
git -C "$REPO" commit -qm "docs(dev): dev moves on"
card_row t_cardA wt/t_cardA 100
run --no-push
if [ "$rc" != 0 ]; then badf "S1: expected rc 0, got $rc: $(cat "$HARNESS/run.out")"; fi
grep -q "DONE t_cardA" "$HARNESS/run.out" || badf "S1: no DONE line: $(cat "$HARNESS/run.out")"
git -C "$REPO" rev-parse --verify -q refs/train/0001-t_cardA >/dev/null || badf "S1: marker ref missing"
[ "$(git -C "$REPO" rev-parse dev)" = "$(git -C "$REPO" rev-parse refs/train/0001-t_cardA)" ] ||
  badf "S1: marker must point at the landing and dev sits at it after one card"
git -C "$REPO" show-ref --verify --quiet refs/heads/wt/t_cardA && badf "S1: card branch not swept"
st="$(status_of t_cardA)"
[ "$st" = "done" ] || badf "S1: card stays done, got $st"
sqlite3 "$KANBAN_DB" "SELECT count(*) FROM task_comments WHERE task_id='t_cardA' AND author='train' AND body LIKE 'train: landed%';" |
  grep -q '^1$' || badf "S1: landing comment missing"
echo "== S2: conflict -> strike -> demote -> reconciler"
ok

mk_harness
new_board
new_repo
card_row t_conf wt/t_conf 50
git -C "$REPO" checkout -q -b wt/t_conf
echo "card line" >"$REPO/shared.txt"
git -C "$REPO" add -A
git -C "$REPO" commit -qm "feat(card): shared.txt card version"
git -C "$REPO" checkout -q dev
echo "dev line" >"$REPO/shared.txt"
git -C "$REPO" add -A
git -C "$REPO" commit -qm "docs(dev): shared.txt dev version"
run --no-push
if [ "$rc" != 3 ]; then badf "S2a: strike 1 should exit 3, got $rc: $(cat "$HARNESS/run.out")"; fi
[ "$(status_of t_conf)" = "done" ] || badf "S2a: strike 1 must keep the card done"
run --no-push
if [ "$rc" != 4 ]; then badf "S2b: strike 2 should exit 4, got $rc: $(cat "$HARNESS/run.out")"; fi
sqlite3 "$KANBAN_DB" "SELECT status||'|'||IFNULL(completed_at,'') FROM tasks WHERE id='t_conf';" |
  grep -q '^ready|$' || badf "S2b: strike 2 must demote to ready with completed_at cleared"
grep -q "strike 2" "$HARNESS/run.out" || badf "S2b: demote note missing"
git -C "$REPO" show-ref --verify --quiet refs/heads/wt/t_conf || badf "S2b: branch must survive the demote"
# third strike: card back in the queue after (a simulated) rerun + approval
sqlite3 "$KANBAN_DB" "UPDATE tasks SET status='done',completed_at=200 WHERE id='t_conf';"
run --no-push
if [ "$rc" != 5 ]; then badf "S2c: strike 3 should exit 5, got $rc: $(cat "$HARNESS/run.out")"; fi
grep -qE "create --json --assignee default .*reconciler" "$HARNESS/mock/hermes.log" ||
  badf "S2c: reconciler card not created: $(tail -3 "$HARNESS/mock/hermes.log")"
bn="$(sqlite3 "$KANBAN_DB" "SELECT IFNULL(branch_name,'') FROM tasks WHERE id='t_conf';")"
[ -z "$bn" ] || badf "S2c: original card must be queue-excluded (branch_name empty, got $bn)"
echo "== S3: red gate -> un-land + evidence"
ok

mk_harness
new_board
new_repo
card_row t_red wt/t_red 60
git -C "$REPO" checkout -q -b wt/t_red
echo "red work" >"$REPO/red.txt"
git -C "$REPO" add -A
git -C "$REPO" commit -qm "feat(card): red work"
git -C "$REPO" checkout -q dev
pre="$(git -C "$REPO" rev-parse dev)"
export TRAIN_GATES_CMD="echo intentional red; exit 1"
run --no-push
unset TRAIN_GATES_CMD
if [ "$rc" != 6 ]; then badf "S3: red gate should exit 6, got $rc: $(cat "$HARNESS/run.out")"; fi
[ "$(git -C "$REPO" rev-parse dev)" = "$pre" ] || badf "S3: dev must be un-landed"
[ "$(status_of t_red)" = "ready" ] || badf "S3: red gate must send the card to ready, got $(status_of t_red)"
git -C "$REPO" show-ref --verify --quiet refs/heads/wt/t_red || badf "S3: rebased branch must be kept on a red gate"
git -C "$REPO" rev-parse --verify -q refs/train/0001-t_red >/dev/null && badf "S3: no marker on a red landing"
grep -q "red gate" "$HARNESS/run.out" || badf "S3: red evidence missing: $(cat "$HARNESS/run.out")"
echo "== S4: empty queue + dirty card worktree guard"
ok

mk_harness
new_board
new_repo
run --no-push
if [ "$rc" != 0 ]; then badf "S4a: empty queue must exit 0, got $rc: $(cat "$HARNESS/run.out")"; fi
grep -q "queue empty" "$HARNESS/run.out" || badf "S4a: empty queue message missing"

mk_harness
new_board
new_repo
# A REGISTERED worktree on the card's branch with uncommitted work in it: the
# free step must refuse, not delete. (Before the fixture carried .worktrees/ in
# its .gitignore this leg never reached the free step - the untracked dir
# tripped the clean-tree precondition first, so the guard was never exercised.)
card_branch t_dirty 70
git -C "$REPO" worktree add -q "$REPO/.worktrees/t_dirty" wt/t_dirty
echo "uncommitted" >"$REPO/.worktrees/t_dirty/leftover.txt"
sqlite3 "$KANBAN_DB" "UPDATE tasks SET workspace_path='$REPO/.worktrees/t_dirty' WHERE id='t_dirty';"
run --no-push
if [ "$rc" != 2 ]; then badf "S4b: dirty card worktree must abort (rc 2), got $rc: $(cat "$HARNESS/run.out")"; fi
grep -q "uncommitted work in a closed card" "$HARNESS/run.out" ||
  badf "S4b: the refusal must be the DIRTY-WORKTREE guard (rc 2 alone is also the clean-tree precondition): $(cat "$HARNESS/run.out")"
[ -f "$REPO/.worktrees/t_dirty/leftover.txt" ] || badf "S4b: the dirty worktree must survive - a human looks at it"
[ -f "$REPO/.worktrees/t_dirty/.git" ] || badf "S4b: a registered worktree keeps its .git file"

echo "== S4c: a HUSK (empty, unregistered dir at the workspace path) is freed and the card LANDS"
ok

mk_harness
new_board
new_repo
# The husk a held-cwd removal leaves behind: an EMPTY dir at the workspace
# path, no .git file, no .git/worktrees/<id> registration (git deleted the
# contents, the top directory survived the handle). The board carries the
# dispatcher's spelling - winbtw writes backslashes, git prints forward
# slashes - so the fold in the free step is exercised, not bypassed.
husk="$REPO/.worktrees/t_husk"
if command -v cygpath >/dev/null 2>&1; then
  husk_spelling="$(cygpath -w "$husk" 2>/dev/null || printf '%s' "$husk")"
else
  husk_spelling="$REPO/.worktrees//t_husk/"
fi
card_branch t_husk 720
mkdir -p "$husk"
sqlite3 "$KANBAN_DB" "UPDATE tasks SET workspace_path='$husk_spelling' WHERE id='t_husk';"
run --no-push
if [ "$rc" != 0 ]; then badf "S4c: a husk must not wedge the pass (rc 0), got $rc: $(cat "$HARNESS/run.out")"; fi
[ -d "$husk" ] && badf "S4c: the husk must be gone after the pass"
grep -q "removed unregistered leftover dir" "$HARNESS/run.out" ||
  badf "S4c: the free step must name the leftover it removed: $(cat "$HARNESS/run.out")"
grep -q "DONE t_husk" "$HARNESS/run.out" || badf "S4c: no landing: $(cat "$HARNESS/run.out")"
[ -f "$REPO/t_husk.txt" ] || badf "S4c: the card's work must land on dev"
[ "$(status_of t_husk)" = "done" ] || badf "S4c: card stays done"

echo "== S4d: a husk a HOLDER keeps unremovable dies loud naming the path"
ok

mk_harness
new_board
new_repo
card_branch t_held 730
mkdir -p "$REPO/.worktrees/t_held"
sqlite3 "$KANBAN_DB" "UPDATE tasks SET workspace_path='$REPO/.worktrees/t_held' WHERE id='t_held';"
held_stub
pre="$(git -C "$REPO" rev-parse dev)"
rc=0
( cd "$REPO" && PATH="$HELDBIN:$PATH" HELD_REAL_RM="$HELD_REAL_RM" \
    "$TRAIN" --no-push >"$HARNESS/run.out" 2>&1 ) || rc=$?
if [ "$rc" != 2 ]; then badf "S4d: an unremovable husk must refuse (rc 2), got $rc: $(cat "$HARNESS/run.out")"; fi
grep -q "could not remove the leftover directory" "$HARNESS/run.out" ||
  badf "S4d: the die must name the leftover path: $(cat "$HARNESS/run.out")"
grep -q "live process still holds it" "$HARNESS/run.out" ||
  badf "S4d: the die must name the probable holder: $(cat "$HARNESS/run.out")"
[ "$(git -C "$REPO" rev-parse dev)" = "$pre" ] || badf "S4d: nothing may land while the husk is held"
[ "$(status_of t_held)" = "done" ] || badf "S4d: a free-step refusal never demotes the card"
git -C "$REPO" show-ref --verify --quiet refs/heads/wt/t_held || badf "S4d: the card branch must survive"

echo "== S4e: a REGISTERED clean worktree is freed by git, not treated as a leftover"
ok

mk_harness
new_board
new_repo
card_branch t_reg 745
git -C "$REPO" worktree add -q "$REPO/.worktrees/t_reg" wt/t_reg
sqlite3 "$KANBAN_DB" "UPDATE tasks SET workspace_path='$REPO/.worktrees/t_reg' WHERE id='t_reg';"
run --no-push
if [ "$rc" != 0 ]; then badf "S4e: a clean registered worktree must be freed and land (rc 0), got $rc: $(cat "$HARNESS/run.out")"; fi
[ -e "$REPO/.worktrees/t_reg" ] && badf "S4e: the registered worktree must be gone"
grep -q "freed card worktree" "$HARNESS/run.out" ||
  badf "S4e: a registered worktree is freed THROUGH git (wt_registered must not misfile it as a leftover): $(cat "$HARNESS/run.out")"
grep -q "removed unregistered leftover dir" "$HARNESS/run.out" &&
  badf "S4e: a registered worktree must never take the leftover path"
git -C "$REPO" worktree list --porcelain | grep -q "t_reg" && badf "S4e: the registration must be gone too"
grep -q "DONE t_reg" "$HARNESS/run.out" || badf "S4e: no landing: $(cat "$HARNESS/run.out")"

echo "== S4f: a 'dir' workspace is never removed by the free step"
ok

mk_harness
new_board
new_repo
card_branch t_dirkind 740
mkdir -p "$REPO/shared-ws"
echo "shared payload" >"$REPO/shared-ws/keep.txt"
git -C "$REPO" add -A && git -C "$REPO" commit -qm "test(fixture): shared workspace dir"
sqlite3 "$KANBAN_DB" "UPDATE tasks SET workspace_kind='dir', workspace_path='$REPO/shared-ws' WHERE id='t_dirkind';"
run --no-push
if [ "$rc" != 0 ]; then badf "S4f: a dir workspace must not refuse the pass (rc 0), got $rc: $(cat "$HARNESS/run.out")"; fi
[ -f "$REPO/shared-ws/keep.txt" ] || badf "S4f: a shared dir workspace must survive the free step"
grep -q "left untouched" "$HARNESS/run.out" ||
  badf "S4f: the free step must say it left the dir workspace alone: $(cat "$HARNESS/run.out")"
grep -q "DONE t_dirkind" "$HARNESS/run.out" || badf "S4f: no landing: $(cat "$HARNESS/run.out")"
# a git stub that reproduces winbtw's held-cwd removal: `worktree remove -f`
# unlinks every file and drops the registration, then fails on the top
# directory a live process holds as its cwd (rc 255, "Permission denied"). The
# leftover is the EMPTY, unregistered husk; HOLD_LEFTOVER=dirty seeds an entry
# in it, the state that must still refuse. Every other invocation is real git.
hold_git_stub() {
  HOLDBIN="$(posix_path "$HARNESS")/holdbin"
  mkdir -p "$HOLDBIN"
  HOLDBIN_REAL_GIT="$(command -v git)"
  HOLDBIN_REAL_RM="$(command -v rm)"
  cat >"$HOLDBIN/git" <<'GITSTUB'
#!/usr/bin/env bash
if [ "${1:-}" = "worktree" ] && [ "${2:-}" = "remove" ]; then
  ws="${!#}"
  "$HOLD_REAL_RM" -rf "$ws" && mkdir -p "$ws"
  case "${HOLD_LEFTOVER:-}" in
    dirty) echo "held open by a live process" >"$ws/held.txt" ;;
  esac
  "$HOLD_REAL_GIT" worktree prune >/dev/null 2>&1
  echo "error: failed to delete '$ws': Permission denied" >&2
  exit 255
fi
exec "$HOLD_REAL_GIT" "$@"
GITSTUB
  chmod +x "$HOLDBIN/git"
}

# free_card_tree's own verdict, without a pass. The pass-start clean gate
# refuses a dirty checkout BEFORE the free step runs, so that branch cannot be
# reached end-to-end; the function is lifted out of the train's own text (never
# copied - a copy drifts from the code it claims to test), sourced from a temp
# file so its expansions stay lazy, and run against the fixture board with the
# train's own helpers stubbed to the same shapes.
free_step() {  # <task_id> -> free_card_tree's exit status, its notes on stdout
  local f="$HARNESS/free-card-tree.sh"
  sed -n '/^dir_is_empty() {/,/^}$/p;/^free_card_tree() {/,/^}$/p' "$TRAIN" >"$f"
  [ -s "$f" ] || { echo "free_step: could not lift free_card_tree out of $TRAIN" >&2; return 97; }
  (
    cd "$REPO" || exit 98
    . "$TRAIN_LIB"
    die() { echo "FATAL: train-pass: $*" >&2; exit 2; }
    note() { echo "==> train: $*"; }
    task_field() { sqlite3 -readonly "$KANBAN_DB" "SELECT $2 FROM tasks WHERE id='$1';"; }
    . "$f"
    free_card_tree "$1" "wt/$1"
  )
}

echo "== S4g: a REGISTERED worktree held by a live session frees and LANDS (review-seat shape)"
ok

mk_harness
new_board
new_repo
card_branch t_hold 750
git -C "$REPO" worktree add -q "$REPO/.worktrees/t_hold" wt/t_hold
sqlite3 "$KANBAN_DB" "UPDATE tasks SET workspace_path='$REPO/.worktrees/t_hold' WHERE id='t_hold';"
hold_git_stub
rc=0
( cd "$REPO" && PATH="$HOLDBIN:$PATH" HOLD_REAL_GIT="$HOLDBIN_REAL_GIT" \
    HOLD_REAL_RM="$HOLDBIN_REAL_RM" "$TRAIN" --no-push >"$HARNESS/run.out" 2>&1 ) || rc=$?
if [ "$rc" != 0 ]; then
  badf "S4g: a held card worktree must not veto the landing (rc 0), got $rc: $(cat "$HARNESS/run.out")"
fi
grep -q "held by a live session" "$HARNESS/run.out" ||
  badf "S4g: the free step must name the holder instead of dying: $(cat "$HARNESS/run.out")"
grep -q "freed card worktree" "$HARNESS/run.out" &&
  badf "S4g: the pass must not claim it removed a directory it left standing"
grep -q "DONE t_hold" "$HARNESS/run.out" || badf "S4g: no landing: $(cat "$HARNESS/run.out")"
[ -f "$REPO/t_hold.txt" ] || badf "S4g: the card's committed work must land on dev"
[ "$(status_of t_hold)" = "done" ] || badf "S4g: card stays done"
[ -d "$REPO/.worktrees/t_hold" ] || badf "S4g: the empty husk belongs to the pruner sweep, not this pass"
git -C "$REPO" worktree list --porcelain | grep -q t_hold &&
  badf "S4g: the registration must be gone after the free step"
git -C "$REPO" show-ref --verify --quiet refs/heads/wt/t_hold &&
  badf "S4g: the landed branch must be swept"

echo "== S4h: a held worktree whose leftover still carries entries is refused (the guard keeps its teeth)"
ok

mk_harness
new_board
new_repo
card_branch t_holddirty 760
git -C "$REPO" worktree add -q "$REPO/.worktrees/t_holddirty" wt/t_holddirty
sqlite3 "$KANBAN_DB" "UPDATE tasks SET workspace_path='$REPO/.worktrees/t_holddirty' WHERE id='t_holddirty';"
hold_git_stub
pre="$(git -C "$REPO" rev-parse dev)"
rc=0
( cd "$REPO" && PATH="$HOLDBIN:$PATH" HOLD_REAL_GIT="$HOLDBIN_REAL_GIT" \
    HOLD_REAL_RM="$HOLDBIN_REAL_RM" HOLD_LEFTOVER=dirty "$TRAIN" --no-push >"$HARNESS/run.out" 2>&1 ) || rc=$?
if [ "$rc" != 2 ]; then
  badf "S4h: a leftover with entries must refuse (rc 2), got $rc: $(cat "$HARNESS/run.out")"
fi
grep -q "could not free the card worktree" "$HARNESS/run.out" ||
  badf "S4h: the die must be the free-step refusal: $(cat "$HARNESS/run.out")"
[ "$(git -C "$REPO" rev-parse dev)" = "$pre" ] || badf "S4h: nothing may land over an unproven leftover"
[ "$(status_of t_holddirty)" = "done" ] || badf "S4h: a free-step refusal never demotes the card"
git -C "$REPO" show-ref --verify --quiet refs/heads/wt/t_holddirty ||
  badf "S4h: the card branch must survive"

echo "== S4i: a hand-landed card's workspace_path IS the main checkout - it lands with a note, no row-edit"
ok

mk_harness
new_board
new_repo
card_branch t_hand 770
# A hand-landed card is created from the repo root and never spawned, so the
# CLI's cwd default (the main checkout) is what the row carries. The train's
# own checkout is a REGISTERED worktree, so the free step used to read it as
# the card's tree, try a removal git cannot perform, and refuse forever.
# Seeded in the dispatcher's spelling - winbtw backslashes plus a trailing
# separator - so the fold, not a lucky string compare, must recognize it.
if command -v cygpath >/dev/null 2>&1; then
  main_spelling="$(cygpath -w "$REPO" 2>/dev/null || printf '%s' "$REPO")/"
else
  main_spelling="$REPO//"
fi
sqlite3 "$KANBAN_DB" "UPDATE tasks SET workspace_path='$main_spelling' WHERE id='t_hand';"
run --no-push
if [ "$rc" != 0 ]; then badf "S4i: a hand-landed card must land (rc 0), got $rc: $(cat "$HARNESS/run.out")"; fi
grep -q "card t_hand has no card worktree (workspace_path names the main checkout" "$HARNESS/run.out" ||
  badf "S4i: the free step must note the main-checkout workspace: $(cat "$HARNESS/run.out")"
grep -q "could not free the card worktree" "$HARNESS/run.out" &&
  badf "S4i: the main checkout must never be freed or refused"
[ -d "$REPO/.git" ] || badf "S4i: the free step must leave the main checkout alone"
grep -q "DONE t_hand" "$HARNESS/run.out" || badf "S4i: no landing: $(cat "$HARNESS/run.out")"
[ -f "$REPO/t_hand.txt" ] || badf "S4i: the card's work must land on dev"
[ "$(status_of t_hand)" = "done" ] || badf "S4i: card stays done"

echo "== S4j: a DIRTY main checkout stays the pass-start gate's business, never the free step's"
ok

mk_harness
new_board
new_repo
card_branch t_handdirty 775
echo "uncommitted" >>"$REPO/base.txt"
sqlite3 "$KANBAN_DB" "UPDATE tasks SET workspace_path='$REPO' WHERE id='t_handdirty';"
pre="$(git -C "$REPO" rev-parse dev)"
run --no-push
if [ "$rc" != 2 ]; then badf "S4j: the pass-start clean gate must refuse (rc 2), got $rc: $(cat "$HARNESS/run.out")"; fi
grep -q "main checkout is dirty" "$HARNESS/run.out" ||
  badf "S4j: the refusal must be the pass-start clean gate: $(cat "$HARNESS/run.out")"
grep -q "could not free the card worktree" "$HARNESS/run.out" &&
  badf "S4j: the free step must not grow a competing main-tree discipline"
[ "$(git -C "$REPO" rev-parse dev)" = "$pre" ] || badf "S4j: nothing may land over a dirty main checkout"
# The free step's own verdict on that same tree: unreachable end-to-end (the
# gate above runs first), so the function is lifted out of the train's own
# text - never a copy, a copy drifts - and run against the fixture board. The
# free step must land: the dirty-die belongs to real card worktrees only.
rc=0
free_step t_handdirty >"$HARNESS/free.out" 2>&1 || rc=$?
if [ "$rc" != 0 ]; then badf "S4j: free_card_tree must not refuse a dirty main checkout, got $rc: $(cat "$HARNESS/free.out")"; fi
grep -q "card t_handdirty has no card worktree" "$HARNESS/free.out" ||
  badf "S4j: the free step must note the main-checkout workspace: $(cat "$HARNESS/free.out")"
[ -f "$REPO/base.txt" ] || badf "S4j: the dirty file must survive the free step"

echo "== S5: marker walk (train-bisect)"
ok

mk_harness
new_board
new_repo
for i in 1 2 3; do
  git -C "$REPO" checkout -q -b "wt/t_l$i" dev
  echo "from landing $i" >"$REPO/l$i.txt"
  if [ "$i" = 2 ]; then echo "BUG_TOKEN" >"$REPO/bug.txt"; fi
  git -C "$REPO" add -A
  git -C "$REPO" commit -qm "feat(card): landing $i"
  git -C "$REPO" checkout -q dev
  git -C "$REPO" merge --no-ff -q -m "Merge card t_l$i: landing $i" "wt/t_l$i"
  git -C "$REPO" update-ref "refs/train/$(printf '%04d' "$i")-t_l$i" HEAD
done
TIP="$(git -C "$REPO" rev-parse dev)"
bisect_run --list
if [ "$rc" != 0 ]; then badf "S5a: --list rc $rc: $(cat "$HARNESS/run.out")"; fi
seqs="$(grep -oE '^000[0-9]' "$HARNESS/run.out" | tr -d '\n')"
[ "$seqs" = "000100020003" ] || badf "S5a: --list order wrong (got $seqs)"

probe="$HARNESS/mock/probe.sh"
printf '[ ! -f bug.txt ]\n' >"$probe"
chmod +x "$probe"
export TRAIN_BISECT_CMD="bash $probe"
bisect_run "$TIP"
unset TRAIN_BISECT_CMD
[ "$rc" = 0 ] || badf "S5b: bisect rc $rc: $(cat "$HARNESS/run.out")"
grep -q "culprit: landing 0002-t_l2" "$HARNESS/run.out" || badf "S5b: wrong culprit: $(cat "$HARNESS/run.out")"

bisect_run "$TIP"
grep -q "git bisect start" "$HARNESS/run.out" || badf "S5c: manual recipe missing when no cmd given"

echo "== S6: second landing gets seq 0002 (the real 1st-to-2nd-landing regression)"
ok

mk_harness
new_board
new_repo
# S1-style landing first (marker 0001), then a second card + landing
git -C "$REPO" checkout -q -b wt/t_cardA
echo "cardA work" >"$REPO/cardA.txt"
git -C "$REPO" add -A && git -C "$REPO" commit -qm "feat(card): cardA work"
git -C "$REPO" checkout -q dev
card_row t_cardA wt/t_cardA 100
run --no-push
git -C "$REPO" rev-parse --verify -q refs/train/0001-t_cardA >/dev/null || badf "S6: first marker missing"
git -C "$REPO" checkout -q -b wt/t_cardB
echo "cardB work" >"$REPO/cardB.txt"
git -C "$REPO" add -A && git -C "$REPO" commit -qm "feat(card): cardB work"
branch_tip="$(git -C "$REPO" rev-parse wt/t_cardB)"
git -C "$REPO" checkout -q dev
card_row t_cardB wt/t_cardB 200
run --no-push
if [ "$rc" != 0 ]; then badf "S6: second landing rc $rc: $(cat "$HARNESS/run.out")"; fi
git -C "$REPO" rev-parse --verify -q refs/train/0002-t_cardB >/dev/null || badf "S6: SEQUENCE BROKEN - second marker must be 0002, not a crashed re-0001"
[ "$(git -C "$REPO" rev-parse dev)" = "$(git -C "$REPO" rev-parse refs/train/0002-t_cardB)" ] ||
  badf "S6: 0002 marker must sit at dev tip"
[ "$(git -C "$REPO" rev-parse dev^2)" = "$branch_tip" ] ||
  badf "S6: the landing must be a real two-parent merge (branch side == replayed tip)"
[ "$(git -C "$REPO" rev-parse dev^1)" = "$(git -C "$REPO" rev-parse refs/train/0001-t_cardA)" ] ||
  badf "S6: the merge's first parent must be the previous dev tip (0001 landing)"
# train-bisect --list must walk both markers in order
bisect_run --list
seqs="$(grep -oE '^000[0-9]' "$HARNESS/run.out" | tr -d '\n')"
[ "$seqs" = "00010002" ] || badf "S6: --list chain wrong (got $seqs)"
# The batch merge subject ends at the title: the builder is not signed into
# the history, and nothing follows the id and the title.
subjects="$(git -C "$REPO" log --merges --format=%s dev)"
grep -qF 'work by' <<<"$subjects" &&
  badf "S6: a merge subject still signs its builder: $subjects"
grep -qxF "Merge card t_cardA: Test card t_cardA" <<<"$subjects" ||
  badf "S6: the batch subject must be the id plus its title: $subjects"
grep -qxF "Merge card t_cardB: Test card t_cardB" <<<"$subjects" ||
  badf "S6: the second batch subject must be the id plus its title: $subjects"

echo "== S6b: zero-replay (patch already on dev) is LOUD, never a silent empty landing"
ok

mk_harness
new_board
new_repo
echo "v0" >"$REPO/x.txt"
git -C "$REPO" add -A && git -C "$REPO" commit -qm "base v0"
# branch: change x.txt to v1
git -C "$REPO" checkout -q -b wt/t_dup
echo "v1" >"$REPO/x.txt"
git -C "$REPO" commit -qam "fix(card): x.txt v1"
# dev: the SAME change lands via dev's own commit first
git -C "$REPO" checkout -q dev
echo "v1" >"$REPO/x.txt"
git -C "$REPO" commit -qam "fix(dev): x.txt v1 (independent)"
card_row t_dup wt/t_dup 300
pre="$(git -C "$REPO" rev-parse dev)"
run --no-push
if [ "$rc" != 4 ]; then badf "S6b: zero-replay must demote (rc 4), got $rc: $(cat "$HARNESS/run.out")"; fi
[ "$(git -C "$REPO" rev-parse dev)" = "$pre" ] || badf "S6b: dev untouched on anomaly"
[ "$(status_of t_dup)" = "ready" ] || badf "S6b: card demoted to ready, got $(status_of t_dup)"
git -C "$REPO" rev-parse --verify -q refs/train/0001-t_dup >/dev/null && badf "S6b: no marker on an aborted landing"
git -C "$REPO" show-ref --verify --quiet refs/heads/wt/t_dup || badf "S6b: branch kept on anomaly"
grep -q "replay anomaly" "$HARNESS/run.out" || badf "S6b: anomaly evidence missing"

echo "== S6c: an initially-empty commit branch still lands a REAL two-parent merge"
ok

mk_harness
new_board
new_repo
card_row t_emp wt/t_emp 400
git -C "$REPO" checkout -q -b wt/t_emp
git -C "$REPO" commit -q --allow-empty -m "empty commit on card branch"
git -C "$REPO" checkout -q dev
pre="$(git -C "$REPO" rev-parse dev)"
run --no-push
# git keeps initially-empty commits during replay, so the landing is a
# genuine two-parent merge with no content drift - never "already up to
# date": the train's no-op-merge guard keeps that path impossible.
if [ "$rc" != 0 ]; then badf "S6c: expected rc 0, got $rc: $(cat "$HARNESS/run.out")"; fi
[ "$(git -C "$REPO" rev-parse dev^2)" != "" ] || badf "S6c: landing has no branch-side parent"
[ "$(git -C "$REPO" rev-parse dev)" = "$(git -C "$REPO" rev-parse refs/train/0001-t_emp)" ] ||
  badf "S6c: marker at dev tip"
[ "$(status_of t_emp)" = "done" ] || badf "S6c: card stays done, got $(status_of t_emp)"
git -C "$REPO" diff-tree -r "$pre" HEAD | grep . && badf "S6c: no content drift from an empty-branch landing"

echo "== S6d: patch dev applied+reverted earlier gets REAPPLIED (cherry-pick suppression)"
ok

mk_harness
new_board
new_repo
echo "keep" >"$REPO/keep.txt"
git -C "$REPO" add -A && git -C "$REPO" commit -qm "base A (smoke proof present)"
git -C "$REPO" tag baseA
# dev: remove the proof (the same patch the branch will carry), then a fixture commit re-adds it
git -C "$REPO" rm -q keep.txt
git -C "$REPO" commit -qm "docs(dev): dev removes the proof"
echo "keep" >"$REPO/keep.txt"
git -C "$REPO" add -A && git -C "$REPO" commit -qm "fix(dev): fixture re-adds the proof"
# branch from baseA: the removal (patch-id identical to dev's earlier removal)
git -C "$REPO" checkout -q -b wt/t_skip baseA
git -C "$REPO" rm -q keep.txt
git -C "$REPO" commit -qm "fix(card): remove the proof (same patch)"
git -C "$REPO" checkout -q dev
card_row t_skip wt/t_skip 500
run --no-push
if [ "$rc" != 0 ]; then badf "S6d: reapply must land (rc 0), got $rc: $(cat "$HARNESS/run.out")"; fi
[ -f "$REPO/keep.txt" ] && badf "S6d: the landing must re-remove the proof from dev"
[ "$(git -C "$REPO" rev-parse dev)" = "$(git -C "$REPO" rev-parse refs/train/0001-t_skip)" ] ||
  badf "S6d: marker at dev tip"
[ "$(status_of t_skip)" = "done" ] || badf "S6d: card stays done, got $(status_of t_skip)"

echo ""
echo "== S7: NO caller env - the board db resolves from the live home (host-remap)"
ok

mk_harness
new_repo
new_board "$HARNESS/app/hermes/kanban/boards/project-omega/kanban.db"
card_branch t_live 600
run_nocaller_env --no-push
if [ "$rc" != 0 ]; then badf "S7: expected rc 0 with no caller env, got $rc: $(cat "$HARNESS/run.out")"; fi
grep -q "board db: .*app/hermes/kanban/boards/project-omega/kanban.db" "$HARNESS/run.out" ||
  badf "S7: the pass must name the live-home db it resolved: $(cat "$HARNESS/run.out")"
grep -q "DONE t_live" "$HARNESS/run.out" || badf "S7: no landing: $(cat "$HARNESS/run.out")"
[ "$(git -C "$REPO" rev-parse dev)" = "$(git -C "$REPO" rev-parse refs/train/0001-t_live)" ] ||
  badf "S7: marker must sit at dev tip"

echo "== S8: no candidate anywhere -> refuse exit 2 naming every probed path"
ok

mk_harness
new_repo
new_board "$HARNESS/elsewhere/kanban.db"
card_branch t_nowhere 610
pre="$(git -C "$REPO" rev-parse dev)"
run_nocaller_env --no-push
if [ "$rc" != 2 ]; then badf "S8: a pass with no board db must refuse exit 2, got $rc: $(cat "$HARNESS/run.out")"; fi
grep -q "no board db for board 'project-omega'" "$HARNESS/run.out" || badf "S8: refusal must name the board: $(cat "$HARNESS/run.out")"
grep -q "Probed, in order" "$HARNESS/run.out" || badf "S8: refusal must name the probes: $(cat "$HARNESS/run.out")"
grep -q "app/hermes/kanban/boards/project-omega/kanban.db" "$HARNESS/run.out" || badf "S8: windows live home not probed"
grep -q "\.hermes/kanban/boards/project-omega/kanban.db" "$HARNESS/run.out" || badf "S8: POSIX live home not probed"
grep -q "DONE t_nowhere" "$HARNESS/run.out" && badf "S8: nothing may land without a board"
[ "$(git -C "$REPO" rev-parse dev)" = "$pre" ] || badf "S8: dev must be untouched"
git -C "$REPO" show-ref --verify --quiet refs/heads/wt/t_nowhere || badf "S8: the card branch must survive a precondition refusal"

echo "== S9: an explicit KANBAN_DB that names no file refuses, never falls back"
ok

mk_harness
new_repo
# the live-home candidate EXISTS - the explicit dead path must still refuse
new_board "$HARNESS/app/hermes/kanban/boards/project-omega/kanban.db"
card_branch t_pin 620
pre="$(git -C "$REPO" rev-parse dev)"
rc=0
( cd "$REPO" && KANBAN_DB="$HARNESS/dead/kanban.db" "$TRAIN" --no-push >"$HARNESS/run.out" 2>&1 ) || rc=$?
if [ "$rc" != 2 ]; then badf "S9: a dead explicit KANBAN_DB must refuse exit 2, got $rc: $(cat "$HARNESS/run.out")"; fi
grep -q "KANBAN_DB is set but there is no board db at .*dead/kanban.db" "$HARNESS/run.out" ||
  badf "S9: refusal must name the dead override: $(cat "$HARNESS/run.out")"
grep -q "DONE t_pin" "$HARNESS/run.out" && badf "S9: an explicit dead override must never land a neighbour board"
[ "$(git -C "$REPO" rev-parse dev)" = "$pre" ] || badf "S9: dev must be untouched"

echo "== S10a: a TRAIN_JOURNEYS_CMD with no derivable lane home refuses BEFORE the merge"
ok

mk_harness
new_repo
new_board
fixture_journeys
git -C "$REPO" add -A
git -C "$REPO" commit -qm "test(fixture): journeys suite"
card_branch t_nolane 630
export TRAIN_JOURNEYS_CMD="scripts/journeys/run.sh"
pre="$(git -C "$REPO" rev-parse dev)"
run --no-push
unset TRAIN_JOURNEYS_CMD
if [ "$rc" != 2 ]; then badf "S10a: no lane home must refuse exit 2, got $rc: $(cat "$HARNESS/run.out")"; fi
grep -q "cannot run green without a lane home" "$HARNESS/run.out" || badf "S10a: refusal must name the lane-home gap: $(cat "$HARNESS/run.out")"
grep -q "TRAIN_JOURNEYS_CMD is set" "$HARNESS/run.out" || badf "S10a: the refusal must name the override that armed it: $(cat "$HARNESS/run.out")"
[ "$(git -C "$REPO" rev-parse dev)" = "$pre" ] || badf "S10a: the refusal must come BEFORE the merge (dev moved)"
[ "$(status_of t_nolane)" = "done" ] || badf "S10a: a precondition refusal never demotes, got $(status_of t_nolane)"
git -C "$REPO" show-ref --verify --quiet refs/heads/wt/t_nolane || badf "S10a: branch must survive"
sqlite3 "$KANBAN_DB" "SELECT count(*) FROM task_comments WHERE task_id='t_nolane';" | grep -q '^0$' ||
  badf "S10a: a precondition refusal posts nothing (no strike, no red-gate evidence)"

echo "== S10b: <checkout>/bin is derived for the debugging unit and the gate inherits OMEGA_HOME/OMEGA_BIN"
ok

mk_harness
new_repo
new_board
fixture_journeys
fixture_lane_home
git -C "$REPO" add -A
git -C "$REPO" commit -qm "test(fixture): journeys suite + lane home"
card_branch t_lane 640
lane_stub
export JOURNEY_WITNESS="$HARNESS/journey.env"
export TRAIN_JOURNEYS_CMD="scripts/journeys/run.sh"
run_with_lane ok
unset JOURNEY_WITNESS TRAIN_JOURNEYS_CMD
if [ "$rc" != 0 ]; then badf "S10b: expected rc 0 with a derived lane home, got $rc: $(cat "$HARNESS/run.out")"; fi
grep -q "journeys lane home (derived): .*bin" "$HARNESS/run.out" || badf "S10b: derivation line missing: $(cat "$HARNESS/run.out")"
[ -f "$HARNESS/journey.env" ] || badf "S10b: the journeys command never ran"
grep -q "^ARGS=$" "$HARNESS/journey.env" ||
  badf "S10b: the debugging unit must receive no injected flag, got: $(cat "$HARNESS/journey.env")"
grep -q "OMEGA_HOME=.*/repo/bin" "$HARNESS/journey.env" || badf "S10b: OMEGA_HOME must reach the gate: $(cat "$HARNESS/journey.env")"
grep -q "OMEGA_BIN=.*/repo/bin/omega" "$HARNESS/journey.env" || badf "S10b: OMEGA_BIN must reach the gate: $(cat "$HARNESS/journey.env")"
grep -q "DONE t_lane" "$HARNESS/run.out" || badf "S10b: no landing: $(cat "$HARNESS/run.out")"

echo "== S10c: a dead lane refuses BEFORE the merge (never a post-merge demote)"
ok

mk_harness
new_repo
new_board
fixture_journeys
fixture_lane_home
git -C "$REPO" add -A
git -C "$REPO" commit -qm "test(fixture): journeys suite + lane home"
card_branch t_deadlane 650
lane_stub
pre="$(git -C "$REPO" rev-parse dev)"
export TRAIN_JOURNEYS_CMD="scripts/journeys/run.sh"
run_with_lane dead
unset TRAIN_JOURNEYS_CMD
if [ "$rc" != 2 ]; then badf "S10c: a dead lane must refuse exit 2, got $rc: $(cat "$HARNESS/run.out")"; fi
grep -q "is not healthy" "$HARNESS/run.out" || badf "S10c: refusal must name the lane health: $(cat "$HARNESS/run.out")"
[ "$(git -C "$REPO" rev-parse dev)" = "$pre" ] || badf "S10c: the refusal must come BEFORE the merge (dev moved)"
[ "$(status_of t_deadlane)" = "done" ] || badf "S10c: a lane red at precondition time never demotes, got $(status_of t_deadlane)"
grep -q "DONE t_deadlane" "$HARNESS/run.out" && badf "S10c: nothing may land on a dead lane"

echo "== S10d: a tree with no ./cmd/omega skips the journeys leg loudly (ruling 2026-12-08)"
ok

mk_harness
new_repo
new_board
fixture_journeys
fixture_lane_home
git -C "$REPO" add -A
git -C "$REPO" commit -qm "test(fixture): journeys suite + lane home, no cmd/omega"
card_branch t_noomega 655
lane_stub
export JOURNEY_WITNESS="$HARNESS/journey.env"
run_with_lane ok
unset JOURNEY_WITNESS
if [ "$rc" != 0 ]; then badf "S10d: expected rc 0, got $rc: $(cat "$HARNESS/run.out")"; fi
[ -f "$HARNESS/journey.env" ] &&
  badf "S10d: the suite ran in a tree that has no ./cmd/omega to serve - the default leg must skip"
grep -q 'validation journeys: SKIPPED (no ./cmd/omega in this tree' "$HARNESS/run.out" ||
  badf "S10d: the pass log must name the skip: $(cat "$HARNESS/run.out")"
grep -q "journeys lane home" "$HARNESS/run.out" &&
  badf "S10d: no override means no pre-merge lane precondition: $(cat "$HARNESS/run.out")"
grep -q "DONE t_noomega" "$HARNESS/run.out" || badf "S10d: no landing: $(cat "$HARNESS/run.out")"

echo "== S11: TRAIN_JOURNEYS_CMD replaces the whole command (no flag injected, spaces allowed)"
ok

mk_harness
new_repo
new_board
fixture_journeys
fixture_lane_home
# a path with a space: the precondition probe takes the WHOLE value as the
# path and the gate runs it as one argument (round-1 nit 3)
mv "$REPO/scripts/journeys/run.sh" "$REPO/scripts/journeys/my suite.sh"
git -C "$REPO" add -A
git -C "$REPO" commit -qm "test(fixture): journeys suite + lane home"
card_branch t_override 660
lane_stub
export JOURNEY_WITNESS="$HARNESS/journey.env"
export TRAIN_JOURNEYS_CMD="scripts/journeys/my suite.sh"
run_with_lane ok
unset JOURNEY_WITNESS TRAIN_JOURNEYS_CMD
if [ "$rc" != 0 ]; then badf "S11: expected rc 0 under a space-bearing override path, got $rc: $(cat "$HARNESS/run.out")"; fi
[ -f "$HARNESS/journey.env" ] || badf "S11: the override command never ran"
grep -q "^ARGS=$" "$HARNESS/journey.env" ||
  badf "S11: the override must receive no injected flag, got: $(cat "$HARNESS/journey.env")"
grep -q "DONE t_override" "$HARNESS/run.out" || badf "S11: no landing under the override: $(cat "$HARNESS/run.out")"

echo ""
echo "== S12a: no cgo toolchain -> the -race leg SKIPS with one receipt and the landing lands (t_7cc44bf1)"
ok

mk_harness
new_board
new_repo
fixture_go_module
go_stub
go_card t_nocgo 800
export TRAIN_CGO_PROBE_CMD="echo ran >\"$HARNESS/probe.witness\"; exit 1"
run_go_gate 0
unset TRAIN_CGO_PROBE_CMD
if [ "$rc" != 0 ]; then badf "S12a: a cgo-less host must still land (rc 0), got $rc: $(cat "$HARNESS/run.out")"; fi
grep -q "race leg skipped: no cgo toolchain on this host (t_7cc44bf1, Endo 2026-11-10)" "$HARNESS/run.out" ||
  badf "S12a: the skip receipt must reach the PASS log, not only the gate log: $(cat "$HARNESS/run.out")"
[ "$(grep -c 'race leg skipped' "$HARNESS/run.out")" = 1 ] ||
  badf "S12a: the skip must be ONE receipt line, got $(grep -c 'race leg skipped' "$HARNESS/run.out")"
[ -f "$HARNESS/probe.witness" ] || badf "S12a: the skip must be decided by the cgo probe"
grep -q -- '-race' "$HARNESS/mock/go.log" &&
  badf "S12a: go test -race must not run without cgo: $(cat "$HARNESS/mock/go.log")"
grep -q "DONE t_nocgo" "$HARNESS/run.out" || badf "S12a: no landing: $(cat "$HARNESS/run.out")"
[ -f "$REPO/pkg/x.go" ] || badf "S12a: the card's work must land on dev"
[ "$(status_of t_nocgo)" = "done" ] || badf "S12a: card stays done, got $(status_of t_nocgo)"

echo "== S12b: a cgo host still runs go test -race on the touched packages"
ok

mk_harness
new_board
new_repo
fixture_go_module
go_stub
go_card t_cgo 810
export TRAIN_CGO_PROBE_CMD="exit 0"
run_go_gate 0
unset TRAIN_CGO_PROBE_CMD
if [ "$rc" != 0 ]; then badf "S12b: expected rc 0, got $rc: $(cat "$HARNESS/run.out")"; fi
grep -qE '^test -race \./pkg$' "$HARNESS/mock/go.log" ||
  badf "S12b: the race leg must run where the toolchain exists: $(cat "$HARNESS/mock/go.log")"
grep -q "race leg skipped" "$HARNESS/run.out" && badf "S12b: no skip receipt on a cgo host"
grep -q "DONE t_cgo" "$HARNESS/run.out" || badf "S12b: no landing: $(cat "$HARNESS/run.out")"

echo "== S12c: a real -race red still un-lands the card (the skip never hides a race)"
ok

mk_harness
new_board
new_repo
fixture_go_module
go_stub
go_card t_racerace 820
pre="$(git -C "$REPO" rev-parse dev)"
export TRAIN_CGO_PROBE_CMD="exit 0"
run_go_gate 1
unset TRAIN_CGO_PROBE_CMD
if [ "$rc" != 6 ]; then badf "S12c: a race red must exit 6, got $rc: $(cat "$HARNESS/run.out")"; fi
[ "$(git -C "$REPO" rev-parse dev)" = "$pre" ] || badf "S12c: dev must be un-landed"
[ "$(status_of t_racerace)" = "ready" ] || badf "S12c: card back to ready, got $(status_of t_racerace)"
grep -q "race leg skipped" "$HARNESS/run.out" && badf "S12c: a cgo host must never print the skip receipt"

echo "== S12d: the battery runs the tree row-menu pin; its red refuses the landing"
ok

mk_harness
new_board
new_repo
fixture_go_module
go_stub
go_card t_menupin 830
export TRAIN_CGO_PROBE_CMD="exit 0"
export MENU_PIN_WITNESS="$HARNESS/menu-pin.witness"
run_go_gate 0
unset TRAIN_CGO_PROBE_CMD MENU_PIN_WITNESS
if [ "$rc" != 0 ]; then badf "S12d: a green tree pin must still land (rc 0), got $rc: $(cat "$HARNESS/run.out")"; fi
grep -q '^menu-pin' "$HARNESS/menu-pin.witness" 2>/dev/null ||
  badf "S12d: the battery never ran the tree row-menu pin"

mk_harness
new_board
new_repo
fixture_go_module
go_stub
go_card t_menured 840
pre="$(git -C "$REPO" rev-parse dev)"
export MENU_PIN_RC=1
run_go_gate 0
unset MENU_PIN_RC
if [ "$rc" != 6 ]; then badf "S12d: a stale-pin red must un-land the batch (exit 6), got $rc: $(cat "$HARNESS/run.out")"; fi
[ "$(git -C "$REPO" rev-parse dev)" = "$pre" ] || badf "S12d: dev must be un-landed on a stale pin"
[ "$(status_of t_menured)" = "ready" ] || badf "S12d: the card must go back to ready, got $(status_of t_menured)"

echo "== S13a: branch_name NULL + a live wt/<id> branch LANDS (scratch-spawned card)"
ok

mk_harness
new_board
new_repo
card_branch t_nobr 900
sqlite3 "$KANBAN_DB" "UPDATE tasks SET branch_name=NULL WHERE id='t_nobr';"
run --no-push
if [ "$rc" != 0 ]; then badf "S13a: expected rc 0, got $rc: $(cat "$HARNESS/run.out")"; fi
grep -q "DONE t_nobr" "$HARNESS/run.out" || badf "S13a: no landing: $(cat "$HARNESS/run.out")"
grep -q "carries no branch_name - resolved its wt branch wt/t_nobr" "$HARNESS/run.out" ||
  badf "S13a: the fallback must name the branch it resolved: $(cat "$HARNESS/run.out")"
[ -f "$REPO/t_nobr.txt" ] || badf "S13a: the card's work must land on dev"
[ "$(git -C "$REPO" rev-parse dev)" = "$(git -C "$REPO" rev-parse refs/train/0001-t_nobr)" ] ||
  badf "S13a: marker must sit at dev tip"
bn="$(sqlite3 "$KANBAN_DB" "SELECT IFNULL(branch_name,'') FROM tasks WHERE id='t_nobr';")"
[ "$bn" = "wt/t_nobr" ] || badf "S13a: landing must repair the row to wt/t_nobr, got '$bn'"

echo "== S13b: the pinned path (review seat) resolves wt/<id> too, never the old refusal"
ok

mk_harness
new_board
new_repo
card_branch t_nobrpin 910
sqlite3 "$KANBAN_DB" "UPDATE tasks SET branch_name=NULL WHERE id='t_nobrpin';"
rc=0
( cd "$REPO" && TRAIN_CARD=t_nobrpin "$TRAIN" --no-push >"$HARNESS/run.out" 2>&1 ) || rc=$?
if [ "$rc" != 0 ]; then badf "S13b: expected rc 0, got $rc: $(cat "$HARNESS/run.out")"; fi
grep -q "not a queued landing" "$HARNESS/run.out" &&
  badf "S13b: a NULL branch_name must not refuse the pinned card: $(cat "$HARNESS/run.out")"
grep -q "pinned card: t_nobrpin" "$HARNESS/run.out" || badf "S13b: the pin did not land: $(cat "$HARNESS/run.out")"
grep -q "DONE t_nobrpin" "$HARNESS/run.out" || badf "S13b: no landing: $(cat "$HARNESS/run.out")"
[ -f "$REPO/t_nobrpin.txt" ] || badf "S13b: the card's work must land on dev"

echo "== S13c: a reconciler-excluded card (NULL branch + exclusion event) stays OUT of the queue"
ok

mk_harness
new_board
new_repo
card_branch t_excl 920
# exactly what reconcile_card writes: the row's branch_name cleared and the
# queue-exclusion event. branch_name NULL alone must not resurrect it.
sqlite3 "$KANBAN_DB" "UPDATE tasks SET branch_name=NULL WHERE id='t_excl';
INSERT INTO task_events(task_id,kind,payload,created_at)
  VALUES('t_excl','commented','{\"author\": \"train\", \"note\": \"third strike (3) - handed to the reconciler, queue-excluded\"}',123);"
pre="$(git -C "$REPO" rev-parse dev)"
run --no-push
if [ "$rc" != 0 ]; then badf "S13c: expected rc 0 (empty queue), got $rc: $(cat "$HARNESS/run.out")"; fi
grep -q "queue empty" "$HARNESS/run.out" || badf "S13c: the excluded card must stay out of the queue: $(cat "$HARNESS/run.out")"
[ "$(git -C "$REPO" rev-parse dev)" = "$pre" ] || badf "S13c: nothing may land for an excluded card"
[ -f "$REPO/t_excl.txt" ] && badf "S13c: the excluded card's work must not reach dev"
git -C "$REPO" show-ref --verify --quiet refs/heads/wt/t_excl || badf "S13c: the excluded card's branch is kept for archaeology"
grep -q "kanban create" "$HARNESS/mock/hermes.log" &&
  badf "S13c: an excluded card must not spawn a second reconciler card: $(cat "$HARNESS/mock/hermes.log")"

echo "== S14: a 3-card batch runs ONE battery and lands all three"
ok

mk_harness
new_board
new_repo
card_branch t_bat1 10
card_branch t_bat2 20
card_branch t_bat3 30
export TRAIN_GATES_CMD="pwd >>'$HARNESS/battery.log'"
run --no-push
unset TRAIN_GATES_CMD
if [ "$rc" != 0 ]; then badf "S14: batch pass rc $rc: $(cat "$HARNESS/run.out")"; fi
[ "$(grep -c . "$HARNESS/battery.log" 2>/dev/null || echo 0)" = "1" ] ||
  badf "S14: 3 cards must cost ONE battery run, got $(grep -c . "$HARNESS/battery.log" 2>/dev/null || echo 0)"
grep -q 'batch: cards=t_bat1,t_bat2,t_bat3 battery=.* runs=1 bisect=no landed=3' "$HARNESS/run.out" ||
  badf "S14: the pass log must name the batch (cards, battery, bisect): $(cat "$HARNESS/run.out")"
for id in t_bat1 t_bat2 t_bat3; do
  grep -q "DONE $id" "$HARNESS/run.out" || badf "S14: $id did not land: $(cat "$HARNESS/run.out")"
  [ "$(status_of "$id")" = "done" ] || badf "S14: $id must stay done"
  [ -f "$REPO/$id.txt" ] || badf "S14: $id work missing from dev"
done
git -C "$REPO" rev-parse --verify -q refs/train/0001-t_bat1 >/dev/null || badf "S14: 0001 marker missing"
git -C "$REPO" rev-parse --verify -q refs/train/0002-t_bat2 >/dev/null || badf "S14: 0002 marker missing"
git -C "$REPO" rev-parse --verify -q refs/train/0003-t_bat3 >/dev/null || badf "S14: 0003 marker missing"
[ "$(git -C "$REPO" rev-parse dev)" = "$(git -C "$REPO" rev-parse refs/train/0003-t_bat3)" ] ||
  badf "S14: the batch tip must be the last landing"
[ "$(git -C "$REPO" rev-parse dev^1)" = "$(git -C "$REPO" rev-parse refs/train/0002-t_bat2)" ] ||
  badf "S14: the batch's merges must chain in landing order"
[ "$(git -C "$REPO" rev-parse dev^1^1)" = "$(git -C "$REPO" rev-parse refs/train/0001-t_bat1)" ] ||
  badf "S14: the first landing must sit under the second"

echo "== S15: a red batch bisects to ONE culprit; the other two re-land"
ok

mk_harness
new_board
new_repo
card_branch t_bi1 10
card_branch t_bi2 20
git -C "$REPO" checkout -q wt/t_bi2
echo "BUG_TOKEN" >"$REPO/bug.txt"
git -C "$REPO" add -A
git -C "$REPO" commit -qm "feat(card): t_bi2 poison"
git -C "$REPO" checkout -q dev
card_branch t_bi3 30
# A title past the 60-char cut: the re-land subject proves the cut is unchanged
# by the message repair. The cut must land inside a word - git's message
# cleanup strips a trailing space, so a cut on one compares unequal.
long_title="Test card t_bi1 with a title long enough to reach the sixtieth character"
sqlite3 "$KANBAN_DB" "UPDATE tasks SET title='$long_title' WHERE id='t_bi1';"
# The discriminating gate: green on any tree without the poison, red on the
# poisoned one - so the walk can name a landing and the anchors can pass.
export TRAIN_GATES_CMD="pwd >>'$HARNESS/battery.log'; test ! -f bug.txt"
run --no-push
unset TRAIN_GATES_CMD
if [ "$rc" != 0 ]; then
  badf "S15: the surviving cards must land (rc 0), got $rc: $(cat "$HARNESS/run.out")"
fi
probe_runs="$(grep -c 'train-bisect' "$HARNESS/battery.log" 2>/dev/null || echo 0)"
[ "${probe_runs:-0}" -ge 2 ] || badf "S15: the red must be attributed by a probe walk (probe runs: ${probe_runs:-0})"
grep -q 'culprit: landing t_bi2' "$HARNESS/run.out" ||
  badf "S15: the walk must name t_bi2: $(cat "$HARNESS/run.out")"
grep -q 'bisect=yes (t_bi2)' "$HARNESS/run.out" ||
  badf "S15: the pass log must record the bisect and its culprit: $(cat "$HARNESS/run.out")"
[ "$(status_of t_bi2)" = "ready" ] || badf "S15: the culprit is back to ready, got $(status_of t_bi2)"
git -C "$REPO" show-ref --verify --quiet refs/heads/wt/t_bi2 || badf "S15: the culprit's branch is KEPT"
[ "$(status_of t_bi1)" = "done" ] || badf "S15: t_bi1 stays done"
[ "$(status_of t_bi3)" = "done" ] || badf "S15: t_bi3 stays done"
[ -f "$REPO/bug.txt" ] && badf "S15: the culprit's bytes must not reach dev"
[ -f "$REPO/t_bi1.txt" ] || badf "S15: t_bi1's work must be on dev"
[ -f "$REPO/t_bi3.txt" ] || badf "S15: t_bi3 must be re-landed on dev"
git -C "$REPO" rev-parse --verify -q refs/train/0001-t_bi1 >/dev/null || badf "S15: 0001 marker missing"
git -C "$REPO" rev-parse --verify -q refs/train/0002-t_bi3 >/dev/null ||
  badf "S15: the re-landed card takes the next seq"
git -C "$REPO" rev-parse --verify -q refs/train/0003-t_bi3 >/dev/null && badf "S15: the culprit never gets a marker"
[ "$(git -C "$REPO" rev-parse dev^1)" = "$(git -C "$REPO" rev-parse refs/train/0001-t_bi1)" ] ||
  badf "S15: the re-land must sit directly on the surviving landing"
sqlite3 "$KANBAN_DB" "SELECT body FROM task_comments WHERE task_id='t_bi2';" |
  grep -q 'train-bisect names this card' ||
  badf "S15: the culprit must carry the attribution evidence"
# The subject ends at the title, in the re-land path too: no builder ending,
# and nothing after the cut title.
subjects="$(git -C "$REPO" log --merges --format=%s dev)"
grep -qF 'work by' <<<"$subjects" &&
  badf "S15: a merge subject still signs its builder: $subjects"
grep -qxF "Merge card t_bi1: $(cut -c1-60 <<<"$long_title")" <<<"$subjects" ||
  badf "S15: the re-land subject must be the id plus its cut title: $subjects"
grep -qxF "Merge card t_bi3: Test card t_bi3" <<<"$subjects" ||
  badf "S15: the re-landed card's subject must be the id plus its title: $subjects"

echo "== S16: a retried batch after an unattributed red lands every card (no false replay anomaly)"
ok

mk_harness
new_board
new_repo
card_branch t_rt1 10
card_branch t_rt2 20
card_branch t_rt3 30
base_tip="$(git -C "$REPO" rev-parse dev)"
# Pass 1: red everywhere, so the walk cannot attribute it (the anchor fails
# too) - the batch un-lands whole, the branches stay rebased onto each other.
export TRAIN_GATES_CMD="exit 1"
run --no-push
unset TRAIN_GATES_CMD
if [ "$rc" != 6 ]; then badf "S16: an unattributed red must exit 6, got $rc: $(cat "$HARNESS/run.out")"; fi
grep -q 'bisect=no (unattributed)' "$HARNESS/run.out" ||
  badf "S16: the pass must record the unattributed walk: $(cat "$HARNESS/run.out")"
for id in t_rt1 t_rt2 t_rt3; do
  [ "$(status_of "$id")" = "ready" ] || badf "S16: $id must go back to ready, got $(status_of "$id")"
  git -C "$REPO" show-ref --verify --quiet "refs/heads/wt/$id" || badf "S16: $id's branch must survive"
done
[ "$(git -C "$REPO" rev-parse dev)" = "$base_tip" ] || badf "S16: dev must be un-landed"
# Pass 2: green. Every card must land - the predecessor copies on each branch
# are duplicates the rebase drops, not lost work.
sqlite3 "$KANBAN_DB" "UPDATE tasks SET status='done',
  completed_at=CASE id WHEN 't_rt1' THEN 10 WHEN 't_rt2' THEN 20 ELSE 30 END
  WHERE status='ready';"
run --no-push
if [ "$rc" != 0 ]; then badf "S16: the retry must land all three (rc 0), got $rc: $(cat "$HARNESS/run.out")"; fi
grep -q 'replay anomaly' "$HARNESS/run.out" &&
  badf "S16: a retried batch must not read a predecessor copy as lost work: $(cat "$HARNESS/run.out")"
for id in t_rt1 t_rt2 t_rt3; do
  [ "$(status_of "$id")" = "done" ] || badf "S16: $id must land on the retry, got $(status_of "$id")"
  [ -f "$REPO/$id.txt" ] || badf "S16: $id's work must be on dev after the retry"
done
git -C "$REPO" rev-parse --verify -q refs/train/0003-t_rt3 >/dev/null ||
  badf "S16: the retry must write one marker per card (0001..0003)"

# ---- the code-health leg on the merged tree (before the push) ------------
# The fixture ratchet: green unless the tree carries a breach marker - the
# shape of a deadcode orphan the LANDING introduced. It witnesses its own
# argument vector, so a test can prove the FULL run (no --leg) reached it.
code_health_breach_stub() {
  cat >"$REPO/scripts/code-health.sh" <<'CH'
#!/usr/bin/env bash
printf 'code-health %s\n' "$*" >>"${CH_WITNESS:-/dev/null}"
if [ -f deadcode-breach.txt ]; then
  # Production shape: 38 baseline orphans, the breach's own symbol FIRST - a
  # byte tail keeps the last lines and cuts it.
  printf 'code-health: deadcode 39 (baseline 38) GREW +1\n'
  printf '    example.com/fixture/pkg/fileExists: unreachable func (pkg/x.go)\n'
  i=1
  while [ "$i" -le 38 ]; do
    printf '    example.com/fixture/core/census%02d.go:111:25: unreachable func baseline%02d\n' "$i" "$i"
    i=$((i + 1))
  done
  printf 'CODE-HEALTH RED: 1 budget(s) grew past baseline (deadcode 39/38)\n'
  exit 1
fi
exit 0
CH
  chmod +x "$REPO/scripts/code-health.sh"
  git -C "$REPO" add -A
  git -C "$REPO" commit -qm "test(fixture): code-health stub reds on the breach marker"
}

# a local bare origin seeded with dev: the push is real, so "nothing was
# pushed" is read off the remote itself, never off a log line.
fixture_origin() {
  ORIGIN="$HARNESS/origin.git"
  git init -q --bare "$ORIGIN"
  git -C "$REPO" remote add origin "$ORIGIN"
  git -C "$REPO" push -q origin dev
}

# the real gate path (no TRAIN_GATES_CMD) with the push allowed
run_go_push() {
  rc=0
  ( cd "$REPO" && PATH="$GOBIN_STUB:$PATH" GO_RACE_RC=0 \
      "$TRAIN" >"$HARNESS/run.out" 2>&1 ) || rc=$?
}

# ---- the journeys leg fixtures ------------------------------------------
# A tree shaped like a real omega checkout: ./cmd/omega (the leg's build
# target) plus the regression set. The suite stub witnesses the env the leg
# handed it and answers STUB_JOURNEY_VERDICT: green (default) lands, red is a
# recipe failure (exit 1), infra is a suite death before any recipe (exit 2,
# the unpinned-browser shape).
journey_tree() {
  mkdir -p "$REPO/cmd/omega" "$REPO/scripts/journeys"
  printf 'package main\n\nfunc main() {}\n' >"$REPO/cmd/omega/main.go"
  printf '60-fixture t_test - a stub regression entry\n' >"$REPO/scripts/journeys/regression.list"
  cat >"$REPO/scripts/journeys/run.sh" <<'JR'
#!/usr/bin/env bash
{
  printf 'BASE=%s\n' "${JOURNEY_BASE_URL:-unset}"
  printf 'PIN=%s\n' "${JOURNEY_AB_REQUIRE_VERSION:-unset}"
  printf 'OMEGA_HOME=%s\n' "${OMEGA_HOME:-unset}"
  printf 'OMEGA_BIN=%s\n' "${OMEGA_BIN:-unset}"
} >"${JOURNEY_WITNESS:-/dev/null}"
printf 'journeys: 60-fixture                    running\n'
case "${STUB_JOURNEY_VERDICT:-green}" in
  red)
    printf 'journeys: 60-fixture                    RED (2s of 120s)\n'
    printf '  | [journey RED] the stub assertion failed\n'
    printf 'journeys: suite done - 3s, green=0 skipped=0 red=1\n'
    printf 'journeys: RED - failing: 60-fixture\n'
    exit 1
    ;;
  infra)
    printf 'journeys: JOURNEY_AB_REQUIRE_VERSION=1 - refusing to run the gate on an unpinned browser\n' >&2
    exit 2
    ;;
esac
printf 'journeys: 60-fixture                    green (2s of 120s)\n'
printf 'journeys: suite done - 3s, green=1 skipped=0 red=0\n'
exit 0
JR
  chmod +x "$REPO/scripts/journeys/run.sh"
  git -C "$REPO" add -A
  git -C "$REPO" commit -qm "test(fixture): journeys suite + cmd/omega"
}

# a lane stub: records its pid and the env the leg handed it, then stays up
# until the leg's teardown kills it. The leg's curl stub (lane_stub) answers
# /health, so no port is ever bound.
journey_lane_stub() {
  JBIN="$(posix_path "$HARNESS")/jbin"
  mkdir -p "$JBIN"
  cat >"$JBIN/serve.sh" <<'SV'
#!/usr/bin/env bash
printf '%s\n' "$$" >"${STUB_SERVE_PID:-/dev/null}"
{
  printf 'PORT=%s\n' "${OMEGA_PORT:-unset}"
  printf 'HOME=%s\n' "${OMEGA_HOME:-unset}"
  printf 'BIN=%s\n' "${OMEGA_BIN:-unset}"
} >"${STUB_SERVE_ENV:-/dev/null}"
trap 'exit 0' TERM
while :; do sleep 1; done
SV
  chmod +x "$JBIN/serve.sh"
  export TRAIN_JOURNEY_BUILD_CMD="exit 0"
  export TRAIN_JOURNEY_SERVE_CMD="exec bash '$JBIN/serve.sh'"
}

journey_stubs_unset() {
  unset TRAIN_JOURNEY_BUILD_CMD TRAIN_JOURNEY_SERVE_CMD STUB_JOURNEY_VERDICT
  unset JOURNEY_WITNESS STUB_SERVE_PID STUB_SERVE_ENV
}

# the real gate path with the journeys leg armed (push allowed; fixture_origin
# is the remote "nothing was pushed" is read off). TRAIN_JOURNEYS_LEG=1 is the
# switch the switchless S18f proves is off by default.
run_journey_gate() {
  rc=0
  ( cd "$REPO" && PATH="$STUBBIN:$GOBIN_STUB:$PATH" GO_RACE_RC=0 STUB_LANE_HEALTH=ok \
      TRAIN_JOURNEYS_LEG=1 "$TRAIN" >"$HARNESS/run.out" 2>&1 ) || rc=$?
}

echo "== S17a: a deadcode breach on the merged tree refuses BEFORE the push"
ok

mk_harness
new_board
new_repo
fixture_go_module
code_health_breach_stub
go_stub
fixture_origin
# the landing IS the breach: the marker arrives only via the card branch, so
# the red can only come from the MERGED tree.
git -C "$REPO" checkout -q -b wt/t_deadcode dev
mkdir -p "$REPO/pkg"
echo "package pkg" >"$REPO/pkg/x.go"
echo "orphan" >"$REPO/deadcode-breach.txt"
git -C "$REPO" add -A
git -C "$REPO" commit -qm "feat(card): t_deadcode work + the orphan"
git -C "$REPO" checkout -q dev
card_row t_deadcode wt/t_deadcode 850
pre="$(git -C "$REPO" rev-parse dev)"
export CH_WITNESS="$HARNESS/code-health.witness"
run_go_push
unset CH_WITNESS
if [ "$rc" != 6 ]; then badf "S17a: a deadcode breach must refuse the merge (rc 6), got $rc: $(cat "$HARNESS/run.out")"; fi
[ "$(git -C "$REPO" rev-parse dev)" = "$pre" ] || badf "S17a: dev must be un-landed"
[ "$(git -C "$ORIGIN" rev-parse --verify -q dev)" = "$pre" ] || badf "S17a: NOTHING may be pushed on a ratchet red"
[ -z "$(git -C "$ORIGIN" for-each-ref refs/train)" ] || badf "S17a: no marker may reach origin on a ratchet red"
[ -f "$HARNESS/code-health.witness" ] || badf "S17a: the battery never ran the ratchet"
grep -qx 'code-health ' "$HARNESS/code-health.witness" || badf "S17a: the ratchet must run BOTH budgets (no --leg), got: $(cat "$HARNESS/code-health.witness")"
grep -q 'CODE-HEALTH RED' "$HARNESS/run.out" || badf "S17a: the refusal must carry the ratchet's own verdict line: $(cat "$HARNESS/run.out")"
grep -q 'fileExists: unreachable func (pkg/x.go)' "$HARNESS/run.out" || badf "S17a: the log must name the orphaned symbol and its file: $(cat "$HARNESS/run.out")"
ev="$(sqlite3 "$KANBAN_DB" "SELECT body FROM task_comments WHERE task_id='t_deadcode';")"
grep -q 'fileExists: unreachable func (pkg/x.go)' <<<"$ev" || badf "S17a: the card evidence must carry the ratchet's symbol line: $ev"
grep -q 'census01.go:111:25: unreachable func baseline01' <<<"$ev" || badf "S17a: the card evidence must carry the WHOLE symbol list, first baseline orphan included: $ev"
[ "$(status_of t_deadcode)" = "ready" ] || badf "S17a: the red gate must send the card back to ready, got $(status_of t_deadcode)"
git -C "$REPO" show-ref --verify --quiet refs/heads/wt/t_deadcode || badf "S17a: the rebased branch must be kept for the cure"
ev="$(sqlite3 "$KANBAN_DB" "SELECT payload FROM task_events WHERE task_id='t_deadcode' AND kind='promoted_manual';")"
grep -q 'rebased branch wt/t_deadcode is KEPT' <<<"$ev" || badf "S17a: the demote must name the branch the cure works on: $ev"

echo "== S17b: a clean tree still merges and pushes under the full ratchet"
ok

mk_harness
new_board
new_repo
fixture_go_module
code_health_breach_stub
go_stub
fixture_origin
git -C "$REPO" checkout -q -b wt/t_clean dev
mkdir -p "$REPO/pkg"
echo "package pkg" >"$REPO/pkg/x.go"
git -C "$REPO" add -A
git -C "$REPO" commit -qm "feat(card): t_clean work"
git -C "$REPO" checkout -q dev
card_row t_clean wt/t_clean 860
export CH_WITNESS="$HARNESS/code-health.witness"
run_go_push
unset CH_WITNESS
if [ "$rc" != 0 ]; then badf "S17b: a clean tree must land (rc 0), got $rc: $(cat "$HARNESS/run.out")"; fi
grep -qx 'code-health ' "$HARNESS/code-health.witness" || badf "S17b: the ratchet must run on a clean landing too, got: $(cat "$HARNESS/code-health.witness")"
grep -q "DONE t_clean" "$HARNESS/run.out" || badf "S17b: no landing: $(cat "$HARNESS/run.out")"
[ -f "$REPO/pkg/x.go" ] || badf "S17b: the card's work must land on dev"
[ "$(git -C "$ORIGIN" rev-parse --verify -q dev)" = "$(git -C "$REPO" rev-parse dev)" ] ||
  badf "S17b: a green landing must push dev to origin"
git -C "$ORIGIN" rev-parse --verify -q refs/train/0001-t_clean >/dev/null ||
  badf "S17b: the marker must ride the push"

echo "== S17c: TRAIN_GATES_CMD still replaces the WHOLE gate list (ratchet skipped)"
ok

mk_harness
new_board
new_repo
fixture_go_module
code_health_breach_stub
go_stub
git -C "$REPO" checkout -q -b wt/t_ovr dev
mkdir -p "$REPO/pkg"
echo "package pkg" >"$REPO/pkg/x.go"
echo "orphan" >"$REPO/deadcode-breach.txt"
git -C "$REPO" add -A
git -C "$REPO" commit -qm "feat(card): t_ovr work + the orphan"
git -C "$REPO" checkout -q dev
card_row t_ovr wt/t_ovr 870
export CH_WITNESS="$HARNESS/code-health.witness"
export TRAIN_GATES_CMD="exit 0"
run_go_push
unset CH_WITNESS TRAIN_GATES_CMD
if [ "$rc" != 0 ]; then badf "S17c: the override must still land a tree it calls green (rc 0), got $rc: $(cat "$HARNESS/run.out")"; fi
[ -f "$HARNESS/code-health.witness" ] && badf "S17c: the override must replace the whole list - the ratchet never runs"

echo ""
echo "== S18a: the default battery runs the regression set on a private lane and lands"
ok

mk_harness
new_board
new_repo
fixture_go_module
go_stub
journey_tree
fixture_origin
card_branch t_jgreen 1000
lane_stub
journey_lane_stub
export JOURNEY_WITNESS="$HARNESS/journey.env"
export STUB_SERVE_PID="$HARNESS/serve.pid"
export STUB_SERVE_ENV="$HARNESS/serve.env"
run_journey_gate
spid="$(cat "$HARNESS/serve.pid" 2>/dev/null || true)"
journey_stubs_unset
if [ "$rc" != 0 ]; then badf "S18a: expected rc 0, got $rc: $(cat "$HARNESS/run.out")"; fi
[ -f "$HARNESS/journey.env" ] || badf "S18a: the regression suite never ran"
grep -qE '^BASE=http://127\.0\.0\.1:[0-9]+$' "$HARNESS/journey.env" ||
  badf "S18a: the suite must be handed JOURNEY_BASE_URL: $(cat "$HARNESS/journey.env")"
grep -q 'BASE=http://127.0.0.1:8098' "$HARNESS/journey.env" &&
  badf "S18a: the leg must never drive the standing :8098 lane"
grep -q '^PIN=1$' "$HARNESS/journey.env" ||
  badf "S18a: JOURNEY_AB_REQUIRE_VERSION must be 1: $(cat "$HARNESS/journey.env")"
grep -q '^OMEGA_HOME=.*train-journeys' "$HARNESS/journey.env" ||
  badf "S18a: the recipes must seed the scratch lane home: $(cat "$HARNESS/journey.env")"
grep -qE '^OMEGA_BIN=.*omega(\.exe)?$' "$HARNESS/journey.env" ||
  badf "S18a: the recipes must run the built binary: $(cat "$HARNESS/journey.env")"
sport="$(sed -n 's/^PORT=//p' "$HARNESS/serve.env" 2>/dev/null)"
bport="$(sed -n 's|^BASE=http://127.0.0.1:||p' "$HARNESS/journey.env" 2>/dev/null)"
[ -n "$sport" ] || badf "S18a: the lane never saw a port"
[ "$sport" = "8098" ] && badf "S18a: the lane must not take the standing port"
[ "$sport" = "$bport" ] || badf "S18a: the suite must drive the port the leg served ($bport vs $sport)"
grep -q '^HOME=.*train-journeys' "$HARNESS/serve.env" ||
  badf "S18a: the served lane must use the leg's scratch home: $(cat "$HARNESS/serve.env")"
grep -qE '^journeys leg: 1 recipes, [0-9]+s$' "$HARNESS/run.out" ||
  badf "S18a: the pass log must carry the receipt: $(cat "$HARNESS/run.out")"
grep -q "DONE t_jgreen" "$HARNESS/run.out" || badf "S18a: no landing: $(cat "$HARNESS/run.out")"
[ -f "$REPO/t_jgreen.txt" ] || badf "S18a: the card's work must land on dev"
if [ -z "$spid" ]; then badf "S18a: the lane stub never recorded its pid"; fi
if kill -0 "$spid" 2>/dev/null; then badf "S18a: the lane must be killed before the pass exits (pid $spid alive)"; fi

echo "== S18b: a red journey refuses the landing with the journey named; nothing is pushed"
ok

mk_harness
new_board
new_repo
fixture_go_module
go_stub
journey_tree
fixture_origin
card_branch t_jred 1010
lane_stub
journey_lane_stub
export STUB_JOURNEY_VERDICT=red
export JOURNEY_WITNESS="$HARNESS/journey.env"
export STUB_SERVE_PID="$HARNESS/serve.pid"
pre="$(git -C "$REPO" rev-parse dev)"
run_journey_gate
spid="$(cat "$HARNESS/serve.pid" 2>/dev/null || true)"
journey_stubs_unset
if [ "$rc" != 6 ]; then badf "S18b: a red journey must un-land the batch (rc 6), got $rc: $(cat "$HARNESS/run.out")"; fi
grep -qE '^journey RED 60-fixture: journeys: 60-fixture +RED \(' "$HARNESS/run.out" ||
  badf "S18b: the pass must name the journey and its red line: $(cat "$HARNESS/run.out")"
grep -q '\[journey RED\] the stub assertion failed' "$HARNESS/run.out" ||
  badf "S18b: the recipe's own failing line must ride the evidence: $(cat "$HARNESS/run.out")"
grep -qE '^journeys leg: 1 recipes, [0-9]+s$' "$HARNESS/run.out" ||
  badf "S18b: the receipt must print on a red leg too: $(cat "$HARNESS/run.out")"
[ "$(git -C "$REPO" rev-parse dev)" = "$pre" ] || badf "S18b: dev must be un-landed"
[ "$(git -C "$ORIGIN" rev-parse --verify -q dev)" = "$pre" ] || badf "S18b: NOTHING may be pushed on a journeys red"
[ "$(status_of t_jred)" = "ready" ] || badf "S18b: the red-gate shape sends the card back to ready, got $(status_of t_jred)"
git -C "$REPO" show-ref --verify --quiet refs/heads/wt/t_jred || badf "S18b: the rebased branch must be kept"
ev="$(sqlite3 "$KANBAN_DB" "SELECT body FROM task_comments WHERE task_id='t_jred';")"
grep -q 'journey RED 60-fixture' <<<"$ev" || badf "S18b: the card evidence must carry the journey line: $ev"
grep -qE 'journeys leg: 1 recipes, [0-9]+s' <<<"$ev" ||
  badf "S18b: the card evidence must carry the leg's receipt: $ev"
if [ -z "$spid" ]; then badf "S18b: the lane stub never recorded its pid"; fi
if kill -0 "$spid" 2>/dev/null; then badf "S18b: a red leg must not leave a listener behind (pid $spid alive)"; fi

echo "== S18c: GATE_PROBE=1 (--gate-only) still skips the browser leg"
ok

mk_harness
new_board
new_repo
fixture_go_module
go_stub
journey_tree
lane_stub
journey_lane_stub
export JOURNEY_WITNESS="$HARNESS/journey.env"
export STUB_SERVE_PID="$HARNESS/serve.pid"
mkdir -p "$HARNESS/gatetmp"
rc=0
( cd "$REPO" && TMPDIR="$HARNESS/gatetmp" PATH="$STUBBIN:$GOBIN_STUB:$PATH" GO_RACE_RC=0 \
    "$TRAIN" --gate-only >"$HARNESS/run.out" 2>&1 ) || rc=$?
journey_stubs_unset
if [ "$rc" != 0 ]; then badf "S18c: a probe gate must stay green, got $rc: $(cat "$HARNESS/run.out")"; fi
[ -f "$HARNESS/journey.env" ] && badf "S18c: the probe gate must not run the browser leg"
[ -f "$HARNESS/serve.pid" ] && badf "S18c: the probe gate must not boot a lane"
glog="$(ls -t "$HARNESS/gatetmp"/train-gates.*.log 2>/dev/null | head -1)"
if [ -z "$glog" ]; then badf "S18c: the probe battery left no gate log under its TMPDIR"; fi
grep -q 'validation journeys: SKIPPED (probe gate' "$glog" ||
  badf "S18c: the probe gate log must name the skip: $(cat "$glog" 2>/dev/null)"

echo "== S18d: a lane that never comes up is a precondition refusal - the card keeps its status"
ok

mk_harness
new_board
new_repo
fixture_go_module
go_stub
journey_tree
fixture_origin
card_branch t_jlane 1020
export TRAIN_JOURNEY_BUILD_CMD="exit 0"
export TRAIN_JOURNEY_SERVE_CMD="exit 1"
pre="$(git -C "$REPO" rev-parse dev)"
# the health answer must come from a DEAD lane: the suite's curl stub is a
# leftover from S18a/S18b, so it has to fail too (the real curl would).
rc=0
( cd "$REPO" && PATH="$STUBBIN:$GOBIN_STUB:$PATH" GO_RACE_RC=0 STUB_LANE_HEALTH=dead \
    TRAIN_JOURNEYS_LEG=1 "$TRAIN" >"$HARNESS/run.out" 2>&1 ) || rc=$?
unset TRAIN_JOURNEY_BUILD_CMD TRAIN_JOURNEY_SERVE_CMD
if [ "$rc" != 8 ]; then badf "S18d: a dead lane must exit 8 (precondition), got $rc: $(cat "$HARNESS/run.out")"; fi
grep -q 'PRECONDITION REFUSAL - the private lane never came up' "$HARNESS/run.out" ||
  badf "S18d: the refusal must name the dead lane: $(cat "$HARNESS/run.out")"
[ "$(git -C "$REPO" rev-parse dev)" = "$pre" ] || badf "S18d: the batch must be un-landed"
[ "$(git -C "$ORIGIN" rev-parse --verify -q dev)" = "$pre" ] || badf "S18d: nothing may be pushed"
[ "$(status_of t_jlane)" = "done" ] || badf "S18d: a precondition refusal never demotes, got $(status_of t_jlane)"
git -C "$REPO" show-ref --verify --quiet refs/heads/wt/t_jlane || badf "S18d: the branch must survive"
[ "$(sqlite3 "$KANBAN_DB" "SELECT count(*) FROM task_comments WHERE task_id='t_jlane';")" = "0" ] ||
  badf "S18d: a precondition refusal posts nothing (no strike, no red-gate evidence)"

echo "== S18e: a suite that dies before a recipe reds the tree is a precondition, not a tree red"
ok

mk_harness
new_board
new_repo
fixture_go_module
go_stub
journey_tree
fixture_origin
card_branch t_jinfra 1030
lane_stub
journey_lane_stub
export STUB_JOURNEY_VERDICT=infra
export JOURNEY_WITNESS="$HARNESS/journey.env"
export STUB_SERVE_PID="$HARNESS/serve.pid"
pre="$(git -C "$REPO" rev-parse dev)"
run_journey_gate
spid="$(cat "$HARNESS/serve.pid" 2>/dev/null || true)"
journey_stubs_unset
if [ "$rc" != 8 ]; then badf "S18e: an infra death must exit 8, got $rc: $(cat "$HARNESS/run.out")"; fi
grep -q 'PRECONDITION REFUSAL - the suite died before measuring the tree' "$HARNESS/run.out" ||
  badf "S18e: the refusal must name the infra death: $(cat "$HARNESS/run.out")"
grep -q 'journey RED ' "$HARNESS/run.out" && badf "S18e: an infra death is never a journey red"
[ "$(git -C "$REPO" rev-parse dev)" = "$pre" ] || badf "S18e: the batch must be un-landed"
[ "$(status_of t_jinfra)" = "done" ] || badf "S18e: the card keeps its status, got $(status_of t_jinfra)"
if [ -n "$spid" ] && kill -0 "$spid" 2>/dev/null; then badf "S18e: the lane must be killed on a precondition death too"; fi

echo "== S18f: with the switch unset the leg is OFF - the gate log names the skip and the switch, the landing proceeds"
ok

mk_harness
new_board
new_repo
fixture_go_module
go_stub
journey_tree
fixture_origin
card_branch t_joff 1040
lane_stub
journey_lane_stub
export JOURNEY_WITNESS="$HARNESS/journey.env"
export STUB_SERVE_PID="$HARNESS/serve.pid"
mkdir -p "$HARNESS/gateoff"
rc=0
( cd "$REPO" && TMPDIR="$HARNESS/gateoff" PATH="$STUBBIN:$GOBIN_STUB:$PATH" GO_RACE_RC=0 STUB_LANE_HEALTH=ok \
    "$TRAIN" >"$HARNESS/run.out" 2>&1 ) || rc=$?
journey_stubs_unset
if [ "$rc" != 0 ]; then badf "S18f: the switch-off battery must land (rc 0), got $rc: $(cat "$HARNESS/run.out")"; fi
[ -f "$HARNESS/journey.env" ] && badf "S18f: the switch-off gate must not run the regression set"
[ -f "$HARNESS/serve.pid" ] && badf "S18f: the switch-off gate must not boot a lane"
glog="$(ls -t "$HARNESS/gateoff"/train-gates.*.log 2>/dev/null | head -1)"
if [ -z "$glog" ]; then badf "S18f: the battery left no gate log under its TMPDIR"; fi
grep -q 'validation journeys: SKIPPED (journeys leg OFF on this host' "$glog" ||
  badf "S18f: the gate log must name the skip: $(cat "$glog" 2>/dev/null)"
grep -q 'TRAIN_JOURNEYS_LEG=1' "$glog" ||
  badf "S18f: the skip line must name the switch: $(cat "$glog" 2>/dev/null)"
grep -q "DONE t_joff" "$HARNESS/run.out" || badf "S18f: the landing must proceed with the leg off: $(cat "$HARNESS/run.out")"
[ -f "$REPO/t_joff.txt" ] || badf "S18f: the card's work must land on dev"

echo "== S18g: TRAIN_JOURNEYS_LEG=1 arms the leg - no skip line, the lane runs, the receipt prints, the scratch dir is removed"
ok

mk_harness
new_board
new_repo
fixture_go_module
go_stub
journey_tree
fixture_origin
card_branch t_json 1050
lane_stub
journey_lane_stub
export JOURNEY_WITNESS="$HARNESS/journey.env"
export STUB_SERVE_PID="$HARNESS/serve.pid"
export STUB_SERVE_ENV="$HARNESS/serve.env"
mkdir -p "$HARNESS/gateon"
rc=0
( cd "$REPO" && TMPDIR="$HARNESS/gateon" PATH="$STUBBIN:$GOBIN_STUB:$PATH" GO_RACE_RC=0 STUB_LANE_HEALTH=ok \
    TRAIN_JOURNEYS_LEG=1 "$TRAIN" >"$HARNESS/run.out" 2>&1 ) || rc=$?
spid="$(cat "$HARNESS/serve.pid" 2>/dev/null || true)"
journey_stubs_unset
if [ "$rc" != 0 ]; then badf "S18g: the armed leg must land (rc 0), got $rc: $(cat "$HARNESS/run.out")"; fi
[ -f "$HARNESS/journey.env" ] || badf "S18g: the switch must run the regression set"
glog="$(ls -t "$HARNESS/gateon"/train-gates.*.log 2>/dev/null | head -1)"
if [ -z "$glog" ]; then badf "S18g: the battery left no gate log under its TMPDIR"; fi
grep -q 'validation journeys (regression set on a private lane from this tree)' "$glog" ||
  badf "S18g: the armed gate must boot the private lane: $(cat "$glog" 2>/dev/null)"
grep -q 'journeys leg OFF on this host' "$glog" &&
  badf "S18g: the armed gate must not print the OFF skip line: $(cat "$glog" 2>/dev/null)"
grep -qE '^journeys leg: 1 recipes, [0-9]+s$' "$glog" ||
  badf "S18g: the armed gate must print the receipt: $(cat "$glog" 2>/dev/null)"
grep -q "DONE t_json" "$HARNESS/run.out" || badf "S18g: no landing: $(cat "$HARNESS/run.out")"
if [ -n "$spid" ] && kill -0 "$spid" 2>/dev/null; then badf "S18g: the lane must be killed before the pass exits"; fi
if ls -d "$HARNESS"/gateon/train-journeys.* >/dev/null 2>&1; then
  badf "S18g: the leg's scratch dir must be removed after the run: $(ls -d "$HARNESS"/gateon/train-journeys.*)"
fi

# a fixture webui node suite: package.json (ESM) plus the named files. The hang
# file is written only inside the throwaway fixture - it proves the leg's bound
# and never enters the repo's default webui suite.
fixture_webui() {
  mkdir -p "$REPO/webui/test"
  printf '{"type":"module"}\n' >"$REPO/webui/package.json"
  for f in "$@"; do
    case "$f" in
      hang)
        cat >"$REPO/webui/test/hang.test.ts" <<'HANG'
import { it } from "node:test";
it("hangs forever", async () => {
  await new Promise(() => {});
});
HANG
        ;;
      ok)
        cat >"$REPO/webui/test/ok.test.ts" <<'OK'
import { it } from "node:test";
it("passes", () => {});
OK
        ;;
    esac
  done
  git -C "$REPO" add -A
  git -C "$REPO" commit -qm "test(fixture): webui node suite"
}

# the real gate path (no TRAIN_GATES_CMD) with a webui bound under test
run_webui_gate() {
  rc=0
  ( cd "$REPO" && PATH="$GOBIN_STUB:$PATH" GO_RACE_RC=0 TRAIN_WEBUI_TIMEOUT="$1" \
      "$TRAIN" --no-push >"$HARNESS/run.out" 2>&1 ) || rc=$?
}

echo "== S19a: a hanging webui test reds the leg inside the bound and names the file"
ok

mk_harness
new_board
new_repo
fixture_go_module
go_stub
fixture_webui hang ok
card_branch t_webhang 1100
pre="$(git -C "$REPO" rev-parse dev)"
started="$(date +%s)"
run_webui_gate 2
elapsed=$(( $(date +%s) - started ))
if [ "$rc" != 6 ]; then badf "S19a: a hanging webui test must un-land the batch (rc 6), got $rc: $(cat "$HARNESS/run.out")"; fi
[ "$elapsed" -le 60 ] ||
  badf "S19a: the bound must cut the leg (2s bound, ${elapsed}s elapsed): $(cat "$HARNESS/run.out")"
grep -q "webui node suite (bound 2s)" "$HARNESS/run.out" ||
  badf "S19a: the leg must state its bound: $(cat "$HARNESS/run.out")"
grep -q "webui suite TIMEOUT after 2s - did not finish: test/hang.test.ts" "$HARNESS/run.out" ||
  badf "S19a: the timeout line must name the file that did not finish: $(cat "$HARNESS/run.out")"
[ "$(git -C "$REPO" rev-parse dev)" = "$pre" ] || badf "S19a: dev must be un-landed"
[ "$(status_of t_webhang)" = "ready" ] || badf "S19a: card back to ready, got $(status_of t_webhang)"

echo "== S19b: a green webui suite under the bound lands"
ok

mk_harness
new_board
new_repo
fixture_go_module
go_stub
fixture_webui ok
card_branch t_webok 1110
run_webui_gate 20
if [ "$rc" != 0 ]; then badf "S19b: a green webui suite must land (rc 0), got $rc: $(cat "$HARNESS/run.out")"; fi
grep -q "DONE t_webok" "$HARNESS/run.out" || badf "S19b: no landing: $(cat "$HARNESS/run.out")"
[ -f "$REPO/t_webok.txt" ] || badf "S19b: the card's work must land on dev"
[ "$(status_of t_webok)" = "done" ] || badf "S19b: card stays done, got $(status_of t_webok)"

echo "== S19c: an invalid webui bound reds the leg naming TRAIN_WEBUI_TIMEOUT"
ok

for bad in 0 abc; do
  mk_harness
  new_board
  new_repo
  fixture_go_module
  go_stub
  fixture_webui ok
  card_branch t_webbad 1120
  pre="$(git -C "$REPO" rev-parse dev)"
  run_webui_gate "$bad"
  if [ "$rc" != 6 ]; then badf "S19c ($bad): an invalid bound must un-land the batch (rc 6), got $rc: $(cat "$HARNESS/run.out")"; fi
  grep -q "webui suite: TRAIN_WEBUI_TIMEOUT must be a positive integer in seconds (got '$bad')" "$HARNESS/run.out" ||
    badf "S19c ($bad): the leg must fail naming TRAIN_WEBUI_TIMEOUT: $(cat "$HARNESS/run.out")"
  [ "$(git -C "$REPO" rev-parse dev)" = "$pre" ] || badf "S19c ($bad): dev must be un-landed"
  [ "$(status_of t_webbad)" = "ready" ] || badf "S19c ($bad): card back to ready, got $(status_of t_webbad)"
done

echo ""
echo "train-pass_test: $pass ok, $fail failed"
[ "$fail" -eq 0 ] || exit 1
exit 0