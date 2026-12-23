#!/bin/bash
# 113-settings-nav - the settings page end state: the left column and the right side.
#
# The settings page is a column (search, the four groups of omega, every module with its
# switch) and the picked group, module or page on the right. The witness:
#
#   column    - the search heads the column; OMEGA holds the four groups Updates, Data,
#               Safety, System; MODULES holds every module GET /modules reports, each
#               name once, in the server's order (always-on on top, each part
#               alphabetical), each row with its switch or its always-on chip.
#   group     - a click on a group shows its pages with their counts; a click on a page
#               opens the page's rows as they exist today.
#   module    - a click on a module shows its name and description, whether it is on,
#               where it lives in daily use, and its options; a module with no option
#               says so in one line; an always-on module shows its chip.
#   search    - typing in the column search lists the matching settings with their
#               place; a click opens the page that holds the setting.
#   tech      - Technical info sits at the top, off by default and remembered; off hides
#               the Modules page's tools/commands lines and always-on chips, on shows
#               them as today.
#   memory    - the last pick is remembered and a reload reopens it.
#   narrow    - the column is a drawer over the right side; a pick closes it.
#   dockmenu  - a module panel's tab menu carries one "Settings" row that opens the
#               settings page with that module picked.
#
# No seeding, no model: the lane's own home is enough. Residue-free.
. "${JROOT:?run must export JROOT}/lib.sh"

plain() { tr -d '"'; }
col_rows() { jsq '(()=>{return [...document.querySelectorAll(".settings-nav-cat")].map(e=>e.getAttribute("data-group")||e.getAttribute("data-module")||e.getAttribute("data-category")).join(",")})()' 2>&1 | plain; }
module_rows() { jsq '(()=>{return [...document.querySelectorAll(".settings-nav-module")].map(e=>e.getAttribute("data-module")).join(",")})()' 2>&1 | plain; }
module_toggle_rows() { jsq '(()=>{return [...document.querySelectorAll(".settings-nav-module")].filter(e=>e.querySelector(".module-toggle")).map(e=>e.getAttribute("data-module")).join(",")})()' 2>&1 | plain; }
module_chip_rows() { jsq '(()=>{return [...document.querySelectorAll(".settings-nav-module")].filter(e=>e.querySelector(".module-alwayson")).map(e=>e.getAttribute("data-module")).join(",")})()' 2>&1 | plain; }
click_group() { jsq "(()=>{const b=document.querySelector('.settings-nav-group[data-group=\"$1\"]');if(!b) return 0;b.click();return 1})()" 2>&1 | plain; }
click_page() { jsq "(()=>{const b=document.querySelector('.settings-page-row[data-page=\"$1\"]');if(!b) return 0;b.click();return 1})()" 2>&1 | plain; }
click_module() { jsq "(()=>{const r=document.querySelector('.settings-nav-module[data-module=\"$1\"]');const b=r&&r.querySelector('.settings-nav-module-name');if(!b) return 0;b.click();return 1})()" 2>&1 | plain; }
pane_ids() { jsq '(()=>{return [...document.querySelectorAll(".settings-category")].map(e=>e.getAttribute("data-category")).join(",")})()' 2>&1 | plain; }
pane_rows() { jsq '(()=>{return document.querySelectorAll(".settings-body .setting-row,.settings-body .setting-item").length})()' 2>&1 | plain; }
url_section() { jsq '(()=>{return new URL(window.location.href).searchParams.get("settings")||""})()' 2>&1 | plain; }
stored_pick() { jsq '(()=>{return localStorage.getItem("omega.settings-category")||""})()' 2>&1 | plain; }
tech_on() { jsq '(()=>{const b=document.querySelector(".settings-tech-toggle");return b&&b.classList.contains("on")?1:0})()' 2>&1 | plain; }
click_tech() { jsq '(()=>{const b=document.querySelector(".settings-tech-toggle");if(!b) return 0;b.click();return 1})()' 2>&1 | plain; }
right_click_chip() {
  local label=$1 box
  box=$(jsq "(() => {const t=[...document.querySelectorAll('.dock-tab')].find(e=>((e.getAttribute('title')||e.getAttribute('aria-label')||'').trim()==='$label')); if(!t) return ''; const r=t.getBoundingClientRect(); return Math.round(r.x+r.width/2)+' '+Math.round(r.y+r.height/2);})()" 2>&1 | plain)
  [ -n "$box" ] || die "no dock chip named $label"
  ab mouse move $box >/dev/null 2>&1
  sleep 0.15   # recipe-lint: allow fixed-sleep - input pacing: the real pointer
               # pipeline coalesces a move and a press that land in one task
  ab mouse down right >/dev/null 2>&1
  ab mouse up right >/dev/null 2>&1
}
menu_rows() { jsq '[...document.querySelectorAll(".context-menu-item .context-menu-label")].map(e=>e.textContent.trim()).join("|")' 2>&1 | plain; }
click_menu_row() {
  local label=$1 box
  box=$(jsq "(() => {const b=[...document.querySelectorAll('.context-menu-item')].find(x=>(x.textContent||'').trim().startsWith('$label')); if(!b) return ''; const r=b.getBoundingClientRect(); return Math.round(r.x+r.width/2)+' '+Math.round(r.y+r.height/2);})()" 2>&1 | plain)
  [ -n "$box" ] || die "no menu row named $label"
  ab mouse move $box >/dev/null 2>&1
  sleep 0.15   # recipe-lint: allow fixed-sleep - input pacing: move and press pacing
  ab mouse down >/dev/null 2>&1
  ab mouse up >/dev/null 2>&1
}

