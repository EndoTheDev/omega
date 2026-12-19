#!/bin/bash
# 92-registry-toggles - the skills/tools/agents toggle round-trip journey
# (card t_11f65e89, journey-upkeep follow-up to t_372b9e9a's v0.14.1
# registry-browser).
#
# The registry-browser shipped without a journey recipe; this pins the
# customer-level contract on the skills tab and the /disabled wire:
#
#   a  fold persistence  - a flipped toggle lands in config.yaml's
#                          `disabled:` fold (the lane home the serve
#                          process owns; same key boot reads, Q7's one
#                          write path) and in GET /disabled
#   b  persisted render  - after a page reload the row STILL shows the
#                          off state: the fold on disk drives the render,
#                          not a memory of the click
#   c  refusal           - an unknown-name PUT is refused (404, plain
#                          "refused" text) and persists NOTHING; the
#                          default agent (main home) disable is refused
#                          in the BROWSER with a visible error row
#                          (409 -> .registry-error) instead of a silent
#                          no-op
#   d  re-enable         - the fold entry is gone: config.yaml, the
#                          wire, and the render all agree it is on again
#
# Lane-home scoped by law (the journey suite law): the seed skill is
# written into $OMEGA_HOME/skills/<name>/SKILL.md. Home resolution
# mirrors cmd/omega/home.go: OMEGA_HOME wins, else the exe's directory.
# The nightly runner's master-copy workflow exports OMEGA_BIN only, so
# the recipe derives OMEGA_HOME from it - no machine-specific path.
# Both unset dies loudly. ListSkills
# re-scans per listing, so the
# seed shows up in GET /skills without a restart. Residue-free: the
# cleanup trap deletes the seed dir and, if a red left the fold dirty,
# PUTs the re-enable (an honest no-op when absent).
#
# Drive-by-aria-label (worker-onboarding law): the refs invalidate each
# snapshot; the toggles are clicked by their aria-label state machine
# ("disable X" -> "enable X"). ONE click switches (card t_5051d523: the
# arm/confirm two-step that needed a second click is dead - the first
# click now writes and the aria flips straight to the opposite name).
. "${JROOT:?run must export JROOT}/lib.sh"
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
[ -z "$_pin_hits" ] \
	|| { printf '%s: pipes a writer into grep -q (SIGPIPE under pipefail): %s\n' "${_PIN_SELF##*/}" "$_pin_hits" >&2; exit 1; }


SKILL="jrn-tgl$(date +%d%b%H%M%S | tr 'A-Z' 'a-z')"
GHOST="jrn-ghost-${SKILL#jrn-tgl}"
if [ -z "${OMEGA_HOME:-}" ]; then
  [ -n "${OMEGA_BIN:-}" ] || die "set OMEGA_HOME or OMEGA_BIN to the serving lane home"
  OMEGA_HOME="$(dirname "$OMEGA_BIN")"
fi
CONFIG="$OMEGA_HOME/config/config.yaml"
SKILL_DIR="$OMEGA_HOME/skills/$SKILL"

# disabled_names <kind>: the folded names on the wire, SPACE-joined (empty
# when the wire answers nothing - a miss reads as absent, never as an
# error). The server sorts the names, so the line ENDS with whichever name
# sorts last: callers must match a WHOLE TOKEN, never a prefix or a suffix
# of the line. Card t_a68f59b1 is that defect - the fold round-trip
# asserted the ending-anchored `*"$SKILL"` glob, so a lane whose fold also
# carried a later-sorting name (`learn-skill` beside `jrn-tgl...`) red'd
# "GET /disabled lost the disabled skill" while the wire answered it all
# along, and the row had already rendered the off state from the same read.
disabled_names() {
  curl -s "$JOURNEY_BASE_URL/disabled" | python3 -c '
import json, sys
print(" ".join((json.load(sys.stdin) or {}).get(sys.argv[1], [])))' "$1" 2>/dev/null
}

