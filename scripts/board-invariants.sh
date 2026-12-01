#!/usr/bin/env bash
set -uo pipefail

# board-invariants.sh - the 41 db-check rules as ONE read-only pass. ADVISORY.
#
# The factory skill corpus carries 41 `shape: db-check` rules (the rules
# mechanization census, Phase 2). The tick re-probed them by hand every pass;
# this is the battery: one line per rule, every line derived from the board
# store and the hermes home tree, nothing written, nothing repaired.
#
# Usage:
#     scripts/board-invariants.sh                 # the live project-omega board
#     BOARD_DB=/path/kanban.db scripts/board-invariants.sh
#     bash scripts/board-invariants_test.sh       # fixture proof (no live board)
#
# Environment:
#     BOARD_DB            board store to read (default: the project-omega board
#                         under BOARD_HOME)
#     BOARD_HOME          hermes home (cron registry + profiles live here);
#                         default $LOCALAPPDATA/hermes, else ~/.hermes
#     BOARD_BOARD         board slug when BOARD_DB is unset (default: project-omega)
#     BOARD_MAX_RUNNING_PER_REPO   running-card cap per repo (default 2 - the
#                         factory runs up to two concurrent workers per repo)
#     BOARD_RECENT_DAYS   window for the merge-evidence rules (default 7)
#     BOARD_CRON_PROMPT_MAX   cron prompt length ceiling (default 700)
#
# Output - one line per rule, always 41, then one summary line:
#     BOARD OK <id> <check>
#     BOARD WARNING <id> <check> <detail>
#     BOARD SKIP <id> <check>: <reason>
#     BOARD SUMMARY <n> rules: <ok> ok, <warn> warning, <skip> skip (board: <path>)
#
# Exit code is 0 always: a finding is advisory, a missing input is a SKIP. An
# absent board, a locked board, or a missing table downgrades the rules that
# need it to SKIP - never to a false OK.
#
# Read-only by construction: every connection is `file:...?mode=ro` plus
# `PRAGMA query_only=ON`, so a write raises instead of landing. The test file
# proves it by hashing the fixture before and after a run.
#
# 27 check implementations cover the 41 rows: 14 rows are duplicates of a rule
# already mechanized elsewhere in the corpus (each still gets its own line -
# the receipt has to show all 41). `206` is the composite of 142 + 143.
#
# Where a rule's prose is wider than its machine shape, the check asserts the
# narrow half and the check name says which (e.g. 212 asserts merge-comment
# imagery on cards whose FILES line names webui/ - the greppable trigger).

RULES="142:gate_round_cap 143:finding_tag_vocab 144:cross_round_dup \
173:running_per_repo 189:cron_tick 190:cron_release_driver \
191:cron_triage 192:cron_watchdog 194:review_batch_shape \
206:round_and_tags 212:ui_merge_imagery 213:perf_merge_numbers \
215:own_artifact_order 216:no_subscription_rows 218:settled_not_reparked \
223:workspace_kind_enum 226:files_overlap 250:worktree_running_fields \
251:review_batch_shape 258:report_only_shape 266:verify_seat \
272:no_subscription_rows 277:settled_not_reparked 278:settled_claim_clear \
279:settled_recorded 288:ui_merge_imagery 289:perf_merge_numbers \
290:own_artifact_order 291:no_subscription_rows 293:settled_not_reparked \
298:worktree_running_fields 300:files_overlap 347:verify_seat \
388:cron_prompt_law 473:ui_merge_imagery 474:component_spec \
475:ui_merge_imagery 492:running_per_repo 643:dup_source_id \
852:no_new_bench 95:schema_check"
export RULES

PY=""
for candidate in python3 python; do
  if command -v "$candidate" >/dev/null 2>&1; then PY=$candidate; break; fi
done

if [ -z "$PY" ]; then
  n=0
  for pair in $RULES; do
    n=$((n + 1))
    printf 'BOARD SKIP %s %s: no python3/python on PATH\n' "${pair%%:*}" "${pair#*:}"
  done
  printf 'BOARD SUMMARY %d rules: 0 ok, 0 warning, %d skip (no python)\n' "$n" "$n"
  exit 0