open_app
ab set viewport 1280 800 >/dev/null 2>&1
ab wait --load networkidle >/dev/null 2>&1 || true

# a virgin client: no remembered pick, no remembered technical switch
js 'localStorage.removeItem("omega.settings-category"); localStorage.removeItem("omega.settings-technical")' >/dev/null 2>&1
ab reload >/dev/null 2>&1
ab wait --load networkidle >/dev/null 2>&1 || true

GEAR='(()=>{const b=document.querySelector("header.menubar button[aria-label=\"Open settings\"]");if(!b) return false;b.click();return true})()'
if ! poll_js "$GEAR" 15; then
  die "settings menubar gear never rendered"
fi
if ! poll_js '(()=>{return !!document.querySelector(".settings-nav")&&!!document.querySelector(".settings-body")})()' 15; then
  die "the settings column and right side never rendered"
fi
step "ok: Settings opened on the column pane"

# --- the column: search, OMEGA with four groups, MODULES with every module -------
if ! wait_js '(()=>{const s=[...document.querySelectorAll(".settings-nav-heading")].map(e=>e.textContent.trim().split(/\s+/)[0]);const g=[...document.querySelectorAll(".settings-nav-group")].map(e=>e.getAttribute("data-group"));return s.includes("OMEGA")&&s.includes("MODULES")&&g.join(",")==="updates,data,safety,system"})()' 15; then
  die "the column does not carry the OMEGA and MODULES headings with the four groups (headings: $(jsq '[...document.querySelectorAll(".settings-nav-heading")].map(e=>e.textContent.trim()).join("|")' 2>&1 | plain), groups: $(col_rows))"
fi
step "ok: the column reads OMEGA [updates,data,safety,system] then MODULES"

assert_eq "$(jsq '(()=>{const n=document.querySelector(".settings-nav-search");const s=document.querySelector(".settings-nav");return (n&&s&&n.contains(document.querySelector(".settings-nav-search input")))?1:0})()' 2>&1 | plain)" "1" "the search heads the left column"

# the module list is EVERY module GET /modules reports, each name once, in the server order
wire=$(curl -s "$JOURNEY_BASE_URL/modules" | python3 -c 'import json,sys; d=json.load(sys.stdin); print(",".join(m.get("name","") for m in d.get("modules") or []))')
[ -n "$wire" ] || die "GET /modules answered no modules"
if ! poll_js "(()=>{const w='$wire'.split(',');const r=[...document.querySelectorAll('.settings-nav-module')].map(e=>e.getAttribute('data-module'));return r.length===w.length&&r.every((x,i)=>x===w[i])})()" 15; then
  die "the column's module rows are not the registry list in GET /modules order (wire $wire, column $(module_rows))"
