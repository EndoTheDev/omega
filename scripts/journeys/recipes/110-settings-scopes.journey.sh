#!/bin/bash
# 110-settings-scopes - the settings SCOPE TABS (settings tier 3b, card
# t_04eb11d6) as they read under the ONE-DOCUMENT pane (card t_8b464090,
# which supersedes the master-detail bones of t_af7e1150: every category is
# a section of one scrollable document, and the nav is a set of jump links -
# so this recipe CLICKS a nav entry to bring its rows on screen instead of
# drilling into a category).
#
#   strip    - an agent home on the lane materializes the VSCode tab row at
#              the head of the CONTENT pane (tier-4 ruling 11), structurally
#              outside the scrollport; it is the same list the payload's
#              scopes carry (R6 placement, re-seated by tier 4).
#   render   - clicking the agent tab switches the WHOLE pane: the nav
#              carries exactly the four overridable categories (provider,
#              system prompt, description, max turns) - no Commonly Used,
#              no chat client state, no other registry domain (R3) - then
#              the APPENDED document entries in the pane's tail order:
#              mcp, cron, modules.
#              The appended three are document sections, not knob domains:
#              the mcp and cron sections each edit a whole config file and
#              the module toggles are configuration over persisted module
#              state, so every one of them exists on EVERY tab, carries its
#              own data-section, and its nav entry is a jump link like any
#              other. modules rides LAST - the lifecycle surface is the
#              pane's tail, never its head.
#              Assert the SHAPE, never a bare count: the four overridable
#              categories first, the appended entries after them, each
#              named in the pane's own order. A count reds on the next
#              appended section while naming nothing, so a stale pin reads
#              exactly like a render break.
#   dots     - a knob the agent's own layer names carries the dot AND the
#              reset affordance, and the dot names its base as MAIN; a
#              knob the layer does not name inherits main and carries
#              neither (the seam ruling: differs-from-main, reset =
#              override removal).
#   search   - the filter on an agent tab narrows the KNOB document to the
#              four categories only (R7) and GREYS every nav entry with no
#              hit (tier-4 ruling 6); the appended mcp and cron sections
#              HIDE under a live query (a non-knob section has no hit to
#              narrow to), modules hides with them, and Main keeps its own
#              query.
#   main     - back on Main the pane is untouched: the curated Commonly
#              Used category and the chat category are in the nav.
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

# --- seed: one agent home whose layer names exactly two of the four
# knobs. Folder presence IS the registration (the roster scan); the layer
# file is the override. max_turns and system_prompt stay absent, so they
# answer the inherited main value with overridden=false - the receipt's
# "inherited knob (no dot)".
#
# ORDER MATTERS: the pane is opened BEFORE the seed so a lane that carries
# no agent home can also prove R8 live (zero scopes = no strip at all).
# The wire is the guard, not an assumption - a lane with real agents skips
# the empty-world step loudly instead of asserting a lie.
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
    if ! poll_js '(()=>{return !!document.querySelector(".settings-filterbar input")})()' 15; then
      die "settings pane never rendered its filter bar"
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

# the payload is the tab strip's one source: prove the wire answers the
# scope before blaming the pane for it. A one-shot read here is the same class
# as a one-shot row read - the wire lands when it lands, and a call that never
# answered used to red as "carries no scope" with an empty body after the colon.
poll_http "$JOURNEY_BASE_URL/settings" "\"name\":\"$AGENT\"" 10 \
  || die "GET /settings never carried the scope $AGENT (the poll names the wire it read)"
wire=$(curl -s "$JOURNEY_BASE_URL/settings")
grep -q "\"name\":\"$AGENT\"" <<<"$wire" || die "GET /settings carries no scope $AGENT: $(printf '%s' "$wire" | head -c 400)"
step "ok: GET /settings carries the seeded scope"

