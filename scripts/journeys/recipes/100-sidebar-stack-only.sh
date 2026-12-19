#!/bin/bash
# 100-sidebar-stack-only - canvas C2, THE SIDEBAR SHAPE LAW: a sidebar is TABS + ONE
# container stack. It never splits - no column split,
# no row split, no local split tree - and every stacking gesture lands a collapsible row
# of the shell's active view. The shell keeps its identity through all of it.
# Beats (the left sessions sidebar is both source and target):
#   1. hover its TOP quarter -> the stack zone lights and NO left/right zone exists
#      anywhere in that sidebar (the deleted gesture's entry point);
#   2. release on its LEFT quarter -> nothing splits and nothing is minted;
#   3. release on its TOP quarter -> the dragged view becomes a ROW of the shell's one
#      container (a section, never a second card, never a fresh pane);
#   4. the shell keeps the SIDEBAR strip: icon-only chips, no split-actions menu, no '+'.
. "${JROOT:?run must export JROOT}/lib.sh"

open_app
# deterministic stage: a prior run's persisted layout (this chrome profile is
# shared across suite invocations) must not leak a grown sidebar into the beats
jsq 'localStorage.removeItem("omega.dock-layout"); 1' >/dev/null 2>&1 || true
ab open "$JOURNEY_BASE_URL/" >/dev/null 2>&1 || true
ab wait --load networkidle >/dev/null 2>&1 || true
ab console --clear >/dev/null 2>&1 || true
ab wait --load networkidle >/dev/null 2>&1 || true

# the stage: the primary sidebar (sessions list) and a chip that may travel -
# the LOCKED sessions tab never joins a container, so the recipe drags the
# sidebar's last (non-locked) chip
left_exists=$(jsq 'document.querySelector(".dock-pane.pinned:not(.edge-bottom)") ? 1 : 0' 2>&1)
assert_eq "$left_exists" "1" "the primary sidebar renders"
chip_exists=$(jsq '[...document.querySelectorAll(".dock-pane.pinned:not(.edge-bottom) .dock-tab")].length > 0 ? 1 : 0' 2>&1)
assert_eq "$chip_exists" "1" "the sidebar carries a tab chip to drag"

panesBefore=$(jsq 'document.querySelectorAll("[data-pane-id]").length' 2>&1)
colsBefore=$(jsq 'document.querySelectorAll(".dock-split.column").length' 2>&1)
rowsBefore=$(jsq 'document.querySelectorAll(".dock-split.row").length' 2>&1)
step "ok: stage set ($panesBefore panes, $colsBefore column splits, $rowsBefore row splits)"

# BEAT 1 - the sidebar offers its vertical lane only: the TOP quarter lights a
# `top` zone, and no left/right zone can be produced inside that sidebar
js '(()=>{
  const chips=[...document.querySelectorAll(".dock-pane.pinned:not(.edge-bottom) .dock-tab")];
  const act=chips.find(t => t.classList.contains("active"));
  const src=chips.find(t => t !== act) || chips[chips.length-1];
  const dst=document.querySelector(".dock-pane.pinned:not(.edge-bottom)");
  if (!src||!dst) return "no stage";
  const dt=new DataTransfer();
  src.dispatchEvent(new DragEvent("dragstart",{dataTransfer:dt,bubbles:true}));
  const r=dst.getBoundingClientRect();
  const bar=dst.querySelector(".dock-tabbar");
  const top=bar?bar.getBoundingClientRect().bottom:r.top;
  window.__jrn_c2_dt=dt;
  dst.dispatchEvent(new DragEvent("dragover",{dataTransfer:dt,bubbles:true,clientX:r.left+r.width*0.5,clientY:top+(r.bottom-top)*0.08}));
  return "ok";
})()' >/dev/null 2>&1 || true
wait_js '!!document.querySelector(".dock-pane.pinned:not(.edge-bottom) .dock-drop-overlay[data-zone=top]")' 10
topZone=$(jsq 'document.querySelector(".dock-pane.pinned:not(.edge-bottom) .dock-drop-overlay[data-zone=top]") ? 1 : 0' 2>&1)
assert_eq "$topZone" "1" "the sidebar's top quarter lights the stack zone"

