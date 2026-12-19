#!/bin/bash
# 77-mobile-drawer - the mobile drawer repairs journey (t_e76ce7b6).
# Two repros, both user-visible, both ride the journeys suite as
# regression guards:
#   REPRO 1  desktop-close -> mobile -> drawer opens WITH content
#            (the drawer is decoupled from the dock tree: a desktop-closed
#            sidebar prunes the edge pane, but the drawer renders its own
#            content regardless - no bare scrim)
#   REPRO 2  the drawer shows its tab bar (sessions on the left; the seven
#            inspector tabs on the right) and tabs switch the content
#
# No model needed: the drawer is pure shell UI. Runs against the dev lane
# (JOURNEY_BASE_URL, default :8098).
# Card t_aca53fee (16ac10a): the mobile drawer-btn handles are deleted -
# the menubar edge toggles are the drawer open path below 768px. Card
# t_051e0b66 folds those four toggles into ONE Layout menu button below
# the band's 470px layout fold, so at 420px the repros open the drawers
# through the Layout menu's rows; the drawer behavior is unchanged.
. "${JROOT:?run must export JROOT}/lib.sh"

# t_051e0b66: below BAND_LAYOUT_FOLD_MAX_PX (470) the band folds its four
# named edge toggles into ONE Layout button; each toggle stays reachable
# as a context-menu row. The 420px repros open the drawers through a row.
open_layout_row() { # $1: row label ("Left sidebar", "Right sidebar", "Bottom panel", "Settings")
  js 'document.querySelector("button.edge-toggle.band-layout-btn")?.click()' >/dev/null 2>&1
  wait_js '!!document.querySelector(".context-menu.measured")' 10
  found=$(jsq "(()=>[...document.querySelectorAll('.context-menu-item .context-menu-label')].some(e=>e.textContent.trim()===\"$1\")?1:0)()")
  [ "$found" = "1" ] || die "the Layout menu has no \"$1\" row"
  js "(()=>{const l=[...document.querySelectorAll('.context-menu-item .context-menu-label')].find(e=>e.textContent.trim()===\"$1\");l?.closest('.context-menu-item')?.click()})()" >/dev/null 2>&1
}

open_app
ab set viewport 1200 800 >/dev/null 2>&1

# clean baseline: the default dock tree (sidebar + main + inspector)
js 'localStorage.clear()' >/dev/null 2>&1
ab reload >/dev/null 2>&1
ab wait --load networkidle >/dev/null 2>&1 || true

panes=$(jsq 'document.querySelectorAll("[data-pane-id]").length')
[ "$panes" -ge 3 ] 2>/dev/null || die "default dock tree did not render ($panes panes)"
step "ok: dock tree renders ($panes panes)"

# capture the REGISTRY-grounded strip BEFORE the strip's pane is closed
# (t_7adf2e7f: a hardcoded expectation went stale with the first drift -
# the assert below now pins the drawer to the strip the desktop sidebar
# renders, and that strip IS INSPECTOR_TAB_COMPONENTS ground truth: the
# loader restores the full set on every fresh boot, and app.vue derives
# the drawer's fallback (drawerTabsForEdge) from the same registry list).
# A future registry tab joins both surfaces and this assert stays green;
# a drawer-derivation regression reds on the mismatch.
desktop_strip=$(jsq '(()=>{const name=(t)=>((t.getAttribute("aria-label")||"")||t.title||((t.querySelector(".dock-tab-title")||{textContent:""}).textContent)).trim();
 const panes=[...document.querySelectorAll(".dock-pane.pinned")]
 .filter(p=>!p.classList.contains("edge-bottom")&&!p.querySelector(".agentchat-list"));
 const pane=panes[0]; if(!pane) return "";
 return [...pane.querySelectorAll(".dock-tab")]
  .map((t)=>name(t)).join(",")})()')
desktop_strip=${desktop_strip#\"}; desktop_strip=${desktop_strip%\"}
[ -n "$desktop_strip" ] || die "could not capture the desktop inspector strip"
step "ok: inspector strip captured: $desktop_strip"

# capture the BOTTOM-home strip from the same desktop tree: the registry's
# defaultHostTabs("bottom") = [terminal, observability], the terminal FIRST
# since card t_07ad4fda gave it the bottom home's head seat. REPRO 3 pins
# the drawer's strip AND its opening tab to this capture, so a registry
# reorder moves both surfaces and the assert stays honest instead of
# carrying a recipe-copied list that rots on the next registry change.
bottom_strip=$(jsq '(()=>{const name=(t)=>((t.getAttribute("aria-label")||"")||t.title||((t.querySelector(".dock-tab-title")||{textContent:""}).textContent)).trim();
 const pane=document.querySelector(".dock-pane.edge-bottom"); if(!pane) return "";
 return [...pane.querySelectorAll(".dock-tab")].map((t)=>name(t)).join(",")})()')