# fold_has_name <kind> <name>: 0 when the wire's fold carries <name> as a
# whole token (never a substring of a longer name, never a position in the
# line).
fold_has_name() {
  case " $(disabled_names "$1") " in
    *" $2 "*) return 0 ;;
  esac
  return 1
}

# fold_has <name>: non-zero unless config.yaml's `disabled:` fold
# carries the name. Go-yaml writes the flat key list under the fold; a
# bare grep of the whole file would match an unrelated top-level use of
# the name, so the scan stays inside the block (its end = the next
# top-level key).
fold_has() {
  # a missing CONFIG is "fold has no entries" (nothing written yet),
  # not an awk error - fresh runner lanes have no config.yaml until
  # the first toggle write
  [ -f "$CONFIG" ] || return 1
  if awk -v want="$1" '
    fold && found { next }
    /^disabled:/ { fold = 1; next }
    fold && /^[A-Za-z_]/ { fold = 0 }
    fold && $0 ~ "^[[:space:]]*- " want "[[:space:]]*$" { found = 1 }
    END { exit (found ? 0 : 1) }
  ' "$CONFIG"; then
    return 0
  fi
  # Go-yaml node round-trips keep the document's original style: a
  # config.yaml that sits as a bare {} (the all-on rewrite after a
  # re-enable) re-serializes the fold INLINE - {disabled: {skills:
  # [name]}} - and the block scan above cannot read it. Read the flow
  # shape too, scoped to the disabled: stretch of its line.
  python3 - "$CONFIG" "$1" <<'PY'
import re, sys
text = open(sys.argv[1]).read()
want = re.escape(sys.argv[2])
for line in text.splitlines():
    i = line.find("disabled:")
    if i < 0:
        continue
    rest = line[i + len("disabled:"):]
    if re.search(r'[\[{,]\s*"?' + want + r'"?\s*[,}\]]', rest):
        sys.exit(0)
    sys.exit(1)
sys.exit(1)
PY
}

# registry_click <kind-selector> <aria-exact> <aria-starts>: click the
# pane's registry toggle matching the aria state machine once. Prints
# 1 when clicked, 0 when not found.
# Card t_d93864e7: the toggle is the shared TogglePill BUTTON (the MCP
# tab's pill), so the selector is button.registry-toggle - no input, no
# .checked prop to read (the state rides the row's class + the aria).
registry_click() {
  jsq "(()=>{const root=document.querySelectorAll('$1 button.registry-toggle');
    const el=[...root].find(b=>{const l=b.getAttribute('aria-label')||'';
    return l==='$2' || l.startsWith('$3')});
    if(!el){return 0}el.click();return 1})()" 2>&1 | tail -1
}

cleanup() {
  # the fold must never keep a journey name: re-enable (no-op if the
  # fold never learned this name) - the wire answers the fresh lists
  curl -s -X PUT "$JOURNEY_BASE_URL/disabled/skills" \
    -H 'Content-Type: application/json' \
    -d "{\"name\": \"$SKILL\", \"enabled\": true}" >/dev/null 2>&1 || true
  rm -rf "$SKILL_DIR" 2>/dev/null || true
}
trap cleanup EXIT

# A missing config/config.yaml is a LEGAL state before the first
# registry fold write (bootstrapHome seeds only config.yaml.example;
# the server materializes config/config.yaml on the first toggle).
[ -d "$OMEGA_HOME" ] || die "OMEGA_HOME does not exist: $OMEGA_HOME (set OMEGA_HOME to the serving lane's home)"

# --- seed: one known skill on the lane home --------------------------------
mkdir -p "$SKILL_DIR" || die "cannot mkdir $SKILL_DIR (OMEGA_HOME not writable?)"
printf -- '---\nname: %s\ndescription: journey seed - registry toggle round-trip\n---\nbody of %s\n' \
  "$SKILL" "$SKILL" > "$SKILL_DIR/SKILL.md" || die "seed write failed"
step "seeded: $SKILL_DIR"

# ListSkills scans live, but give the lane a couple of seconds to the
# next listing; die on never
i=0
while [ "$i" -lt 40 ]; do
  grep -q "\"$SKILL\"" <<<"$(curl -s "$JOURNEY_BASE_URL/skills")" && break
  sleep 0.5
  i=$((i + 1))