# the pane's dots derive from THIS payload: a scope that reports an error
# (a layer the host could not read) or answers different flags would make
# the dot assertions below blame the wrong layer. Fail here, naming which.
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
  # the SPA fetched its payload before the home existed: a reload re-mounts
  # and re-reads, which is exactly the customer's path after a new agent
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

# placement (tier-4 ruling 11: the strip is the head of the CONTENT pane -
# inside .settings-content, outside the scrollport, above the document).
# card t_a8063683: the heading stripe that used to sit under it is GONE -
# its presence here is a FAILURE, because a stripe is exactly the mirror
# the card deleted (the section headings are the only headings now).
placement=$(jsq '(()=>{const s=document.querySelector(".settings-scopes"),c=document.querySelector(".settings-content"),b=document.querySelector(".settings-body"),bar=document.querySelector(".settings-content-bar");if(!s||!c||!b) return "missing";if(bar) return "stale-bar";const inside=c.contains(s),outside=!b.contains(s);const before=(s.compareDocumentPosition(b)&Node.DOCUMENT_POSITION_FOLLOWING)!==0;return inside&&outside&&before?"head":"misplaced"})()' 2>&1 | tr -d '"')
assert_eq "$placement" "head" "the strip heads the CONTENT pane, above the scrollport, and NO heading stripe remains"

# --- the agent tab: the four overridable categories (R3) first, then the
# appended document entries (mcp, cron, modules) in the pane's tail order ---
clicked=$(jsq "(()=>{const t=[...document.querySelectorAll('.settings-scopes .settings-scope-tab')].find(b=>(b.textContent||'').trim()==='$AGENT');if(!t) return 0;t.click();return 1})()" 2>&1 | tr -d '"')
assert_eq "$clicked" "1" "the agent tab is clickable"

# the SHAPE, not a count: the four overridable categories head the nav and the
# appended document entries follow them in the pane's own order. A miss NAMES
# the rendered nav rather than leaving a bare timeout.
nav_pin='g.slice(0,4).join(",")==="provider,system_prompt,description,max_turns"&&g.slice(4).join(",")==="mcp,cron,modules"'
if ! poll_js "(()=>{const g=[...document.querySelectorAll('.settings-nav-cat')].map(e=>(e.getAttribute('data-category')||''));return $nav_pin})()" 15; then
  die "agent tab nav is not the four overridable categories then the appended mcp, cron, modules entries (nav: $(jsq '(()=>{return [...document.querySelectorAll(".settings-nav-cat")].map(e=>e.getAttribute("data-category")).join(",")})()' 2>&1 | tr -d '"'))"
fi
cats=$(jsq '(()=>{return [...document.querySelectorAll(".settings-nav-cat .settings-nav-label")].map(e=>(e.textContent||"").trim()).join(",")})()' 2>&1 | tr -d '"')
# the four overridable categories first, the appended entries after them, and
# modules LAST (the lifecycle surface is the pane's tail, never its head)
assert_eq "$cats" "provider,system prompt,description,max turns,mcp,cron,modules" "the agent tab's nav carries the four overridable categories, then the appended mcp, cron, modules entries (modules last)"
step "ok: agent-tab nav = $cats"

# the main-scope surfaces never ride an agent tab: not the curated
# category, not the chat client-state category
leak=$(jsq '(()=>{const t=[...document.querySelectorAll(".settings-nav-cat,.settings-nav-sub")].map(e=>(e.getAttribute("data-category")||"").toLowerCase());return t.some(x=>x==="common"||x==="chat"||x==="dock"||x.indexOf("chat/")===0)?1:0})()' 2>&1 | tr -d '"')
assert_eq "$leak" "0" "no Commonly Used / chat / dock category on an agent tab"

