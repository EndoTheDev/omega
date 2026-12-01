#!/usr/bin/env bash
set -uo pipefail

# rules-liveness.sh - the advisory liveness pass: the B-class probes a silent
# drift breaks first, plus the environment facts the factory law names.
# The table below IS the census: 91 B-class rows (rules-mechanization phase 3)
# plus the env rows. One verdict line per row:
#     LIVE OK <id> <check>
#     LIVE WARNING <id> <check> <detail>
#     LIVE SKIP <id> <reason>
#     LIVE SUMMARY ok=<n> warning=<n> skip=<n>
#
# A row runs only when it carries a probe; every other seed row skips as
# `manual <census shape>: <note>` so the backlog stays countable. A state root
# absent on this host skips its rows with the reason - CI holds none of the
# dev-box state, and a skip is never a false OK. Warnings never change the
# exit code (0); only an unusable table or probe name exits 2.
#
# Usage:
#     scripts/rules-liveness.sh
#
# Environment:
#     LIVENESS_ROOT                 dev checkout (default: the checkout above scripts/)
#     LIVENESS_HERMES_ROOT          hermes state root (default: $HERMES_HOME)
#     LIVENESS_DEV_ROOT             dev lane home (default: the main checkout of LIVENESS_ROOT)
#     LIVENESS_TICK_WINDOW_MINUTES  tick staleness window (default: 40, the watchdog law)
#     LIVENESS_LANE_URL             dev lane health URL (default: http://127.0.0.1:8098/health)
#     LIVENESS_BUNDLE_URL           dev lane base URL (default: http://127.0.0.1:8098)
#     LIVENESS_HTTP_TIMEOUT         loopback HTTP cap in seconds (default: 3)
#     LIVENESS_PYTHON               interpreter for the jobs.json reads

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="${LIVENESS_ROOT:-$(cd "$HERE/.." && pwd)}"
HERMES_ROOT="${LIVENESS_HERMES_ROOT:-${HERMES_HOME:-$HOME/.hermes}}"
TICK_WINDOW_MINUTES="${LIVENESS_TICK_WINDOW_MINUTES:-40}"
LANE_URL="${LIVENESS_LANE_URL:-http://127.0.0.1:8098/health}"
BUNDLE_URL="${LIVENESS_BUNDLE_URL:-http://127.0.0.1:8098}"
HTTP_TIMEOUT="${LIVENESS_HTTP_TIMEOUT:-3}"

# A native interpreter (python3, git) cannot open an MSYS /c/... path.
REPO_ROOT="${REPO_ROOT//\\//}"
HERMES_ROOT="${HERMES_ROOT//\\//}"

# native_path <dir>: the path as the native tools on this host read it.
native_path() { (cd "$1" 2>/dev/null && pwd -W 2>/dev/null) || printf '%s\n' "$1"; }

GIT_ROOT="$(native_path "$REPO_ROOT")"