done
grep -q "\"$SKILL\"" <<<"$(curl -s "$JOURNEY_BASE_URL/skills")" || \
  die "seeded skill never showed up in GET /skills"
step "ok: seeded skill in the inventory"

# --- boot: the SPA sees the skills tab as the customer opens it ------------
open_app
js 'localStorage.clear()' >/dev/null 2>&1
ab reload >/dev/null 2>&1
ab wait --load networkidle >/dev/null 2>&1 || true
wait_booted

# the right sidebar (inspector) is open before the tab chip is clicked
side=$(jsq 'document.querySelector(".dock-pane.kind-files")?1:0' 2>/dev/null | tail -1)
if [ "$side" != "1" ]; then
  js 'document.querySelector("[aria-label=\"Toggle right sidebar\"]")?.click()'
  wait_js '(()=>{return document.querySelector(".dock-pane.kind-files")?true:false})()' 5 \
    || die "the right sidebar never opened"
fi

# Tab chips: the sidebar shells are ICON-ONLY strips (t_502b8e81) -
# no .dock-tab-title text, the accessible name rides aria-label. Tab
# matching is by aria-label (text fallback kept for main/bottom chips),
# and the labels are the runtime titles: module dockable.json titles
# override the registry fallback (Skills / Tools / Agents, Title
# Case - 86-dock-round5's rename law voice).
open_tab() {
  local label="$1"
  js "(()=>{const t=[...document.querySelectorAll('.dock-tabbar .dock-tab')].find(e=>{const n=((e.getAttribute('aria-label')||e.textContent||'').trim());return n==='$label'});t&&t.click();return t?1:0})()" >/dev/null
}

open_tab Skills
wait_js '(()=>{return document.querySelector(".skills-list .registry-rows")?true:false})()' 10 \
  || die "the skills tab never rendered rows"
step "ok: skills tab rendered"

# --- the toggle round-trip: off --------------------------------------------
wait_js "(()=>{return [...document.querySelectorAll('.skills-list .registry-row')].some(r=>r.querySelector('.reg-row-name').textContent.trim()==='$SKILL')})()" 10 \
  || die "the seeded skill's row never rendered"
step "ok: seeded row renders"

# ONE click switches (card t_5051d523): "disable X" -> the write lands ->
# the row re-renders as "enable X". No arm state, no confirm click.
# Card t_d92a1f74: the ON row's accessible name carries the consequence of
# the click it offers ("disable X - excluded from the session prompt
# build"), so the ON-state match is fold-aware; the OFF row offers a plain
# "enable X" and stays exact.
clicked=$(registry_click ".skills-list" "disable $SKILL" "disable $SKILL - ")
assert_eq "$clicked" "1" "the single click found the toggle"
wait_js "(()=>{return [...document.querySelectorAll('.skills-list button.registry-toggle')].some(b=>(b.getAttribute('aria-label')||'')==='enable $SKILL')})()" 10 \
  || die "one click did not switch the toggle (row never showed the off state)"

# (a) the fold persists: the wire answers it AND config.yaml owns it
# Card t_a68f59b1: the old shape polled with `*"$SKILL"*` (a token match,
# which found the name) and then RE-READ the wire for the assertion with
# `*"$SKILL"` - an ENDING-anchored glob against a space-joined, sorted
# list, which only matches when the name sorts LAST. A lane whose fold
# also carried `learn-skill` red'd on three train runs while the wire
# answered the name on every read. The poll now KEEPS the one answer it
# read and the assertion grades that answer, with the same whole-token
# match (fold_has_name) every other fold check in this recipe uses.
# Card t_a68f59b1 (harness gap): a red here printed one fact ("lost the
# disabled skill") and left the operator guessing between a refused write,
# a fold that never learned the name, and an optimistic row that flipped
# anyway. It now names the three witnesses in one line: the wire body it
# read (with its status), the row's observed state (aria + off class), and
# the pane's own error line (the row flips from load() while a refused PUT
# renders over it).
fold_wire=""
i=0
while [ "$i" -lt 20 ]; do
  fold_wire=$(disabled_names skills)
  case " $fold_wire " in *" $SKILL "*) break ;; esac
  sleep 0.5
  i=$((i + 1))
