<template>
  <div
    ref="paneEl"
    class="dock-pane dock-cell"
    :class="[
      kindClass,
      {
        'drop-hover': dropHover,
        'drop-refused': refusedIdx !== null,
        pinned,
        narrow: paneNarrow,
        'edge-bottom': node.edge === 'bottom',
        // Endo's comment: the fullscreen VIEW rides the pane class - bottompanel.css
        // owns the takeover; the sidebars never hide (Endo: they stay as-is, still
        // self-toggled)
        'bottom-fullscreen': node.edge === 'bottom' && api.bottomFullscreen.value,
      },
    ]"
    :style="cellStyle"
    :data-pane-id="node.id"
    @pointerdown.capture="api.notePaneFocus(node.id)"
    @contextmenu="onPaneContextMenu"
    @dragover="onPaneDragOver"
    @dragleave="onPaneDragLeave"
    @drop="onPaneDrop">
    <!-- the pane's tab bar IS the header (35px, MenuBar contract) - the kit's band row. -->
    <TabBand
      ref="tabBandRef"
      class="dock-tabbar"
      strip
      @contextmenu="onStripContextMenu">
      <template v-if="node.tabs.length">
        <TabStrip
          :tabs="stripTabs"
          @select="(index) => api.focus(node.id, index)"
          @tabmenu="onTabContextMenu"
          @close="onTabClose"
          @auxclick="onStripAuxClick"
          @mousedown="onStripMouseDown"
          @dragstart="onTabDragStart"
          @dragover="onTabbarDragOver"
          @drop="onTabbarDrop">
          <BandButton
            v-if="!pinned"
            class="dock-tab-new"
            :class="{ 'caret-before': dropIdx === node.tabs.length, 'door-dimmed': draftFocused }"
            label="new session"
            :aria-disabled="draftFocused || undefined"
            :tabindex="draftFocused ? -1 : undefined"
            :title="draftFocused ? 'the draft conversation already has the focus' : 'new session'"
            @click.stop="newSession()">
              +
            </BandButton>
        </TabStrip>
        <BandButton
          v-if="node.edge === 'bottom'"
          class="dock-tab-btn"
          :label="api.bottomFullscreen.value ? 'exit logs fullscreen' : 'logs fullscreen'"
          :title="api.bottomFullscreen.value ? 'exit fullscreen' : 'fullscreen'"
          @click.stop="api.toggleBottomFullscreen()">
          ⛶
        </BandButton>
        <BandButton
          v-if="!pinned"
          class="dock-tab-btn actions"
          label="pane actions"
          title="pane actions"
          @click.stop="toggleActionsMenu">
          ⋯
        </BandButton>
      </template>
      <template v-else>
        <span class="dock-tabs empty" />
        <BandButton
          v-if="api.canRemovePane(node.id)"
          class="dock-tab-btn"
          label="remove pane"
          title="remove pane"
          @click.stop="api.remove(node.id)">
          ×
        </BandButton>
      </template>
      <!-- the bottom shell's own X: the edge is pinned, so its close is the menubar
           toggle's hide (the layout record remembers the closed edge), never a pane
           remove. Same glyph and class as the strip's close. -->
      <BandButton
        v-if="node.edge === 'bottom'"
        class="dock-tab-btn dock-pane-close"
        label="close bottom panel"
        title="close bottom panel"
        @click.stop="api.toggleBottom()">
        ×
      </BandButton>
    </TabBand>

    <!-- THE STACK: a container holding more than one view renders one collapsible row per
         member, each row carrying its own header (the kit's StackHeader); a one-view
         container keeps the plain outlet, where the band title IS the view's title. A sash
         between rows trades their heights. -->
    <div
      v-if="stackViews.length > 1"
      ref="stackEl"
      class="dock-stack">
      <template
        v-for="(view, i) in stackViews"
        :key="sectionKey(view)">
        <DockSection
          :title="tabTitle(view)"
          :tab-key="sectionKey(view)"
          :icon="tabIcon(view)"
          :expanded="!sectionCollapsed(view)"
          :style="sectionStyle(view)"
          :draggable="stackMemberIndex(view) !== null"
          :pane-id="node.id"
          :host-index="activeIndex"
          :member-index="stackMemberIndex(view)"
          :insert-edge="insertEdgeFor(view)"
          @toggle="toggleSection(sectionKey(view))">
          <div class="dock-content">
            <slot
              :name="sectionOutlet(view)"
              :pane="node.id"
              :tab="view" />
          </div>
        </DockSection>
        <div
          v-if="i < stackViews.length - 1"
          class="dock-sash"
          role="separator"
          aria-orientation="horizontal"
          aria-label="resize the members"
          @pointerdown="startSash($event, view)" />
      </template>
    </div>

    <!-- the pane's active tab: the slot app.vue forwards by outlet name -->
    <div
      v-else-if="outletName"
      class="dock-content">
      <slot
        :name="outletName"
        :pane="node.id"
        :tab="activeTab" />
    </div>

    <!--
      an empty pane's component menu is gone on purpose: the canvas class-law + menu work
      owns adding views; until then a drop (or a menubar/palette opener) refills the pane.
    -->
    <div
      v-else
      class="dock-empty" />

    <div
      v-if="menuOpen"
      class="dock-menu"
      role="menu"
      aria-label="pane actions"
      @click.stop>
      <BandButton
        v-for="row in menuRows"
        :key="row.id"
        class="dock-menu-btn"
        role="menuitem"
        :label="row.label"
        @click="row.run()">
        {{ row.label }}
      </BandButton>
      <BandButton
        v-if="canSplit('row')"
        class="dock-menu-btn"
        role="menuitem"
        label="split right"
        @click="api.split(node.id, 'row', 'after')">
        split right
      </BandButton>
      <BandButton
        v-if="canSplit('column')"
        class="dock-menu-btn"
        role="menuitem"
        label="split down"
        @click="api.split(node.id, 'column', 'after')">
        split down
      </BandButton>
      <BandButton
        v-if="api.canRemovePane(node.id)"
        class="dock-menu-btn danger"
        role="menuitem"
        label="remove pane"
        @click="api.remove(node.id)">
        remove pane
      </BandButton>
    </div>
    <div
      v-if="dropZone"
      class="dock-drop-overlay"
      :data-zone="dropZone">
      <div
        class="dock-drop-zone"
        :class="{ refused: predicted?.refused }"
        :style="zoneStyle">
        <DockGhost
          v-if="predicted"
          :preview="predicted"
          :drag="dragGhost" />
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
  import { computed, inject, onBeforeUnmount, onMounted, ref, watch } from "vue";
  import {
    DOCK_API_KEY,
    DOCK_CHAT_OPEN_KEY,
    DOCK_TAB_TITLE_KEY,
    DOCK_DRAFT_FOCUS_KEY,
    containerViews,
    findComponentTab,
    lastTabLocked as lastTabLockedIn,
    resolveSashPair,
    sectionKeyOf,
    type DockPane as DockPaneNode,
    type DockTab,
  } from "../composables/dock";
  import {
    COMPONENT_TITLES,
    DOCK_TAB_DESCRIPTION_KEY,
    MODULE_FORM_TAB_OWNERS,
    clippedTabMenuItems,
    dockTabMenuItems,
    dockableIcon,
    dockableOf,
    hiddenTabMenuItems,
    isClosableTab,
    moduleOwnership,
    type DockComponentName,
    type StripChip,
  } from "../composables/dockables";
  import { modulePanels } from "../composables/module-panels.generated";
  import { moduleTabs } from "../composables/module-tabs.generated";
  import { jumpToSettingsSection } from "../composables/settingsJump";
  import { moduleSelection } from "./settings/settingsNav";
  import { CONTEXT_MENU_KEY, type ContextMenuEntry, type ContextMenuItem } from "../composables/contextMenu";
  import { endGesture, onGestureEnd, tabDrag, tabDropTarget, zoneForPointer, zoneRectFractions, type DragZone, type TabChipRect, type TabDropTarget, type ZoneRect } from "../composables/dockdnd";
  import { splitFitsZone, paneMenuItems, type SplitDirection } from "../composables/panes";
  import { ghostPreview, ghostRegistry, type GhostPreview } from "../composables/dockghost";
  import {
    foreignDropTargetAt,
    foreignInsertIndex,
    type StackRowRect,
  } from "../composables/stackmember";
  import DockGhost from "./DockGhost.vue";
  import DockSection from "./DockSection.vue";
  import TabBand from "./ui/TabBand.vue";
  import TabStrip from "./ui/TabStrip.vue";
  import BandButton from "./ui/BandButton.vue";
  import { chipSeats, iconOnlyStrip, type TabStripEntry } from "./ui/tabStrip";
  import { glyphKindFor, glyphIcon } from "../../../harness/files/ui/rowicon";
  import { notificationsBadgeText } from "./shell/notificationFeed";
  import { useNarrow } from "../composables/narrow";

  const props = defineProps<{
    node: DockPaneNode;
    cellStyle?: Record<string, string>;
  }>();

  const api = inject(DOCK_API_KEY)!;
  const openChat = inject(DOCK_CHAT_OPEN_KEY, null);
  const draftFocus = inject(DOCK_DRAFT_FOCUS_KEY, null);
  // the shell's ONE menu service (CONTEXT_MENU_KEY): the pane never opens a menu of its own
  const contextMenu = inject(CONTEXT_MENU_KEY, null);
  // the pane root: the zone math, the strip's reachability and the narrow measure all read it
  const paneEl = ref<HTMLElement | null>(null);
  const paneNarrow = useNarrow(paneEl);

  /** hand a row list to the injected menu; false when nothing fireable exists */
  function openRows(
    rows: readonly ContextMenuEntry[],
    at: { clientX: number; clientY: number },
  ): boolean {
    return contextMenu ? contextMenu.open(rows, at) : false;
  }
  const draftFocused = computed(() => draftFocus?.value === true);
  const tabTitleFor = inject(DOCK_TAB_TITLE_KEY, null);

  function tabTitle(tab: DockTab): string {
    return tabTitleFor?.(tab) ?? COMPONENT_TITLES[tab.component];
  }

  // the chat tab's description rides the chip's tooltip, resolved from the pushed
  // description or the session row; a non-chat tab or an empty answer carries none.
  const tabDescriptionFor = inject(DOCK_TAB_DESCRIPTION_KEY, null);
  function tabDescription(tab: DockTab): string {
    if (tab.component !== "chat") return "";
    return tabDescriptionFor?.(tab) ?? "";
  }

  // the pinned identity is the EDGE MARKER; the SIDEBAR ZONE carries the same identity, so
  // a pane inside a sidebar's stack reads as a sidebar pane too - one strip shape, no split
  // actions.
  const paneZone = computed(() => api.zoneOf(props.node.id));
  const inSidebarZone = computed(() => {
    const z = paneZone.value;
    return z === "left" || z === "right";
  });
  const pinned = computed(() => props.node.edge !== undefined || inSidebarZone.value);

  // THE HIDDEN CHIP: hiding is a visibility flag, never a close - the tab keeps its seat,
  // its ref and its pane. The strip renders only visible chips, and the pane body follows
  // the ACTIVE chip when it is visible, else the first that is, so hiding never blanks a pane.
  const hiddenTabs = computed(() => api.hiddenTabs.value);
  function tabHidden(tab: DockTab): boolean {
    return hiddenTabs.value.includes(tab.component);
  }
  const visibleCount = computed(() => props.node.tabs.filter((t) => !tabHidden(t)).length);
  const activeIndex = computed(() => {
    const active = props.node.tabs[props.node.active];
    if (active && !tabHidden(active)) return props.node.active;
    const first = props.node.tabs.findIndex((t) => !tabHidden(t));
    return first >= 0 ? first : props.node.active;
  });
  const activeTab = computed(() => props.node.tabs[activeIndex.value]);
  // THE SHAPE LAW: which split actions this pane may OFFER. A sidebar stacks, so its panes
  // offer no side-by-side split at all - the entry point is gone, never a greyed-out button.
  function canSplit(direction: SplitDirection): boolean {
    const z = paneZone.value;
    return z !== null && splitFitsZone(z, direction);
  }
  // the X renders on EVERY closable-class tab: the last-main-pane law protects the PANE
  // (removePane), never the tabs.
  function tabClosable(t: DockTab): boolean {
    return isClosableTab(t.component);
  }
  // the SAME predicate closeTab's guard reads, so the dimmed surface cannot drift from it
  const lastTabLocked = computed(() => lastTabLockedIn(api.tree.value, props.node));
  function onTabClose(index: number) {
    if (lastTabLocked.value) return;
    api.closeTab(props.node.id, index);
  }

  // MIDDLE-CLICK CLOSES, the VS Code gesture. The strip root hears both halves: the
  // chip under the pointer names the tab, and the close control keeps its own click.
  // The autoscroll is armed by mousedown, so cancelling button 1 there is what keeps
  // the strip from scrolling; the auxclick half is the close door.
  function middleClickIndex(e: MouseEvent): number | null {
    if (e.button !== 1) return null;
    const target = e.target as HTMLElement | null;
    if (!target?.closest || target.closest(".dock-tab-close")) return null;
    const chip = target.closest(".dock-tab") as HTMLElement | null;
    const index = Number.parseInt(chip?.dataset.index ?? "-1", 10);
    return index >= 0 && index < props.node.tabs.length ? index : null;
  }
  function onStripMouseDown(e: MouseEvent) {
    if (middleClickIndex(e) === null) return;
    e.preventDefault();
  }
  function onStripAuxClick(e: MouseEvent) {
    const index = middleClickIndex(e);
    if (index === null) return;
    e.preventDefault();
    onTabClose(index);
  }

  // SPEC 13: a module panel's tab menu carries one "Settings" row that opens the settings
  // page with that panel's module picked. The owner map is the ONE join the module gate
  // reads; the shell's form/config tabs name their module in MODULE_FORM_TAB_OWNERS.
  const moduleOwner = moduleOwnership(modulePanels, moduleTabs);
  function settingsModuleOf(component: string): string | null {
    return moduleOwner.get(component) ?? MODULE_FORM_TAB_OWNERS[component] ?? null;
  }
  function openSettingsForModule(module: string): void {
    jumpToSettingsSection(moduleSelection(module));
    const found = findComponentTab(api.tree.value, "settings");
    if (found) {
      api.focus(found.paneId, found.index);
      return;
    }
    api.openSingleton(api.ensureMainPane(), "settings");
  }

  // The right-click SELECTS the tab it menus, so the verbs land on the tab the user pointed
  // at. The item closures capture that index, never the active tab. Hide is the secondary
  // sidebar's own axis: the strip keeps one chip, and that chip's right-click restores the rest.
  function onTabContextMenu(index: number, e: MouseEvent) {
    api.focus(props.node.id, index);
    const secondary = paneZone.value === "right";
    const tab = props.node.tabs[index];
    const settingsModule = tab ? settingsModuleOf(tab.component) : null;
    void openRows(
      dockTabMenuItems(props.node, index, {
        close: () => api.closeTab(props.node.id, index),
        closeOthers: () => closeOtherTabs(index),
        lastTabLocked: lastTabLocked.value,
        ...(settingsModule
          ? { settings: () => openSettingsForModule(settingsModule) }
          : {}),
        ...(secondary
          ? {
              hide: () => api.setTabHidden(props.node.tabs[index]!.component, true),
              visibleCount: visibleCount.value,
            }
          : {}),
        // THE UNSTACK (Q11): the host's own chip names each view it holds, and the verb
        // returns that view to its seat-map home
        ...(tab?.members?.length
          ? {
              unstack: (memberIndex: number) =>
                api.unstackView(props.node.id, index, memberIndex),
              memberTitle: (component: DockComponentName) =>
                tabTitle({ component }),
            }
          : {}),
      }),
      e,
    );
  }

  // THE PANE AREA: the pane's own chrome (its strip's empty band, an empty pane's body)
  // menus the verbs the pane's actions popup already carries. Content keeps the browser's
  // native menu (chat text, previews, links - the chrome line), a tab chip opens its own,
  // and a pinned pane (a sidebar, the bottom shell) has no close and no split action at
  // all, so it registers nothing.
  function onPaneContextMenu(e: MouseEvent) {
    if (e.defaultPrevented) return; // an inner chrome surface (the terminal) already claimed it
    if (pinned.value) return;
    const el = e.target as HTMLElement | null;
    if (el?.closest?.(".dock-content, .dock-tab, .dock-menu")) return;
    const rows = paneMenuItems({
      closePane: api.canRemovePane(props.node.id) ? () => api.remove(props.node.id) : null,
      splitRight: canSplit("row") ? () => api.split(props.node.id, "row", "after") : null,
      splitDown: canSplit("column") ? () => api.split(props.node.id, "column", "after") : null,
    });
    if (rows.length === 0) return;
    if (openRows(rows, e)) e.preventDefault();
  }

  // THE SIDEBAR TITLE BAR holds the HIDDEN chips' restore list (hiding is the secondary
  // sidebar's axis); every strip also offers the chips its scroll band cuts off, because a
  // clipped chip has no other door. Nothing to offer keeps the browser's own menu.
  function hiddenStripRows(): ContextMenuEntry[] {
    if (paneZone.value !== "right") return [];
    return hiddenTabMenuItems(
      props.node,
      api.hiddenTabs.value,
      (component) => COMPONENT_TITLES[component],
      (component) => api.setTabHidden(component, false),
    );
  }

  function onStripContextMenu(e: MouseEvent) {
    const rows: ContextMenuEntry[] = [...hiddenStripRows(), ...clippedRowsNow()];
    if (rows.length === 0) return;
    e.preventDefault();
    void openRows(rows, e);
  }

  // Descending, so every index not yet visited is still the one the store holds: closeTab
  // refuses an uncloseable tab and the last main pane's locked tab, and the selected tab is
  // never closed, so this pane never empties.
  function closeOtherTabs(index: number) {
    const count = props.node.tabs.length;
    for (let i = count - 1; i >= 0; i -= 1) {
      if (i === index) continue;
      api.closeTab(props.node.id, i);
    }
  }

  const outletName = computed(() => {
    const c = activeTab.value?.component;
    // an EMPTY pane (a fresh split group, a shell drained by a drag) has no outlet.
    if (!c) return null;
    return "pane-" + c as `pane-${DockComponentName}`;
  });

  // THE STACK: the active container's views, host first. More than one renders sections;
  // one keeps the plain outlet and the band title stays the view's title. A hidden
  // view stays hidden here too - the chip's visibility flag governs its section alike.
  // Collapse is per-section state on the host tab: the layout record persists it.
  const stackViews = computed(() =>
    (activeTab.value ? containerViews(activeTab.value) : []).filter((v) => !tabHidden(v)),
  );
  /** the member's index among the container's members, unfiltered: the hidden-filtered
   *  section list skips rows, so its position never addresses `members` directly. */
  function stackMemberIndex(view: DockTab): number | null {
    const tab = activeTab.value;
    if (!tab) return null;
    const index = containerViews(tab).indexOf(view) - 1;
    return index >= 0 ? index : null;
  }
  function sectionKey(view: DockTab): string {
    return sectionKeyOf(view);
  }
  function sectionCollapsed(view: DockTab): boolean {
    return (activeTab.value?.collapsed ?? []).includes(sectionKeyOf(view));
  }
  function sectionOutlet(view: DockTab): `pane-${DockComponentName}` {
    return "pane-" + view.component as `pane-${DockComponentName}`;
  }
  /** the section a foreign drag would land above/below: the pointer's row, read once for
   *  every row, so the line renders on the row the geometry named */
  function insertEdgeFor(view: DockTab): "before" | "after" | null {
    const row = insertRow.value;
    if (row === null) return null;
    return (stackMemberIndex(view) ?? -1) === row ? insertEdge.value : null;
  }
  function toggleSection(key: string): void {
    if (!activeTab.value) return;
    api.setSectionCollapsed(
      props.node.id,
      activeIndex.value,
      key,
      !(activeTab.value.collapsed ?? []).includes(key),
    );
  }

  // THE MEMBER'S SHARE: the record's weights are px-shaped, so the render shares height by
  // ratio and a pane resize keeps the trade. A member without a weight takes the mean of the
  // ones that have them, so a view revealed into an already-sized stack lands fair.
  function sectionWeight(view: DockTab): number {
    const sizes = activeTab.value?.sizes;
    const own = sizes?.[sectionKeyOf(view)];
    if (typeof own === "number" && Number.isFinite(own) && own > 0) return own;
    const known = Object.values(sizes ?? {}).filter(
      (w) => typeof w === "number" && Number.isFinite(w) && w > 0,
    );
    if (!known.length) return 1;
    return known.reduce((a, w) => a + w, 0) / known.length;
  }
  function sectionStyle(view: DockTab): Record<string, string> {
    return sectionCollapsed(view) ? {} : { flexGrow: String(sectionWeight(view)) };
  }

  // THE SASH: the nearest open member above it and the nearest open member below it trade
  // height (resolveSashPair, the same resolver dragSectionSash reads). A collapsed member is
  // a fixed bar, so the sash beside one moves the open members around it.
  const stackEl = ref<HTMLElement | null>(null);

  /** the sash holds its pointer past the pane's edge; the window listeners already carry
   *  the gesture, so a refused capture (no live pointer for the id) costs nothing. */
  function capturePointer(el: HTMLElement, id: number): void {
    if (!el.setPointerCapture) return;
    try {
      el.setPointerCapture(id);
    } catch {
      // no capture to take: the listeners are the gesture
    }
  }
  function startSash(e: PointerEvent, above: DockTab): void {
    if (e.button !== 0) return;
    const tab = activeTab.value;
    const stack = stackEl.value;
    if (!tab || !stack) return;
    const views = containerViews(tab);
    const a = views.indexOf(above);
    if (a < 0 || a + 1 >= views.length) return;
    // the pair the drag moves is the nearest OPEN member on each side: a collapsed member
    // between them never makes the sash inert
    if (!resolveSashPair(views, tab.collapsed ?? [], a)) return;
    // the gesture's frozen heights, in containerViews order: the drag always pays out from
    // the start vector, so a return stroke lands back where it began
    const startPx: number[] = views.map(() => 0);
    const cells = [...stack.querySelectorAll<HTMLElement>(":scope > .dock-section")];
    cells.forEach((el, k) => {
      const view = stackViews.value[k];
      if (!view) return;
      const index = views.indexOf(view);
      if (index >= 0) startPx[index] = el.offsetHeight;
    });
    e.preventDefault();
    stopSash?.(); // a second pointerdown mid-gesture replaces the drag, never stacks it
    const sash = e.currentTarget as HTMLElement;
    capturePointer(sash, e.pointerId);
    api.beginResize();
    const origin = e.clientY;
    const onMove = (ev: PointerEvent) => {
      api.resizeSections(props.node.id, activeIndex.value, a, startPx, ev.clientY - origin);
    };
    const onUp = () => {
      stopSash?.();
    };
    sash.classList.add("active");
    window.addEventListener("pointermove", onMove);
    window.addEventListener("pointerup", onUp);
    window.addEventListener("pointercancel", onUp);
    stopSash = () => {
      window.removeEventListener("pointermove", onMove);
      window.removeEventListener("pointerup", onUp);
      window.removeEventListener("pointercancel", onUp);
      sash.classList.remove("active");
      stopSash = null;
    };
  }
  /** the live sash gesture's teardown (a drag dies with its pane, never leaves listeners) */
  let stopSash: (() => void) | null = null;
  const kindClass = computed(
    () => "kind-" + (activeTab.value?.component ?? "empty"),
  );

  function newSession() {
    if (openChat) openChat(props.node.id, null);
    else api.setComponent(props.node.id, "chat"); // unreachable: app always provides the opener
  }

  // ICON-ONLY IS A ROOM DECISION, never the pin alone: a sidebar strip sheds its labels (that
  // rail's whole job), and so does any pane narrower than the kit's narrow measure - those are
  // the two shapes where a label would not fit. A pinned BOTTOM pane keeps its labels: the
  // strip is full width, so hiding them spends nothing and costs the names.
  const iconTabs = computed(() => iconOnlyStrip(inSidebarZone.value, paneNarrow.value));
  function tabIcon(tab: DockTab): string | null {
    if (tab.component === "viewer" && tab.viewer) {
      if (tab.viewer.kind === "dir") return "folder";
      return tab.viewer.kind === "skill"
        ? "skills"
        : glyphIcon(glyphKindFor(tab.viewer.name));
    }
    return dockableIcon(tab.component);
  }

  function tabBadge(tab: DockTab): string {
    return tab.component === "notifications" ? notificationsBadgeText.value : "";
  }

  // THE STRIP'S DATA: the kit's TabStrip renders chips, never the pane's markup. Hidden chips
  // keep their original index (a drop's caret and the menu rows address the pane's tabs).
  const stripTabs = computed<TabStripEntry[]>(() =>
    props.node.tabs
      .map((t, i) => ({ t, i }))
      .filter(({ t }) => !tabHidden(t))
      .map(({ t, i }) => ({
        index: i,
        title: tabTitle(t),
        description: tabDescription(t),
        icon: tabIcon(t),
        badge: tabBadge(t),
        active: i === activeIndex.value,
        caret: dropIdx.value === i,
        join: joinIdx.value === i,
        refused: refusedIdx.value === i,
        close: chipSeats(iconTabs.value, tabClosable(t)).close,
        locked: lastTabLocked.value,
        iconOnly: iconTabs.value,
      })),
  );

  const TAB_MIME = "application/x-omega-dock-tab";

  interface DragPayload {
    p: string; // pane id
    t: number; // tab index in the source pane
    c?: string; // component id (drop-time re-check belt for the lock)
  }
  function payloadOf(e: DragEvent): DragPayload | null {
    const raw = e.dataTransfer?.getData(TAB_MIME);
    if (!raw) return null;
    try {
      const d = JSON.parse(raw) as DragPayload;
      return typeof d.p === "string" && Number.isInteger(d.t) ? d : null;
    } catch {
      return null;
    }
  }
  // dragover can READ types (data itself is protected until drop)
  function isTabDrag(e: DragEvent): boolean {
    return e.dataTransfer?.types.includes(TAB_MIME) ?? false;
  }

  function onTabDragStart(index: number, e: DragEvent) {
    // EVERY tab drags now - sessions too (it may reorder inside its own bar).
    const tab = props.node.tabs[index]!;
    e.dataTransfer?.setData(
      TAB_MIME,
      JSON.stringify({ p: props.node.id, t: index, c: tab.component }),
    );
    if (e.dataTransfer) e.dataTransfer.effectAllowed = "move";
    // identity for the LIVE hit-test (data is protected until drop):
    tabDrag.start({ paneId: props.node.id, index, component: tab.component });
    ghostRegistry.begin(props.node.id, index);
  }

  // one caret per pane: the index BEFORE which to insert.
  const dropIdx = ref<number | null>(null);
  // THE JOIN: the chip whose container a release would move the dragged view INTO (drop-on).
  // A caret and a join are exclusive - a chip's middle band joins, a gap takes the caret.
  const joinIdx = ref<number | null>(null);
  // THE SECTION SEAT: a release on a member's header row stacks at the pointer's slot. The
  // row is the section the read hit (the host row is -1) and the slot is its member-list
  // index; the band's DROP-ON names no seat and appends.
  const insertAt = ref<number | null>(null);
  const insertRow = ref<number | null>(null);
  const insertEdge = ref<"before" | "after" | null>(null);
  const refusedIdx = ref<number | null>(null);
  const dropHover = ref(false);
  const dropZone = ref<DragZone | null>(null);
  const predicted = ref<GhostPreview | null>(null);
  const dragGhost = computed(() => {
    if (!dropZone.value) return null;
    const d = tabDrag.current();
    return d ? dockableOf(d.component) : null;
  });
  const zoneStyle = computed(() => {
    const f = zoneRectFractions(dropZone.value ?? "center");
    return {
      left: f.x * 100 + "%",
      top: f.y * 100 + "%",
      width: f.w * 100 + "%",
      height: f.h * 100 + "%",
    };
  });
  // the zone math runs on the pane BODY (under the tab bar) - VS Code's read.
  function bodyRect(): ZoneRect {
    const pane = paneEl.value;
    if (!pane) return { x: 0, y: 0, w: 0, h: 0 };
    const pr = pane.getBoundingClientRect();
    const bar = pane.querySelector(".dock-tabbar");
    const top = bar ? bar.getBoundingClientRect().bottom : pr.top;
    return { x: pr.left, y: top, w: pr.width, h: Math.max(0, pr.bottom - top) };
  }
  /** the section HEADER rows in viewport coordinates - the header landing's input. The row
   *  is the drop surface, so its rect is the header's own: a section's body rides below it
   *  and would drag the row's midpoint past the header's half. The host's row reads -1. */
  function stackRows(): StackRowRect[] {
    const out: StackRowRect[] = [];
    const stack = paneEl.value?.querySelector<HTMLElement>(":scope > .dock-stack");
    for (const el of stack?.querySelectorAll<HTMLElement>(":scope > .dock-section") ?? []) {
      const head = el.querySelector<HTMLElement>(":scope > .stack-header");
      if (!head) continue;
      const r = head.getBoundingClientRect();
      out.push({ index: Number.parseInt(el.dataset.member ?? "-1", 10), top: r.top, bottom: r.bottom });
    }
    return out;
  }
  const menuOpen = ref(false); // the pane-actions (split / remove) menu
  // the pane-actions menu's rows, measured when it opens: the active tab's close door,
  // then the chips the band cuts off
  const menuRows = ref<ContextMenuItem[]>([]);
  // the kit band is the strip's row: its root element is the DOM host every measurement reads
  const tabBandRef = ref<{ $el?: HTMLElement } | null>(null);
  const tabsEl = computed(() => tabBandRef.value?.$el ?? null);

  function toggleActionsMenu(): void {
    if (menuOpen.value) {
      menuOpen.value = false;
      return;
    }
    menuRows.value = [...activeTabRows(), ...clippedRowsNow()];
    menuOpen.value = true;
  }

  // THE ACTIVE TAB'S CLOSE: an icon-only chip renders no inline X (chipSeats), so the
  // pane-actions menu is that chip's close door - the same tab:close verb a right-click
  // carries. The last main pane's lone tab keeps the dock's refusal: the row is absent exactly
  // where the X would be dimmed, never a verb that silently does nothing.
  function activeTabRows(): ContextMenuItem[] {
    const index = activeIndex.value;
    const tab = props.node.tabs[index];
    if (!tab || lastTabLocked.value || !tabClosable(tab)) return [];
    return [{ id: "tab:close", label: "Close " + tabTitle(tab), run: () => onTabClose(index) }];
  }

  // active-tab reachability: the strip scrolls at narrow widths, so a selection can land
  // outside the visible band. Scroll just enough to bring the chip fully into view and never
  // touch the vertical axis.
  function revealChip(el: HTMLElement | null): void {
    const strip = tabsEl.value?.querySelector<HTMLElement>(".dock-tabs");
    if (!strip || !el) return;
    const sr = strip.getBoundingClientRect();
    const r = el.getBoundingClientRect();
    if (r.left < sr.left) strip.scrollLeft += r.left - sr.left;
    else if (r.right > sr.right) strip.scrollLeft += r.right - sr.right;
  }
  function scrollActiveIntoView(): void {
    const strip = tabsEl.value?.querySelector<HTMLElement>(".dock-tabs");
    revealChip(strip?.querySelector<HTMLElement>(".dock-tab.active") ?? null);
  }

  // A chip the band cuts off is unreachable without hand-scrolling, so both strip menus list
  // it. Measured at menu-open time: the band is a snapshot, so a chip that has scrolled away
  // by the time the menu closes never leaves a row that acts on the wrong tab.
  function clippedRowsNow(): ContextMenuItem[] {
    const strip = tabsEl.value?.querySelector<HTMLElement>(".dock-tabs");
    if (!strip) return [];
    const sr = strip.getBoundingClientRect();
    const chips: StripChip[] = [];
    for (const el of strip.querySelectorAll<HTMLElement>(".dock-tab")) {
      const index = Number.parseInt(el.dataset.index ?? "-1", 10);
      if (index < 0 || index >= props.node.tabs.length) continue;
      const r = el.getBoundingClientRect();
      // the strip's SCROLL coordinates: the rect delta plus where the strip is scrolled to
      chips.push({ index, left: r.left - sr.left + strip.scrollLeft, width: r.width });
    }
    return clippedTabMenuItems(
      chips,
      { scrollLeft: strip.scrollLeft, clientWidth: strip.clientWidth },
      (index) => tabTitle(props.node.tabs[index]!),
      (index) => revealTab(index),
    );
  }

  // a clipped row SELECTS the tab it shows: focus is the strip's own scroll door (the watcher
  // moves the active chip into the band), and the explicit scroll covers the one chip that
  // was already active when the band scrolled away from it.
  function revealTab(index: number): void {
    const strip = tabsEl.value?.querySelector<HTMLElement>(".dock-tabs");
    api.focus(props.node.id, index);
    revealChip(strip?.querySelector<HTMLElement>(`.dock-tab[data-index="${index}"]`) ?? null);
  }
  watch(
    () => [props.node.active, props.node.tabs.map((t) => t.component).join("\u0000")],
    () => scrollActiveIntoView(),
    { flush: "post" },
  );
  // tabs carry a readable floor, so a narrow pane SCROLLS; scrolling never changes the
  // strip's box, so this observer cannot re-enter itself.
  let stripObserver: ResizeObserver | null = null;
  onMounted(() => {
    scrollActiveIntoView();
    const strip = tabsEl.value?.querySelector<HTMLElement>(".dock-tabs");
    if (strip && typeof ResizeObserver !== "undefined") {
      stripObserver = new ResizeObserver(() => scrollActiveIntoView());
      stripObserver.observe(strip);
    }
  });

  // the LIVE hit-test: is the current gesture allowed to drop into THIS pane? THE ZONE LAW
  // answers for every tab - the store's seatOk reads the class law over this pane's zone.
  function dropAllowed(): boolean {
    const d = tabDrag.current();
    if (!d) return false;
    return api.seatOk(d.component, props.node.id);
  }

  /** the rendered chips in viewport coordinates: the pure drop read's input, in strip order. */
  function chipRects(): TabChipRect[] {
    const out: TabChipRect[] = [];
    for (const el of tabsEl.value?.querySelectorAll<HTMLElement>(".dock-tab") ?? []) {
      const index = Number.parseInt(el.dataset.index ?? "-1", 10);
      if (index < 0) continue;
      const r = el.getBoundingClientRect();
      out.push({ index, left: r.left, width: r.width });
    }
    return out;
  }

  /** the pure read over the strip; the dragged tab's OWN chip never joins (no self-move), and
   *  a multi-instance tab never joins at all - as the dragged view or as the host - so the
   *  strip's caret is the only landing it knows, exactly like the pure op's refusal. */
  function dropTargetAt(e: DragEvent): TabDropTarget {
    const target = tabDropTarget(chipRects(), e.clientX);
    const d = tabDrag.current();
    if (!d) return target;
    if (dockableOf(d.component).policy === "multi") return { join: null, caret: target.join ?? target.caret };
    if (target.join !== null) {
      const host = props.node.tabs[target.join];
      if (host && dockableOf(host.component).policy === "multi") return { join: null, caret: target.join };
    }
    if (target.join !== null && d.paneId === props.node.id && d.index === target.join) {
      return { join: null, caret: target.join };
    }
    return target;
  }

  // toIndex contract (moveTab).
  function postRemoval(idx: number, fromIndex: number): number {
    return fromIndex < idx ? idx - 1 : idx;
  }

  function refuse(e: DragEvent): void {
    e.preventDefault();
    if (e.dataTransfer) e.dataTransfer.dropEffect = "none";
    const t = tabDropTarget(chipRects(), e.clientX);
    refusedIdx.value = t.join ?? Math.min(t.caret, Math.max(0, props.node.tabs.length - 1));
    dropHover.value = false;
    dropIdx.value = null;
    joinIdx.value = null;
    dropZone.value = null;
    predicted.value = null;
    insertAt.value = null;
    insertRow.value = null;
    insertEdge.value = null;
  }

  function onTabbarDragOver(e: DragEvent) {
    if (!isTabDrag(e)) return;
    e.stopPropagation(); // a nested pane must not re-handle its neighbour's bar
    if (!dropAllowed()) return refuse(e); // locked drag, wrong shell
    e.preventDefault();
    if (e.dataTransfer) e.dataTransfer.dropEffect = "move";
    dropHover.value = true;
    refusedIdx.value = null;
    dropZone.value = null; // the bar's band: the caret or the join predicts, zones clear
    predicted.value = null;
    insertAt.value = null;
    insertRow.value = null;
    insertEdge.value = null;
    const target = dropTargetAt(e);
    joinIdx.value = target.join;
    dropIdx.value = target.caret;
  }

  function onTabbarDrop(e: DragEvent) {
    e.preventDefault();
    e.stopPropagation();
    const d = payloadOf(e);
    if (d && dropAllowed()) {
      const join = joinIdx.value;
      if (join !== null) {
        // DROP-ON: the view moves INTO that container, where it stacks as a section
        api.moveViewInto(d.p, d.t, props.node.id, join);
      } else {
        // DROP-BETWEEN: the strip reorders, no container touched
        const idx = dropIdx.value ?? dropTargetAt(e).caret;
        const adj = d.p === props.node.id ? postRemoval(idx, d.t) : idx;
        api.moveTab(d.p, d.t, props.node.id, adj);
      }
    }
    clearDrop();
  }

  function onPaneDragOver(e: DragEvent) {
    if (!isTabDrag(e)) return;
    e.stopPropagation(); // a nested pane must not re-handle its neighbour's body
    if (!dropAllowed()) return refuse(e); // locked drag, wrong shell
    e.preventDefault(); // a drop anywhere in the pane lands
    if (e.dataTransfer) e.dataTransfer.dropEffect = "move";
    // the TAB BAR band rides through (the per-tab handlers own it).
    const el = e.target as HTMLElement | null;
    if (el?.closest?.(".dock-tabbar")) {
      dropHover.value = true;
      refusedIdx.value = null;
      dropZone.value = null;
      predicted.value = null;
      joinIdx.value = null; // the band's padding: no chip under the pointer
      insertAt.value = null;
      insertRow.value = null;
      insertEdge.value = null;
      return;
    }
    // THE SECTION HEADER IS THE STACK'S LANDING: a release on a member's row stacks the
    // dragged view into this container at the pointer's seat - the SAME outcome the band's
    // DROP-ON writes, never a split. The split zones own the pane BODY only, so this branch
    // clears the zone instead of reading it.
    if (el?.closest?.(".stack-header")) {
      const hit = foreignDropTargetAt(stackRows(), e.clientY);
      dropHover.value = false;
      dropIdx.value = null;
      joinIdx.value = null;
      refusedIdx.value = null;
      dropZone.value = null;
      predicted.value = null;
      insertRow.value = hit?.over ?? null;
      insertEdge.value = hit?.edge ?? null;
      insertAt.value = hit ? foreignInsertIndex(hit) : null;
      return;
    }
    joinIdx.value = null; // off the strip: only the caret/zone reads apply
    insertAt.value = null;
    insertRow.value = null;
    insertEdge.value = null;
    const d = tabDrag.current();
    // the split zones self-drop; THE SHAPE LAW bounds the read by the pane's ZONE - a
    // sidebar has no left/right half at all, so that split cannot even be entered.
    const zone = paneZone.value;
    if (zone === null) return;
    const rawZone = zoneForPointer(zone, e.clientX, e.clientY, bodyRect());
    const selfRaw = d && d.paneId === props.node.id ? rawZone : null;
    if (d && d.paneId === props.node.id && selfRaw === "center") {
      dropHover.value = true;
      refusedIdx.value = null;
      dropZone.value = null;
      predicted.value = null;
      return;
    }
    const raw = selfRaw ?? rawZone;
    dropHover.value = false; // the overlay carries the body affordance
    refusedIdx.value = null;
    dropZone.value = raw;
    // the GHOST reads the commit's own formula over the registry's frozen tree
    const drag = tabDrag.current();
    const rect = bodyRect();
    ghostRegistry.record(props.node.id, rect);
    const axisPx =
      raw === "left" || raw === "right" ? rect.w
      : raw === "top" || raw === "bottom" ? rect.h
      : null;
    predicted.value = ghostPreview(api.tree.value, drag!.paneId, drag!.index, props.node.id, raw, axisPx);
  }

  function onPaneDragLeave(e: DragEvent) {
    if (e.target !== e.currentTarget) return; // bubbling leaves ignore
    if (e.relatedTarget && (e.currentTarget as Node).contains(e.relatedTarget as Node)) return;
    // a leave clears ONLY this pane's local hover state: a mid-gesture pane exit must not
    // kill the global gesture record the next pane's dragover still reads.
    dropHover.value = false;
    dropIdx.value = null;
    joinIdx.value = null;
    refusedIdx.value = null;
    dropZone.value = null;
    predicted.value = null;
    insertAt.value = null;
    insertRow.value = null;
    insertEdge.value = null;
  }

  // body drop: same pane + a SPLIT zone = the pane splits around it. The pure op refuses its
  // illegal landings as no-ops, so a release never tears the layout.
  function onPaneDrop(e: DragEvent) {
    e.preventDefault();
    e.stopPropagation(); // the pane under the pointer owns the drop
    const d = payloadOf(e);
    const zone = dropZone.value;
    const overHead = (e.target as HTMLElement | null)?.closest?.(".stack-header") ?? null;
    if (d && dropAllowed()) {
      const samePane = d.p === props.node.id;
      if (overHead) {
        // THE HEADER LANDING: the view stacks into this container at the seat the pointer
        // named - the band's DROP-ON outcome, positioned. No split zone reads here.
        if (insertAt.value !== null) {
          api.moveViewInto(d.p, d.t, props.node.id, activeIndex.value, insertAt.value);
        }
      } else if (zone && (!samePane || zone !== "center")) {
        api.dockDropToZone(d.p, d.t, props.node.id, zone);
      } else if (samePane) {
        api.focus(props.node.id, d.t);
      } else {
        api.moveTab(d.p, d.t, props.node.id, props.node.tabs.length);
      }
    }
    clearDrop();
  }

  function clearDrop() {
    // the global record and every pane's local highlights clear through the COMPOSABLE's
    // endGesture, never through instance-owned state.
    endGesture();
  }
  // dragend/drop/Esc/blur cleanup is composable-owned; this pane holds only its local
  // highlight state, so an instance dying mid-gesture cannot orphan the record.
  const clearLocal = () => {
    dropHover.value = false;
    dropIdx.value = null;
    joinIdx.value = null;
    refusedIdx.value = null;
    dropZone.value = null;
    predicted.value = null;
    insertAt.value = null;
    insertRow.value = null;
    insertEdge.value = null;
  };
  const unbindGesture = onGestureEnd(clearLocal);
  onMounted(() => {
    document.addEventListener("click", onDocClick);
  });
  function onDocClick() {
    menuOpen.value = false;
  }
  onBeforeUnmount(() => {
    stripObserver?.disconnect();
    stripObserver = null;
    document.removeEventListener("click", onDocClick);
    stopSash?.();
    unbindGesture();
  });
</script>
<style scoped>
  /* the pane menu rows keep body type and left alignment over the kit button's band base */
  .dock-menu-btn {
    --band-tool-tone: var(--text);
    justify-content: flex-start;
    font: inherit;
    font-size: 13px;
  }
  .dock-menu-btn.danger {
    --band-tool-tone: var(--err, var(--accent));
  }
  /* the kit hover outranks main.css: the strip's chips keep their raised fill */
  .dock-tab-new:hover:not(:disabled):not([aria-disabled="true"]),
  .dock-tab-btn:hover:not(:disabled):not([aria-disabled="true"]) {
    background: var(--z1-raised);
    color: var(--text);
  }
</style>