fi

"$PY" - <<'PY'
import glob
import json
import os
import re
import sqlite3
import sys
import time

LIVE = ("running", "ready", "todo", "blocked", "triage")
TERMINAL = ("done", "archived")
ENUM_TAGS = ("important", "nit", "pre-existing")
STRAY_TAGS = ("critical", "major", "minor", "blocker", "blocking", "high",
              "medium", "low", "suggestion", "question")
SEATS = ("main", "operator", "tick", "train")


class Skip(Exception):
    def __init__(self, reason):
        Exception.__init__(self, reason)
        self.reason = reason


def env_int(name, default):
    try:
        return int(os.environ.get(name, "") or default)
    except ValueError:
        return default


def default_home():
    la = os.environ.get("LOCALAPPDATA")
    if la:
        return os.path.join(la, "hermes")
    return os.path.join(os.path.expanduser("~"), ".hermes")


class Ctx(object):
    def __init__(self):
        self.home = os.environ.get("BOARD_HOME") or default_home()
        board = os.environ.get("BOARD_BOARD") or "project-omega"
        self.db = os.environ.get("BOARD_DB") or os.path.join(
            self.home, "kanban", "boards", board, "kanban.db")
        self.now = int(time.time())
        self.recent_days = env_int("BOARD_RECENT_DAYS", 7)
        self._con = None
        self._dead = None
        self._tables = None
        self._tasks = None
        self._comments = None
        self._summaries = None

    @property
    def con(self):
        if self._con is None:
            if self._dead:
                raise Skip(self._dead)
            if not os.path.exists(self.db):
                self._dead = "board db absent: %s" % self.db
                raise Skip(self._dead)
            path = os.path.abspath(self.db).replace("\\", "/")
            try:
                con = sqlite3.connect("file:%s?mode=ro" % path, uri=True, timeout=1.0)
                con.execute("PRAGMA query_only=ON")
                con.execute("SELECT count(*) FROM sqlite_master").fetchone()
            except sqlite3.OperationalError as exc:
                self._dead = "board db unusable: %s" % exc
                raise Skip(self._dead)
            self._con = con
        return self._con

    def close(self):
        if self._con is not None:
            self._con.close()
            self._con = None

    def rows(self, sql, args=()):
        try:
            return self.con.execute(sql, args).fetchall()
        except sqlite3.OperationalError as exc:
            raise Skip("query failed: %s" % exc)

    def tables(self):
        if self._tables is None:
            self._tables = set(r[0] for r in self.rows(
                "SELECT name FROM sqlite_master WHERE type='table'"))
        return self._tables

    def need(self, *names):
        missing = [n for n in names if n not in self.tables()]
        if missing:
            raise Skip("schema missing: %s" % ",".join(missing))

    def cols(self, table):
        try:
            return set(r[1] for r in self.con.execute("PRAGMA table_info(%s)" % table))
        except sqlite3.OperationalError as exc:
            raise Skip("cannot read schema of %s: %s" % (table, exc))

    def tasks(self):
        if self._tasks is None:
            self.need("tasks")
            cols = self.cols("tasks")
            required = ("id", "title", "status", "body", "workspace_kind",
                        "workspace_path", "branch_name")
            missing = [c for c in required if c not in cols]
            if missing:
                raise Skip("tasks lacks column %s" % ",".join(missing))
            optional = ("completed_at", "claim_lock", "claim_expires",
                        "idempotency_key", "last_heartbeat_at")
            picked = list(required) + [c for c in optional if c in cols]
            sql = "SELECT " + ", ".join(
                "coalesce(%s, '')" % c if c in ("body", "workspace_path",
                                                "branch_name") else c
                for c in picked) + " FROM tasks"
            out = {}
            for row in self.rows(sql):
                rec = dict(zip(picked, row))
                out[rec["id"]] = rec
            self._tasks = out
        return self._tasks

    def comments(self):
        if self._comments is None:
            self.need("task_comments")
            out = {}
            for (cid, tid, author, body, created) in self.rows(
                    "SELECT id, task_id, author, coalesce(body,''), created_at"
                    " FROM task_comments ORDER BY id"):
                out.setdefault(tid, []).append(
                    {"id": cid, "author": author, "body": body, "at": created})
            self._comments = out
        return self._comments

    def summaries(self):
        if self._summaries is None:
            self.need("task_runs")
            out = {}
            for (tid, summ) in self.rows(
                    "SELECT task_id, summary FROM task_runs WHERE summary IS NOT NULL"
                    " ORDER BY id"):
                out.setdefault(tid, []).append(summ)
            self._summaries = out
        return self._summaries

    def evidence(self, tid):
        blob = [c["body"] for c in self.comments().get(tid, [])]
        blob.extend(self.summaries().get(tid, []))
        return "\n".join(blob)

    def live(self):
        return [t for t in self.tasks().values() if t["status"] in LIVE]

    def files_tokens(self, body):
        for line in body.splitlines():
            stripped = line.strip()
            if stripped.upper().startswith("FILES"):
                rest = stripped.split(":", 1)[1] if ":" in stripped else stripped
                return rest.split()
        return []