bottom_strip=${bottom_strip#\"}; bottom_strip=${bottom_strip%\"}
[ -n "$bottom_strip" ] || die "could not capture the desktop bottom-home strip"
step "ok: bottom-home strip captured: $bottom_strip"

# --- REPRO 1 setup: desktop-close BOTH sidebars (prune the pinned panes) ---
js 'Array.from(document.querySelectorAll("button.icon-btn.edge-toggle")).find(b=>b.getAttribute("aria-label")==="Toggle left sidebar").click()' >/dev/null 2>&1
wait_layout   # the prune re-renders the tree: wait for it to stop moving
js 'Array.from(document.querySelectorAll("button.icon-btn.edge-toggle")).find(b=>b.getAttribute("aria-label")==="Toggle right sidebar").click()' >/dev/null 2>&1
wait_layout
panes=$(jsq 'document.querySelectorAll("[data-pane-id]").length')
# card t_67fc1905: the fresh dock tree is column [main row, bottom shell]
# - 4 panes total. The desktop-close prunes BOTH SIDEBARS, not the
# bottom shell (it has no menubar sidebar among the toggles this journey
# clicks): 2 panes survive (the main pane + the bottom panel).
assert_eq "$panes" "2" "desktop-close prunes both sidebars (main + bottom left)"

# --- narrow to mobile (the breakpoint crossing flips isMobile via the
#     matchMedia change listener; NO reload - a reload would re-assert the
#     fixed shape via ensurePinnedEdges and undo the desktop-close) ---
ab set viewport 420 840 >/dev/null 2>&1
wait_layout   # the breakpoint cross re-lays out the tree: settle, never pause

# the drawer handles are GONE by design (16ac10a, card t_aca53fee):
# one set of menubar edge toggles serves every width - below 768px they
# drive the drawer flips (app.vue routes the same emits on isMobile).
# Below the band's 470px layout fold they fold into ONE Layout button
# (t_051e0b66): the open path is a menu row, the cluster never hides.
# Pin both halves: no drawer-btn, one Layout toggle + a visible cluster.
handles=$(jsq 'document.querySelectorAll("button.icon-btn.drawer-btn").length')
assert_eq "$handles" "0" "16ac10a: the mobile drawer-btn handles are gone (one toggle set, every breakpoint)"
layout=$(jsq '(() => {
  const l = document.querySelector("button.edge-toggle.band-layout-btn[aria-label=\"Layout\"]");
  const c = document.querySelector(".nav-cluster");
  return l && getComputedStyle(l).display !== "none" && c && getComputedStyle(c).display !== "none" ? 1 : 0;
})()')
assert_eq "$layout" "1" "mobile: one Layout toggle is the open path and the cluster is visible (t_051e0b66)"

# open the sessions drawer via the Layout menu row; REPRO 1 asserts it
# opens WITH content (not a bare scrim) even though the edge pane was
# pruned at desktop
open_layout_row "Left sidebar"
wait_js '!!document.querySelector(".mobile-drawer.left.open")' 10   # the drawer opening is the event
scrim=$(jsq 'document.querySelector(".scrim")?1:0')
open=$(jsq 'document.querySelector(".mobile-drawer.left.open")?1:0')
content=$(jsq 'document.querySelector(".mobile-drawer.left .agentchat-list")?1:0')
assert_eq "$scrim" "1" "REPRO 1: drawer scrim renders"
assert_eq "$open" "1" "REPRO 1: sessions drawer opens (left.open)"
assert_eq "$content" "1" "REPRO 1: drawer opens WITH content after desktop-close (not blank)"
step "ok: REPRO 1 - desktop-close -> mobile -> drawer opens with content"