fi
names=$(module_rows)
dupes=$(printf '%s' "$names" | tr ',' '\n' | sort | uniq -d | wc -l | tr -d ' ')
assert_eq "$dupes" "0" "every module name appears once"
step "ok: the column lists all $(printf '%s' "$names" | tr ',' '\n' | wc -l | tr -d ' ') modules in the server order"

# the always-on rows stand on top with the chip; switchable rows follow with a switch
toggles=$(module_toggle_rows)
chips=$(module_chip_rows)
[ -n "$toggles" ] || die "no module row carries a switch"
[ -n "$chips" ] || die "no always-on module row carries its chip"
first_toggle=$(printf '%s' "$names" | tr ',' '\n' | grep -n -x -m1 -F -f <(printf '%s' "$toggles" | tr ',' '\n') | head -1 | cut -d: -f1)
last_chip=$(printf '%s' "$names" | tr ',' '\n' | grep -n -x -F -f <(printf '%s' "$chips" | tr ',' '\n') | tail -1 | cut -d: -f1)
[ "${last_chip:-0}" -lt "${first_toggle:-0}" ] || die "an always-on chip sits below a switchable row (chips $chips, toggles $toggles)"
step "ok: always-on rows ($chips) stand above every switchable row"

# --- the right side: the landing, a group's pages, a page as today ---------------
if ! wait_js '!!document.querySelector(".settings-landing")' 10; then
  die "a fresh pane did not open on the landing"
fi
assert_eq "$(click_group safety)" "1" "a group row is clickable"
if ! poll_js '(()=>{const g=document.querySelector(".settings-group-page");return !!g&&g.getAttribute("data-group")==="safety"})()' 15; then
  die "the group click did not open the Safety group page"
fi
if ! wait_js '(()=>{const rows=[...document.querySelectorAll(".settings-group-page .settings-page-row")];return rows.length>0&&rows.every(r=>!!r.querySelector(".settings-page-count")&&(r.querySelector(".settings-page-count").textContent||"").trim().length>0)})()' 10; then
  die "the group page did not show its pages with counts"
fi
pages=$(jsq '[...document.querySelectorAll(".settings-group-page .settings-page-row")].map(e=>e.getAttribute("data-page")).join(",")' 2>&1 | plain)
case ",$pages," in
  *,sends,*) ;;
  *) die "the Safety group lost the What omega sends page ($pages)" ;;
esac
step "ok: the Safety group shows its pages with counts ($pages)"

assert_eq "$(click_group system)" "1" "the System group row is clickable"
if ! poll_js '(()=>{const g=document.querySelector(".settings-group-page");return !!g&&g.getAttribute("data-group")==="system"})()' 15; then
  die "the System group page never opened"
fi
assert_eq "$(click_page server)" "1" "a page row is clickable"
if ! poll_js '(()=>{const s=[...document.querySelectorAll(".settings-category")].find(e=>e.getAttribute("data-category")==="server");return !!s&&s.querySelectorAll(".setting-row,.setting-item").length>0})()' 15; then
  die "the server page did not open with its rows (sections: $(pane_ids))"
fi
rows=$(pane_rows)
[ "${rows:-0}" -gt 0 ] || die "the server page rendered no rows"
step "ok: a page click opens the page as today ($rows rows)"

# --- a module: name, description, state, daily place, options --------------------
assert_eq "$(click_module provider)" "1" "a module row's name is clickable"
if ! poll_js '(()=>{const m=document.querySelector(".settings-module-page");if(!m||m.getAttribute("data-module")!=="provider") return false;const state=m.querySelector("[data-fact=\"state\"] .settings-fact-label");const lives=m.querySelector("[data-fact=\"lives\"] .settings-fact-label");return !!state&&/always on/i.test(state.textContent||"")&&!!lives&&/It lives with/.test(lives.textContent||"")&&!!m.querySelector(".settings-page-title")})()' 15; then
  die "the provider module page lost its name, state or daily place"
fi
if ! poll_js '(()=>{const s=[...document.querySelectorAll(".settings-category")].find(e=>e.getAttribute("data-category")==="provider");return !!s&&s.querySelectorAll(".setting-row,.setting-item").length>0})()' 15; then
  die "the provider module page did not render its options"
fi
step "ok: a module click shows its name, state, daily place and options"

