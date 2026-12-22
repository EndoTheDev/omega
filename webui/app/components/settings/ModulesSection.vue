<template>
  <!-- the module lifecycle surface is CONFIGURATION, not content. -->
  <div class="settings-modules" :class="{ narrow: narrow }">
    <p v-if="technicalOn" class="extensions-summary">{{ summary }}</p>
    <p
      v-if="stateNote"
      class="extensions-status extensions-state-note">
      {{ stateNote }}
    </p>
    <ul
      v-if="rows.length"
      class="extensions-list">
      <li
        v-for="row in rows"
        :key="row.name"
        class="extension-row reg-row"
        :class="{ 'module-off': row.state === 'disabled' }">
        <div class="extension-head reg-row-head">
          <BandButton
            v-if="technicalOn"
            class="extension-expand reg-row-lead"
            :label="`${isExpanded(row.name) ? 'collapse' : 'expand'} ${row.label}`"
            :title="isExpanded(row.name) ? 'Collapse' : 'Expand'"
            :aria-expanded="isExpanded(row.name)"
            @click="toggleExpand(row.name)">
            <Icon
              class="extension-chevron"
              :class="{ open: isExpanded(row.name) }"
              name="chevron-down"
              :size="12" />
          </BandButton>
          <span v-else class="extension-expand-gap" aria-hidden="true" />
          <div class="reg-row-main">
            <!-- a module with UI opens through its name. -->
            <BandButton
              v-if="row.hasUi"
              class="extension-name extension-open-name reg-row-name"
              :label="row.label"
              :title="`open ${row.label} panel`"
              @click="$emit('open-module', row.name)">{{ row.label }}</BandButton>
            <span
              v-else
              class="extension-name reg-row-name"
              :title="row.description">{{ row.label }}</span>
            <span class="reg-row-sub">
              <span
                v-if="row.description"
                class="reg-row-sub-text extension-desc"
                :title="row.description">{{ row.description }}</span>
              <span
                v-if="technicalOn"
                class="extension-meta">{{ row.tools }} tool{{ row.tools === 1 ? "" : "s" }} - {{ row.commands }} command{{ row.commands === 1 ? "" : "s" }}</span>
              <span
                v-if="technicalOn && !row.hasUi"
                class="extension-noui">no UI</span>
            </span>
          </div>
          <!--
            the right control seat: the shared TogglePill for toggleable rows.
            ONE click applies. A module in the always-on tier renders a VISIBLE always-on
            CHIP, never a disabled control - the seam refuses that toggle
            (api/server_modules.go: "module <name> is always on"), so this row is only the
            mirror.
          -->
          <TogglePill
            v-if="seamAvailable && row.toggleable"
            class="module-toggle reg-row-ctrl"
            :state="row.state === 'mounted'"
            :disabled="busy !== null"
            :label="`${row.state === 'mounted' ? 'disable' : 'enable'} ${row.name}`"
            :hint="rowHint(row)"
            @click="onToggle(row, row.state !== 'mounted')" />
          <span
            v-else-if="row.state === 'shell'"
            class="extension-state extension-shell reg-row-ctrl">shell</span>
          <span
            v-else-if="technicalOn"
            class="module-alwayson reg-row-ctrl"
            :title="`${row.name} is always on - the toggle endpoint refuses it`">always on</span>
        </div>
        <p
          v-if="rowNote(row)"
          class="setting-help module-note reg-row-note">{{ rowNote(row) }}</p>
        <!--
          the expanded detail: the row's own facts, verbatim - the tools it provides
          (registry-sorted names), the slash commands it registered (registration
          order), and the panels it ships per the composition manifest.
        -->
        <div
          v-if="isExpanded(row.name) && technicalOn"
          class="extension-detail">
          <p class="detail-group">
            <span class="detail-label">tools</span>
            <span
              v-if="row.toolNames.length"
              class="detail-items">{{ row.toolNames.join(", ") }}</span>
            <span
              v-else
              class="detail-none">{{ row.state === "disabled" ? "none (disabled)" : "none" }}</span>
          </p>
          <!-- the loop's built-ins are the tools module's charge: they ride its row,
               marked always on, with no individual toggle. The row's own tool count
               stays the module's own tools (the built-ins never inflate it). -->
          <p
            v-if="builtinNamesFor(row.name).length"
            class="detail-group builtin-detail">
            <span class="detail-label">built-ins</span>
            <span class="detail-items">{{ builtinNamesFor(row.name).join(", ") }}</span>
            <span class="detail-none detail-marker">always on while the module is on</span>
          </p>
          <p class="detail-group">
            <span class="detail-label">commands</span>
            <span
              v-if="row.commandNames.length"
              class="detail-items">{{ row.commandNames.join(", ") }}</span>
            <span
              v-else
              class="detail-none">{{ row.state === "disabled" ? "none (disabled)" : "none" }}</span>
          </p>
          <p class="detail-group">
            <span class="detail-label">panels</span>
            <span
              v-if="row.panels.length"
              class="detail-items">{{ row.panels.join(", ") }}</span>
            <span
              v-else
              class="detail-none">none</span>
          </p>
        </div>
      </li>
    </ul>
    <p
      v-else-if="!loading"
      class="extensions-status">
      no modules loaded
    </p>
    <p
      v-else
      class="extensions-status">
      loading
    </p>
    <p
      v-if="error"
      class="extensions-status extensions-error">
      {{ error }}
    </p>
    <p
      v-if="toggleError"
      class="extensions-status extensions-error">
      {{ toggleError }}
    </p>
    <p
      v-for="r in moduleRefusals"
      :key="r.at + r.module"
      class="module-refusal">
      {{ r.module }}: {{ r.err }}
    </p>
  </div>
