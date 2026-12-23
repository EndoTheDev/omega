<template>
  <section
    ref="rootEl"
    class="tools-list"
    :class="{ narrow: narrow }">
    <!--
      the UNIVERSAL band (the shared TabBand). The band renders BEFORE the scroll body:
      scrolling the list never moves it. The compact in-band search (TabBand's
      shared.band-search seat) filters the LOADED registry by tool name or description,
      client-side, inside this tab only.
    -->
    <TabBand title="Tools">
      <div class="band-search">
        <SearchInput
          v-model="query"
          placeholder="Search tools" />
      </div>
      <BandButton
        class="band-tool"
        label="refresh tools"
        title="refresh"
        icon="refresh"
        :icon-size="13"
        :disabled="refreshing"
        @click="refresh" />
    </TabBand>
    <div class="tools-body">
      <p
        v-if="error"
        class="panel-status">
        {{ error }}
      </p>
      <p
        v-else-if="!loaded"
        class="panel-status">
        loading
      </p>
      <template v-else>
        <p
          v-if="query.trim()"
          class="tools-match"
          aria-live="polite">
          {{ matches }} matching {{ matches === 1 ? "tool" : "tools" }}
        </p>
        <p
          v-if="!visibleGroups.length"
          class="panel-status">
          {{ query.trim() ? "no matching tools" : "no tools registered" }}
        </p>
        <ul
          v-else
          class="tool-groups">
          <li
            v-for="g in visibleGroups"
            :key="g.name"
            class="tool-group reg-row registry-row"
            :class="{ 'registry-off': g.off }"
            @contextmenu="onGroupMenu($event, g)">
            <div
              class="reg-row-head"
              @click="onHeadClick($event, g.name)">
              <BandButton
                class="tool-group-expander reg-row-lead"
                :label="isOpen(g.name) ? `collapse ${g.name}` : `expand ${g.name}`"
                :aria-expanded="isOpen(g.name)"
                @click.stop="flipGroup(g.name)">
                <Icon
                  class="registry-expander-icon"
                  :class="{ open: isOpen(g.name) }"
                  name="chevron-right"
                  :size="12" />
              </BandButton>
              <div class="reg-row-main">
                <div class="reg-row-name-line">
                  <span class="reg-row-name">{{ g.name }}</span>
                  <span class="tool-group-count">{{ g.count }}</span>
                </div>
                <span class="reg-row-sub">
                  <span class="reg-row-sub-text">{{ g.description }}</span>
                </span>
              </div>
              <!-- the module toggle: one pill per group, fanning out to every tool it owns.
                   A module switched off in settings > modules offers nothing and the fold
                   cannot re-enable it, so its pill is a disabled face naming the real door. -->
              <TogglePill
                v-if="toggleable"
                class="registry-toggle reg-row-ctrl"
                :state="!g.off"
                :disabled="busy !== null || !g.enabled"
                :label="g.enabled ? `${g.off ? 'enable' : 'disable'} ${g.name}` : `${g.name}: module off`"
                :hint="g.enabled ? '' : 'enable it in settings > modules'"
                @click="onToggle(g)" />
            </div>
            <ul
              v-if="isOpen(g.name)"
              class="tool-rows">
              <li
                v-for="t in g.tools"
                :key="t.name"
                class="tool-row"
                :class="{ 'tool-row-off': !t.offered }">
                <span class="tool-row-name">{{ t.name }}</span>
                <span class="tool-row-desc">{{ t.description }}</span>
                <span
                  v-if="!t.offered"
                  class="tool-row-marker">not offered</span>
              </li>
            </ul>
          </li>
        </ul>
        <!--
          the loop's built-ins: the tools module's charge. Always on while that module is
          on, no pill, no per-tool toggle. They ride the same payload so the panel names
          every tool the model can call.
        -->
        <section
          v-if="builtins.length"
          class="builtin-group">
          <header class="builtin-head">
            <span class="reg-row-name">{{ builtinModule }}</span>
            <span class="tool-group-count">{{ builtins.length }}</span>
          </header>
          <p class="builtin-note">always on while the module is on</p>
          <ul class="tool-rows builtin-rows">
            <li
              v-for="b in builtins"
              :key="b.name"
              class="tool-row">
              <span class="tool-row-name">{{ b.name }}</span>
              <span class="tool-row-desc">{{ b.description }}</span>
            </li>
          </ul>
        </section>
        <p
          v-if="toggleError"
          class="panel-status">
          {{ toggleError }}
        </p>
      </template>
    </div>
  </section>
</template>