assert_eq "$(click_module cron)" "1" "a module without options is clickable"
if ! poll_js '(()=>{const m=document.querySelector(".settings-module-page");if(!m||m.getAttribute("data-module")!=="cron") return false;const none=m.querySelector(".settings-no-options");return !!none&&document.querySelectorAll(".settings-category").length===0})()' 15; then
  die "a module without an option did not say so in one line (sections: $(pane_ids))"
fi
step "ok: a module with no setting of its own says so in one line"

# --- search: the column lists the hits; a click opens the place of the setting ---
ab fill '.settings-nav-search input' "model" >/dev/null 2>&1 || die "the column search never accepted text"
if ! wait_js '(()=>{const h=[...document.querySelectorAll(".settings-search-hit")];return h.length>0&&h.every(e=>!!e.querySelector(".settings-search-place"))})()' 10; then
  die "the column search listed no hits with their place"
fi
hit_key=$(jsq '(()=>{const h=document.querySelector(".settings-search-hit");return h?h.getAttribute("data-key"):""})()' 2>&1 | plain)
[ -n "$hit_key" ] || die "the search hit carries no key"
jsq '(()=>{const h=document.querySelector(".settings-search-hit");if(!h) return 0;h.click();return 1})()' >/dev/null 2>&1
if ! poll_js "(()=>{const row=document.querySelector('[data-knob=\"$hit_key\"]');return !!row})()" 15; then
  die "the search hit click did not open the page of $hit_key"
fi
assert_eq "$(jsq '(()=>{const i=document.querySelector(".settings-nav-search input");return i?i.value:""})()' 2>&1 | plain)" "" "a hit click clears the column search"
step "ok: a search hit opens the place of the setting ($hit_key)"

# --- Technical info: off by default, remembered, hides the technical lines --------
assert_eq "$(tech_on)" "0" "Technical info is off by default"
assert_eq "$(click_group system)" "1" "the System group row is clickable"
poll_js '(()=>{const g=document.querySelector(".settings-group-page");return !!g&&g.getAttribute("data-group")==="system"})()' 15 >/dev/null 2>&1 || true
assert_eq "$(click_page modules)" "1" "the Modules page row is clickable"
if ! poll_js '(()=>{const s=document.querySelector(".settings-modules-category");return !!s&&s.querySelectorAll(".extension-row").length>0})()' 15; then
  die "the Modules page did not render its rows"
fi
# off: the tools/commands lines and the always-on chips are hidden; row names and switches stay
tech=$(jsq '(()=>{const s=document.querySelector(".settings-modules-category");const meta=s?s.querySelectorAll(".extension-meta").length:0;const chip=s?s.querySelectorAll(".module-alwayson").length:0;const rows=s?s.querySelectorAll(".extension-row").length:0;const sw=s?s.querySelectorAll(".module-toggle").length:0;return [meta,chip,rows,sw].join("|")})()' 2>&1 | plain)
IFS='|' read -r meta chip rows sw <<<"$tech"
assert_eq "$meta" "0" "Technical info off hides the tools/commands lines on Modules"
assert_eq "$chip" "0" "Technical info off hides the always-on chips on Modules"
[ "${rows:-0}" -gt 0 ] || die "Technical info off hid the module rows"
[ "${sw:-0}" -gt 0 ] || die "Technical info off hid the module switches"
step "ok: Technical info off hides the technical lines only ($tech)"

assert_eq "$(click_tech)" "1" "the Technical info switch is clickable"
if ! poll_js '(()=>{const s=document.querySelector(".settings-modules-category");return !!s&&s.querySelectorAll(".extension-meta").length>0&&s.querySelectorAll(".module-alwayson").length>0})()' 10; then
  die "Technical info on did not show the tools/commands lines and always-on chips"
fi
step "ok: Technical info on shows the technical lines as today"
assert_eq "$(click_tech)" "1" "the Technical info switch turns off again"
assert_eq "$(tech_on)" "0" "Technical info is off again"
js 'localStorage.removeItem("omega.settings-technical")' >/dev/null 2>&1

# --- memory + URL: a pick is remembered and a reload reopens it -------------------
assert_eq "$(click_module cron)" "1" "cron is clickable in the column"
if ! poll_js '(()=>{const m=document.querySelector(".settings-module-page");return !!m&&m.getAttribute("data-module")==="cron"})()' 15; then
  die "the module click did not open cron"