done
case " $fold_wire " in
  *" $SKILL "*) ;;
  *)
    row_state=$(jsq "(()=>{
      const r=[...document.querySelectorAll('.skills-list .registry-row')].find(x=>x.querySelector('.reg-row-name').textContent.trim()==='$SKILL');
      if(!r) return 'row-missing';
      const b=r.querySelector('button.registry-toggle');
      return (b?b.getAttribute('aria-label'):'no-pill')+(r.classList.contains('registry-off')?' [off]':' [on]');
    })()" 2>&1 | tail -1 | tr -d '\r"')
    pane_error=$(jsq "(()=>{
      for(const s of ['.skills-list .registry-error','.skills-list .panel-status']){
        const e=document.querySelector(s); if(e&&e.textContent.trim()) return e.textContent.trim();
      }
      return 'none';
    })()" 2>&1 | tail -1 | tr -d '\r"')
    wire_http=$(curl -s -o /dev/null -w '%{http_code}' "$JOURNEY_BASE_URL/disabled")
    die "GET /disabled lost the disabled skill: wire=[$fold_wire] http=$wire_http row=[$row_state] pane-error=[$pane_error]"
    ;;
esac
fold_has "$SKILL" || die "config.yaml disabled: fold does not persist $SKILL"
step "ok: (a) fold persisted on the wire and in config.yaml"

# (b) the persisted fold drives the render: reload, re-open, row off
ab reload >/dev/null 2>&1
ab wait --load networkidle >/dev/null 2>&1 || true
wait_booted
open_tab skills
wait_js "(()=>{const r=[...document.querySelectorAll('.skills-list .registry-row')].find(x=>x.querySelector('.reg-row-name').textContent.trim()==='$SKILL'); const b=r&&r.querySelector('button.registry-toggle'); return !!r&&r.classList.contains('registry-off')&&!!b&&b.getAttribute('aria-label')==='enable $SKILL'})()" 10 \
  || die "after reload the seeded row does not render the persisted off state"
step "ok: (b) reload renders the persisted off state"

# --- (c) refusal: unknown name on the wire (all three registries) ----------
# The tabs only list registry names, so an unknown name has no row to
# click: the refusal surface is the API probe this card mirrors from the
# live check on :8098. NOTHING may persist from it.
for ns in skills tools agents; do
  body=$(curl -s -X PUT "$JOURNEY_BASE_URL/disabled/$ns" \
    -H 'Content-Type: application/json' \
    -d "{\"name\":\"$GHOST\",\"enabled\":false}")
  grep -q "toggle refused" <<<"$body" || \
    die "$ns unknown-name toggle did not answer a visible refusal text: $body"
  code=$(curl -s -o /dev/null -w '%{http_code}' -X PUT "$JOURNEY_BASE_URL/disabled/$ns" \
    -H 'Content-Type: application/json' \
    -d "{\"name\":\"$GHOST\",\"enabled\":false}")
  assert_eq "$code" "404" "$ns unknown-name toggle refused 404"
  if fold_has_name "$ns" "$GHOST"; then die "$ns fold persisted the ghost name (invisible forever)"; fi
  if fold_has "$GHOST"; then die "config.yaml fold persisted the ghost name"; fi
done
step "ok: (c) unknown-name toggles refused 404, nothing persisted"

# (c, visible half) the NO-TOGGLE default agent (card t_db378a0d,
# superseding t_2d8deb8c's locked pill, Endo verbatim "default agent
# does not need to have the toggle at all"). The merged chats list keeps
# the default agent's row with its `main` badge and NO toggle verb in its
# row menu (the registry switch was a roster control, and the roster
# surface is gone); the default's row menu also keeps no Delete. The curl
# must hit the same wall the absent control does.
wait_js '!!document.querySelector(".agentchat-agent[data-agent=\"default\"] .agentchat-row")' 15 \
  || die "the chats list never rendered the default agent row"