<script setup lang="ts">
  import { computed, onBeforeUnmount, onMounted, ref } from "vue";
  import BandButton from "~/components/ui/BandButton.vue";
  import { isNarrowWidth } from "./narrow";
  import {
    builtinRows,
    isGroupOpen,
    moduleToggleTargets,
    toolGroups,
    type RegistryWire,
    type ToolGroup,
  } from "./toolRows";
  // the band search's filter (tool name / description across every group), pure.
  import { filterToolGroups, matchCount } from "./search";
  import {
    openContextMenu,
    type ContextMenuEntry,
  } from "~/composables/contextMenu";
  import { toolMenuItems } from "./toolMenu";

  const payload = ref<RegistryWire>({});
  // the collapse state: a group is shut until clicked (the tool-first default).
  const open = ref<string[]>([]);
  const loaded = ref(false);
  const error = ref("");
  const busy = ref<string | null>(null);
  // the refresh's lock: a second click while a chain is in flight is dropped.
  const refreshing = ref(false);
  const toggleError = ref<string | null>(null);
  const toggleable = ref(false);

  const groups = computed(() => toolGroups(payload.value));
  const builtins = computed(() => builtinRows(payload.value));
  // the built-ins ride the module that owns them (the tools switch): the payload names it,
  // so the group header is the module, never a hand-kept label.
  const builtinModule = computed(() => builtins.value[0]?.module || "tools");

  // the in-band search - CLIENT-SIDE on the loaded registry (no new backend route).
  const query = ref("");
  const visibleGroups = computed(() => filterToolGroups(groups.value, query.value));
  const matches = computed(() => matchCount(visibleGroups.value));

  const isOpen = (name: string) => isGroupOpen(name, open.value, query.value);
  function flipGroup(name: string) {
    open.value = open.value.includes(name)
      ? open.value.filter((n) => n !== name)
      : [...open.value, name];
  }
  // the whole header is the expand surface, except the controls living in it: a toggle
  // click must never collapse the rows it just marked not offered.
  function onHeadClick(e: MouseEvent, name: string) {
    const target = e.target as Element | null;
    if (target && target.closest("button, a, input, select, textarea, label")) return;
    flipGroup(name);
  }

  // THE GROUP MENU: the tab's only verb is the module toggle, so an untoggleable registry
  // registers nothing and the browser's own menu stays. The menu face is local: module UI
  // imports no shell client.
  function onGroupMenu(e: MouseEvent, group: ToolGroup) {
    const items = groupMenu(group);
    if (items.length === 0) return;
    e.preventDefault();
    void openContextMenu(e.clientX, e.clientY, items);
  }
  function groupMenu(group: ToolGroup): ContextMenuEntry[] {
    return toolMenuItems(
      { disabled: group.off, toggleable: toggleable.value && group.enabled },
      { toggle: () => void onToggle(group) },
    );
  }

  async function load(): Promise<void> {
    // the ONE tool surface: GET /tool-registry names every module with the tools it
    // registers, each tool's live description and whether the config offers it.
    const res = await fetch("/tool-registry");
    if (!res.ok) throw new Error(`GET /tool-registry: ${res.status}`);
    payload.value = (await res.json()) as RegistryWire;
    try {
      const dRes = await fetch("/disabled");
      if (dRes.status === 501) {
        toggleable.value = false; // no seam: read-only
      } else if (dRes.ok) {
        toggleable.value = true;
      }
    } catch {
      // /disabled unreachable is not fatal to the LIST.
      toggleable.value = false;
    }
  }

  async function refresh(): Promise<void> {
    if (refreshing.value) return;
    refreshing.value = true;
    toggleError.value = null;
    try {
      await load();
      error.value = "";
    } catch (e) {
      error.value = e instanceof Error ? e.message : String(e);
    } finally {
      refreshing.value = false;
    }
  }

  // narrow adaptation, the module-UI recipe.
  const rootEl = ref<HTMLElement | null>(null);
  const narrow = ref(false);
  let resizeObs: ResizeObserver | null = null;
  onMounted(() => {
    if (typeof ResizeObserver === "undefined" || !rootEl.value) return;
    // (same rAF deferral as the shell's useNarrow: the flip changes the
    // observed layout itself, so the callback must not mutate this frame)
    resizeObs = new ResizeObserver((entries) => {
      const pending = entries
        .map((e) => Math.round(e.contentRect.width))
        .filter((w) => w > 0);
      if (pending.length === 0) return;
      requestAnimationFrame(() => {
        if (resizeObs === null) return;
        for (const w of pending) narrow.value = isNarrowWidth(w);
      });
    });
    resizeObs.observe(rootEl.value);
    // mount measures NOW: a tab remount in place produces no further
    // resize entry, so the class must not wait for the next width
    // change (the shell's useNarrow does the same on mount)
    narrow.value = isNarrowWidth(Math.round(rootEl.value.getBoundingClientRect().width));
  });
  onBeforeUnmount(() => {
    resizeObs?.disconnect();
    resizeObs = null;
  });

  onMounted(async () => {
    try {
      await load();
      error.value = "";
    } catch (e) {
      error.value = e instanceof Error ? e.message : String(e);
    }
    loaded.value = true;
  });

  // the module toggle: the fold stores EXACT tool names, so one click writes every name
  // the group owns (the prompt's offered rule reads the same fold back).
  async function onToggle(group: ToolGroup): Promise<void> {
    if (busy.value !== null || !toggleable.value || !group.enabled) return;
    busy.value = group.name;
    toggleError.value = null;
    const enabled = group.off;
    try {
      for (const target of moduleToggleTargets(group)) {
        const res = await fetch("/disabled/tools", {
          method: "PUT",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ name: target, enabled }),
        });
        if (!res.ok) throw new Error(`${target}: ${await res.text()}`);
      }
    } catch (e) {
      toggleError.value = e instanceof Error ? e.message : String(e);
    } finally {
      try {
        await load();
      } catch {
      }
      busy.value = null;
    }
  }