TAG_RE = re.compile(r"^[ \t]*(?:[-*][ \t]+)?\*{0,2}([A-Za-z][A-Za-z-]{2,14})"
                    r"\*{0,2}[ \t]*[:\-]", re.M)
SETTLED_RE = re.compile(r"^[ \t]*\*{0,2}DESIGN SETTLED\b", re.M)
BRANCH_RE = re.compile(r"wt/(t_[0-9a-f]{8})")
CARD_RE = re.compile(r"t_[0-9a-f]{8}")


def tag_lines(body):
    for match in TAG_RE.finditer(body):
        word = match.group(1).lower()
        if word in ENUM_TAGS or word in STRAY_TAGS:
            yield word, body[match.end():match.end() + 80]


def gate_rounds(ctx):
    ctx.need("task_runs")
    bad = [(tid, n) for (tid, n) in ctx.rows(
        "SELECT task_id, count(*) FROM task_runs WHERE status='review'"
        " GROUP BY task_id HAVING count(*) > 3")]
    if not bad:
        return None
    bad.sort(key=lambda x: -x[1])
    return "over the 3-round cap: " + ", ".join("%s=%d" % b for b in bad[:5])


def tag_vocab(ctx):
    bad = []
    for tid, comments in ctx.comments().items():
        for comment in comments:
            for word, _tail in tag_lines(comment["body"]):
                if word in STRAY_TAGS:
                    bad.append("%s@%s" % (word, tid))
    if not bad:
        return None
    return "%d out-of-enum finding tags (%s)" % (len(bad), ", ".join(bad[:5]))


def cross_round_dup(ctx):
    seen = {}
    for tid, comments in ctx.comments().items():
        for comment in comments:
            for word, tail in tag_lines(comment["body"]):
                if word not in ENUM_TAGS:
                    continue
                text = re.sub(r"\W+", " ", tail.lower()).strip()
                if len(text) < 20:
                    continue
                seen.setdefault((tid, word, text), []).append(comment["id"])
    dups = [(k, v) for k, v in seen.items() if len(v) > 1]
    if not dups:
        return None
    sample = ", ".join("%s in %s" % (k[0], k[1]) for k, _v in dups[:3])
    return "%d finding texts repeated across comments (%s)" % (len(dups), sample)


def repo_key(task):
    path = (task["workspace_path"] or "").replace("\\", "/").rstrip("/")
    cut = path.lower().find("/.worktrees/")
    if cut >= 0:
        path = path[:cut]
    if path:
        return path.lower()
    branch = task["branch_name"] or ""
    if "/" in branch:
        return branch.split("/", 1)[0]
    return "unknown"


def running_per_repo(ctx):
    cap = env_int("BOARD_MAX_RUNNING_PER_REPO", 2)
    counts = {}
    for task in ctx.live():
        if task["status"] != "running":
            continue
        counts.setdefault(repo_key(task), []).append(task["id"])
    bad = [(k, v) for k, v in counts.items() if len(v) > cap]
    if not bad:
        return None
    return "; ".join("%s has %d running (cap %d)" % (k, len(v), cap) for k, v in bad[:4])


