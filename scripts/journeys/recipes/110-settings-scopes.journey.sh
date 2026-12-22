#!/bin/bash
# 110-settings-scopes - the settings SCOPE TABS (settings tier 3b, card
# t_04eb11d6) over the settings page end state (the left column: the four groups of
# omega and every module; the right side: the picked group, module or page).
#
#   strip    - an agent home on the lane materializes the VSCode tab row at the
#              head of the CONTENT pane (tier-4 ruling 11), structurally
#              outside the scrollport; it is the same list the payload's
#              scopes carry (R6 placement, re-seated by tier 4).
#   render   - clicking the agent tab switches the WHOLE pane: the column carries
#              the four overridable pages (provider, system prompt, description,
#              max turns) then the appended pages modules and the What omega
#              sends page - no Commonly Used, no chat client state, no other
#              registry domain (R3).
#   dots     - a knob the agent's own layer names carries the dot AND the
#              reset affordance, and the dot names its base as MAIN; a knob the
#              layer does not name inherits main and carries neither.
#   search   - the column's search on an agent tab lists the hits of the scope's
#              four groups only (R7); a hit opens the page that holds it.
#   main     - back on Main the column is the four omega groups and every module;
#              its query is its own (empty).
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

# --- seed: one agent home whose layer names exactly two of the four knobs ----
pre_scopes=$(curl -s "$JOURNEY_BASE_URL/settings" | grep -o '"scopes":\[[^]]*\]' | head -1)
step "pre-seed wire: ${pre_scopes:-<none>}"

open_app

# --- open Settings from the menubar gear (no inspector chip exists) ---
GEAR_POLL='(()=>{const b=document.querySelector("header.menubar button[aria-label=\"Open settings\"]");if(!b) return false;b.click();return true})()'
if ! poll_js "$GEAR_POLL" 15; then
  die "settings menubar gear never rendered"
fi
step "ok: Settings opens from the menubar gear"

case "${pre_scopes:-}" in
  '"scopes":[]')
    if ! poll_js '(()=>{return !!document.querySelector(".settings-nav-search input")})()' 15; then
      die "settings pane never rendered its column search"
    fi
    empty=$(jsq '(()=>{return document.querySelector(".settings-scopes")?1:0})()' 2>&1 | tr -d '"')
    assert_eq "$empty" "0" "R8 empty world: zero scopes renders NO strip at all"
    SEEDED_LATE=1
    ;;
  *)
    step "note: lane already carries scopes - the R8 empty-world step is skipped (wire is not [])"
    SEEDED_LATE=0
    ;;
esac

mkdir -p "$SEED_DIR/config"
cat > "$SEED_DIR/config/config.yaml" <<YAML
# (journey) settings scope seed - card t_04eb11d6
description: journey scope helper
provider:
  model_name: jrn-model-7b
YAML
[ -f "$SEED_DIR/config/config.yaml" ] || die "seed layer file never landed"
step "ok: seeded agent home $SEED_DIR"

poll_http "$JOURNEY_BASE_URL/settings" "\"name\":\"$AGENT\"" 10 \
  || die "GET /settings never carried the scope $AGENT (the poll names the wire it read)"
wire=$(curl -s "$JOURNEY_BASE_URL/settings")
grep -q "\"name\":\"$AGENT\"" <<<"$wire" || die "GET /settings carries no scope $AGENT: $(printf '%s' "$wire" | head -c 400)"
step "ok: GET /settings carries the seeded scope"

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

if [ "${SEEDED_LATE:-0}" = "1" ]; then
  ab reload >/dev/null 2>&1 || die "reload failed"
  if ! poll_js "$GEAR_POLL" 15; then
    die "settings menubar gear never re-rendered after reload"
  fi
fi

# --- strip: the tab row, Main first, the seeded agent second ---
if ! poll_js "(()=>{return !!document.querySelector('.settings-scopes .settings-scope-tab')})()" 15; then
  die "scope strip never materialized for a payload that carries a scope (R6/R8)"
fi
tabs=$(jsq '(()=>{return [...document.querySelectorAll(".settings-scopes .settings-scope-tab")].map(b=>(b.textContent||"").trim()).join(",")})()' 2>&1 | tr -d '"')
assert_eq "$tabs" "Main,$AGENT" "the strip reads [Main | $AGENT]"

placement=$(jsq '(()=>{const s=document.querySelector(".settings-scopes"),c=document.querySelector(".settings-content"),b=document.querySelector(".settings-body"),bar=document.querySelector(".settings-content-bar");if(!s||!c||!b) return "missing";if(bar) return "stale-bar";const inside=c.contains(s),outside=!b.contains(s);const before=(s.compareDocumentPosition(b)&Node.DOCUMENT_POSITION_FOLLOWING)!==0;return inside&&outside&&before?"head":"misplaced"})()' 2>&1 | tr -d '"')
assert_eq "$placement" "head" "the strip heads the CONTENT pane, above the scrollport, and NO heading stripe remains"