fi
assert_eq "$(stored_pick)" "module:cron" "the pick is remembered as the anchor"
assert_eq "$(url_section)" "module:cron" "the in-app URL carries the same pick"
ab reload >/dev/null 2>&1
ab wait --load networkidle >/dev/null 2>&1 || true
if ! poll_js "$GEAR" 15; then
  die "settings gear never re-rendered after reload"
fi
if ! poll_js '(()=>{const m=document.querySelector(".settings-module-page");return !!m&&m.getAttribute("data-module")==="cron"})()' 20; then
  die "the reload did not restore the remembered module pick"
fi
step "ok: a reload lands on the remembered pick (module:cron)"

# --- narrow: the column is a drawer over the right side --------------------------
ab set viewport 340 780 >/dev/null 2>&1
if ! wait_js '(()=>{const a=document.querySelector("aside.settings");return !!a&&a.classList.contains("narrow")})()' 15; then
  die "the pane never flipped narrow at 340px"
fi
closed=$(jsq '(()=>{const n=document.querySelector(".settings-nav");const c=document.querySelector(".settings-body");return (n?1:0)+"|"+(c?1:0)})()' 2>&1 | plain)
assert_eq "$closed" "0|1" "narrow shows the right side; the column is not on screen until asked"
assert_eq "$(jsq '(()=>{return document.querySelector(".settings-jump")?1:0})()' 2>&1 | plain)" "1" "the drawer toggle rides the band"
js '(()=>{const b=document.querySelector(".settings-jump");if(b) b.click();return 1})()' >/dev/null 2>&1
if ! wait_js '(()=>{const n=document.querySelector(".settings-nav");return !!n&&n.classList.contains("drawer")})()' 10; then
  die "the column drawer never opened"
fi
assert_eq "$(click_group data)" "1" "a drawer entry is a pick"
if ! poll_js '(()=>{const n=document.querySelector(".settings-nav");const g=document.querySelector(".settings-group-page");return !n&&!!g&&g.getAttribute("data-group")==="data"})()' 15; then
  die "a drawer pick did not open its group and close the drawer"
fi
step "ok: narrow opens the column as a drawer; a pick closes it"

ab set viewport 1280 800 >/dev/null 2>&1
if ! wait_js '(()=>{const a=document.querySelector("aside.settings");const n=document.querySelector(".settings-nav");return !!a&&!a.classList.contains("narrow")&&!!n})()' 15; then
  die "widening did not restore the always-on column"
fi

# --- dock menu: a module panel carries one "Settings" row -------------------------
# the sidebar's cron chip opens the Cron panel; its right-click menu holds Settings
cron_tab=$(jsq '(()=>{const t=[...document.querySelectorAll(".dock-tab")].find(e=>((e.getAttribute("title")||e.getAttribute("aria-label")||"").trim()==="cron"));return t?1:0})()' 2>&1 | plain)
if [ "$cron_tab" = "1" ]; then
  jsq '(()=>{const t=[...document.querySelectorAll(".dock-tab")].find(e=>((e.getAttribute("title")||e.getAttribute("aria-label")||"").trim()==="cron"));if(!t) return 0;t.click();return 1})()' >/dev/null 2>&1
  right_click_chip cron
  if ! wait_js '!!document.querySelector(".context-menu.measured")' 10; then
    die "the cron panel's tab menu never opened"
  fi
  rows=$(menu_rows)
  case "|$rows|" in
    *"|Settings|"*) ;;
    *) die "the cron panel's tab menu carries no Settings row ($rows)" ;;
  esac
  click_menu_row Settings
  if ! poll_js '(()=>{const m=document.querySelector(".settings-module-page");return !!m&&m.getAttribute("data-module")==="cron"})()' 15; then
    die "the Settings row did not open the settings page with cron picked"
  fi
  step "ok: a module panel's Settings row opens the settings page with that module picked"
else
  step "note: no cron chip in the dock on this lane - the dock-menu step is skipped (pinned in webui/test/settingsnav.test.ts)"
fi

js 'localStorage.removeItem("omega.settings-category"); localStorage.removeItem("omega.settings-technical")' >/dev/null 2>&1
step "113-settings-nav green"