</template>

<script setup lang="ts">
  import { computed, ref, watch } from "vue";
  import {
    fetchExtensions,
    fetchToolRegistry,
    toggleNote,
    type ModuleRow,
    type OmegaExtension,
  } from "../../composables/omega";
  // the live module state is the SHARED store now - the dock's runtime gate reads the
  // same copy, so a row's flip and the strip's chip can never disagree (one GET at boot
  // + the toggle responses; this section neither owns nor re-fetches the state).
  import {
    commitModuleToggle,
    loadModules,
    moduleRefusals,
    moduleRows,
    modulesKnown,
  } from "../../composables/moduleState";
  import {
    extensionsRows,
    extensionsSummary,
    sortModuleRows,
    type PanelRef,
  } from "../shell/extensionsRows";
  import { modulePanels } from "../../composables/module-panels.generated";
  import Icon from "../ui/Icon.vue";
  import TogglePill from "../ui/TogglePill.vue";
  import BandButton from "../ui/BandButton.vue";

  const props = defineProps<{
    narrow?: boolean;
    /** the Technical info switch: off, the tools/commands lines and the always-on chips stay hidden */
    technical?: boolean;
  }>();

  const technicalOn = computed(() => props.technical === true);

  const emit = defineEmits<{
    (e: "open-module", moduleId: string): void;
    (e: "count", count: number): void;
  }>();

  const extensions = ref<OmegaExtension[]>([]);
  // the per-module tool count is GET /tool-registry's row count - the SAME number the
  // Tools panel renders. The settings page has no session, so it reads the global shape.
  const toolCounts = ref<ReadonlyMap<string, number>>(new Map<string, number>());
  // the loop's built-ins, with the module that owns them: the tools row lists them under
  // its own detail, always on while that module is on.
  const builtins = ref<{ name: string; module: string }[]>([]);
  const loading = ref(false);
  const error = ref("");
  const toggleError = ref<string | null>(null);
  const busy = ref<string | null>(null);
  const seamAvailable = ref(true);
  const stateNote = ref("");

  const panelRefs = computed<PanelRef[]>(() =>
    modulePanels.map((p) => ({
      module: p.module,
      title: p.dockable?.title ?? p.module,
    })),
  );

  const rows = computed(() =>
    // the settings pane MERGES two sources (the mounted inventory in mount order, then
    // the registry rows) - the one row order is applied last, so the pane reads the same
    // sequence GET /modules serves.
    sortModuleRows(
      extensionsRows(
        extensions.value,
        panelRefs.value,
        moduleRows.value,
        toolCounts.value,
      ),
    ),
  );
  const summary = computed(() => extensionsSummary(rows.value));

  // builtinNamesFor is the row's detail line: the loop's built-ins that ride that module.
  // Empty for every module but the tools switch (and while it is off, the payload names
  // none).
  const builtinNamesFor = (module: string): string[] =>
    builtins.value.filter((b) => b.module === module).map((b) => b.name);
  watch(
    rows,
    (list) => emit("count", list.length),
    { immediate: true },
  );

  const expanded = ref<Set<string>>(new Set());
  const isExpanded = (name: string) => expanded.value.has(name);
  function toggleExpand(name: string) {
    const next = new Set(expanded.value);
    if (next.has(name)) next.delete(name);
    else next.add(name);
    expanded.value = next;
  }

  // One activation commits; busy names the in-flight row so a second click cannot
  // overlap the write.

  // toggleNote speaks the registry introspection's dialect (ModuleRow).
  const asModuleRow = (row: {
    name: string;
    toggleable: boolean;
    dependents: string[];
  }): ModuleRow => ({
    name: row.name,
    state: "mounted",
    toggleable: row.toggleable,
    dependents: row.dependents,
  });

  // rowHint: the consequence line ("this also disables ...") rides the pill's title,
  // where it informs without ever blocking the switch.
  const rowHint = (row: {
    name: string;
    state: string;
    toggleable: boolean;
    dependents: string[];
  }): string => toggleNote(asModuleRow(row), row.state !== "mounted");

  const rowNote = (row: {
    name: string;
    state: string;
    toggleable: boolean;
    dependents: string[];
  }): string => {
    if (row.toggleable && row.dependents.length > 0) {
      return `dependents: ${row.dependents.join(", ")}`;
    }
    return "";
  };

  type ToggleRow = {
    name: string;
    state: string;
    toggleable: boolean;
    dependents: string[];
  };

  async function onToggle(row: ToggleRow, checked: boolean) {
    if (busy.value !== null) return;
    busy.value = row.name;
    toggleError.value = null;
    try {
      await commitModuleToggle(row.name, checked);
    } catch (err) {
      toggleError.value = err instanceof Error ? err.message : String(err);
      try {
        await loadModules();
      } catch {
      }
    } finally {
      busy.value = null;
    }
  }

  async function load() {
    loading.value = true;
    error.value = "";
    try {
      extensions.value = await fetchExtensions();
    } catch (e) {
      error.value = e instanceof Error ? e.message : String(e);
    } finally {
      loading.value = false;
    }
    try {
      const registry = await fetchToolRegistry();
      toolCounts.value = new Map(
        registry.modules.map((m) => [m.name, m.tools?.length ?? 0] as const),
      );
      builtins.value = (registry.builtins ?? []).map((b) => ({
        name: b.name,
        module: b.module ?? "tools",
      }));
    } catch (e) {
      const msg = e instanceof Error ? e.message : String(e);
      if (!error.value) error.value = `tool counts unavailable: ${msg}`;
    }
    try {
      await loadModules();
      seamAvailable.value = true;
      stateNote.value = "";
    } catch (e) {
      seamAvailable.value = modulesKnown.value;
      stateNote.value = e instanceof Error && e.message.includes("501")
        ? "module state unavailable - no toggle seam"
        : `module state unavailable: ${
            e instanceof Error ? e.message : String(e)
          }`;
      if (!(e instanceof Error && e.message.includes("501"))) {
        console.error("modules load failed:", e);
      }
    }
  }

  load();