# --- REPRO 2: the inspector drawer shows its tab bar and tabs switch ---
# the right drawer opens via the Layout menu's "Right sidebar" row (16ac10a;
# the named toggle folded at 420px, t_051e0b66)
open_layout_row "Right sidebar"
wait_js '!!document.querySelector(".mobile-drawer.right.open")' 10
open=$(jsq 'document.querySelector(".mobile-drawer.right.open")?1:0')
assert_eq "$open" "1" "REPRO 2: inspector drawer opens (right.open)"
# card t_4bf1d5b7 (report 2, Endo ruling: ICONS): the drawer chips are
# ICON-ONLY, the same dockableIcon vocabulary the desktop edge chips
# render. The name rides aria-label + the tooltip; no text label renders.
tabs=$(jsq 'Array.from(document.querySelectorAll(".mobile-drawer.right .mobile-drawer-tab")).map(t=>(t.getAttribute("aria-label")||"").trim()).join(",")')
tabs=${tabs#\"}; tabs=${tabs%\"}  # jsq returns JSON-encoded strings; strip the quotes
# the strip is pinned to the DESKTOP inspector strip captured above (the
# registry's right-area panels - agents (t_7e2b7002) and extensions
# (t_14f73742) joined it via the registry, and so will the next one):
# the drawer must EQUAL that strip, never a recipe-copied list
assert_eq "$tabs" "$desktop_strip" "REPRO 2: inspector drawer shows the registry tab strip (== desktop strip, via aria names)"
icons=$(jsq 'Array.from(document.querySelectorAll(".mobile-drawer.right .mobile-drawer-tab svg")).length')
assert_eq "$icons" "$(echo "$desktop_strip" | tr ',' '\n' | wc -l)" "REPRO 2: every drawer chip renders its registry glyph"
bare=$(jsq 'Array.from(document.querySelectorAll(".mobile-drawer.right .mobile-drawer-tab")).filter(t=>t.textContent.trim()!=="").length')
assert_eq "$bare" "0" "REPRO 2: no text label renders inside a drawer chip (icon-only, 4bf1d5b7)"

# the active tab is Files (the file tree renders, not a module panel)
active=$(jsq 'document.querySelector(".mobile-drawer.right .mobile-drawer-tab.active")?.getAttribute("aria-label")?.trim()')
active=${active#\"}; active=${active%\"}
assert_eq "$active" "Files" "REPRO 2: Files is the default active inspector tab"
files=$(jsq 'document.querySelector(".mobile-drawer.right .inspector-files")?1:0')
assert_eq "$files" "1" "REPRO 2: Files tab renders the file tree"

# switch to Skills -> the content swaps to the skills module panel
js 'Array.from(document.querySelectorAll(".mobile-drawer.right .mobile-drawer-tab")).find(t=>(t.getAttribute("aria-label")||"").trim()==="Skills").click()' >/dev/null 2>&1
wait_js '(()=>{const a=document.querySelector(".mobile-drawer.right .mobile-drawer-tab.active");return !!a&&(a.getAttribute("aria-label")||"").trim()==="Skills"})()' 10
active=$(jsq 'document.querySelector(".mobile-drawer.right .mobile-drawer-tab.active")?.getAttribute("aria-label")?.trim()')
active=${active#\"}; active=${active%\"}
assert_eq "$active" "Skills" "REPRO 2: clicking Skills activates it"
skills=$(jsq 'document.querySelector(".mobile-drawer.right .module-panels")?1:0')
assert_eq "$skills" "1" "REPRO 2: Skills tab renders the module panel (content switched)"

# switch to Insights -> the shell view renders (content swapped again)
# card t_81d0901b: the Modules cockpit tab retired (module toggles are
# configuration now - the settings tab's MODULES section), so this step
# walks the strip's other shell-owned branch instead.
js 'Array.from(document.querySelectorAll(".mobile-drawer.right .mobile-drawer-tab")).find(t=>(t.getAttribute("aria-label")||"").trim()==="Insights").click()' >/dev/null 2>&1
wait_js '(()=>{const a=document.querySelector(".mobile-drawer.right .mobile-drawer-tab.active");return !!a&&(a.getAttribute("aria-label")||"").trim()==="Insights"})()' 10
active=$(jsq 'document.querySelector(".mobile-drawer.right .mobile-drawer-tab.active")?.getAttribute("aria-label")?.trim()')
active=${active#\"}; active=${active%\"}
assert_eq "$active" "Insights" "REPRO 2: clicking Insights activates it"
insights=$(jsq 'document.querySelector(".mobile-drawer.right .insights")?1:0')
assert_eq "$insights" "1" "REPRO 2: Insights tab renders its shell view (content switched)"
# and the retired tab has no chip in the drawer strip at all
modules_chip=$(jsq 'Array.from(document.querySelectorAll(".mobile-drawer.right .mobile-drawer-tab")).filter(t=>(t.getAttribute("aria-label")||"").trim()==="Modules").length')
assert_eq "$modules_chip" "0" "REPRO 2: the retired Modules tab is not a drawer chip"
step "ok: REPRO 2 - drawer tab bar switches content (Files -> Skills -> Insights)"

# card t_00e4a784: the settings gear is GLOBAL chrome - below the
# breakpoint it opens settings as a MAIN tab (the one surface that never
# collapses to a drawer), never as an inspector drawer tab.
js 'document.querySelector(".scrim")?.click()' >/dev/null 2>&1
wait_js '!document.querySelector(".scrim")' 10
open_layout_row "Settings"
wait_js '[...document.querySelectorAll(".dock-tab")].filter(t=>t.title==="Settings").length===1' 15
gtab=$(jsq '[...document.querySelectorAll(".dock-tab")].filter(t=>t.title==="Settings").length')
assert_eq "$gtab" "1" "REPRO 2b: the menubar gear opens a settings TAB on mobile"
gpanel=$(jsq 'document.querySelector(".settings")?1:0')
assert_eq "$gpanel" "1" "REPRO 2b: the mobile settings tab renders the knob panel"
step "ok: REPRO 2b - the gear reaches settings from every pane context on mobile"

# --- REPRO 3 (card t_4bf1d5b7, report 1): the menubar BOTTOM toggle ---
# below the breakpoint the zero-collapse CSS takes the .edge-bottom cell
# out of flow regardless of tree state - the toggle must drive the BOTTOM
# DRAWER (side="bottom"), and the desktop tree must survive the round-trip.
# At 420px the toggle is the Layout menu's "Bottom panel" row (t_051e0b66).
js 'document.querySelector(".scrim")?.click()' >/dev/null 2>&1
wait_js '!document.querySelector(".scrim")' 10
bottom_pane=$(jsq 'document.querySelector(".dock-pane.edge-bottom")?1:0')
[ "$bottom_pane" = "1" ] || die "no edge-bottom pane in the tree before the bottom-drawer repro"
open_layout_row "Bottom panel"
wait_js '!!document.querySelector(".mobile-drawer.bottom.open")' 10
bscrim=$(jsq 'document.querySelector(".scrim")?1:0')
bdrawer=$(jsq 'document.querySelector(".mobile-drawer.bottom.open")?1:0')
brect=$(jsq 'JSON.stringify((r=>({w:Math.round(r.width),h:Math.round(r.height),bottom:Math.round(r.bottom)}))(document.querySelector(".mobile-drawer.bottom.open")?.getBoundingClientRect()||{width:0,height:0,bottom:0}))')
brect=${brect#\"}; brect=${brect%\"}
assert_eq "$bscrim" "1" "REPRO 3: the bottom drawer opens over the scrim"
assert_eq "$bdrawer" "1" "REPRO 3: the bottom drawer opens (bottom.open)"
assert_eq "$bottom_pane" "$(jsq 'document.querySelector(".dock-pane.edge-bottom")?1:0')" "REPRO 3: the toggle left the tree alone (the edge-bottom cell never pruned)"
echo "$brect" | grep -q '"h":0' && die "REPRO 3: the bottom drawer has zero height (geometry broken)"
# card t_bb817cf5: REPRO 3 asserts the CURRENT bottom-home contract, and
# asserts it harder than the retired one did.
#   - the drawer's chips must EQUAL the desktop bottom strip captured above
#     (the registry's bottom-home floor - never a recipe-copied list), and
#   - a fresh drawer seats the strip's FIRST tab's view. That tab is the
#     integrated terminal (t_07ad4fda moved it ahead of Logs), and a tab
#     capsule paints its own root class, so the seat is .terminal-pane. A
#     registry reorder reds on the strip/active asserts above before this
#     pin can lie.
#   - then the strip's SECOND tab is clicked and the observability stream
#     must render: c006f9ac retired the raw tail, so the Logs tab seats
#     .obs-pane (not .logs-view / .logs-line), and the terminal view must
#     UNMOUNT - that is the "content switches with the tab" half.
btabs=$(jsq 'Array.from(document.querySelectorAll(".mobile-drawer.bottom.open .mobile-drawer-tab")).map(t=>(t.getAttribute("aria-label")||"").trim()).join(",")')
btabs=${btabs#\"}; btabs=${btabs%\"}
assert_eq "$btabs" "$bottom_strip" "REPRO 3: bottom drawer shows the registry bottom-home strip (== desktop strip)"
first_tab=${bottom_strip%%,*}
rest_tabs=${bottom_strip#*,}
[ "$rest_tabs" != "$bottom_strip" ] || die "REPRO 3: the bottom-home strip has a single tab ($bottom_strip)"
second_tab=${rest_tabs%%,*}
bactive=$(jsq 'document.querySelector(".mobile-drawer.bottom.open .mobile-drawer-tab.active")?.getAttribute("aria-label")?.trim()')
bactive=${bactive#\"}; bactive=${bactive%\"}
assert_eq "$bactive" "$first_tab" "REPRO 3: the drawer opens on the first bottom-home tab ($first_tab)"
poll_js '!!document.querySelector(".mobile-drawer.bottom.open .terminal-pane")' 15 || true
bterm=$(jsq 'document.querySelector(".mobile-drawer.bottom.open .terminal-pane")?1:0')
assert_eq "$bterm" "1" "REPRO 3: the first tab seats its view (.terminal-pane - the terminal is the bottom home's head tab)"
js "Array.from(document.querySelectorAll(\".mobile-drawer.bottom .mobile-drawer-tab\")).find(t=>(t.getAttribute(\"aria-label\")||\"\").trim()===\"$second_tab\").click()" >/dev/null 2>&1
poll_js '!!document.querySelector(".mobile-drawer.bottom.open .obs-pane")' 15 || true
bactive=$(jsq 'document.querySelector(".mobile-drawer.bottom.open .mobile-drawer-tab.active")?.getAttribute("aria-label")?.trim()')
bactive=${bactive#\"}; bactive=${bactive%\"}
assert_eq "$bactive" "$second_tab" "REPRO 3: clicking $second_tab activates it"
bobs=$(jsq 'document.querySelector(".mobile-drawer.bottom.open .obs-pane")?1:0')
assert_eq "$bobs" "1" "REPRO 3: $second_tab tab seats the observability stream (.obs-pane, c006f9ac - the raw tail is retired)"
bterm=$(jsq 'document.querySelector(".mobile-drawer.bottom.open .terminal-pane")?1:0')
assert_eq "$bterm" "0" "REPRO 3: the previous view unmounts (content actually switched)"
# close: the same Layout menu row closes the drawer again
open_layout_row "Bottom panel"
wait_js '!document.querySelector(".mobile-drawer.bottom.open")' 10
bclosed=$(jsq 'document.querySelector(".mobile-drawer.bottom.open")?1:0')
assert_eq "$bclosed" "0" "REPRO 3: the toggle closes the bottom drawer again"
step "ok: REPRO 3 - mobile bottom toggle opens the bottom drawer over a scrim, closes, tree untouched"

# --- desktop regression: the toggles still hide/show sidebars at desktop ---
js 'document.querySelector(".scrim")?.click()' >/dev/null 2>&1
wait_js '!document.querySelector(".scrim")' 10
ab set viewport 1200 800 >/dev/null 2>&1
wait_layout
js 'Array.from(document.querySelectorAll("button.icon-btn.edge-toggle")).find(b=>b.getAttribute("aria-label")==="Toggle left sidebar").click()' >/dev/null 2>&1
wait_js '!!document.querySelector(".dock-pane .sessions")' 10
after_close=$(jsq 'document.querySelector(".dock-pane .sessions")?1:0')
assert_eq "$after_close" "1" "desktop: reopen left sidebar (boot re-asserted edges on the breakpoint cross; toggle closes)"
js 'Array.from(document.querySelectorAll("button.icon-btn.edge-toggle")).find(b=>b.getAttribute("aria-label")==="Toggle left sidebar").click()' >/dev/null 2>&1
wait_layout
# closing again prunes; reopening brings it back
js 'Array.from(document.querySelectorAll("button.icon-btn.edge-toggle")).find(b=>b.getAttribute("aria-label")==="Toggle left sidebar").click()' >/dev/null 2>&1
wait_js '!!document.querySelector(".dock-pane .sessions")' 10
final=$(jsq 'document.querySelector(".dock-pane .sessions")?1:0')
assert_eq "$final" "1" "desktop: toggle hide/show round-trips the sidebar"
step "ok: desktop toggle hide/show unchanged"

assert_no_console_errors