# the deleted gesture's entry point: no horizontal half exists in a sidebar -
# hovering its LEFT quarter (the same x recipe 71 splits a main pane with)
# must never light a left/right zone inside that sidebar
js '(()=>{
  const dt=window.__jrn_c2_dt;
  const dst=document.querySelector(".dock-pane.pinned:not(.edge-bottom)");
  if (!dt||!dst) return "no gesture";
  const r=dst.getBoundingClientRect();
  const bar=dst.querySelector(".dock-tabbar");
  const top=bar?bar.getBoundingClientRect().bottom:r.top;
  dst.dispatchEvent(new DragEvent("dragover",{dataTransfer:dt,bubbles:true,clientX:r.left+r.width*0.08,clientY:top+(r.bottom-top)*0.5}));
  return "ok";
})()' >/dev/null 2>&1 || true
sideZone=$(jsq '(()=>{const s=document.querySelector(".dock-pane.pinned:not(.edge-bottom)");if(!s)return "no sidebar";return s.querySelector(".dock-drop-overlay[data-zone=left], .dock-drop-overlay[data-zone=right]") ? 1 : 0})()' 2>&1)
assert_eq "$sideZone" "0" "a sidebar body has no left/right half (the split gesture is gone)"

# BEAT 2 - release on the LEFT quarter: a FOLD (the same-pane center read). A
# sidebar has no column split to enter, so nothing is minted and nothing grows.
out2=$(js '(()=>{
  const dt=window.__jrn_c2_dt;
  const dst=document.querySelector(".dock-pane.pinned:not(.edge-bottom)");
  if (!dt||!dst) return "no gesture";
  const r=dst.getBoundingClientRect();
  const bar=dst.querySelector(".dock-tabbar");
  const top=bar?bar.getBoundingClientRect().bottom:r.top;
  dst.dispatchEvent(new DragEvent("drop",{dataTransfer:dt,bubbles:true,clientX:r.left+r.width*0.08,clientY:top+(r.bottom-top)*0.5}));
  return "ok";
})()' 2>&1)
step "left-quarter release: $out2"
wait_js '!document.querySelector(".dock-drop-overlay")' 10
panesAfter2=$(jsq 'document.querySelectorAll("[data-pane-id]").length' 2>&1)
assert_eq "$panesAfter2" "$panesBefore" "the left-quarter drop minted no pane"
rowsAfter2=$(jsq 'document.querySelectorAll(".dock-split.row").length' 2>&1)
assert_eq "$rowsAfter2" "$rowsBefore" "no row split appeared beside the sidebar"
noSplitAfter2=$(jsq 'document.querySelector(".dock-pane.pinned:not(.edge-bottom) > .dock-split") ? 1 : 0' 2>&1)
assert_eq "$noSplitAfter2" "0" "the sidebar grew nothing (no split tree)"

# BEAT 3 - release on the TOP quarter: the sidebar STACKS - the dragged view becomes a
# ROW of the shell's one container (no pane minted, no local split tree, no second card).
# BEAT 2's center release FOCUSED the chip it carried, so that chip IS the shell's active
# tab now, and a chip never stacks into its own container (the self-dock refusal). The
# source is therefore a chip that is NOT the active one - read from the DOM, never
# guessed - and never the locked sessions chip, which never joins a container. The shell
# carries two chips (the locked Sessions tab and the cron view), so focus the locked
# Sessions chip again first; otherwise the only other chip is the active one.
js '(()=>{const s=document.querySelector(".dock-pane.pinned:not(.edge-bottom)"); if(!s) return 0; const t=[...s.querySelectorAll(".dock-tab")].find(x=>((x.getAttribute("aria-label")||x.title||"").trim())==="Sessions"); if(!t) return 0; if(t.classList.contains("active")) return 1; t.click(); return 1;})()' >/dev/null 2>&1 || true
wait_js '(()=>{const s=document.querySelector(".dock-pane.pinned:not(.edge-bottom)"); if(!s) return false; const t=[...s.querySelectorAll(".dock-tab")].find(x=>((x.getAttribute("aria-label")||x.title||"").trim())==="Sessions"); return !!(t && t.classList.contains("active"));})()' 10
active3=$(jsq '(()=>{const s=document.querySelector(".dock-pane.pinned:not(.edge-bottom)");const a=s?s.querySelector(".dock-tab.active"):null;return a?Number.parseInt(a.dataset.index,10):-1})()' 2>&1 | tr -d '"')
src3=$(jsq '(()=>{const s=document.querySelector(".dock-pane.pinned:not(.edge-bottom)");if(!s)return "";const a=Number.parseInt((s.querySelector(".dock-tab.active")||{dataset:{}}).dataset.index,10);const chips=[...s.querySelectorAll(".dock-tab")].filter(t=>{const n=(t.getAttribute("aria-label")||t.title||"").trim();return Number.parseInt(t.dataset.index,10)!==a && n!=="Sessions"});const pick=chips.find(t=>((t.getAttribute("aria-label")||t.title||"").trim())==="Cron")||chips[0];return pick?((pick.getAttribute("aria-label")||pick.title||"").trim()):""})()' 2>&1 | tr -d '"')
assert_ne "$src3" "" "the sidebar carries a second chip"
step "ok: stack source is $src3 (the shell's active chip is index $active3)"

