#!/bin/bash
# 110-settings-scopes - the settings of one agent left the settings page: the page
# carries no scope tab and shows no value of an agent, and the wire still hands the
# agent form its scopes.
#
# The witness (the settings page end state, minus the scope tabs):
#   wire     - GET /settings still carries one scope per agent home, with the
#              overridden flags the agent form reads (the page never renders them).
#   notabs   - the pane renders no scope strip and no content head: no
#              .settings-scopes, no .settings-content-head, no tablist in settings.
#   omega    - the column keeps the four omega groups and one row Modules; no row is
#              named after the seeded agent.
#   novalues - the page shows no value of an agent: the provider module's options
#              carry no model name row and no serving provider row, the System >
#              Runtime page carries no max turns row, and the column search lists
#              no provider.model_name hit.
#   kept     - the omega-wide knobs of those pages still render (provider.instances
#              on the provider page, http timeout on the runtime page).
#
# Residue-free: the seeded home carries the jrn- prefix, so the suite's
# own reaper (cleanup_journey_residue, card t_a99ffcd7) owns it; the EXIT
# trap also removes it directly in case this recipe dies mid-way.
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


runtag=$(date +%d%H%M%S)
AGENT="jrn-${runtag}-scope"

# the lane home: OMEGA_HOME wins, else derived from OMEGA_BIN - the same
# contract as 60-settings-themes and 92-registry-toggles. Both unset dies
# loudly rather than seeding into a guess.
if [ -z "${OMEGA_HOME:-}" ]; then
  [ -n "${OMEGA_BIN:-}" ] || die "set OMEGA_HOME or OMEGA_BIN to the serving lane home"
  OMEGA_HOME="$(dirname "$OMEGA_BIN")"
fi
SEED_DIR="$OMEGA_HOME/agents/$AGENT"

cleanup_seed() {
  case "${SEED_DIR:-}" in
    */agents/jrn-*) rm -rf "$SEED_DIR" ;;
    *) : ;;
  esac
}
trap 'cleanup_seed; cleanup_journey_residue' EXIT

plain() { tr -d '"'; }

# --- seed: one agent home whose layer names exactly two of the four knobs ----
mkdir -p "$SEED_DIR/config"
cat > "$SEED_DIR/config/config.yaml" <<YAML
# (journey) settings scope seed - a layer that names two of the four knobs
description: journey scope helper
provider:
  model_name: jrn-model-7b
YAML
[ -f "$SEED_DIR/config/config.yaml" ] || die "seed layer file never landed"
step "ok: seeded agent home $SEED_DIR"

# --- wire: the scope slice still rides GET /settings for the agent form ------
poll_http "$JOURNEY_BASE_URL/settings" "\"name\":\"$AGENT\"" 10 \
  || die "GET /settings never carried the scope $AGENT (the agent form reads it)"