# --- dots: one override set (dot + reset), one inherited knob (neither).
# The document carries every category at once (tier-4 one-document law,
# card t_8b464090), so the recipe still CLICKS a nav entry - not to swap
# the view, but to bring the rows it reasons about on screen and to prove
# the jump links work on an agent tab.
navclick() {
  jsq "(()=>{const b=[...document.querySelectorAll('.settings-nav-cat,.settings-nav-sub')].find(x=>x.getAttribute('data-category')==='$1');if(!b) return 0;b.click();return 1})()" 2>&1 | tr -d '"'
}
rows_now() {
  jsq '(()=>{const out=[];for(const r of document.querySelectorAll(".setting-item")){const lab=(r.querySelector(".setting-head > span")?.textContent||"").trim();const d=r.querySelector(".setting-dot");const rs=r.querySelector(".setting-reset");out.push(lab+"="+(d?d.getAttribute("aria-label"):"none")+(rs?"+reset":""))}return out.join(";")})()' 2>&1 | tr -d '"'
}
# the document's OWN heading for one category (card t_a8063683: the section
# heading is the pane's only heading - the mirror stripe is gone, so this
# reads the real one rather than a copy that lags behind the scroll)
sec_title() {
  jsq "(()=>{const s=[...document.querySelectorAll('.settings-category')].find(x=>x.getAttribute('data-section')==='$1');const h=s&&s.querySelector('.settings-section-title');return h?(h.textContent||'').replace(/\s+/g,' ').trim():''})()" 2>&1 | tr -d '"'
}
# the sections the document is painting right now, in document order
doc_sections() {
  jsq '(()=>{return [...document.querySelectorAll(".settings-category")].map(x=>x.getAttribute("data-section")).join(",")})()' 2>&1 | tr -d '"'
}

assert_eq "$(doc_sections)" "provider,system_prompt,description,max_turns,mcp,cron,modules" "the agent tab's DOCUMENT carries the four scope sections, then the appended mcp, cron and modules sections in the nav's own order (the headings are the surface now - no stripe)"

assert_eq "$(navclick provider)" "1" "the provider category is in the agent nav"
if ! wait_js "(()=>{return !!document.querySelector('.setting-item')})()" 10; then
  die "the provider category never rendered its rows"
fi
rows=$(rows_now)
case ",$rows," in
  *"model name=differs from main+reset"*) step "ok: the overridden model row carries the dot + reset, and the dot names main as its base" ;;
  *) die "the overridden model row lost its dot/reset (rows: $rows)" ;;
esac

assert_eq "$(navclick max_turns)" "1" "the max turns category is clickable"
if ! wait_js "(()=>{const s=[...document.querySelectorAll('.settings-category')].find(x=>x.getAttribute('data-section')==='max_turns');return !!s&&!!s.querySelector('.setting-item')})()" 10; then
  die "the max turns section never rendered its row (sections: $(doc_sections))"
fi
case "$(sec_title max_turns)" in
  "max turns"*) step "ok: the document's max turns heading names the section (the pane's ONLY heading)" ;;
  *) die "the max turns section heading reads '$(sec_title max_turns)'" ;;
esac
rows=$(rows_now)
case ",$rows," in
  *"max turns=none"*) step "ok: the inherited max turns row carries no dot (it IS main's value)" ;;
  *) die "the inherited max turns row lit a dot (rows: $rows)" ;;
esac

assert_eq "$(navclick description)" "1" "the description category is clickable"
if ! wait_js "(()=>{const s=[...document.querySelectorAll('.settings-category')].find(x=>x.getAttribute('data-section')==='description');return !!s&&!!s.querySelector('.setting-item')})()" 10; then
  die "the description section never rendered its row (sections: $(doc_sections))"
fi
case "$(sec_title description)" in
  "description"*) step "ok: the document's description heading names the section" ;;
  *) die "the description section heading reads '$(sec_title description)'" ;;
esac
rows=$(rows_now)
case ",$rows," in
  *"description=differs from main+reset"*) step "ok: the seeded description override reads as its own row" ;;
  *) die "the seeded description override lost its marker (rows: $rows)" ;;