# --- the agent tab: the four overridable pages first, then modules, then sends ---
clicked=$(jsq "(()=>{const t=[...document.querySelectorAll('.settings-scopes .settings-scope-tab')].find(b=>(b.textContent||'').trim()==='$AGENT');if(!t) return 0;t.click();return 1})()" 2>&1 | tr -d '"')
assert_eq "$clicked" "1" "the agent tab is clickable"

nav_pin='g.length===6&&g.slice(0,4).join(",")==="provider,system_prompt,description,max_turns"&&g[4]==="modules"&&g[5]==="sends"'
if ! poll_js "(()=>{const g=[...document.querySelectorAll('.settings-nav-cat')].map(e=>(e.getAttribute('data-category')||''));return $nav_pin})()" 15; then
  die "agent tab column is not the four overridable pages, then modules, then the What omega sends page (column: $(jsq '(()=>{return [...document.querySelectorAll(".settings-nav-cat")].map(e=>e.getAttribute("data-category")).join(",")})()' 2>&1 | tr -d '"'))"
fi
cats=$(jsq '(()=>{return [...document.querySelectorAll(".settings-nav-cat .settings-nav-label")].map(e=>(e.textContent||"").trim()).join(",")})()' 2>&1 | tr -d '"')
assert_eq "$cats" "provider,system prompt,description,max turns,modules,What omega sends" "the agent tab's column carries the four overridable pages, then modules, then the What omega sends page (sends last)"
step "ok: agent-tab column = $cats"

leak=$(jsq '(()=>{const t=[...document.querySelectorAll(".settings-nav-cat")].map(e=>(e.getAttribute("data-category")||"").toLowerCase());return t.some(x=>x==="common"||x==="chat"||x==="dock")?1:0})()' 2>&1 | tr -d '"')
assert_eq "$leak" "0" "no Commonly Used / chat / dock page on an agent tab"

# --- dots: one override set (dot + reset), one inherited knob (neither) ----------
navclick() {
  jsq "(()=>{const b=[...document.querySelectorAll('.settings-nav-cat')].find(x=>x.getAttribute('data-category')==='$1');if(!b) return 0;b.click();return 1})()" 2>&1 | tr -d '"'
}
rows_now() {
  jsq '(()=>{const out=[];for(const r of document.querySelectorAll(".setting-item")){const lab=(r.querySelector(".setting-head > span")?.textContent||"").trim();const d=r.querySelector(".setting-dot");const rs=r.querySelector(".setting-reset");out.push(lab+"="+(d?d.getAttribute("aria-label"):"none")+(rs?"+reset":""))}return out.join(";")})()' 2>&1 | tr -d '"'
}
doc_sections() {
  jsq '(()=>{return [...document.querySelectorAll(".settings-category")].map(x=>x.getAttribute("data-section")).join(",")})()' 2>&1 | tr -d '"'
}

assert_eq "$(doc_sections)" "" "an agent tab opens on the landing, no page picked"
assert_eq "$(navclick provider)" "1" "the provider page is in the agent column"
if ! poll_js "(()=>{const s=[...document.querySelectorAll('.settings-category')].find(x=>x.getAttribute('data-section')==='provider');return !!s&&!!s.querySelector('.setting-item')})()" 10; then
  die "the provider page never rendered its rows (sections: $(doc_sections))"
fi
assert_eq "$(doc_sections)" "provider" "a page click shows only that page's settings"
rows=$(rows_now)
case ",$rows," in
  *"model name=differs from main+reset"*) step "ok: the overridden model row carries the dot + reset, and the dot names main as its base" ;;
  *) die "the overridden model row lost its dot/reset (rows: $rows)" ;;
esac

assert_eq "$(navclick max_turns)" "1" "the max turns page is clickable"
if ! poll_js "(()=>{const s=[...document.querySelectorAll('.settings-category')].find(x=>x.getAttribute('data-section')==='max_turns');return !!s&&!!s.querySelector('.setting-item')})()" 10; then
  die "the max turns page never rendered its row (sections: $(doc_sections))"
fi
rows=$(rows_now)
case ",$rows," in
  *"max turns=none"*) step "ok: the inherited max turns row carries no dot (it IS main's value)" ;;
  *) die "the inherited max turns row lit a dot (rows: $rows)" ;;
esac

assert_eq "$(navclick description)" "1" "the description page is clickable"
if ! poll_js "(()=>{const s=[...document.querySelectorAll('.settings-category')].find(x=>x.getAttribute('data-section')==='description');return !!s&&!!s.querySelector('.setting-item')})()" 10; then
  die "the description page never rendered its row (sections: $(doc_sections))"
fi
rows=$(rows_now)
case ",$rows," in
  *"description=differs from main+reset"*) step "ok: the seeded description override reads as its own row" ;;
  *) die "the seeded description override lost its marker (rows: $rows)" ;;
esac
bases=$(jsq '(()=>{const d=[...document.querySelectorAll(".setting-dot")].map(e=>e.getAttribute("aria-label"));return d.every(x=>x==="differs from main")?1:0})()' 2>&1 | tr -d '"')
assert_eq "$bases" "1" "every dot names MAIN as the base on an agent tab"