out3=$(js "(()=>{
  const dt=new DataTransfer();
  const dst=document.querySelector('.dock-pane.pinned:not(.edge-bottom)');
  if(!dst) return 'no gesture';
  const active=Number.parseInt((dst.querySelector('.dock-tab.active')||{dataset:{}}).dataset.index,10);
  const chips=[...dst.querySelectorAll('.dock-tab')].filter(t=>{const n=(t.getAttribute('aria-label')||t.title||'').trim();return Number.parseInt(t.dataset.index,10)!==active && n!=='Sessions'});
  const src=chips.find(t=>((t.getAttribute('aria-label')||t.title||'').trim())==='$src3')||chips[0];
  if(!src) return 'no source chip';
  src.dispatchEvent(new DragEvent('dragstart',{dataTransfer:dt,bubbles:true}));
  const r=dst.getBoundingClientRect();
  const bar=dst.querySelector('.dock-tabbar');
  const top=bar?bar.getBoundingClientRect().bottom:r.top;
  const x=r.left+r.width*0.5, y=top+(r.bottom-top)*0.2;
  dst.dispatchEvent(new DragEvent('dragover',{dataTransfer:dt,bubbles:true,clientX:x,clientY:y}));
  dst.dispatchEvent(new DragEvent('drop',{dataTransfer:dt,bubbles:true,clientX:x,clientY:y}));
  src.dispatchEvent(new DragEvent('dragend',{dataTransfer:dt,bubbles:true}));
  return 'ok: '+((src.getAttribute('aria-label')||src.title||'').trim());
})()" 2>&1)
step "stack release: $out3"
wait_js '(()=>{const s=document.querySelector(".dock-pane.pinned:not(.edge-bottom)");return !!(s && s.querySelectorAll(":scope > .dock-stack > .dock-section").length >= 2)})()' 10
panesAfter3=$(jsq 'document.querySelectorAll("[data-pane-id]").length' 2>&1)
assert_eq "$panesAfter3" "$panesBefore" "the sidebar stacked a ROW (no pane minted)"
builtSplit=$(jsq '(()=>{const s=document.querySelector(".dock-pane.pinned:not(.edge-bottom)");return s ? s.querySelectorAll(":scope > .dock-split").length : -1})()' 2>&1)
assert_eq "$builtSplit" "0" "no local split tree: a shell never splits"
stackRows=$(jsq '(()=>{const s=document.querySelector(".dock-pane.pinned:not(.edge-bottom)");return s ? s.querySelectorAll(":scope > .dock-stack > .dock-section").length : -1})()' 2>&1)
assert_eq "$stackRows" "2" "the shell's stack is two collapsible rows"