# A worktree shares the dev checkout's refs but not its lane home (bin/ holds
# the served binary and its log), so the lane rows read the main checkout.
DEV_ROOT="${LIVENESS_DEV_ROOT:-}"
if [ -z "$DEV_ROOT" ]; then
  common="$(git -C "$GIT_ROOT" rev-parse --git-common-dir 2>/dev/null || true)"
  case "$common" in
    '') DEV_ROOT="$REPO_ROOT" ;;
    /* | [A-Za-z]:*) DEV_ROOT="$(native_path "$(dirname "$common")")" ;;
    *) DEV_ROOT="$(native_path "$(dirname "$GIT_ROOT/$common")")" ;;
  esac
fi
DEV_ROOT="${DEV_ROOT//\\//}"

# HERMES_HOME names the running profile on some hosts; the profile dir keeps
# its own cron/ and kanban.db, so the hermes root is the nearest of the
# candidate, its parent and its grandparent that holds profiles/.
for ancestor in "$HERMES_ROOT" "$(dirname "$HERMES_ROOT")" "$(dirname "$(dirname "$HERMES_ROOT")")"; do
  if [ -d "$ancestor/profiles" ]; then
    HERMES_ROOT="$ancestor"
    break
  fi
done

PY=""
for cand in "${LIVENESS_PYTHON:-}" python3 python; do
  [ -n "$cand" ] || continue
  if command -v "$cand" >/dev/null 2>&1; then
    PY="$(command -v "$cand")"
    break
  fi
done

ok=0
warn=0
skip=0
detail=""
skip_reason=""
CRON_ROWS=""

skip_row() {
  skip=$((skip + 1))
  echo "LIVE SKIP $id $1"
}

# root_usable <kind>: a root only counts when it holds the state it is named
# for; a bare directory must read as absent, not as a pile of missing files.
root_usable() {
  case "$1" in
    hermes)
      [ -d "$HERMES_ROOT" ] &&
        { [ -d "$HERMES_ROOT/cron" ] || [ -d "$HERMES_ROOT/profiles" ] || [ -d "$HERMES_ROOT/kanban" ]; }
      ;;
    dev)
      [ -d "$DEV_ROOT" ] && { [ -d "$DEV_ROOT/bin" ] || [ -d "$DEV_ROOT/.git" ]; }
      ;;
  esac
}

# cron_facts: job_id, file, name, skills, enabled, prompt length, last delivery
# error, one tab-separated line per job, into CRON_ROWS. A file that will not
# parse prints a ! row so the prompt row can name it.
cron_facts() {
  [ -n "$PY" ] || {
    skip_reason="no python3/python for the jobs.json reads"
    return 3
  }
  CRON_ROWS="$("$PY" - "$(native_path "$HERMES_ROOT")" 2>/dev/null <<'PY'
import glob, json, os, sys

SEP = "\t"


def cell(value):
    # IFS tab read collapses empty fields, so an empty cell is always "-".
    text = str(value).replace("\t", " ").replace("\n", " ").strip()
    return text or "-"


root = sys.argv[1]
candidates = [os.path.join(root, "cron", "jobs.json")]
candidates += sorted(glob.glob(os.path.join(root, "profiles", "*", "cron", "jobs.json")))
found = False
for path in candidates:
    if not os.path.isfile(path):
        continue
    try:
        doc = json.load(open(path, encoding="utf-8"))
    except (OSError, ValueError):
        print(SEP.join(["!", cell(path), "unreadable jobs.json"]))
        continue
    jobs = doc.get("jobs", doc) if isinstance(doc, dict) else doc
    if isinstance(jobs, dict):
        pairs = list(jobs.items())
    elif isinstance(jobs, list):
        pairs = [(j.get("id", "?"), j) for j in jobs]
    else:
        pairs = []
    for jid, job in pairs:
        if not isinstance(job, dict):
            continue
        found = True
        prompt = job.get("prompt")
        if not isinstance(prompt, str):
            prompt = job.get("message") if isinstance(job.get("message"), str) else ""
        skills = job.get("skills") or []
        skills = ",".join(str(s) for s in skills) if isinstance(skills, list) else str(skills)
        print(SEP.join([
            cell(jid),
            cell(path),
            cell(job.get("name", "")),
            cell(skills),
            "true" if job.get("enabled", True) else "false",
            str(len(prompt)),
            cell(job.get("last_delivery_error") or "")[:120],
            "false" if job.get("no_agent") or job.get("script") or job.get("monitor_script") else "true",
        ]))
if not found:
    sys.exit(1)
PY
)"
  local rc=$?
  CRON_ROWS="${CRON_ROWS//$'\r'/}"
  if [ "$rc" -ne 0 ] && [ -z "$CRON_ROWS" ]; then
    skip_reason="no cron state under $HERMES_ROOT"
    return 3
  fi
  return 0
}

# cron_row <id>: the facts line for one job id, empty when the id is gone.
cron_row() {
  printf '%s\n' "$CRON_ROWS" | awk -F'\t' -v id="$1" '$1 == id { print; exit }'
}

# shape_cron_prompt: a job that runs an agent turn needs a prompt; a script or
# no_agent job has none by design (the drift this catches is a one-character
# prompt, a law piped through the wrong CLI flag).
shape_cron_prompt() {
  cron_facts || return $?
  local bad="" jid jfile jskills jenabled plen jerr jagent
  while IFS=$'\t' read -r jid jfile _ jskills jenabled plen jerr jagent; do
    [ -n "$jid" ] || continue
    case "$jid" in
      '!') bad="${bad:+$bad; }unreadable: $jfile" ;;
      *)
        [ "$jagent" = "true" ] || continue
        if [ "${plen:-0}" -le 1 ]; then
          bad="${bad:+$bad; }$jid (${plen} char)"
        fi
        ;;
    esac
  done <<<"$CRON_ROWS"
  [ -z "$bad" ] && return 0
  detail="prompt too short: $bad"
  return 1
}

shape_cron_jobs() {
  local mode=$1 ids=$2 id row shown
  local jid jfile jskills jenabled jerr jagent
  local bad=""
  cron_facts || return $?
  for id in $ids; do
    row="$(cron_row "$id")"
    if [ -z "$row" ]; then
      bad="${bad:+$bad; }$id missing from every jobs.json"
      continue
    fi
    IFS=$'\t' read -r jid jfile _ jskills jenabled _ jerr jagent <<<"$row"
    case "$mode" in
      skill)
        shown="$jskills"
        [ "$shown" = "-" ] && shown="none"
        case ",$jskills," in
          *",factory,"*) ;;
          *) bad="${bad:+$bad; }$id skills: $shown" ;;
        esac
        ;;
      state)
        [ "$jenabled" = "true" ] || bad="${bad:+$bad; }$id disabled"
        [ "$jerr" = "-" ] || bad="${bad:+$bad; }$id last delivery error: $jerr"
        ;;
    esac
  done
  [ -z "$bad" ] && return 0
  detail="$bad"
  return 1
}

shape_law_file() {
  [ -f "$HERMES_ROOT/$1" ] && return 0
  detail="missing: $1"
  return 1
}

# The watchdog law carries its own liveness check; the pass pins both halves of
# it (the log it reads and the window it uses).
shape_law_line() {
  local f="$HERMES_ROOT/$1" missing=""
  if [ ! -f "$f" ]; then
    skip_reason="law file absent: $1"
    return 3
  fi
  grep -qF -- 'factory-tick.log' "$f" || missing="factory-tick.log"
  grep -qF -- '40 minutes' "$f" || missing="${missing:+$missing, }40 minutes"
  [ -z "$missing" ] && return 0
  detail="liveness line missing: $missing"
  return 1
}

shape_hermes_path() { shape_path "$HERMES_ROOT" "$1"; }
shape_dev_path() { shape_path "$DEV_ROOT" "$1"; }

shape_path() {
  local root=$1 rel=$2 m
  local -a hits=()
  for m in "$root"/$rel; do
    [ -e "$m" ] && hits+=("$m")
  done
  [ "${#hits[@]}" -gt 0 ] && return 0
  detail="missing: $rel"
  return 1
}

# shape_tick_fresh <log>: the newest `==== <timestamp> tick` header within the
# watchdog window - the same read the watchdog law makes by hand.
shape_tick_fresh() {
  local log="$HERMES_ROOT/$1" stamp epoch now age
  if [ ! -f "$log" ]; then
    skip_reason="tick log absent: $1"
    return 3
  fi
  stamp="$(awk '/^==== [0-9][0-9][0-9][0-9]-/ { last = $2 } END { if (last != "") print last }' "$log" 2>/dev/null)"
  if [ -z "$stamp" ]; then
    detail="no tick header in $1"
    return 1
  fi
  epoch="$(date -d "$stamp" +%s 2>/dev/null)" || epoch=""
  if [ -z "$epoch" ]; then
    skip_reason="cannot parse a tick timestamp on this host: $stamp"
    return 3
  fi
  now="$(date +%s)"
  age=$(((now - epoch) / 60))
  if [ "$age" -gt "$TICK_WINDOW_MINUTES" ]; then
    detail="newest tick header is ${age} min old (window ${TICK_WINDOW_MINUTES}): $stamp"
    return 1
  fi
  return 0
}

# shape_git_ancestry <a> <b>: a's history is contained in b's.
shape_git_ancestry() {
  local a b rc
  read -r a b <<<"$1"
  git -C "$GIT_ROOT" rev-parse --verify --quiet "$a" >/dev/null 2>&1 || {
    skip_reason="ref absent: $a"
    return 3
  }
  git -C "$GIT_ROOT" rev-parse --verify --quiet "$b" >/dev/null 2>&1 || {
    skip_reason="ref absent: $b"
    return 3
  }
  git -C "$GIT_ROOT" merge-base --is-ancestor "$a" "$b" 2>/dev/null
  rc=$?
  [ "$rc" -eq 0 ] && return 0
  if [ "$rc" -eq 1 ]; then
    detail="$a is not an ancestor of $b"
    return 1
  fi
  skip_reason="git could not answer in $REPO_ROOT"
  return 3
}

shape_git_sync() {
  local local_ref remote_ref ahead
  read -r local_ref remote_ref <<<"$1"
  git -C "$GIT_ROOT" rev-parse --verify --quiet "$local_ref" >/dev/null 2>&1 || {
    skip_reason="ref absent: $local_ref"
    return 3
  }
  git -C "$GIT_ROOT" rev-parse --verify --quiet "$remote_ref" >/dev/null 2>&1 || {
    skip_reason="ref absent: $remote_ref"
    return 3
  }
  ahead="$(git -C "$GIT_ROOT" rev-list --count "$remote_ref..$local_ref" 2>/dev/null)" || ahead=""
  if [ -z "$ahead" ]; then
    skip_reason="git could not count $local_ref..$remote_ref"
    return 3
  fi
  [ "$ahead" -eq 0 ] && return 0
  detail="$local_ref is $ahead commit(s) ahead of $remote_ref (unpushed)"
  return 1
}

# shape_lane_health <ref>: the served lane's version carries the ref's tip. A
# bare `dev` version is the unstamped-build signature, not a fresh lane.
shape_lane_health() {
  local ref=$1 body ver status tip
  body="$(curl -s -m "$HTTP_TIMEOUT" "$LANE_URL" 2>/dev/null)"
  if [ -z "$body" ]; then
    skip_reason="no answer from $LANE_URL in ${HTTP_TIMEOUT}s"
    return 3
  fi
  ver="$(printf '%s' "$body" | sed -n 's/.*"version"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p')"
  status="$(printf '%s' "$body" | sed -n 's/.*"status"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p')"
  tip="$(git -C "$GIT_ROOT" rev-parse --short=8 "$ref" 2>/dev/null)"
  if [ -z "$tip" ]; then
    skip_reason="ref absent: $ref"
    return 3
  fi
  if [ -n "$status" ] && [ "$status" != "ok" ]; then
    detail="lane health status $status"
    return 1
  fi
  if [ -z "$ver" ]; then
    detail="lane answered without a version field"
    return 1
  fi
  case "$ver" in
    *"$tip"*) return 0 ;;
  esac
  if [ "$ver" = "dev" ]; then
    detail="lane serves an unstamped build, $ref tip is $tip"
    return 1
  fi
  detail="lane serves $ver, $ref tip is $tip"
  return 1
}

shape_http_bundle() {
  local body url="${BUNDLE_URL}$1"
  body="$(curl -s -m "$HTTP_TIMEOUT" "$url" 2>/dev/null)"
  if [ -z "$body" ]; then
    skip_reason="no answer from $url in ${HTTP_TIMEOUT}s"
    return 3
  fi
  if printf '%s' "$body" | grep -q -F -e '<<<<<<<' -e '>>>>>>>'; then
    detail="conflict markers in the served page"
    return 1
  fi
  return 0
}

# The table is id, corpus, source, shape, check, probe, subject, note; corpus
# and source are census provenance (the tests pin the split), so the run skips
# them.
while IFS=$'\t' read -r id _ _ shape check probe subject note; do
  case "$id" in '' | '#'*) continue ;; esac
  detail=""
  skip_reason=""

  case "$probe" in
    -)
      skip_row "manual $shape: $note"
      continue
      ;;
    cron-prompt | cron-skill | cron-state | law-file | law-line | hermes-path | tick-fresh)
      if ! root_usable hermes; then
        skip_row "hermes state root absent on this host: $HERMES_ROOT"
        continue
      fi
      ;;
    dev-path)
      if ! root_usable dev; then
        skip_row "dev checkout absent on this host: $DEV_ROOT"
        continue
      fi
      ;;
    git-ancestry | git-sync)
      if ! git -C "$GIT_ROOT" rev-parse --git-dir >/dev/null 2>&1; then
        skip_row "no git checkout at $REPO_ROOT"
        continue
      fi
      ;;
  esac

  rc=0
  case "$probe" in
    cron-prompt) shape_cron_prompt || rc=$? ;;
    cron-skill) shape_cron_jobs skill "$subject" || rc=$? ;;
    cron-state) shape_cron_jobs state "$subject" || rc=$? ;;
    law-file) shape_law_file "$subject" || rc=$? ;;
    law-line) shape_law_line "$subject" || rc=$? ;;
    hermes-path) shape_hermes_path "$subject" || rc=$? ;;
    dev-path) shape_dev_path "$subject" || rc=$? ;;
    tick-fresh) shape_tick_fresh "$subject" || rc=$? ;;
    git-ancestry) shape_git_ancestry "$subject" || rc=$? ;;
    git-sync) shape_git_sync "$subject" || rc=$? ;;
    lane-health) shape_lane_health "$subject" || rc=$? ;;
    http-bundle) shape_http_bundle "$subject" || rc=$? ;;
    *)
      echo "rules liveness: row $id names unknown probe '$probe'" >&2
      exit 2
      ;;
  esac

  case "$rc" in
    0)
      ok=$((ok + 1))
      echo "LIVE OK $id $check"
      ;;
    1)
      warn=$((warn + 1))
      echo "LIVE WARNING $id $check ${detail:0:180}"
      ;;
    *)
      skip_row "${skip_reason:-not checkable on this host}"
      ;;
  esac
done <<'LIVE_ROWS'
env-cron-prompt	env	cron/jobs.json	-	every agent-run cron job's prompt is longer than one character	cron-prompt	-	a single-character prompt is a law piped through the wrong CLI flag
env-cron-skill	env	heartbeat-nightly-watchdog.md	-	the law-named jobs carry the factory skill	cron-skill	663f72e532a0 9e0ed45f4660 437c3c649235 f18267b9d914	the watchdog and the factory lane jobs ride the factory skill
env-watchdog-law	env	heartbeat-nightly-watchdog.md	-	the watchdog law file exists	law-file	skills/devops/factory/references/heartbeat-nightly-watchdog.md	the watchdog is the only independent catch for a wedged tick
env-watchdog-liveness	env	heartbeat-nightly-watchdog.md	-	the watchdog law carries its liveness line	law-line	skills/devops/factory/references/heartbeat-nightly-watchdog.md	newest tick header older than 40 minutes = speak
env-board-db	env	kanban.db	-	the board DB exists	hermes-path	kanban/boards/project-omega/kanban.db	dispatch and claim locks live in this DB
env-tick-log	env	factory-tick.log	-	the tick log exists	hermes-path	kanban/boards/project-omega/logs/factory-tick.log	the tick's only durable report
env-dev-binary	env	bin/omega	-	the dev lane binary exists	dev-path	bin/omega*	the :8098 lane serves this build
env-dev-log	env	bin/omega.log	-	the dev lane log exists	dev-path	bin/omega.log	the lane's own log
125	factory	AGENTS.md	probe-port-binding	listen address loopback probe	-	-	default bind address live check
132	factory	AGENTS.md	probe-registry	live tool registry merge probe	-	-	runtime merge asserted
140	factory	AGENTS.md	probe-trust-resolution	nearest-directory trust probe	-	-	trust-unit semantics verified at runtime
160	factory	SKILL.md (omega-factory)	probe-log	tick log entry per pass	tick-fresh	kanban/boards/project-omega/logs/factory-tick.log	full-report-per-pass log check
168	factory	SKILL.md (omega-factory)	probe-process	leaked Hermes process sweep	-	-	kill-orphaned sweep at tick bounds
169	factory	SKILL.md (omega-factory)	probe-git-ancestry	master within dev history probe	git-ancestry	origin/master origin/dev	workflow default-branch clause config-checkable
176	factory	SKILL.md (omega-factory)	probe-board-state	gated child with done parent sweep	-	-	un-gate fires on parent done
177	factory	SKILL.md (omega-factory)	probe-board-state	parked card with done parent promoted	-	-	park is status not latch
198	factory	SKILL.md (omega-factory)	probe-lane-health	lane health names fix merge	-	-	approval is symptom only
199	factory	SKILL.md (omega-factory)	probe-lane-health	served lane current vs merge	lane-health	dev	stale-lane check before reopen
200	factory	SKILL.md (omega-factory)	probe-event-log	reopen has post-completion event	-	-	respawn guard event requirement
201	factory	SKILL.md (omega-factory)	probe-fault-injection	test fails when behavior restored	-	-	teeth probe is runnable
204	factory	SKILL.md (omega-factory)	probe-suppression-checker	suppression points to live checker	-	-	checker existence and run
210	factory	SKILL.md (omega-factory)	probe-board-state	first-send side effect exists query	-	-	idempotency board check
214	factory	SKILL.md (omega-factory)	probe-log	no journeys run in card verify	-	-	suite ban on this host
238	factory	SKILL.md (omega-factory)	probe-liveness	executions.db current pass row	-	-	registry is ground truth
253	factory	references/card-authorship.md	probe-board-run	active review claim present	-	-	tool precondition is live run state
273	factory	references/card-authorship.md	probe-git	local dev equals origin dev	git-sync	dev origin/dev	unpushed commit poisons tick push
286	factory	references/card-authorship.md	probe-board-state	first-send side effect exists	-	-	dup of SKILL.md idempotency rule
311	factory	references/dispatch-law.md	probe-board-state	concurrent running cards cap census	-	-	cap value lives in SKILL.md one-home
351	factory	references/platform-quirks.md	probe-write-guard	cron write-guard blocks approver	-	-	response is procedure
352	factory	references/platform-quirks.md	probe-cli-hazard	show trips source update probe	-	-	avoidance is procedure
353	factory	references/platform-quirks.md	probe-approval-flag	restart verb flags approval	-	-	guard behavior probe
354	factory	references/platform-quirks.md	probe-approval-flag	python3 -c flagged dangerous	-	-	guard behavior probe
355	factory	references/platform-quirks.md	probe-shell	MSYS mangles powershell strings	-	-	shell behavior probe
358	factory	references/platform-quirks.md	probe-cli	comment positional-arg contract	-	-	CLI arg contract probe
359	factory	references/platform-quirks.md	probe-guard	guard refuses db-path literals	-	-	guard behavior probe
360	factory	references/platform-quirks.md	probe-shell	heredoc apostrophe truncation probe	-	-	shell behavior probe
372	factory	references/platform-quirks.md	probe-port-binding	orphan nuxt dev holds port	-	-	leaked serve port check
375	factory	references/platform-quirks.md	probe-path-resolution	tmp fixture resolution probe	-	-	native vs MSYS path divergence
384	factory	references/platform-quirks.md	probe-git	tag refspec to branch rejected	-	-	deterministic git behavior
387	factory	references/platform-quirks.md	probe-cron-state	cron job paused state query	cron-state	663f72e532a0 9e0ed45f4660 437c3c649235 f18267b9d914	last_delivery_error check
399	factory	references/release-and-nightly.md	probe-git	origin ref has tip before dispatch	-	-	workflow_dispatch resolves origin
400	factory	references/release-and-nightly.md	probe-run-tag	red nightly has no tag	-	-	suite owns the gate
403	factory	references/release-and-nightly.md	probe-git-tags	nightly tag presence ls-remote	-	-	tag as outcome proxy
407	factory	references/release-and-nightly.md	probe-git-ancestry	master within dev history	git-ancestry	origin/master origin/dev	dup of SKILL.md bootstrap law
412	factory	references/release-announcements.md	probe-discord-post	release triggers discord post	-	-	auto-post pipeline probe
423	factory	references/release-gate.md	probe-git-tip	dev tip unchanged before tag	-	-	re-check at ff+tag time
433	factory	references/release.md	probe-git-log	doc fixes single-commit check	-	-	one commit on dev
434	factory	references/release.md	probe-board-drain	board empty trigger query	-	-	trigger machine-checkable by design
436	factory	references/release.md	probe-board-state	board empty before stable tag	-	-	wave completeness gates tag
440	factory	references/release.md	probe-board-drain	board empty trigger query	-	-	dup of standing-order rule
455	factory	references/report-routing.md	probe-nightly-dispatch	no nightly tag implies dispatch	-	-	bootstrap re-dispatch check
483	factory	references/standing-rules-caselaw.md	probe-log	tick log entry per pass	-	-	dup of exceptions-only rule
490	factory	references/standing-rules-caselaw.md	probe-process	leaked process sweep	-	-	dup; twice-per-tick cleanup
491	factory	references/standing-rules-caselaw.md	probe-git-ancestry	master within dev history	git-ancestry	origin/master origin/dev	dup; bootstrap law
502	factory	references/standing-rules-caselaw.md	probe-log	full report per pass	-	-	dup; exceptions-only law
509	factory	references/standing-rules-caselaw.md	probe-process	start and end process sweep	-	-	dup; cleanup twice
513	factory	references/standing-rules-caselaw.md	probe-board-state	gated child with done parent	-	-	dup; gate on status
514	factory	references/standing-rules-caselaw.md	probe-board-state	parked with done parent promoted	-	-	dup; park is status
522	factory	references/standing-rules-caselaw.md	probe-board-state	concurrent runs cap census	-	-	dup; seat cap
527	factory	references/webui-merge-lessons.md	probe-http	conflict markers in served UI	http-bundle	/	poisoned-bundle live probe
535	factory	references/write-guard-shapes.md	probe-git-status	worktree dirty-state sweep	-	-	no uncommitted guard edits in worktrees
564	vault	context-arc	probe-model-switch-dialog-options	dialog three-options probe	-	-	UI behavior probe once shipped
566	vault	context-arc	probe-preamble-format	preamble idle-silence probe	-	-	UI format plus silence, probe once shipped
568	vault	context-arc	probe-search-index-rebuild	derived-index rebuild probe	-	-	JSONL source of truth, rebuildable index
602	vault	factory-flow	probe-verdict-tool-advisory	advisory-only verdict tool probe	-	-	no payload execution, probe once shipped
603	vault	factory-flow	probe-trust-module-removable	trust module removability proof	-	-	removal needs build plus runtime proof
641	vault	migrate-arc	probe-source-home-unchanged	source home checksum probe	-	-	copy-not-move verified by checksums
642	vault	migrate-arc	probe-migration-readback	migration read-back probe	-	-	guard behavior needs a migration run
644	vault	migrate-arc	probe-delta-sync	delta-sync re-run probe	-	-	re-run shows only what is new
645	vault	migrate-arc	probe-scope-isolation	per-scope isolation probe	-	-	one scope failing spares others
793	vault	omega-summary	probe-agent-home-isolation	agent home plus wake probe	-	-	home-dir shape grep-able; wake runtime
794	vault	omega-summary	probe-lane-ports	lane port and unit probe	-	-	prod 8099 dev 8098 live state
839	vault	omega-todo	probe-merge-follows-approval	merge-on-approval probe	-	-	merger machinery behavior once shipped
843	vault	omega-todo	probe-canvas-visit-grammar	visit grammar UI probe	-	-	close always returns home, once shipped
844	vault	omega-todo	probe-git-harness	git harness path probe	-	-	WSL git banned; binary path check
845	vault	omega-todo	probe-done-card-husks	worktree husk sweep	-	-	done cards leave no worktree or branch
846	vault	omega-todo	probe-agents-tab-semantics	agents tab semantics probe	-	-	UI semantics once shipped
850	vault	omega-todo	probe-concurrent-cap	3+1 cap probe	-	-	superseded 2026-11-20 by 1+1 ruling
851	vault	omega-todo	probe-concurrent-cap	1+1 cap probe	-	-	one-home law: cap lives in SKILL.md
858	vault	omega	probe-linear-history	linear history probe	-	-	inventory; history plus module path checkable
860	vault	omega	probe-prod-install	installed instance probe	-	-	home, PATH, unit live state
862	vault	omega	probe-persistence-reload	reload matches live probe	-	-	persistence order runtime behavior
866	vault	omega	probe-branch-sync	dev equals origin/dev probe	-	-	dated git state snapshot
945	vault	settings-vscode-parity	probe-settings-search-scope	search scope probe	-	-	searches selected scope only
951	vault	jobs-surface	probe-call-response-pairing	one response per call probe	-	-	needs runtime instrumentation
952	vault	jobs-surface	probe-ack-payload	background-ack payload probe	-	-	identity plus guidance, once shipped
953	vault	jobs-surface	probe-attributed-wake	attributed wake probe	-	-	behavior once shipped
954	vault	jobs-surface	probe-wake-batching	batched wakes probe	-	-	multiple results ride one wake
955	vault	jobs-surface	probe-turn-continuation	turn continues after flip probe	-	-	behavior once shipped
957	vault	jobs-surface	probe-resource-keyed-parallelism	resource-keyed parallelism probe	-	-	behavior once shipped
958	vault	jobs-surface	probe-no-dropped-calls	never drop a call probe	-	-	truth class, runtime behavior
962	vault	kanban-card-polish	probe-running-heartbeat-chip	running heartbeat chip probe	-	-	UI probe; data verified live
967	vault	prompt-cache-economics	probe-volatile-tail	volatile tail placement probe	-	-	prompt structure once shipped
996	vault	updater-arc	probe-rollback-snapshots	rollback snapshot files probe	-	-	snapshots appear at finalize, once shipped
997	vault	updater-arc	probe-dev-lane-update	dev lane no self-update probe	-	-	scope: release-managed installs only
998	vault	updater-arc	probe-updates-surface	updates settings surface probe	-	-	UI surface once shipped
80	profile	MEMORY.md	probe-cli-flags	omega update flag probe	-	-	run omega update help; assert --yes exists
91	profile	MEMORY.md	probe-remote-repo	omega GitHub repo state probe	-	-	public, MIT, default master via gh; dev-to-master flow is conduct
93	profile	MEMORY.md	probe-http-api	keyless API response probe	-	-	ipapi.is and Open-Meteo return stated fields keyless
LIVE_ROWS

echo "LIVE SUMMARY ok=$ok warning=$warn skip=$skip"
exit 0