wire=$(curl -s "$JOURNEY_BASE_URL/settings")
grep -q "\"name\":\"$AGENT\"" <<<"$wire" || die "GET /settings carries no scope $AGENT: $(printf '%s' "$wire" | head -c 400)"
ovr=$(printf '%s' "$wire" | AGENT="$AGENT" python3 -c '
import json, os, sys
name = os.environ["AGENT"]
scopes = json.load(sys.stdin).get("scopes") or []
s = next((x for x in scopes if x.get("name") == name), None)
if s is None:
    print("missing"); raise SystemExit
if s.get("error"):
    print("error: " + str(s["error"])); raise SystemExit
knobs = {k.get("key"): k for g in (s.get("groups") or []) for k in (g.get("knobs") or [])}
want = {"provider.model_name": True, "description": True, "max_turns": False, "system_prompt": False}
got = {k: bool(knobs.get(k, {}).get("overridden")) for k in want}
print("flags-ok" if got == want else "flags-bad: " + json.dumps(got) + " values: " + json.dumps({k: knobs.get(k, {}).get("value") for k in want}))
')
assert_eq "$ovr" "flags-ok" "the wire marks exactly the seeded knobs overridden (provider.model_name + description)"
step "ok: GET /settings still carries the scope slice for the agent form"

open_app
ab set viewport 1280 800 >/dev/null 2>&1
ab wait --load networkidle >/dev/null 2>&1 || true
js 'localStorage.removeItem("omega.settings-category"); localStorage.removeItem("omega.settings-technical")' >/dev/null 2>&1
ab reload >/dev/null 2>&1
ab wait --load networkidle >/dev/null 2>&1 || true

# --- open Settings from the menubar gear -------------------------------------
GEAR_POLL='(()=>{const b=document.querySelector("header.menubar button[aria-label=\"Open settings\"]");if(!b) return false;b.click();return true})()'
if ! poll_js "$GEAR_POLL" 15; then
  die "settings menubar gear never rendered"
fi
if ! poll_js '(()=>{return !!document.querySelector(".settings-nav")&&!!document.querySelector(".settings-body")})()' 15; then
  die "the settings column and right side never rendered"
fi
step "ok: Settings opens from the menubar gear"

# --- notabs: no scope strip, no content head, no tablist in the pane ---------
if ! wait_js '!!document.querySelector(".settings-landing")' 10; then
  die "a fresh pane did not open on the landing"
fi
tabs=$(jsq '(()=>{const pane=document.querySelector(".settings");if(!pane) return "missing";const strip=pane.querySelector(".settings-scopes");const head=pane.querySelector(".settings-content-head");const list=pane.querySelector("[role=\"tablist\"]");return (strip||head||list)?"present":"absent"})()' 2>&1 | plain)
assert_eq "$tabs" "absent" "the settings page renders no scope strip, no content head and no tablist"
step "ok: no scope tab remains on the settings page"

# --- omega: the column keeps the four groups and every module ----------------
# --- omega: the column keeps the four groups and one row Modules --------------
if ! wait_js '(()=>{const g=[...document.querySelectorAll(".settings-nav-group")].map(e=>(e.getAttribute("data-group")||""));const rows=document.querySelectorAll(".settings-nav .settings-nav-cat");const m=document.querySelector(".settings-nav-modules");return g.join(",")==="updates,data,safety,system"&&rows.length===5&&!!m&&document.querySelectorAll(".settings-nav [data-module]").length===0})()' 15; then
  die "the column lost the four omega groups or the Modules row (groups: $(jsq '[...document.querySelectorAll(".settings-nav-group")].map(e=>e.getAttribute("data-group")).join(",")' 2>&1 | plain))"
fi
named=$(jsq "(()=>{return [...document.querySelectorAll('.settings-nav-cat')].some(e=>(e.textContent||'').includes('$AGENT'))})()" 2>&1 | plain)
assert_eq "$named" "false" "no row of the column is named after the seeded agent"
step "ok: the column is the four omega groups and one row Modules, with no agent row"

# --- novalues + kept: the provider and runtime pages --------------------------
clicked=$(jsq '(()=>{const b=document.querySelector(".settings-nav-modules");if(!b) return 0;b.click();return 1})()' 2>&1 | plain)
assert_eq "$clicked" "1" "the Modules row is clickable"
if ! poll_js '(()=>{const r=document.querySelector(".settings-modules-category .extension-row[data-module=\"provider\"]");return !!r})()' 15; then
  die "the Modules page never listed the provider module"
fi
clicked=$(jsq '(()=>{const r=document.querySelector(".settings-modules-category .extension-row[data-module=\"provider\"]");const b=r&&r.querySelector(".extension-name");if(!b) return 0;b.click();return 1})()' 2>&1 | plain)
assert_eq "$clicked" "1" "the provider module row is clickable"
if ! poll_js '(()=>{const s=document.querySelector(".settings-category[data-section=\"provider\"]");return !!s&&!!s.querySelector("[data-knob]")})()' 15; then
  die "the provider module's options never rendered"
fi
provider_vals=$(jsq '(()=>{const s=document.querySelector(".settings-category[data-section=\"provider\"]");if(!s) return "missing";const names=[...s.querySelectorAll("[data-knob]")].map(e=>e.getAttribute("data-knob"));const agent=names.filter(k=>k==="provider.model_name"||k==="provider.serving");return agent.length?"agent-value:"+agent.join(","):"clean"})()' 2>&1 | plain)
assert_eq "$provider_vals" "clean" "the provider page shows no model name row and no serving provider row"
kept=$(jsq '(()=>{return document.querySelector(".settings-category[data-section=\"provider\"] [data-knob=\"provider.instances\"]")?1:0})()' 2>&1 | plain)
assert_eq "$kept" "1" "the provider instances knob still renders (omega-wide)"
step "ok: the provider page keeps its omega-wide knobs and shows no agent value"

clicked=$(jsq '(()=>{const b=document.querySelector(".settings-nav-group[data-group=\"system\"]");if(!b) return 0;b.click();return 1})()' 2>&1 | plain)
assert_eq "$clicked" "1" "the System group row is clickable"
if ! poll_js '(()=>{const g=document.querySelector(".settings-group-page");return !!g&&g.getAttribute("data-group")==="system"})()' 15; then
  die "the System group page never opened"
fi
clicked=$(jsq '(()=>{const b=document.querySelector(".settings-page-row[data-page=\"runtime\"]");if(!b) return 0;b.click();return 1})()' 2>&1 | plain)
assert_eq "$clicked" "1" "the runtime page row is clickable"
# the runtime page holds one technical row (http_timeout) and nothing else omega-wide;
# with Technical info off the picked page draws its empty line and no section
if ! poll_js '(()=>{const e=document.querySelector(".settings-empty");const u=new URL(window.location.href).searchParams.get("settings");return u==="runtime"&&!!e&&(e.textContent||"").includes("no settings here")})()' 15; then
  die "the runtime page never opened"
fi
off_row=$(jsq '(()=>{const s=document.querySelector(".settings-category[data-section=\"runtime\"]");return s&&s.querySelector("[data-knob=\"http_timeout\"]")?1:0})()' 2>&1 | plain)
assert_eq "$off_row" "0" "Technical info off hides the runtime page's technical row"
clicked=$(jsq '(()=>{const b=document.querySelector(".settings-tech-toggle");if(!b) return 0;b.click();return 1})()' 2>&1 | plain)
assert_eq "$clicked" "1" "the Technical info switch is clickable"
if ! poll_js '(()=>{const s=document.querySelector(".settings-category[data-section=\"runtime\"]");return !!s&&!!s.querySelector("[data-knob]")})()' 15; then
  die "the runtime page never rendered its rows with Technical info on"
fi
turns=$(jsq '(()=>{const s=document.querySelector(".settings-category[data-section=\"runtime\"]");return s&&s.querySelector("[data-knob=\"max_turns\"]")?1:0})()' 2>&1 | plain)
assert_eq "$turns" "0" "the runtime page carries no max turns row (the value lives in the agent form)"
timeout_row=$(jsq '(()=>{const s=document.querySelector(".settings-category[data-section=\"runtime\"]");return s&&s.querySelector("[data-knob=\"http_timeout\"]")?1:0})()' 2>&1 | plain)
assert_eq "$timeout_row" "1" "the runtime page keeps the omega-wide http timeout row"
step "ok: the runtime page keeps its omega-wide knob and shows no agent value"

# --- novalues: the column search lists no agent-owned knob --------------------
ab fill '.settings-nav-search input' "model name" >/dev/null 2>&1 || die "column search never accepted text"
if ! wait_js '(()=>{return !!document.querySelector(".settings-nav-search input")&&document.querySelector(".settings-nav-search input").value.length>0})()' 10; then
  die "the column search never took the query"
fi
agent_hits=$(jsq '(()=>{return [...document.querySelectorAll(".settings-search-hit")].map(e=>e.getAttribute("data-key")).filter(k=>k==="provider.model_name"||k==="max_turns").join(",")})()' 2>&1 | plain)
assert_eq "$agent_hits" "" "the column search lists no agent-owned knob (provider.model_name, max_turns)"
step "ok: the column search never surfaces an agent value"

step "110-settings-scopes green"