# the badge says which row is the default and why it carries no toggle
badge=$(jsq 'document.querySelector(".agentchat-agent[data-agent=\"default\"] .agentchat-main-badge")?.textContent?.trim()||""' 2>&1 | tail -1 | tr -d '"')
assert_eq "$badge" "main" "the default agent row still carries the main tag"
# the row menu carries no toggle verb and no Delete on the locked default
jsq '(() => {const row=document.querySelector(".agentchat-agent[data-agent=\"default\"] .agentchat-row"); if(!row) return 0; const r=row.getBoundingClientRect(); row.dispatchEvent(new MouseEvent("contextmenu",{bubbles:true,cancelable:true,clientX:Math.round(r.x+r.width/2),clientY:Math.round(r.y+r.height/2)})); return 1})()' >/dev/null 2>&1
wait_js '(() => !!document.querySelector(".context-menu.measured"))()' 10 \
  || die "the default agent row's right-click opened no menu"
menu=$(jsq '[...document.querySelectorAll(".context-menu-item .context-menu-label")].map(e=>e.textContent.trim()).join("|")' 2>&1 | tail -1 | tr -d '"')
case "|$menu|" in
  *"|Edit agent|"*) ;;
  *) die "the default agent row menu lost Edit agent: $menu" ;;
esac
case "$menu" in
  *Disable*|*Enable*|*toggle*|*Toggle*|*Delete*) die "the default agent row menu offers a forbidden verb: $menu" ;;
  *) ;;
esac
ab press Escape >/dev/null 2>&1
if ! wait_js '(() => !document.querySelector(".context-menu"))()' 10; then
  die "Escape did not close the agent row menu"
fi
step "ok: (c) the default agent carries NO toggle, the row menu keeps Edit agent, the wire refuses"
# the wire: a curl hits the same wall the absent control does - refusal
# 409, the reason text states the law, nothing persists.
code=$(curl -s -o "$JOURNEY_WORKTMP/omega-jrn-disable-default.$$" -w '%{http_code}' -X PUT "$JOURNEY_BASE_URL/disabled/agents" \
  -H 'Content-Type: application/json' -d '{"name": "default", "enabled": false}')
body=$(cat "$JOURNEY_WORKTMP/omega-jrn-disable-default.$$" 2>/dev/null)
rm -f "$JOURNEY_WORKTMP/omega-jrn-disable-default.$$"
assert_eq "$code" "409" "the default-agent disable PUT is refused 409"
grep -q "cannot be disabled" <<<"$body" || die "the refusal text lost the law: $body"
if fold_has_name agents default; then die "the default agent landed in the fold (refusal bypassed)"; fi
step "ok: (c) the default agent carries NO toggle and the wire refuses the disable"

# --- (d) re-enable clears the fold -----------------------------------------
open_tab Skills
wait_js "(()=>{return [...document.querySelectorAll('.skills-list button.registry-toggle')].some(b=>(b.getAttribute('aria-label')||'')==='enable $SKILL')})()" 10 \
  || die "the skills tab lost the seeded row before the re-enable"
clicked=$(registry_click ".skills-list" "enable $SKILL" "__arm__")
assert_eq "$clicked" "1" "the single re-enable click landed"
wait_js "(()=>{const s=(b)=>{const l=(b&&b.getAttribute('aria-label'))||'';return l==='disable $SKILL'||l.startsWith('disable $SKILL - ')};return [...document.querySelectorAll('.skills-list button.registry-toggle')].some(s)})()" 10 \
  || die "one click did not re-enable (row never back on)"
if fold_has_name skills "$SKILL"; then die "the fold kept the disabled skill after the re-enable: wire=[$(disabled_names skills)]"; fi
fold_has "$SKILL" && die "config.yaml fold kept the disabled skill after the re-enable"
step "ok: (d) re-enable cleared the fold (wire + config.yaml)"

assert_no_console_errors
step "92-registry-toggles GREEN"