esac
# every dot on this tab speaks the agent vocabulary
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
# and the pane still names main as the base - no 409 lock, no error line
locked=$(jsq '(()=>{return document.querySelector(".settings-error")?1:0})()' 2>&1 | tr -d '"')
assert_eq "$locked" "0" "the write did not lock the tab"

# --- R7: the search on an agent tab filters its four KNOB categories only;
# tier 4 GREYS the nav entries instead of hiding them (ruling 6), while the
# appended mcp and cron sections HIDE (they are whole-file editors with no
# knob hit to narrow to) ---
ab fill '.settings-filterbar input' "model" >/dev/null 2>&1 || die "search input never accepted text"
if ! wait_js "(()=>{const s=[...document.querySelectorAll('.settings-category')].map(x=>x.getAttribute('data-section'));return s.length===1&&s[0]==='provider'})()" 10; then
  die "agent-tab search did not narrow the content pane to the provider hits"
fi
step "ok: agent-tab search narrows within the four categories (provider only)"
hits=$(jsq '(()=>{return [...document.querySelectorAll(".setting-item .setting-head > span")].map(e=>(e.textContent||"").trim()).filter(Boolean).join(",")})()' 2>&1 | tr -d '"')
case ",$hits," in
  *,model\ name,*) step "ok: the model row is the surviving hit" ;;
  *) die "the search hit list lost the model row (hits: $hits)" ;;
esac
# the nav keeps ALL SEVEN entries and greys the SIX with no hit - provider is
# the only hit. mcp and cron are whole-file document sections, not knob
# categories, so a live query greys their entries like modules' and also HIDES
# their sections; the greyed count therefore does not scale with the entry
# count, it is MEASURED here (7 entries, 6 greyed).
navshape=$(jsq '(()=>{const all=document.querySelectorAll(".settings-nav-cat").length;const dim=document.querySelectorAll(".settings-nav-cat.dim").length;return all+"|"+dim})()' 2>&1 | tr -d '"')
assert_eq "$navshape" "7|6" "the nav keeps its shape (7 entries: the four overridable categories + mcp, cron, modules) and greys the 6 with no hit"
step "ok: query shape = $navshape (entries|greyed under the live query)"

# --- back to Main: per-scope search + the tier-2b pane is untouched ---
clicked=$(jsq "(()=>{const t=[...document.querySelectorAll('.settings-scopes .settings-scope-tab')].find(b=>(b.textContent||'').trim()==='Main');if(!t) return 0;t.click();return 1})()" 2>&1 | tr -d '"')
assert_eq "$clicked" "1" "the Main tab is clickable"
if ! wait_js "(()=>{const g=[...document.querySelectorAll('.settings-nav-cat')].map(e=>(e.getAttribute('data-category')||'').toLowerCase());return g.includes('common')&&g.includes('chat')})()" 15; then
  die "Main never came back to the tier-2b pane (Commonly Used + chat)"
fi
step "ok: Main keeps its curated category and chat state"
mainq=$(jsq '(()=>{const i=document.querySelector(".settings-filterbar input");return i?i.value:""})()' 2>&1 | tr -d '"')
assert_eq "$mainq" "" "per-scope search: Main's query is its own (empty), never the agent tab's"

# card t_a8063683 (Endo, 2026-11-11): each heading renders ONCE. The old top
# stripe mirrored the section heading, so "commonly used" appeared TWICE and
# kept a stale name after a deselect. The pane's own text proves the mirror
# is gone - the nav sits outside .settings-content, so a count of exactly one
# is the document heading itself.
dupes=$(jsq '(()=>{const c=document.querySelector(".settings-content");if(!c) return -1;return ((c.textContent||"").toLowerCase().match(/commonly used/g)||[]).length})()' 2>&1 | tr -d '"')
assert_eq "$dupes" "1" "the pane's heading renders exactly ONCE (no mirror stripe)"

step "110-settings-scopes green"