</script>

<style scoped>
  .settings-modules {
    padding: 2px 0 4px;
  }
  .extensions-summary {
    margin: 0 0 6px;
    padding: 0 2px;
    font-size: var(--row-meta);
    color: var(--text-dim);
    font-family: var(--mono);
  }
  .extensions-state-note {
    padding: 0 2px;
    color: var(--text-dim);
  }
  .extensions-list {
    list-style: none;
    margin: 0;
    padding: 0 0 var(--row-pad);
  }
  .extension-row {
    border-radius: var(--r-chip);
  }
  .extension-row:hover { background: var(--z1-raised); }
  .extension-row.module-off .extension-name { color: var(--text-dim); }
  .extension-head {
    min-width: 0;
  }
  .extension-expand {
    border: none;
    background: none;
    color: var(--text-dim);
    font: inherit;
    /* the kit seat's 20px floor would grow the head row's glyph box */
    min-height: 0;
    cursor: pointer;
    padding: 0;
  }
  .extension-expand:hover { color: var(--text); }
  .extension-expand-gap { flex: none; width: 12px; }
  .extension-chevron { transition: transform 0.15s ease; }
  .extension-chevron.open { transform: rotate(90deg); }
  /* the name is the row tier's: SANS at 14px/500. The kit band paint the button
     wears is mono at 12px, so the button re-asserts family, size and weight. */
  .extension-open-name {
    border: none;
    background: none;
    color: inherit;
    cursor: pointer;
    padding: 0;
    font-family: var(--sans);
    font-size: var(--row-name);
    font-weight: var(--row-name-weight);
    /* the kit button centers its content - a title inside it drifts to the middle */
    justify-content: flex-start;
    text-align: left;
  }
  .extension-open-name:hover { text-decoration: underline; }
  .extension-state {
    font-size: var(--row-meta);
  }
  .extension-shell { font-family: var(--mono); }
  /*
   * the always-on CHIP - the visible mirror of the seam's refusal.
   * A chip, never a disabled switch.
   */
  .module-alwayson {
    flex: none;
    padding: 1px 6px;
    border: 1px solid var(--text-dim);
    border-radius: var(--r-chip);
    font-size: var(--row-meta);
    font-family: var(--mono);
    color: var(--text-dim);
    white-space: nowrap;
  }
  .extension-meta {
    font-family: var(--mono);
    font-size: var(--row-meta);
  }
  /* the note sits under the description: the chevron lead (12px) + the head gap (8px) */
  .module-note {
    margin-left: 20px;
  }
  .extension-detail {
    margin: 6px 0 0;
    padding: 2px 0 2px 10px;
    border-left: 1px solid var(--text-dim);
  }
  .detail-group {
    margin: 0 0 2px;
    display: flex;
    gap: 6px;
    align-items: baseline;
    min-width: 0;
  }
  .detail-label {
    flex: none;
    font-family: var(--mono);
    font-size: var(--row-meta);
    color: var(--text-dim);
    min-width: 48px;
  }
  .detail-items {
    min-width: 0;
    font-family: var(--mono);
    font-size: var(--row-meta);
    overflow-wrap: anywhere;
  }
  .detail-none {
    font-size: var(--row-meta);
    color: var(--text-dim);
  }
  .extensions-status {
    margin: 0;
    padding: 4px 2px;
    font-size: var(--row-desc);
    color: var(--text-dim);
  }
  .extensions-error { color: var(--err); }

  .settings-modules.narrow .extensions-summary {
    overflow-wrap: anywhere;
  }
  .settings-modules.narrow .extension-desc {
    overflow-wrap: anywhere;
  }
</style>