# --- R4: ONE write path - a pane edit lands through the agents endpoint ---
set_desc=$(jsq '(()=>{const r=[...document.querySelectorAll(".setting-item")].find(x=>((x.querySelector(".setting-head > span")?.textContent||"").trim())==="description");if(!r) return 0;const i=r.querySelector("input");if(!i) return 0;i.focus();i.value="journey edited description";i.dispatchEvent(new Event("input",{bubbles:true}));return 1})()' 2>&1 | tr -d '"')
assert_eq "$set_desc" "1" "the description row accepts an edit"
if ! wait_js '(()=>{const b=document.querySelector(".settings-save");return !!b&&(b.textContent||"").trim()==="save 1 change"})()' 10; then
  die "the save row never counted the edit"
fi
step "ok: the dirty edit surfaces one save (no second write path)"
saved=$(jsq '(()=>{const b=document.querySelector(".settings-save");if(!b) return 0;b.click();return 1})()' 2>&1 | tr -d '"')
assert_eq "$saved" "1" "the save button is clickable"
if ! wait_js '(()=>{return !document.querySelector(".settings-save-row")})()' 20; then
  die "the save row never cleared after the write (refused or stuck)"
fi
step "ok: the save landed and the pane re-read the scope"
onfile=$(cat "$SEED_DIR/config/config.yaml" 2>/dev/null)
case "$onfile" in
  *"journey edited description"*) step "ok: the edit reached the agent's own layer file (the endpoint, not the pane, wrote it)" ;;
  *) die "the edit never reached $SEED_DIR/config/config.yaml: $onfile" ;;
esac
case "$onfile" in
  *"jrn-model-7b"*) step "ok: the untouched provider override survived the write" ;;
  *) die "the write clobbered the neighbouring override: $onfile" ;;
esac
locked=$(jsq '(()=>{return document.querySelector(".settings-error")?1:0})()' 2>&1 | tr -d '"')
assert_eq "$locked" "0" "the write did not lock the tab"

# --- R7: the search on an agent tab lists hits from its four pages only ----------
ab fill '.settings-nav-search input' "model" >/dev/null 2>&1 || die "column search never accepted text"
if ! wait_js '(()=>{const h=[...document.querySelectorAll(".settings-search-hit")];return h.length>0&&h.some(e=>e.getAttribute("data-key")==="provider.model_name")})()' 10; then
  die "agent-tab search did not list the provider.model_name hit"
fi
hits=$(jsq '(()=>{return [...document.querySelectorAll(".settings-search-hit")].map(e=>e.getAttribute("data-key")).join(",")})()' 2>&1 | tr -d '"')
case ",$hits," in
  *",provider.model_name,"*) step "ok: the model hit is in the column list ($hits)" ;;
  *) die "the column hit list lost the model setting (hits: $hits)" ;;
esac
bad=$(printf '%s' "$hits" | tr ',' '\n' | grep -cv '^\(provider\.\|system_prompt$\|description$\|max_turns$\)' || true)
assert_eq "${bad:-0}" "0" "an agent tab's search only ever hits the scope's four pages"
jsq '(()=>{const h=document.querySelector(".settings-search-hit");if(!h) return 0;h.click();return 1})()' >/dev/null 2>&1
if ! poll_js "(()=>{return !!document.querySelector('[data-knob=\"provider.model_name\"]')})()" 10; then
  die "the agent-tab search hit did not open the page holding the model setting"
fi
step "ok: an agent-tab search hit opens its page"

# --- back to Main: per-scope search + the column's four groups -------------------
clicked=$(jsq "(()=>{const t=[...document.querySelectorAll('.settings-scopes .settings-scope-tab')].find(b=>(b.textContent||'').trim()==='Main');if(!t) return 0;t.click();return 1})()" 2>&1 | tr -d '"')
assert_eq "$clicked" "1" "the Main tab is clickable"
if ! wait_js "(()=>{const g=[...document.querySelectorAll('.settings-nav-group')].map(e=>(e.getAttribute('data-group')||''));return g.join(',')==='updates,data,safety,system'&&document.querySelectorAll('.settings-nav-module').length>0})()" 15; then
  die "Main never came back to the column's four groups and every module"
fi
step "ok: Main keeps its four omega groups and the module column"
mainq=$(jsq '(()=>{const i=document.querySelector(".settings-nav-search input");return i?i.value:""})()' 2>&1 | tr -d '"')
assert_eq "$mainq" "" "per-scope search: Main's query is its own (empty), never the agent tab's"
dupes=$(jsq '(()=>{const c=document.querySelector(".settings-nav");if(!c) return -1;return ((c.textContent||"").toLowerCase().match(/commonly used/g)||[]).length})()' 2>&1 | tr -d '"')
assert_eq "$dupes" "0" "the curated Commonly Used page is gone from the column"

step "110-settings-scopes green"