def cron_jobs(ctx):
    files = [os.path.join(ctx.home, "cron", "jobs.json")]
    files.extend(sorted(glob.glob(os.path.join(ctx.home, "profiles", "*", "cron",
                                               "jobs.json"))))
    present = [f for f in files if os.path.exists(f)]
    if not present:
        raise Skip("no cron registry under %s" % ctx.home)
    jobs = []
    for path in present:
        try:
            with open(path, encoding="utf-8") as handle:
                data = json.load(handle)
        except (OSError, ValueError):
            continue
        batch = data.get("jobs", []) if isinstance(data, dict) else data
        for job in batch or []:
            if isinstance(job, dict):
                jobs.append(job)
    if not jobs:
        raise Skip("cron registries parse to zero jobs")
    return jobs


def cron_job(ctx, name, kind=None):
    jobs = [j for j in cron_jobs(ctx) if (j.get("name") or "") == name]
    if not jobs:
        return "job %s not registered" % name
    job = jobs[0]
    if kind and (job.get("schedule") or {}).get("kind") != kind:
        return "job %s schedule kind is %s, expected %s" % (
            name, (job.get("schedule") or {}).get("kind"), kind)
    if job.get("enabled") is False:
        return "job %s is disabled" % name
    return None


def cron_tick(ctx):
    return cron_job(ctx, "omega-factory", "interval")


def cron_release_driver(ctx):
    return cron_job(ctx, "omega-release-driver")


def cron_triage(ctx):
    return cron_job(ctx, "omega-triage", "cron")


def cron_watchdog(ctx):
    return cron_job(ctx, "omega-nightly-watchdog")


def review_batch_shape(ctx):
    pattern = re.compile(r"^\s*(review|gate|re-review)\b", re.I)
    bad = []
    for task in ctx.live():
        if not pattern.search(task["title"]):
            continue
        problems = []
        if task["workspace_kind"] != "scratch":
            problems.append("workspace_kind=%s" % task["workspace_kind"])
        if not CARD_RE.search(task["body"]):
            problems.append("names no card id")
        if problems:
            bad.append("%s (%s)" % (task["id"], ", ".join(problems)))
    if not bad:
        return None
    return "%d review-shaped cards off shape: %s" % (len(bad), ", ".join(bad[:4]))


def round_and_tags(ctx):
    parts = [p for p in (gate_rounds(ctx), tag_vocab(ctx)) if p]
    return "; ".join(parts) if parts else None


IMG_RE = re.compile(r"screenshot|imagery|\.png|\.jpe?g|capture", re.I)


def ui_merge_imagery(ctx):
    ctx.tasks()
    if "completed_at" not in ctx.cols("tasks"):
        raise Skip("tasks has no completed_at")
    cutoff = ctx.now - ctx.recent_days * 86400
    bad = []
    for task in ctx.tasks().values():
        if task["status"] != "done":
            continue
        if (task.get("completed_at") or 0) <= cutoff:
            continue
        if not any("webui/" in tok for tok in ctx.files_tokens(task["body"])):
            continue
        if not IMG_RE.search(ctx.evidence(task["id"])):
            bad.append(task["id"])
    if not bad:
        return None
    return "%d webui cards closed in %dd with no imagery evidence: %s" % (
        len(bad), ctx.recent_days, ", ".join(bad[:5]))


NUM_RE = re.compile(r"\d+(?:\.\d+)?\s*(?:ms|us|\u00b5s|ns|s|%|MiB|MB|fps)\b")
PERF_RE = re.compile(r"^\s*(?:perf|benchmark|latency)\b", re.I)