</script>

<style scoped>
  /*
   * the root stops being a flat scroll child - the TabBand stays fixed, the body owns
   * the scroll (structurally, never sticky).
   */
  .tools-list {
    flex: 1;
    min-height: 0;
    min-width: 0;
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }
  .tools-body {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    overflow-x: hidden;
    padding: 4px 12px 14px;
  }
  /* narrow: the ROOT stays padding-free. */
  .tools-list.narrow .tools-body {
    padding: 4px 8px 10px;
  }
  .tool-groups {
    list-style: none;
    margin: 0;
    padding: 0;
  }
  .tool-group-expander {
    display: inline-flex;
    align-items: center;
    justify-content: flex-start;
    min-height: 0;
    border: none;
    background: none;
    color: inherit;
    opacity: 0.55;
    cursor: pointer;
    padding: 0 2px;
  }
  .tool-group-expander:hover:not(:disabled):not([aria-disabled="true"]) {
    background: none;
    opacity: 0.9;
  }
  .registry-expander-icon {
    display: block;
    transition: transform 0.12s ease;
  }
  .registry-expander-icon.open {
    transform: rotate(90deg);
  }
  .tool-groups .reg-row-head {
    cursor: pointer;
  }
  /* the count is the header's live fact: tabular digits, never a chip */
  .tool-group-count {
    flex: none;
    font-size: var(--row-meta);
    opacity: 0.5;
    font-variant-numeric: tabular-nums;
  }
  /* the tool rows indent past the expander glyph, one hairline spine */
  .tool-rows {
    list-style: none;
    margin: 2px 0 4px 20px;
    padding: 0 0 0 8px;
    border-left: 1px solid color-mix(in srgb, currentcolor 12%, transparent);
  }
  .tool-row {
    display: flex;
    align-items: baseline;
    gap: 8px;
    min-width: 0;
    padding: 2px 0;
    font-size: var(--row-desc);
  }
  .tool-row-name {
    flex: none;
    font-family: var(--mono);
    opacity: 0.85;
  }
  .tool-row-desc {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    opacity: 0.55;
  }
  .tool-row-off .tool-row-name,
  .tool-row-off .tool-row-desc {
    opacity: 0.4;
  }
  .tool-row-marker {
    flex: none;
    font-size: var(--row-meta);
    opacity: 0.6;
    font-style: italic;
  }
  .tools-match {
    margin: 0 0 4px;
    font-size: var(--row-meta);
    opacity: 0.6;
  }
  /* the built-ins: a read-only tail group, no pill, no expander */
  .builtin-group {
    margin-top: 10px;
    padding-top: 6px;
    border-top: 1px solid color-mix(in srgb, currentcolor 12%, transparent);
  }
  .builtin-head {
    display: flex;
    align-items: baseline;
    gap: 6px;
    min-width: 0;
  }
  .builtin-note {
    margin: 0;
    font-size: var(--row-desc);
    opacity: 0.5;
  }
  .builtin-rows {
    margin-left: 0;
    padding-left: 0;
    border-left: none;
  }
  .panel-status {
    margin: 0;
    font-size: 11px;
    opacity: 0.6;
  }
</style>