# BEAT 4 - the shell keeps the SIDEBAR strip: icon-only chips, and no split-actions
# menu and no '+' (the shape law's entry points are gone with the gesture) - a text
# strip in a narrow pane was the bleed class
leafIcon=$(jsq '(()=>{const s=document.querySelector(".dock-pane.pinned:not(.edge-bottom)");if(!s)return 0;const tabs=[...s.querySelectorAll(":scope > .dock-tabbar .dock-tab")];return tabs.length>0 && tabs.every(t=>t.classList.contains("ic-only")) ? 1 : 0})()' 2>&1)
assert_eq "$leafIcon" "1" "the sidebar renders icon-only chips"
leafMenu=$(jsq '(()=>{const s=document.querySelector(".dock-pane.pinned:not(.edge-bottom)");if(!s)return -1;return s.querySelectorAll(".dock-tab-btn.actions").length})()' 2>&1)
assert_eq "$leafMenu" "0" "no split-actions menu inside a sidebar"
leafNew=$(jsq '(()=>{const s=document.querySelector(".dock-pane.pinned:not(.edge-bottom)");if(!s)return -1;return s.querySelectorAll(".dock-tab-new").length})()' 2>&1)
assert_eq "$leafNew" "0" "no '+' inside a sidebar"

# BEAT 5 - THE CONTAINER STACK (part 3): a chip released ON another chip joins its
# container (no pane minted), the sections render host-first, one collapses to its
# header alone while the other stays open, the arrows walk the headers, and the
# collapsed state survives a reload (the record keeps it beside the grouping). The
# INSPECTOR is untouched by beats 1-4, so its chips are the stage.
inspector_exists=$(jsq 'document.querySelector(".dock-pane.kind-files:not(.edge-bottom)") ? 1 : 0' 2>&1 | tr -d '"')
assert_eq "$inspector_exists" "1" "the inspector sidebar renders"
inspector_pair=$(jsq '(()=>{const p=document.querySelector(".dock-pane.kind-files:not(.edge-bottom)");return p && p.querySelectorAll(".dock-tab").length >= 2 ? 1 : 0})()' 2>&1 | tr -d '"')
assert_eq "$inspector_pair" "1" "the inspector carries two chips to join"
panesBeforeJoin=$(jsq 'document.querySelectorAll("[data-pane-id]").length' 2>&1 | tr -d '"')

js '(()=>{
  const pane=document.querySelector(".dock-pane.kind-files:not(.edge-bottom)");
  if(!pane) return "no inspector";
  const chips=[...pane.querySelectorAll(".dock-tab")];
  const host=chips.find(c=>((c.getAttribute("aria-label")||c.textContent||"").trim())==="Files")||chips[0];
  const src=chips.find(c=>c!==host);
  if(!host||!src) return "no pair";
  const dt=new DataTransfer();
  src.dispatchEvent(new DragEvent("dragstart",{dataTransfer:dt,bubbles:true}));
  const r=host.getBoundingClientRect();
  const x=r.left+r.width*0.5, y=r.top+r.height*0.5;
  host.dispatchEvent(new DragEvent("dragover",{dataTransfer:dt,bubbles:true,clientX:x,clientY:y}));
  host.dispatchEvent(new DragEvent("drop",{dataTransfer:dt,bubbles:true,clientX:x,clientY:y}));
  src.dispatchEvent(new DragEvent("dragend",{dataTransfer:dt,bubbles:true}));
  return "ok";
})()' >/dev/null 2>&1 || true
wait_js '(()=>{const p=document.querySelector(".dock-pane.kind-files:not(.edge-bottom)");return !!(p && p.querySelectorAll(".dock-section").length===2)})()' 10
panesAfterJoin=$(jsq 'document.querySelectorAll("[data-pane-id]").length' 2>&1 | tr -d '"')
assert_eq "$panesAfterJoin" "$panesBeforeJoin" "the join minted no pane (a container, not a second pane)"
memberTitle=$(jsq '(()=>{const p=document.querySelector(".dock-pane.kind-files:not(.edge-bottom)");const t=[...p.querySelectorAll(".stack-header-toggle")].map(h=>h.getAttribute("aria-label"));return t.length===2?t[1]:""})()' 2>&1 | tr -d '"')
assert_ne "$memberTitle" "Files" "the joined section is a second view, not the host"
sectionTitles=$(jsq '[...document.querySelectorAll(".dock-pane.kind-files:not(.edge-bottom) .stack-header-toggle")].map(h=>h.getAttribute("aria-label")).join("|")' 2>&1 | tr -d '"')
assert_eq "$sectionTitles" "Files|$memberTitle" "the host section comes first, each named by its view title"
expandedAll=$(jsq '[...document.querySelectorAll(".dock-pane.kind-files:not(.edge-bottom) .stack-header-toggle")].every(h=>h.getAttribute("aria-expanded")==="true") ? 1 : 0' 2>&1 | tr -d '"')
assert_eq "$expandedAll" "1" "every section starts expanded"