def perf_merge_numbers(ctx):
    ctx.tasks()
    if "completed_at" not in ctx.cols("tasks"):
        raise Skip("tasks has no completed_at")
    cutoff = ctx.now - ctx.recent_days * 86400
    bad = []
    for task in ctx.tasks().values():
        if not PERF_RE.search(task["title"]):
            continue
        if task["status"] in ("archived",):
            continue
        if task["status"] == "done" and (task.get("completed_at") or 0) <= cutoff:
            continue
        if not NUM_RE.search(ctx.evidence(task["id"])):
            bad.append(task["id"])
    if not bad:
        return None
    return "%d perf cards with no measured number: %s" % (len(bad), ", ".join(bad[:5]))


def own_artifact_order(ctx):
    latest = {}
    for (tid, summ) in ctx.rows(
            "SELECT task_id, summary FROM task_runs WHERE summary IS NOT NULL"
            " ORDER BY id"):
        latest[tid] = summ
    bad = []
    for tid, summ in latest.items():
        match = BRANCH_RE.search(summ)
        if match and match.group(1) != tid:
            bad.append("%s names wt/%s first" % (tid, match.group(1)))
    if not bad:
        return None
    return "%d handoffs lead with another card's branch: %s" % (
        len(bad), ", ".join(bad[:4]))


def no_subscription_rows(ctx):
    ctx.need("kanban_notify_subs")
    count = ctx.rows("SELECT count(*) FROM kanban_notify_subs")[0][0]
    if not count:
        return None
    return "%d subscription rows (pull-based law: none)" % count


def settled_cards(ctx):
    marked = set()
    for tid, task in ctx.tasks().items():
        if SETTLED_RE.search(task["body"]):
            marked.add(tid)
    for tid, comments in ctx.comments().items():
        if any(SETTLED_RE.search(c["body"]) for c in comments):
            marked.add(tid)
    return marked


def settled_not_reparked(ctx):
    ctx.need("task_events")
    bad = []
    for tid, comments in ctx.comments().items():
        marks = [c["at"] for c in comments if SETTLED_RE.search(c["body"])]
        if not marks:
            continue
        after = ctx.rows(
            "SELECT kind FROM task_events WHERE task_id=? AND created_at > ?"
            " AND kind IN ('promoted','promoted_manual','unblocked','assigned',"
            "'claimed')", (tid, max(marks)))
        if after:
            bad.append("%s %s" % (tid, after[0][0]))
    if not bad:
        return None
    return "%d settled cards were re-queued: %s" % (len(bad), ", ".join(bad[:4]))


def workspace_kind_enum(ctx):
    allowed = ("scratch", "worktree", "dir")
    bad = [(t["id"], t["workspace_kind"]) for t in ctx.live()
           if t["workspace_kind"] not in allowed]
    if not bad:
        return None
    return "%d live cards off the workspace_kind enum: %s" % (
        len(bad), ", ".join("%s=%s" % b for b in bad[:4]))


def files_overlap(ctx):
    owners = {}
    for task in ctx.live():
        for tok in ctx.files_tokens(task["body"]):
            owners.setdefault(tok, set()).add(task["id"])
    bad = [(f, sorted(ids)) for f, ids in owners.items() if len(ids) > 1]
    if not bad:
        return None
    return "%d files claimed by two live cards: %s" % (
        len(bad), "; ".join("%s in %s" % (f, ",".join(ids)) for f, ids in bad[:3]))


def worktree_running_fields(ctx):
    bad = [t["id"] for t in ctx.live()
           if t["status"] == "running" and t["workspace_kind"] == "worktree"
           and (not t["branch_name"] or not t["workspace_path"])]
    if not bad:
        return None
    return "%d running worktree cards without branch/path: %s" % (
        len(bad), ", ".join(bad[:4]))


def report_only_shape(ctx):
    pattern = re.compile(r"^\s*report[- ]only\b", re.I | re.M)
    bad = [t["id"] for t in ctx.live()
           if pattern.search(t["body"]) and t["workspace_kind"] != "scratch"]
    if not bad:
        return None
    return "%d report-only cards holding a workspace: %s" % (len(bad), ", ".join(bad[:4]))


def verify_seat(ctx):
    seats = set(SEATS)
    profiles = glob.glob(os.path.join(ctx.home, "profiles", "*"))
    for path in profiles:
        if os.path.isdir(path):
            seats.add(os.path.basename(path))
    if not os.path.isdir(os.path.join(ctx.home, "profiles")):
        raise Skip("no profiles tree under %s" % ctx.home)
    pattern = re.compile(r"^[ \t]*VERIFY[:\s]+([A-Za-z0-9_-]+)", re.M)
    bad = []
    for task in ctx.live():
        for match in pattern.finditer(task["body"]):
            seat = match.group(1).lower()
            if seat not in seats:
                bad.append("%s names %s" % (task["id"], match.group(1)))
    if not bad:
        return None
    return "%d VERIFY lines name an unknown seat: %s" % (len(bad), ", ".join(bad[:4]))


def settled_claim_clear(ctx):
    ctx.tasks()
    cols = ctx.cols("tasks")
    if "claim_expires" not in cols:
        raise Skip("tasks has no claim_expires")
    holds = dict(ctx.rows(
        "SELECT id, claim_expires FROM tasks WHERE claim_lock IS NOT NULL"))
    bad = [tid for tid in settled_cards(ctx)
           if tid in holds and (holds[tid] or 0) > ctx.now]
    if not bad:
        return None
    return "%d settled cards hold a live claim: %s" % (len(bad), ", ".join(bad[:4]))


def settled_recorded(ctx):
    marked = settled_cards(ctx)
    bad = []
    for tid in marked:
        task = ctx.tasks().get(tid)
        if task is None:
            continue
        comment_marked = any(SETTLED_RE.search(c["body"])
                             for c in ctx.comments().get(tid, []))
        if task["status"] not in TERMINAL and not comment_marked:
            bad.append("%s=%s" % (tid, task["status"]))
    if not bad:
        return None
    return "%d settled cards neither terminal nor comment-marked: %s" % (
        len(bad), ", ".join(bad[:4]))


def cron_prompt_law(ctx):
    limit = env_int("BOARD_CRON_PROMPT_MAX", 700)
    bad = []
    for job in cron_jobs(ctx):
        name = job.get("name") or ""
        if not name.startswith("omega"):
            continue
        prompt = job.get("prompt") or ""
        if not re.search(r"skill", prompt, re.I):
            bad.append("%s names no skill" % name)
        elif len(prompt) > limit:
            bad.append("%s prompt %d chars (limit %d)" % (name, len(prompt), limit))
    if not bad:
        return None
    return "; ".join(bad[:4])


SPEC_RE = re.compile(r"^[ \t]*(?:#+[ \t]*)?\**(ACCEPTANCE|SPEC|DONE WHEN|VERIFY:)", re.I | re.M)


def component_spec(ctx):
    bad = []
    for task in ctx.live():
        if not any("webui/app/components/" in tok
                   for tok in ctx.files_tokens(task["body"])):
            continue
        if not SPEC_RE.search(task["body"]):
            bad.append(task["id"])
    if not bad:
        return None
    return "%d component cards carry no spec/acceptance section: %s" % (
        len(bad), ", ".join(bad[:4]))


def dup_source_id(ctx):
    ctx.tasks()
    if "idempotency_key" not in ctx.cols("tasks"):
        raise Skip("tasks has no idempotency_key")
    bad = ctx.rows(
        "SELECT idempotency_key, count(*) FROM tasks"
        " WHERE idempotency_key IS NOT NULL AND idempotency_key != ''"
        " GROUP BY 1 HAVING count(*) > 1")
    if not bad:
        return None
    return "%d duplicated source ids: %s" % (
        len(bad), ", ".join("%s x%d" % b for b in bad[:4]))


def no_new_bench(ctx):
    pattern = re.compile(r"^\s*bench\b", re.I)
    bad = [t["id"] for t in ctx.live() if pattern.search(t["title"])]
    if not bad:
        return None
    return "%d BENCH-class cards queued after the class retired: %s" % (
        len(bad), ", ".join(bad[:4]))