# collapse the host's section: the row stays, the body goes hidden (out of the rendering and,
# via inert, out of the tab order)
jsq '(()=>{const h=[...document.querySelectorAll(".dock-pane.kind-files:not(.edge-bottom) .stack-header-toggle")].find(h=>h.getAttribute("aria-label")==="Files");if(!h)return 0;h.click();return 1})()' >/dev/null 2>&1 || true
wait_js '(()=>{const p=document.querySelector(".dock-pane.kind-files:not(.edge-bottom)");const h=[...p.querySelectorAll(".stack-header-toggle")].find(h=>h.getAttribute("aria-label")==="Files");return !!(h && h.getAttribute("aria-expanded")==="false")})()' 10
collapsedBodies=$(jsq '(()=>{const s=document.querySelector(".dock-pane.kind-files:not(.edge-bottom) .dock-section.collapsed");if(!s)return -1;return [...s.querySelectorAll(".dock-section-body")].filter(b=>getComputedStyle(b).display!=="none").length})()' 2>&1 | tr -d '"')
assert_eq "$collapsedBodies" "0" "the collapsed section shows its header only"
otherOpen=$(jsq '(()=>{const hs=[...document.querySelectorAll(".dock-pane.kind-files:not(.edge-bottom) .stack-header-toggle")];const o=hs.find(h=>h.getAttribute("aria-label")!=="Files");return o && o.getAttribute("aria-expanded")==="true" ? 1 : 0})()' 2>&1 | tr -d '"')
assert_eq "$otherOpen" "1" "the other section stays expanded (one collapsed, one open)"

# the keyboard contract, with REAL key events: Space and Enter both activate the focused
# toggle (it is a native button), and ArrowDown walks to the next section's toggle.
headerSel='.dock-pane.kind-files .stack-header-toggle[aria-label="Files"]'
ab focus "$headerSel" >/dev/null 2>&1 || true
ab press Space >/dev/null 2>&1 || true
wait_js '(()=>{const h=document.querySelector(".dock-pane.kind-files .stack-header-toggle[aria-label=\"Files\"]");return !!(h && h.getAttribute("aria-expanded")==="true")})()' 10
step "ok: Space expands the focused section header"
ab press Space >/dev/null 2>&1 || true
wait_js '(()=>{const h=document.querySelector(".dock-pane.kind-files .stack-header-toggle[aria-label=\"Files\"]");return !!(h && h.getAttribute("aria-expanded")==="false")})()' 10
step "ok: Space collapses it again"
ab press Enter >/dev/null 2>&1 || true
wait_js '(()=>{const h=document.querySelector(".dock-pane.kind-files .stack-header-toggle[aria-label=\"Files\"]");return !!(h && h.getAttribute("aria-expanded")==="true")})()' 10
step "ok: Enter expands the same header"
ab press Enter >/dev/null 2>&1 || true
wait_js '(()=>{const h=document.querySelector(".dock-pane.kind-files .stack-header-toggle[aria-label=\"Files\"]");return !!(h && h.getAttribute("aria-expanded")==="false")})()' 10
step "ok: Enter collapses it again"
ab press ArrowDown >/dev/null 2>&1 || true
arrowTo=$(jsq '(()=>{const a=document.activeElement;return a?(a.getAttribute("aria-label")||""):""})()' 2>&1 | tr -d '"')
assert_eq "$arrowTo" "$memberTitle" "ArrowDown moves focus to the next section header"

# the record keeps the collapse: a reload restores the same closed section
ab open "$JOURNEY_BASE_URL/" >/dev/null 2>&1 || true
ab wait --load networkidle >/dev/null 2>&1 || true
wait_js '(()=>{const p=document.querySelector(".dock-pane.kind-files:not(.edge-bottom)");if(!p||p.querySelectorAll(".dock-section").length!==2)return false;const h=[...p.querySelectorAll(".stack-header-toggle")].find(h=>h.getAttribute("aria-label")==="Files");return !!(h && h.getAttribute("aria-expanded")==="false")})()' 20
step "ok: the collapsed section survived the reload (the layout record keeps it)"

assert_no_console_errors