def schema_check(ctx):
    problems = []
    have = ctx.tables()
    for table in ("tasks", "task_runs", "task_comments", "task_links",
                  "kanban_notify_subs"):
        if table not in have:
            problems.append("no %s table" % table)
    if "task_runs" in have:
        run_cols = ctx.cols("task_runs")
        for want in ("last_heartbeat_at", "started_at", "status"):
            if want not in run_cols:
                problems.append("task_runs lacks %s" % want)
    if "tasks" in have:
        task_cols = ctx.cols("tasks")
        for want in ("id", "status", "workspace_kind"):
            if want not in task_cols:
                problems.append("tasks lacks %s" % want)
    stamps = []
    if "task_runs" in have and "last_heartbeat_at" in ctx.cols("task_runs"):
        stamps += [v for (v,) in ctx.rows(
            "SELECT last_heartbeat_at FROM task_runs"
            " WHERE last_heartbeat_at IS NOT NULL LIMIT 500")]
    if "tasks" in have and "last_heartbeat_at" in ctx.cols("tasks"):
        stamps += [v for (v,) in ctx.rows(
            "SELECT last_heartbeat_at FROM tasks"
            " WHERE last_heartbeat_at IS NOT NULL LIMIT 500")]
    off = [s for s in stamps if not isinstance(s, int) or not 1e8 < s < 1e11]
    if off:
        problems.append("%d heartbeat stamps are not epoch seconds (e.g. %r)"
                        % (len(off), off[0]))
    parts = os.path.abspath(ctx.db).replace("\\", "/").split("/")
    if "profiles" in parts and parts.index("profiles") == len(parts) - 3:
        problems.append("db is the profile-root store, not a board store")
    if problems:
        return "; ".join(problems[:4])
    return None


CHECKS = {
    "gate_round_cap": gate_rounds,
    "finding_tag_vocab": tag_vocab,
    "cross_round_dup": cross_round_dup,
    "running_per_repo": running_per_repo,
    "cron_tick": cron_tick,
    "cron_release_driver": cron_release_driver,
    "cron_triage": cron_triage,
    "cron_watchdog": cron_watchdog,
    "review_batch_shape": review_batch_shape,
    "round_and_tags": round_and_tags,
    "ui_merge_imagery": ui_merge_imagery,
    "perf_merge_numbers": perf_merge_numbers,
    "own_artifact_order": own_artifact_order,
    "no_subscription_rows": no_subscription_rows,
    "settled_not_reparked": settled_not_reparked,
    "workspace_kind_enum": workspace_kind_enum,
    "files_overlap": files_overlap,
    "worktree_running_fields": worktree_running_fields,
    "report_only_shape": report_only_shape,
    "verify_seat": verify_seat,
    "settled_claim_clear": settled_claim_clear,
    "settled_recorded": settled_recorded,
    "cron_prompt_law": cron_prompt_law,
    "component_spec": component_spec,
    "dup_source_id": dup_source_id,
    "no_new_bench": no_new_bench,
    "schema_check": schema_check,
}


def main():
    rules = os.environ.get("RULES", "").split()
    ctx = Ctx()
    ok = warn = skip = 0
    try:
        for pair in rules:
            rid, name = pair.split(":", 1)
            check = CHECKS.get(name)
            if check is None:
                skip += 1
                print("BOARD SKIP %s %s: no implementation" % (rid, name))
                continue
            try:
                detail = check(ctx)
            except Skip as exc:
                skip += 1
                print("BOARD SKIP %s %s: %s" % (rid, name, exc.reason))
            except Exception as exc:
                skip += 1
                print("BOARD SKIP %s %s: check error: %s" % (rid, name, str(exc)[:160]))
            else:
                if detail:
                    warn += 1
                    print("BOARD WARNING %s %s %s" % (rid, name, detail))
                else:
                    ok += 1
                    print("BOARD OK %s %s" % (rid, name))
            sys.stdout.flush()
    finally:
        ctx.close()
    print("BOARD SUMMARY %d rules: %d ok, %d warning, %d skip (board: %s)"
          % (len(rules), ok, warn, skip, ctx.db))


try:
    main()
except Exception as exc:  # a battery never dies mid-receipt
    print("BOARD SUMMARY aborted: %s" % str(exc)[:200])
PY

exit 0
