<template>
    <!-- this pane carries NO tab band - do not add one back -->
    <aside
      ref="rootEl"
      class="settings aside pane inspector-panel"
      :class="{ open: open, narrow: narrow }"
      @contextmenu="onSettingsContextMenu"
      @keydown="onDrawerKey">

    <!--
      the ONE-DOCUMENT law: selection never filters the document - it always shows every
      knob and its description. Expansion follows SELECTION: a category discloses its
      jump links only while it (or one of its subsections) is selected - one branch open,
      no remembered toggle set.
    -->
    <div class="settings-filterbar">
      <span class="settings-band-name">Settings</span>
      <div class="settings-tech">
        <span class="settings-tech-label">Technical info</span>
        <TogglePill
          class="settings-tech-toggle"
          :state="technicalInfo"
          label="Technical info"
          hint="show the lines about tools and commands"
          @click="toggleTechnicalInfo()" />
      </div>
      <BandButton
        class="settings-modified"
        :class="{ on: modifiedOnly }"
        :pressed="modifiedOnly"
        label="modified only"
        title="show only knobs that differ from the default"
        @click="modifiedOnly = !modifiedOnly">modified only</BandButton>
      <BandButton
        v-if="narrow"
        ref="jumpEl"
        class="settings-jump"
        label="settings categories"
        :aria-expanded="drawerOpen"
        @click="drawerOpen ? closeDrawer() : openDrawer()">
        <Icon class="settings-jump-icon" name="chevron-down" :size="12" />
        <span>categories</span>
      </BandButton>
      <div ref="configMenuEl" class="settings-config">
        <BandButton
          class="settings-config-btn"
          label="config file actions"
          :title="configChipHint"
          :aria-expanded="configMenuOpen"
          aria-haspopup="menu"
          :disabled="configBusy"
          @click="toggleConfigMenu()">
          <span>config</span>
          <Icon class="settings-config-caret" name="chevron-down" :size="10" />
        </BandButton>
        <div
          v-if="configMenuOpen"
          class="settings-config-menu"
          @click.stop>
          <p class="settings-config-target">{{ configTargetLabel }}</p>
          <div
            class="settings-config-items"
            role="menu"
            aria-label="config file actions">
            <button
              class="settings-config-item"
              role="menuitem"
              type="button"
              :disabled="configBusy"
              :title="resetHint"
              @click="onResetToDefaults()">
              {{ resetArmed ? "confirm: reset all?" : "reset to default" }}
            </button>
            <button
              class="settings-config-item"
              role="menuitem"
              type="button"
              :disabled="configBusy"
              title="download the config as a yaml file"
              @click="onExportYaml()">
              export to yaml
            </button>
            <button
              class="settings-config-item"
              role="menuitem"
              type="button"
              :disabled="configBusy"
              title="edit the config file as yaml"
              @click="onEditYaml()">
              edit as yaml
            </button>
          </div>
        </div>
      </div>
    </div>

    <div class="settings-split">
      <!-- the scrim is DECORATION: it carries no name, no state and no focus. -->
      <div
        v-if="narrow && drawerOpen"
        class="settings-scrim"
        role="presentation"
        @click="closeDrawer()" />
      <nav
        v-if="!narrow || drawerOpen"
        ref="drawerEl"
        class="settings-nav"
        :class="{ drawer: narrow }"
        aria-label="settings categories">
        <div class="settings-nav-search">
          <SearchInput
            v-model="query"
            placeholder="search settings" />
        </div>
        <template v-if="searching">
          <div class="settings-nav-heading">SEARCH</div>
          <button
            v-for="hit in searchHits"
            :key="hit.key"
            class="settings-search-hit"
            :data-key="hit.key"
            type="button"
            @click="openHit(hit)">
            <span class="settings-nav-label">{{ hit.label }}</span>
            <span class="settings-search-place">{{ hit.place }}</span>
          </button>
          <p v-if="searchHits.length === 0" class="settings-nav-empty">
            no settings match
          </p>
        </template>
        <template v-else-if="activeScope === null">
          <div class="settings-nav-heading">OMEGA</div>
          <button
            v-for="group in omegaGroups"
            :key="group.id"
            class="settings-nav-cat settings-nav-group"
            :class="{ active: activeGroupId === group.id }"
            :data-group="group.id"
            type="button"
            @click="pickGroup(group.id)">
            <span class="settings-nav-label">{{ group.label }}</span>
            <span class="settings-nav-count">{{ groupCount(group) }}</span>
          </button>
          <div class="settings-nav-heading">
            MODULES
            <span class="settings-nav-count">{{ moduleColumn.length }}</span>
          </div>
          <div
            v-for="row in moduleColumn"
            :key="row.name"
            class="settings-nav-module"
            :class="{
              'module-off': row.state === 'disabled',
              active: activeModuleName === row.name,
            }"
            :data-module="row.name">
            <button
              class="settings-nav-cat settings-nav-module-name"
              :class="{ active: activeModuleName === row.name }"
              type="button"
              :aria-current="activeModuleName === row.name ? 'true' : undefined"
              @click="pickModule(row.name)">
              <span class="settings-nav-label">{{ row.label }}</span>
            </button>
            <TogglePill
              v-if="seamAvailable && row.toggleable"
              class="module-toggle"
              :state="row.state === 'mounted'"
              :disabled="moduleToggleBusy !== null"
              :label="`${row.state === 'mounted' ? 'disable' : 'enable'} ${row.name}`"
              :hint="moduleRowHint(row)"
              @click="onModuleToggle(row, row.state !== 'mounted')" />
            <span
              v-else-if="row.state === 'shell'"
              class="extension-state extension-shell">shell</span>
            <span
              v-else
              class="module-alwayson"
              :title="`${row.name} is always on - the toggle endpoint refuses it`">always on</span>
          </div>
          <p v-if="moduleToggleError" class="settings-nav-error">{{ moduleToggleError }}</p>
        </template>
        <template v-else>
          <div class="settings-nav-heading">OMEGA</div>
          <button
            v-for="cat in nav"
            :key="cat.id"
            class="settings-nav-cat settings-nav-page"
            :class="{ active: selection === cat.id, off: catOff(cat) !== '' }"
            :data-category="cat.id"
            type="button"
            :aria-current="selection === cat.id ? 'true' : undefined"
            @click="pickPage(cat.id)">
            <span class="settings-nav-label">{{ cat.label }}</span>
            <span
              v-if="catOff(cat)"
              class="settings-nav-off"
              :title="`the ${catOff(cat)} module is off`">off</span>
            <span class="settings-nav-count">{{ categoryCount(cat) }}</span>
          </button>
        </template>
      </nav>

      <section class="settings-content">
        <!-- the head is a flex child: an empty wrapper would still hold a seat, so a
             payload with no second scope renders no head at all -->
        <div v-if="scopeTabs.length > 1" class="settings-content-head">
    <!-- zero agent scopes render no strip at all; one or more materialize Main + one tab
         per agent name, and a tab switches the WHOLE pane - its groups, its search, the
         dot's base, the reset target. The strip is a real tablist over the document, so it
         keeps its own roles; the kit's strip is the DOCK's chip row (drag + close), a
         different surface. -->
    <div
      class="settings-scopes"
      role="tablist"
      aria-label="settings scope">
      <button
        v-for="tab in scopeTabs"
        :key="tab.name ?? 'main'"
        class="settings-scope-tab"
        :class="{ active: tab.name === activeScope }"
        type="button"
        role="tab"
        :aria-selected="tab.name === activeScope"
        @click="selectScope(tab.name)">
        {{ tab.label }}
      </button>
    </div>
        </div>

    <!-- a scope whose layer file cannot be read or written: the endpoint refuses it too,
         so the pane shows the message and goes read-only - never a silent edit -->
    <p v-if="scopeMessage" class="settings-error">
      {{ scopeMessage }}
    </p>

    <p v-if="loadError" class="settings-error">
      {{ loadError }}
    </p>
    <div
      ref="bodyEl"
      class="settings-body"
      :class="{ 'settings-readonly': scopeReadOnly }">
      <!-- the landing: nothing is picked; the four groups of omega stand ready to open -->
      <div v-if="pickKind === null && !loadError" class="settings-landing">
        <h2 class="settings-page-title">Settings</h2>
        <p class="settings-page-line">
          A setting lives where the thing it changes lives. Pick a group or a module on the left.
        </p>
        <div class="settings-page-list">
          <button
            v-for="group in omegaGroups"
            :key="group.id"
            class="settings-page-row settings-landing-row"
            :data-group="group.id"
            type="button"
            @click="pickGroup(group.id)">
            <span class="settings-page-name">{{ group.label }}</span>
            <span class="settings-page-line">{{ group.line }}</span>
            <span class="settings-page-count">{{ groupCount(group) }}</span>
          </button>
        </div>
      </div>
      <!-- a picked group: its pages with their counts -->
      <div
        v-else-if="pickKind === 'group'"
        class="settings-group-page"
        :data-group="pickId">
        <h2 class="settings-page-title">{{ currentGroup?.label }}</h2>
        <p class="settings-page-line">{{ currentGroup?.line }}</p>
        <div class="settings-page-list">
          <button
            v-for="pg in currentGroupPages"
            :key="pg.id"
            class="settings-page-row"
            :data-page="pg.id"
            :class="{ off: pageOff(pg.id) !== '' }"
            type="button"
            @click="pickPage(pg.id)">
            <span class="settings-page-name">{{ pg.label }}</span>
            <span class="settings-page-line">{{ pg.line }}</span>
            <span class="settings-page-count">{{ pg.count }}</span>
          </button>
        </div>
      </div>
      <!-- a picked module: its name, description, state, daily place and options -->
      <div
        v-else-if="pickKind === 'module'"
        class="settings-module-page"
        :data-module="pickId">
        <h2 class="settings-page-title">{{ currentModule?.label ?? pickId }}</h2>
        <p v-if="currentModule?.description" class="settings-page-line">
          {{ currentModule.description }}
        </p>
        <div class="settings-module-facts">
          <div class="settings-fact" data-fact="state">
            <span class="settings-fact-text">
              <span class="settings-fact-label">The module is {{ moduleStateWord }}</span>
              <span class="settings-fact-line">{{ moduleStateLine }}</span>
            </span>
            <TogglePill
              v-if="seamAvailable && currentModule?.toggleable"
              class="module-toggle"
              :state="currentModule?.state === 'mounted'"
              :disabled="moduleToggleBusy !== null"
              :label="`${currentModule?.state === 'mounted' ? 'disable' : 'enable'} ${pickId}`"
              :hint="currentModule ? moduleRowHint(currentModule) : ''"
              @click="toggleFromPage(currentModule?.state !== 'mounted')" />
            <span
              v-else
              class="module-alwayson"
              :title="`${pickId} is always on - the toggle endpoint refuses it`">always on</span>
          </div>
          <div class="settings-fact" data-fact="lives">
            <span class="settings-fact-text">
              <span class="settings-fact-label">It lives with {{ currentLives.label }}</span>
              <span class="settings-fact-line">the place where you use the module day by day</span>
            </span>
            <BandButton
              v-if="currentLives.dockable"
              class="settings-lives-open"
              :label="`open ${currentLives.label}`"
              @click="openLivesPanel()">open</BandButton>
          </div>
        </div>
        <p v-if="moduleOptionsMissing" class="settings-no-options">
          this module has no setting of its own
        </p>
      </div>
      <p
      v-if="!loadError && pickKind !== null && pickKind !== 'group' && totalCount === 0 && !modulesShown && !sendsShown && !moduleOptionsMissing"
      class="settings-empty">
        {{ emptyText }}
      </p>

    <!-- two knob origins share one renderer: the chat group is client state
         (props/emits, never sent to the server); every other group is server config,
         edited in the draft map and saved by a diff-only PUT /settings. Sections paint
         in SURFACE GROUPS, and a section filter drops the band (wayfinding only), so the
         selected section heads the document -->
    <template v-for="group in docGroups" :key="'surface:' + group.surface">
      <h2
        v-if="group.header && filterSection === null"
        class="settings-surface-title">{{ group.label }}</h2>
      <section
        v-for="section in group.items"
        :key="section.id"
        class="settings-category"
        :data-category="section.id"
        :data-section="section.id">
      <h2 class="settings-section-title">
        {{ section.label }}
        <span class="settings-knob-count">{{ section.count }}</span>
      </h2>
      <!-- the group's module is off: the page keeps ONE line and the way back on. No
           editor renders and no settings write is sent - the stored values stay as
           they are, so turning the module on brings the page back intact. -->
      <div v-if="sectionOff(section)" class="settings-module-off">
        <p class="settings-module-off-line">
          The {{ sectionOff(section) }} module is off.
          <BandButton
            class="settings-module-enable"
            :label="`switch the ${sectionOff(section)} module on`"
            :disabled="moduleBusy !== null"
            @click="enableModule(sectionOff(section))">switch on</BandButton>
        </p>
        <p
          v-if="moduleError && moduleError.name === sectionOff(section)"
          class="settings-error">{{ moduleError.message }}</p>
      </div>
      <template v-else>
      <!-- the desktop window's own four rows: the app answers them in the embedded window,
           a browser tab gets the reason the autostart row is absent and edits the three
           config toggles below -->
      <DesktopWindowField
        v-if="section.id === 'desktop'"
        :app-owned="desktopWindowOwned"
        :knobs="desktopWindowKnobs" />
      <div
        v-for="block in section.blocks"
        :key="block.id"
        class="settings-block"
        :data-category="block.id"
        :data-section="block.id">
      <h3 v-if="block.heading" class="settings-subgroup-title">{{ block.label }}</h3>
        <template v-for="knob in block.knobs" :key="knob.key">
        <!-- the app answers the desktop window's three config toggles in an embedded
             window (DesktopWindowField above); the generic renderer keeps the dot and the
             reset in a browser tab -->
        <div
          v-if="knob.type === 'toggle' && !desktopWindowOwnedKnob(knob.key)"
          class="setting-row setting-toggle"
          :data-knob="knob.key">
          <label class="setting-toggle-main">
            <input
              type="checkbox"
              :checked="toggleValue(owner(knob), knob)"
              @change="
                setToggle(owner(knob), knob, ($event.target as HTMLInputElement).checked)
              " />
            <span>{{ knob.label }}</span>
          </label>
          <span class="setting-badges">
            <span
              v-if="isModified(owner(knob), knob)"
              class="setting-dot"
              role="img"
              :aria-label="dotLabel"
              :title="dotLabel" />
            <BandButton
              v-if="canReset(owner(knob), knob)"
              class="setting-reset"
              :label="resetLabel"
              @click.stop.prevent="resetKnob(owner(knob), knob)">reset</BandButton>
          </span>
        </div>
        <div v-else-if="knob.type !== 'toggle'" class="setting-item" :data-knob="knob.key">
          <div class="setting-head">
            <span>{{ knob.label }}</span>
            <span class="setting-badges">
              <span
                v-if="isModified(owner(knob), knob)"
                class="setting-dot"
                role="img"
                :aria-label="dotLabel"
                :title="dotLabel" />
              <span
                v-if="serverKnobDirty(knob)"
                class="setting-dirty"
                title="edited, not saved">*</span>
              <BandButton
                v-if="canReset(owner(knob), knob)"
                class="setting-reset"
                :label="resetLabel"
                @click.stop.prevent="resetKnob(owner(knob), knob)">reset</BandButton>
            </span>
          </div>
          <BandSelect
            v-if="knob.type === 'select'"
            class="setting-select"
            :model-value="selectValue(owner(knob), knob)"
            :options="knobOptions(knob)"
            :label="knob.label"
            drop="down"
            @update:model-value="setSelect(owner(knob), knob, $event)" />
          <ModelField
            v-else-if="knob.type === 'model'"
            :knob="knob"
            :value="modelValue(knob)"
            @update="setServer(knob, $event)" />
          <ProvidersField
            v-else-if="knob.type === 'providers'"
            :knob="knob"
            :value="providersValue(knob)"
            @update="setServer(knob, $event)" />
          <InstancesField
            v-else-if="knob.type === 'instances'"
            :knob="knob"
            :value="instancesValue(knob)"
            :error="fieldError(knob)"
            @update="setServer(knob, $event)" />
          <textarea
            v-else-if="knob.type === 'textarea'"
            class="setting-input setting-textarea"
            rows="3"
            :value="serverValue(knob)"
            @input="setServer(knob, ($event.target as HTMLTextAreaElement).value)" />
          <input
            v-else-if="knob.type === 'number' || knob.type === 'secret' || !isPathKnob(knob)"
            class="setting-input"
            :type="knob.type === 'secret' ? 'password' : knob.type === 'number' ? 'number' : 'text'"
            :min="knob.min"
            :max="knob.max"
            :step="knob.step ?? (knob.type === 'number' ? 1 : undefined)"
            autocomplete="off"
            spellcheck="false"
            :value="knob.type === 'number' ? numberValue(knob) : serverValue(knob)"
            @input="
              setServer(
                knob,
                ($event.target as HTMLInputElement).value,
                knob.type === 'number',
              )
            " />
          <div
            v-else
            class="setting-path">
            <input
              class="setting-input"
              type="text"
              autocomplete="off"
              spellcheck="false"
              :value="serverValue(knob)"
              @input="setServer(knob, ($event.target as HTMLInputElement).value)" />
            <WorkspaceSelect
              browse-label="browse"
              @update:workspace="(v: string) => setServer(knob, v)" />
          </div>
          <p v-if="knob.help" class="setting-help">{{ knob.help }}</p>
        </div>
        </template>
      </div>
      <!-- the update channel's live pane: current version, staged state, actions and the
           last recorded outcome, all from the same /updates engine the CLI and tray drive -->
      <UpdatesSection v-if="section.id === 'updates'" />
      </template>
    </section>
    </template>
    <!--
      the MODULES section and the "What omega sends" page are the pane's TAIL, in
      that order, and their nav entries (settingsNav's modulesNavCategory and
      sendsNavCategory) are jump links like any other: they carry .settings-category +
      data-section, so the jump/anchor/spy machinery treats them the same. No row
      is a knob, so a live query or "modified only" HIDES the sections.
    -->
    <section
      v-if="modulesShown"
      class="settings-category settings-modules-category"
      data-category="modules"
      data-section="modules">
      <h2 class="settings-section-title">
        modules
        <span class="settings-knob-count">{{ moduleCount }}</span>
      </h2>
      <ModulesSection
        :narrow="narrow"
        :technical="technicalInfo"
        @count="moduleCount = $event"
        @open-module="(moduleId: string) => emit('open-module', moduleId)" />
    </section>
    <section
      v-if="sendsShown"
      class="settings-category settings-sends-category"
      data-category="sends"
      data-section="sends">
      <h2 class="settings-section-title">
        What omega sends
        <span class="settings-knob-count">{{ sendsCount }}</span>
      </h2>
      <WhatOmegaSends
        :narrow="narrow"
        @count="sendsCount = $event" />
    </section>
    </div>
    <div v-if="dirtyCount > 0 && !scopeReadOnly" class="settings-save-row">
      <BandButton
        class="settings-save"
        :label="saveLabel"
        :disabled="saving"
        @click="save">{{ saveLabel }}</BandButton>
      <BandButton
        class="settings-revert"
        label="discard the unsaved changes"
        :disabled="saving"
        @click="resetDraft">discard</BandButton>
    </div>
    <p v-if="saveError && !inlineErrorShown" class="settings-error" role="alert">{{ saveError }}</p>
    <p class="settings-note">
      {{ noteText }}
    </p>
      </section>
    </div>

    <dialog
      ref="yamlDialogEl"
      class="settings-yaml"
      aria-label="edit config yaml"
      @close="yamlOpen = false"
      @keydown.ctrl.enter.prevent="saveYaml()"
      @keydown.meta.enter.prevent="saveYaml()">
      <div class="settings-yaml-head">
        <span class="settings-yaml-title">config.yaml</span>
        <BandButton
          class="settings-yaml-close"
          label="close the config editor"
          @click="closeYamlEditor()">close</BandButton>
      </div>
      <textarea
        v-model="yamlText"
        class="settings-yaml-editor"
        aria-label="config yaml"
        spellcheck="false"
        autocomplete="off" />
      <p v-if="yamlError" class="settings-yaml-error">{{ yamlError }}</p>
      <div class="settings-yaml-actions">
        <BandButton
          class="settings-save"
          label="save"
          :disabled="yamlSaving || !yamlDirty"
          @click="saveYaml()">{{ yamlSaving ? "saving…" : "save" }}</BandButton>
        <BandButton
          class="settings-revert"
          label="revert"
          :disabled="yamlSaving || !yamlDirty"
          @click="yamlText = yamlLoaded">revert</BandButton>
        <span class="settings-yaml-hint">ctrl+enter saves (cmd+enter on mac)</span>
      </div>
    </dialog>
  </aside>
</template>

<script setup lang="ts">
  import {
    computed,
    nextTick,
    onBeforeUnmount,
    onMounted,
    reactive,
    ref,
    watch,
  } from "vue";
  import {
    DEFAULT_THEME_ID,
    configExportFilename,
    fetchConfigYaml,
    fetchSettings,
    fetchSettingsScopes,
    filterSettingGroups,
    knobDiffersFromDefault,
    knobHasDefault,
    resetSettings,
    saveConfigYaml,
    saveSettings,
    scopeConfigDiff,
    scopeKnobDiffersFromMain,
    settingsDiff,
    toggleNote,
    updateAgentConfig,
    valuesEqual,
    themePickOptions,
    colorModeOptions,
    type ModuleRow,
    type SettingGroup,
    type SettingKnob,
    type SettingsPayload,
    type SettingsScope,
    type SettingsScopeKnob,
    type Appearance,
    type ColorMode,
    type UserTheme,
    type ProviderInstanceRow,
  } from "~/composables/omega";
  import { refreshModelCatalog } from "~/composables/modelCatalog";
  import { shellKnobOptions, shellKnobValue } from "~/composables/shellpick";
  import ModelField from "./ModelField.vue";
  import ProvidersField from "./ProvidersField.vue";
  import InstancesField from "./InstancesField.vue";
  import {
    INSTANCE_CHANGED_EVENT,
    instancesAreAppOwned,
    saveInstancesInApp,
    type SavedInstance,
  } from "~/composables/instances";
  import { whenShellDecided } from "~/composables/desktopChrome";
  import { DESKTOP_CONFIG_ROWS } from "~/composables/desktopWindow";
  import DesktopWindowField from "./DesktopWindowField.vue";
  import {
    NAV_STORAGE_KEY,
    MODULES_CATEGORY,
    OMEGA_GROUPS,
    SENDS_CATEGORY,
    TECH_INFO_STORAGE_KEY,
    buildNav,
    categoryCount,
    columnHits,
    documentFor,
    groupBySurface,
    groupPages,
    groupSelection,
    moduleColumn,
    moduleLives,
    moduleOffName,
    modulePageIds,
    moduleSelection,
    modulesNavCategory,
    pagePlace,
    parsePick,
    parseSelection,
    parseSettingsSection,
    parseTechInfo,
    resolvePick,
    sendsNavCategory,
    selectionLost,
    techInfoValue,
    withSettingsSection,
    withSubgroups,
    type ColumnHit,
    type DocSection,
    type GroupPageRow,
    type NavCategory,
    type OmegaGroup,
    type SurfaceGroup,
  } from "./settingsNav";
  import ModulesSection from "./ModulesSection.vue";
  import UpdatesSection from "./UpdatesSection.vue";
  import WhatOmegaSends from "./WhatOmegaSends.vue";
  import { useSettingsJump } from "~/composables/settingsJump";
  import { useNarrow } from "~/composables/narrow";
  import {
    commitModuleToggle,
    loadModules,
    moduleRows,
    modulesKnown,
    modulesOff,
  } from "~/composables/moduleState";
  import { moduleLabel, sortModuleRows } from "../shell/extensionsRows";
  import { openContextMenu } from "~/composables/contextMenu";
  import { settingsMenuItems } from "./settingsMenu";
  import { DEFAULT_TOOL_DISPLAY, type ToolDisplay } from "~/composables/toolDisplay";
  import { DEFAULT_THINKING_DISPLAY, type ThinkingDisplay } from "~/composables/thinkingDisplay";
  import BandButton from "../ui/BandButton.vue";
  import TogglePill from "../ui/TogglePill.vue";
  import Icon from "../ui/Icon.vue";
  import WorkspaceSelect from "../chat/WorkspaceSelect.vue";
  import {
    DEFAULT_BOTTOM_WIDTH_MODE,
    setBottomWidthMode,
    useBottomWidthMode,
  } from "~/composables/bottomWidth";
  import { DEFAULT_WORKSPACE_KNOB, setDefaultWorkspace } from "~/composables/defaultWorkspace";

  const props = defineProps<{
    showThinking: boolean;
    appearance: Appearance;
    toolDisplay: ToolDisplay;
    thinkingDisplay: ThinkingDisplay;
    colorMode: ColorMode;
    themeId: string;
    userThemes: UserTheme[];
    /** the developer panel switch: client state, off by default. It opens or closes the
     *  developer tab; the model-call recording behind the panel is always on. */
    developerPanel?: boolean;
    /** the mobile drawer's overlay state (desktop never toggles it) */
    open?: boolean;
    /** whether this tab can close right now - app.vue reads the dock's own refusal (the
     *  locked last tab), so the menu can never offer a Close the tab's X would deny */
    canClose?: boolean;
  }>();

  const rootEl = ref<HTMLElement | null>(null);
  const narrow = useNarrow(rootEl);

  const emit = defineEmits<{
    (e: "update:showThinking", value: boolean): void;
    (e: "update:appearance", value: Appearance): void;
    (e: "update:toolDisplay", value: ToolDisplay): void;
    (e: "update:thinkingDisplay", value: ThinkingDisplay): void;
    (e: "update:developerPanel", value: boolean): void;
    (e: "set-color-mode", mode: ColorMode): void;
    (e: "set-theme", id: string): void;
    (e: "open-module", moduleId: string): void;
    (e: "close"): void;
  }>();


  // THE SETTINGS TAB'S ONE STANDARD ROW: Close, offered only where the tab can close. A
  // right-click inside an editable field keeps the browser's own menu - paste lives there -
  // and the config editor's dialog is the same kind of ground.
  function onSettingsContextMenu(e: MouseEvent) {
    const el = e.target as HTMLElement | null;
    if (el?.closest?.("input, textarea, select, [contenteditable], dialog")) return;
    const rows = settingsMenuItems(props.canClose === true, () => emit("close"));
    if (rows.length === 0) return;
    if (openContextMenu(e.clientX, e.clientY, rows)) e.preventDefault();
  }

  const groups = ref<SettingGroup[]>([]);
  const loaded = ref<Record<string, unknown>>({});
  const draft = ref<Record<string, unknown>>({});
  const loadError = ref<string | null>(null);
  // the pane's one refusal line. saveErrorKey names the knob the sentence was ABOUT when
  // the failed save submitted exactly one, so a list editor can carry it at its own field
  // and the foot line can step aside.
  const saveError = ref<string | null>(null);
  const saveErrorKey = ref<string | null>(null);
  function setSaveError(text: string | null, key: string | null = null) {
    saveError.value = text;
    saveErrorKey.value = text === null ? null : key;
  }
  const saving = ref(false);

  // the payload's scopes ARE the tab strip; each keeps its OWN loaded/draft/unset, so
  // switching tabs never throws an unsaved edit away (a main save round-trip keeps an
  // untouched agent tab's draft too - see applyScopes).
  interface ScopeState {
    loaded: Record<string, unknown>;
    draft: Record<string, unknown>;
    // the dotted keys whose override the user asked to REMOVE: the wire
    // verb is `unset` (a key deletion), never a write of main's value
    unset: string[];
  }
  const scopes = ref<SettingsScope[]>([]);
  const activeScope = ref<string | null>(null);
  const scopeStates = reactive<Record<string, ScopeState>>({});
  // a 409 (or any refusal that means "this layer is not writable") locks the scope.
  const scopeLocks = reactive<Record<string, string>>({});

  const activeScopeData = computed<SettingsScope | null>(() =>
    activeScope.value === null
      ? null
      : scopes.value.find((s) => s.name === activeScope.value) ?? null,
  );
  const activeState = computed<ScopeState | null>(() =>
    activeScope.value === null ? null : scopeStates[activeScope.value] ?? null,
  );

  const scopeTabs = computed<{ name: string | null; label: string }[]>(() => [
    { name: null, label: "Main" },
    ...scopes.value.map((s) => ({ name: s.name, label: s.name })),
  ]);

  // each tab keeps its OWN query, so switching from a broad Main search to an agent tab
  // never lands on a stale "no settings match".
  const queries = reactive<Record<string, string>>({});
  const query = computed<string>({
    get: () => queries[activeScope.value ?? "main"] ?? "",
    set: (value: string) => {
      queries[activeScope.value ?? "main"] = value;
    },
  });

  function selectScope(name: string | null) {
    if (activeScope.value === name) return;
    activeScope.value = name;
    setSaveError(null);
  }

  const scopeMessage = computed(() => {
    const scope = activeScopeData.value;
    if (!scope) return "";
    return scope.error ?? (activeScope.value ? scopeLocks[activeScope.value] ?? "" : "");
  });
  const scopeReadOnly = computed(() => scopeMessage.value !== "");

  const dotLabel = computed(() =>
    activeScope.value === null ? "differs from default" : "differs from main",
  );
  const resetLabel = computed(() =>
    activeScope.value === null ? "reset to default" : "reset to main",
  );
  const noteText = computed(() =>
    activeScope.value === null
      ? "knobs marked live apply to the running server; the rest take effect on restart."
      : "agent knobs override main; a knob without a dot inherits main. reset removes the override and falls back to main. changes apply to this agent's next run.",
  );

  onMounted(() => {
    // one always-attached outside-click listener, guarded by the open state, so
    // opening/closing never juggles registrations
    document.addEventListener("click", onDocumentClick);
    void reload();
    // the entries answer to the module list: a switch made in another window is true the
    // moment this pane opens. One fetch through the shared store; no polling.
    // the store keeps its last known state when this fetch fails, so the entries render
    // from the modules fetched at boot; a stale off mark beats a blank pane.
    void loadModules().catch(() => {});
  });

  async function reload() {
    loadError.value = null;
    setSaveError(null);
    try {
      applyPayload(await fetchSettings());
      refreshModelCatalog();
      // the document exists only once the payload does, so the anchor restores HERE (a
      // save round-trip re-arms, never restores)
      void nextTick(() => {
        restoreAnchor();
        // a palette jump or the dock menu's Settings row that arrived before this payload lands HERE.
        applyJump();
      });
    } catch (err) {
      groups.value = [];
      loaded.value = {};
      draft.value = {};
      loadError.value = err instanceof Error ? err.message : String(err);
    }
  }

  function applyPayload(payload: SettingsPayload) {
    groups.value = payload.groups;
    const values: Record<string, unknown> = {};
    for (const g of payload.groups)
      for (const k of g.knobs) values[k.key] = k.value;
    loaded.value = values;
    draft.value = { ...values };
    applyScopes(payload.scopes);
    setDefaultWorkspace(values[DEFAULT_WORKSPACE_KNOB]);
  }

  function applyScopes(next: SettingsScope[]) {
    scopes.value = next;
    const seen = new Set<string>();
    for (const scope of next) {
      seen.add(scope.name);
      const values: Record<string, unknown> = {};
      for (const g of scope.groups)
        for (const k of g.knobs) values[k.key] = k.value;
      const prev = scopeStates[scope.name];
      if (prev && valuesEqual(prev.loaded, values)) {
        prev.loaded = values; // same truth: draft + unset survive
        continue;
      }
      scopeStates[scope.name] = { loaded: values, draft: { ...values }, unset: [] };
      delete scopeLocks[scope.name];
    }
    for (const name of Object.keys(scopeStates))
      if (!seen.has(name)) {
        delete scopeStates[name];
        delete scopeLocks[name];
      }
    if (activeScope.value !== null && !seen.has(activeScope.value))
      activeScope.value = null;
  }


  // a server-flagged broken theme never enters the option list
  const themeOptions = computed(() => themePickOptions(props.userThemes));

  const optLabel = (opt: string | { value: string; label: string }) =>
    typeof opt === "string" ? opt : opt.label;
  const optValue = (opt: string | { value: string; label: string }) =>
    typeof opt === "string" ? opt : opt.value;

  function knobOptions(knob: SettingKnob) {
    if (knob.key === "shell") return shellKnobOptions(knob);
    return (knob.options ?? []).map((opt) => ({
      value: optValue(opt),
      label: optLabel(opt),
    }));
  }

  const chatGroup = computed<SettingGroup>(() => ({
    key: "chat",
    label: "chat",
    knobs: [
      {
        key: "chat.show_thinking",
        label: "show thinking blocks in chat",
        type: "toggle",
        value: props.showThinking,
        default: true,
      },
      {
        key: "chat.color_mode",
        label: "color mode",
        type: "select",
        value: props.colorMode,
        default: "auto",
        options: [...colorModeOptions],
        help: "interface colour palette; auto follows the system preference live",
      },
      {
        key: "chat.theme",
        label: "theme",
        type: "select",
        value: props.themeId,
        default: DEFAULT_THEME_ID,
        options: themeOptions.value,
        help: "colour theme; default is the built-in palette, the rest are the server's themes/ folder files",
      },
      {
        key: "chat.appearance",
        label: "chat appearance",
        type: "select",
        value: props.appearance,
        default: "chat",
        options: ["chat", "stacked"],
        help:
          "stacked renders each turn as one block and pins it to the top " +
          "of the pane while the answer streams; chat is the flat chronolog",
      },
      {
        key: "chat.tool_display",
        label: "tool result display",
        type: "select",
        value: props.toolDisplay,
        default: DEFAULT_TOOL_DISPLAY,
        options: ["auto", "expanded", "collapsed"],
        help:
          "auto expands tool rows while a call runs and collapses them " +
          "once it settles; a manual toggle pins a row; expanded/collapsed force one state",
      },
      {
        key: "chat.thinking_display",
        label: "thinking display",
        type: "select",
        value: props.thinkingDisplay,
        default: DEFAULT_THINKING_DISPLAY,
        options: ["auto", "expanded", "collapsed"],
        help:
          "auto keeps thinking blocks collapsed behind their one-line " +
          "summary and a manual click pins one open; expanded/collapsed force one state",
      },
    ],
  }));

  const bottomWidthMode = useBottomWidthMode();
  const dockGroup = computed<SettingGroup>(() => ({
    key: "dock",
    label: "dock",
    knobs: [
      {
        key: "dock.bottom_width",
        label: "bottom panel width",
        type: "select",
        value: bottomWidthMode.value,
        default: DEFAULT_BOTTOM_WIDTH_MODE,
        options: ["aligned", "full"],
        help:
          "aligned matches the bottom panel to the main pane's width " +
          "(the sidebars stand clear, like the VS Code panel); full " +
          "spans the whole window",
      },
    ],
  }));

  // the developer panel switch: its own client-state group, off by default. It never
  // turns the model-call recording off - the always-on recorder runs whether or not this
  // is on; the developer capsule's own switch decides whether its reads exist.
  const developerGroup = computed<SettingGroup>(() => ({
    key: "developer",
    label: "developer",
    knobs: [
      {
        key: "developer.panel",
        label: "developer panel",
        type: "toggle",
        value: props.developerPanel === true,
        default: false,
        help:
          "opens the developer tab: the exact prompt and feature list of a turn with " +
          "token counts per section, step details, the request log and an environment " +
          "check. Read-only. The recording itself always runs",
      },
    ],
  }));

  // routing is per KNOB, never per group: the Commonly Used group renders both origins
  // side by side, and a curated theme row read through serverValue would render empty
  // and swallow its edit into a PUT /settings the server never accepts.
  const CLIENT_KNOB_PREFIXES = ["chat.", "dock.", "developer."];
  const isClientKnob = (knob: SettingKnob) =>
    CLIENT_KNOB_PREFIXES.some((prefix) => knob.key.startsWith(prefix));
  const isClient = (group: SettingGroup, knob?: SettingKnob) =>
    group.key === "chat" ||
    group.key === "dock" ||
    group.key === "developer" ||
    (knob !== undefined && isClientKnob(knob));

  const isPathKnob = (knob: SettingKnob) =>
    knob.key === "server.default_workspace";


  // mainValues / mainKnobByKey read the MAIN registry only: chat/dock are client state
  // and can never be an agent knob, so one vocabulary serves both tabs.
  const mainValues = computed<Record<string, unknown>>(() => {
    const out: Record<string, unknown> = {};
    for (const group of groups.value)
      for (const knob of group.knobs) out[knob.key] = knob.value;
    return out;
  });
  const mainKnobByKey = computed(() => {
    const out = new Map<string, SettingKnob>();
    for (const group of groups.value)
      for (const knob of group.knobs) out.set(knob.key, knob);
    return out;
  });

  const SCOPE_GROUP_LABELS: Record<string, string> = {
    provider: "provider",
    system_prompt: "system prompt",
    description: "description",
    max_turns: "max turns",
  };
  const SCOPE_KNOB_TYPES: Record<string, SettingKnob["type"]> = {
    "provider.type": "select",
    "provider.host": "text",
    "provider.api_key": "secret",
    "provider.model_name": "model",
    system_prompt: "textarea",
    description: "text",
    max_turns: "number",
  };
  // the help text names what the row MEANS on this tab: the main registry's text talks
  // about config.yaml and restarts, which is not this surface's contract
  const SCOPE_KNOB_HELP: Record<string, string> = {
    "provider.type": "provider flavor for this agent; empty defaults to ollama; mock answers deterministically",
    "provider.host": "provider base URL for this agent; empty inherits main's",
    "provider.api_key": "masked; a key here overrides main's for this agent - reset falls back to main's key",
    "provider.model_name": "model this agent serves; reset falls back to the main model",
    system_prompt: "this agent's system prompt; reset falls back to the main system prompt",
    description: "one-line description for this agent (the roster subtitle)",
    max_turns: "tool-loop turn cap for this agent's runs; empty inherits main (0 = the 100 default)",
  };

  function scopeKnobDef(knob: SettingsScopeKnob): SettingKnob {
    const base = mainKnobByKey.value.get(knob.key);
    return {
      key: knob.key,
      label: base?.label ?? SCOPE_GROUP_LABELS[knob.key] ?? knob.key,
      type: SCOPE_KNOB_TYPES[knob.key] ?? base?.type ?? "text",
      value: knob.value,
      // the DIFF base on an agent tab is MAIN's value; a knob MAIN does not carry falls
      // back to the loaded (inherited) value, never to a blank that would read as a diff.
      default: mainValues.value[knob.key] ?? knob.value,
      options: base?.options,
      min: base?.min,
      max: base?.max,
      step: base?.step,
      help: SCOPE_KNOB_HELP[knob.key],
    };
  }

  const scopeGroups = computed<SettingGroup[]>(() => {
    const scope = activeScopeData.value;
    if (!scope) return [];
    const out: SettingGroup[] = [];
    for (const group of scope.groups) {
      const knobs = group.knobs.map(scopeKnobDef);
      if (knobs.length === 0) continue;
      out.push({
        key: group.key,
        label: SCOPE_GROUP_LABELS[group.key] ?? group.key,
        knobs,
      });
    }
    return out;
  });

  // the developer panel's switch is CLIENT state, but the tab it opens belongs to the
  // developer module: with that module off there is no panel to open, so the entry leaves
  // the page. The module's own row (modules) is where it is turned back on.
  const developerSwitchers = computed<SettingGroup[]>(() =>
    modulesOff.value.has("developer") ? [] : [developerGroup.value],
  );

  const allGroups = computed<SettingGroup[]>(() => {
    // an agent tab's ONE source is the scope's four groups
    if (activeScope.value !== null) return scopeGroups.value;
    return [
      chatGroup.value,
      dockGroup.value,
      ...developerSwitchers.value,
      ...groups.value,
    ];
  });



  // A knob's OWN domain: it may render from the virtual Commonly Used category, but its
  // diff base, routing and reset target belong to the domain that DEFINED it - so the
  // lookup is built from the real groups, never from the nav.
  const ownerGroups = computed<SettingGroup[]>(() =>
    activeScope.value === null
      ? [chatGroup.value, dockGroup.value, ...developerSwitchers.value, ...groups.value]
      : scopeGroups.value,
  );
  const ownerMap = computed(() => {
    const map = new Map<string, SettingGroup>();
    for (const group of ownerGroups.value)
      for (const knob of group.knobs) if (!map.has(knob.key)) map.set(knob.key, group);
    return map;
  });
  const owner = (knob: SettingKnob): SettingGroup =>
    ownerMap.value.get(knob.key) ?? { key: "", label: "", knobs: [] };

  // The nav builds itself from the per-knob subgroup DATA; empty categories never enter.
  // The MODULES entry is APPENDED (a page, not knobs) and its count is the live row total
  // the section reports; the "What omega sends" page closes the list the same way.
  const moduleCount = ref(0);
  const sendsCount = ref(0);
  const nav = computed<NavCategory[]>(() => [
    ...buildNav(withSubgroups(allGroups.value)),
    modulesNavCategory(moduleCount.value),
    sendsNavCategory(sendsCount.value),
  ]);

  // THE LEFT COLUMN: search, the four groups of omega, then every module with its switch.
  // The module order is the one server rule (always-on first, then switchable, each
  // name-ascending) read through sortModuleRows - never a second copy.
  type ModuleColumnRow = ModuleRow & { label: string };
  const moduleColumn = computed<ModuleColumnRow[]>(() =>
    sortModuleRows(moduleRows.value).map((row) => ({ ...row, label: moduleLabel(row.name) })),
  );
  // a host with no toggle seam answers 501 on GET /modules: the store stays empty and
  // no row renders; every row that renders came from the seam, so its switch is live.
  const seamAvailable = computed(() => moduleRows.value.length > 0);
  const omegaGroups: readonly OmegaGroup[] = OMEGA_GROUPS;
  const groupCounts = computed<Record<string, number>>(() => ({
    modules: moduleCount.value || moduleRows.value.length,
    sends: sendsCount.value,
  }));
  const groupCount = (group: OmegaGroup): number =>
    groupPages(group, nav.value, groupCounts.value).reduce((n, page) => n + page.count, 0);

  // selection is what the USER picked: "group:<id>", "module:<name>", a page id, or null.
  const selection = ref<string | null>(null);
  const pick = computed(() => parsePick(selection.value));
  const pickKind = computed(() => pick.value.kind);
  const pickId = computed(() => pick.value.id);
  const activeGroupId = computed<string | null>(() => {
    const p = pick.value;
    if (p.kind === "group") return p.id;
    if (p.kind === "page") {
      const place = pagePlace(p.id);
      if (place.kind === "group") return place.id;
    }
    return null;
  });
  const activeModuleName = computed<string | null>(() => {
    const p = pick.value;
    if (p.kind === "module") return p.id;
    if (p.kind === "page") {
      const place = pagePlace(p.id);
      if (place.kind === "module") return place.id;
    }
    return null;
  });
  const currentGroup = computed<OmegaGroup | null>(() =>
    pick.value.kind === "group"
      ? OMEGA_GROUPS.find((g) => g.id === pick.value.id) ?? null
      : null,
  );
  const currentGroupPages = computed<GroupPageRow[]>(() => {
    const group = currentGroup.value;
    if (!group) return [];
    const rows = groupPages(group, nav.value, groupCounts.value);
    if (!modifiedOnly.value) return rows;
    const out: GroupPageRow[] = [];
    for (const row of rows) {
      const cat = nav.value.find((c) => c.id === row.id);
      if (!cat || cat.knobs.length === 0) continue;
      const count = cat.knobs.filter((knob) => knobModified(knob)).length;
      if (count > 0) out.push({ ...row, count });
    }
    return out;
  });
  const currentModule = computed<ModuleColumnRow | null>(() => {
    if (pick.value.kind !== "module") return null;
    const row = moduleColumn.value.find((r) => r.name === pick.value.id);
    if (row) return row;
    const raw = moduleRows.value.find((r) => r.name === pick.value.id);
    return raw ? { ...raw, label: moduleLabel(raw.name) } : null;
  });
  const currentLives = computed(() => moduleLives(pickId.value));
  const moduleOptionsMissing = computed(
    () => pick.value.kind === "module" && modulePageIds(pickId.value, nav.value).length === 0,
  );
  const moduleStateWord = computed(() => {
    const row = currentModule.value;
    if (!row) return "on";
    if (!row.toggleable) return "always on";
    return row.state === "mounted" ? "on" : "off";
  });
  const moduleStateLine = computed(() => {
    const row = currentModule.value;
    if (row && !row.toggleable) return "this module cannot be switched off";
    return "off stops its tools, its commands and its page";
  });
  const moduleRowHint = (row: ModuleRow): string => toggleNote(row, row.state !== "mounted");
  const moduleToggleBusy = ref<string | null>(null);
  const moduleToggleError = ref<string | null>(null);
  async function onModuleToggle(row: ModuleRow, enable: boolean) {
    if (moduleToggleBusy.value !== null) return;
    moduleToggleBusy.value = row.name;
    moduleToggleError.value = null;
    try {
      await commitModuleToggle(row.name, enable);
    } catch (err) {
      moduleToggleError.value = err instanceof Error ? err.message : String(err);
      try {
        await loadModules();
      } catch {
        // the refusal line already names what failed; the store keeps its last state
      }
    } finally {
      moduleToggleBusy.value = null;
    }
  }
  const pageOff = (pageId: string): string => {
    const cat = nav.value.find((c) => c.id === parseSelection(pageId).category);
    return cat ? catOff(cat) : "";
  };
  function toggleFromPage(enable: boolean) {
    const row = currentModule.value;
    if (row) void onModuleToggle(row, enable);
  }
  function openLivesPanel() {
    const dockable = currentLives.value.dockable;
    if (dockable) emit("open-module", dockable);
  }

  // THE OFF STATE of an entry. The pane reads the SAME module-state store the modules
  // section and the dock's runtime gate read: one copy, no polling. A module that is off
  // greys its entry and turns its page into one line and the switch back on.
  const catOff = (cat: NavCategory): string =>
    moduleOffName(cat.module, modulesOff.value, modulesKnown.value);
  const sectionOff = (section: DocSection): string =>
    moduleOffName(section.module, modulesOff.value, modulesKnown.value);

  const moduleBusy = ref<string | null>(null);
  /** keyed by module: a refusal on the trust page never shows on the memory page. */
  const moduleError = ref<{ name: string; message: string } | null>(null);
  /** the off page's ONE button: the modules section's own write path, no second door. */
  async function enableModule(name: string) {
    if (moduleBusy.value !== null) return;
    moduleBusy.value = name;
    moduleError.value = null;
    try {
      await commitModuleToggle(name, true);
    } catch (err) {
      moduleError.value = {
        name,
        message: err instanceof Error ? err.message : String(err),
      };
      try {
        await loadModules();
      } catch {
        // the refusal line already names what failed; the store keeps its last state
      }
    } finally {
      moduleBusy.value = null;
    }
  }

  // a domain whose knobs all land in ONE child shows no child jump link.
  const drawerOpen = ref(false);

  // The narrow nav is a MODAL drawer: while it is open the keyboard may not wander into
  // the document behind the scrim, Escape closes it, and closing hands focus back to the
  // toggle that opened it.
  const drawerEl = ref<HTMLElement | null>(null);
  // the kit button's host element is what closeDrawer hands focus back to
  const jumpEl = ref<InstanceType<typeof BandButton> | null>(null);

  const FOCUSABLE =
    'button:not([disabled]), [href], input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])';

  function drawerFocusables(): HTMLElement[] {
    const nav = drawerEl.value;
    if (!nav) return [];
    return Array.from(nav.querySelectorAll<HTMLElement>(FOCUSABLE)).filter(
      (el) => el.offsetParent !== null,
    );
  }

  function openDrawer() {
    drawerOpen.value = true;
    // a modal drawer holds focus, so focus enters it - the trap has nothing to hold.
    void nextTick(() => drawerFocusables()[0]?.focus());
  }

  function closeDrawer() {
    if (!drawerOpen.value) return;
    drawerOpen.value = false;
    void nextTick(() => (jumpEl.value?.$el as HTMLElement | undefined)?.focus());
  }

  /** Escape closes; Tab and Shift+Tab WRAP inside the drawer - a boundary check on the
      pane, not a body-wide listener. */
  function onDrawerKey(e: KeyboardEvent) {
    if (!narrow.value || !drawerOpen.value) return;
    if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      closeDrawer();
      return;
    }
    if (e.key !== "Tab") return;
    const items = drawerFocusables();
    if (!items.length) return;
    const first = items[0]!;
    const last = items[items.length - 1]!;
    const active = document.activeElement as HTMLElement | null;
    if (!active || !drawerEl.value?.contains(active)) {
      e.preventDefault();
      (e.shiftKey ? last : first).focus();
      return;
    }
    if (e.shiftKey && active === first) {
      e.preventDefault();
      last.focus();
    } else if (!e.shiftKey && active === last) {
      e.preventDefault();
      first.focus();
    }
  }

  const bodyEl = ref<HTMLElement | null>(null);

  function persistAnchor(id: string | null) {
    try {
      // DESELECTED persists as NO anchor: a reload must open at the top
      if (id) localStorage.setItem(NAV_STORAGE_KEY, id);
      else localStorage.removeItem(NAV_STORAGE_KEY);
    } catch {
      // private mode / quota: the session still navigates, only the
      // memory is gone - never a broken click
    }
  }

  // THE PICK: one click on the column opens that group, module or page on the right. A
  // pick is remembered as the anchor and written into the URL, so a reload and a deep
  // link land on it.
  function choose(id: string) {
    selection.value = id;
    persistAnchor(id);
    writeUrlSection(id);
    if (narrow.value) closeDrawer();
    if (bodyEl.value) bodyEl.value.scrollTop = 0;
  }
  function pickGroup(id: string) {
    choose(groupSelection(id));
  }
  function pickModule(name: string) {
    choose(moduleSelection(name));
  }
  function pickPage(id: string) {
    choose(id);
  }

  // a search hit opens the page that holds the setting and lands the row in view
  function openHit(hit: ColumnHit) {
    query.value = "";
    choose(hit.page);
    void nextTick(() => {
      const root = bodyEl.value;
      if (!root) return;
      const row = root.querySelector<HTMLElement>(`[data-knob="${hit.key}"]`);
      if (!row) return;
      root.scrollTop =
        root.scrollTop + row.getBoundingClientRect().top - root.getBoundingClientRect().top - 48;
    });
  }

  // THE TECHNICAL INFO SWITCH: off by default, remembered per client. Off hides the lines
  // about tools and commands and the always-on chips of the Modules page.
  function readTechnicalInfo(): boolean {
    try {
      return parseTechInfo(localStorage.getItem(TECH_INFO_STORAGE_KEY));
    } catch {
      return false;
    }
  }
  const technicalInfo = ref(readTechnicalInfo());
  function toggleTechnicalInfo() {
    technicalInfo.value = !technicalInfo.value;
    try {
      localStorage.setItem(TECH_INFO_STORAGE_KEY, techInfoValue(technicalInfo.value));
    } catch {
      // private mode / quota: the switch still holds for this session
    }
  }

  const pendingJump = useSettingsJump();

  function applyJump(): boolean {
    const id = pendingJump.value;
    if (!id) return false;
    const resolved = resolvePick(nav.value, id);
    if (!resolved) return false;
    pendingJump.value = null;
    choose(resolved);
    return true;
  }

  watch(pendingJump, (id) => {
    if (!id) return;
    void nextTick(() => {
      applyJump();
    });
  });

  const modifiedOnly = ref(false);


  const paneLoaded = computed<Record<string, unknown>>(() =>
    activeScope.value === null ? loaded.value : activeState.value?.loaded ?? {},
  );
  const paneDraft = computed<Record<string, unknown>>(() =>
    activeScope.value === null ? draft.value : activeState.value?.draft ?? {},
  );

  function writeDraft(key: string, value: unknown) {
    const name = activeScope.value;
    if (name !== null) {
      const state = scopeStates[name];
      if (!state) return;
      state.draft = { ...state.draft, [key]: value };
      if (state.unset.includes(key))
        state.unset = state.unset.filter((k) => k !== key);
      return;
    }
    draft.value = { ...draft.value, [key]: value };
  }

  // clientValue reads the live chat/dock state: a knob the user edited (dirty or not)
  // always shows the client's own truth - never the server draft map.
  const clientValue = (knob: SettingKnob): unknown => {
    if (knob.key === "chat.show_thinking") return props.showThinking;
    if (knob.key === "chat.appearance") return props.appearance;
    if (knob.key === "chat.tool_display") return props.toolDisplay;
    if (knob.key === "chat.thinking_display") return props.thinkingDisplay;
    if (knob.key === "dock.bottom_width") return bottomWidthMode.value;
    if (knob.key === "chat.color_mode") return props.colorMode;
    if (knob.key === "developer.panel") return props.developerPanel === true;
    return props.themeId;
  };

  // serverValue reads draft-first.
  const serverValue = (knob: SettingKnob): unknown =>
    paneDraft.value[knob.key] ?? paneLoaded.value[knob.key];

  const modelValue = (knob: SettingKnob): string => {
    const v = serverValue(knob);
    return typeof v === "string" ? v : v == null ? "" : String(v);
  };

  // an empty value stays empty, so a number input never shows a half-state
  const numberValue = (knob: SettingKnob): unknown => {
    const v = serverValue(knob);
    return v === "" ? "" : v;
  };

  // providersValue: the list editor's rows - a structural value coerced to its
  // named-endpoint shape (tolerant: an unexpected kind degrades to no rows, never a
  // render crash).
  const providersValue = (knob: SettingKnob): ProviderInstanceRow[] => {
    const v = serverValue(knob);
    if (!Array.isArray(v)) return [];
    return v
      .filter((r): r is ProviderInstanceRow => !!r && typeof r === "object")
      .map((r) => ({
        name: typeof r["name"] === "string" ? r["name"] : "",
        type: typeof r["type"] === "string" ? r["type"] : "",
        host: typeof r["host"] === "string" ? r["host"] : "",
        api_key: typeof r["api_key"] === "string" ? r["api_key"] : "",
      }));
  };

  // instancesValue: the saved-connection rows, coerced with the same tolerance as the
  // providers list - an unexpected kind degrades to no rows, never a render crash. The
  // unverified flag rides through here or a pane save would clear a hatch row's marker.
  const instancesValue = (knob: SettingKnob): SavedInstance[] => {
    const v = serverValue(knob);
    if (!Array.isArray(v)) return [];
    return v
      .filter((r): r is Record<string, unknown> => !!r && typeof r === "object")
      .map((r) => {
        const row: SavedInstance = {
          name: typeof r["name"] === "string" ? r["name"] : "",
          url: typeof r["url"] === "string" ? r["url"] : "",
        };
        if (r["unverified"] === true) row.unverified = true;
        return row;
      });
  };

  // fieldError: a list editor renders the server's refusal at the field, as written.
  // Only the last failed save's own knob answers - a refusal about another knob is the
  // foot line's.
  const fieldError = (knob: SettingKnob): string | null =>
    saveError.value !== null && saveErrorKey.value === knob.key ? saveError.value : null;

  // The desktop window's own options. Inside the embedded window the APP owns the four
  // rows (its own config.yaml and the OS registration), so the section renders
  // DesktopWindowField and the three config toggles stand down; a browser tab keeps the
  // toggles, which are the serving server's config.yaml. The verdict lands after the
  // first mount - the shim arrives at NavigationCompleted - so the pane watches it.
  const desktopWindowOwned = ref(instancesAreAppOwned());
  if (!desktopWindowOwned.value) {
    void whenShellDecided().then((verdict) => {
      if (verdict === "armed") desktopWindowOwned.value = true;
    });
  }
  const desktopWindowKnobs = computed<SettingKnob[]>(
    () => groups.value.find((group) => group.key === "desktop")?.knobs ?? [],
  );
  // the three toggles the app answers in an embedded window, by their dotted key
  const desktopWindowOwnedKnob = (key: string): boolean =>
    desktopWindowOwned.value &&
    DESKTOP_CONFIG_ROWS.some((row) => `desktop.${row}` === key);

  // inlineErrorShown: the foot line yields to a knob type that renders the refusal itself.
  const inlineErrorShown = computed(() => {
    const key = saveErrorKey.value;
    if (saveError.value === null || key === null) return false;
    for (const group of groups.value)
      for (const knob of group.knobs) if (knob.key === key) return knob.type === "instances";
    return false;
  });

  function toggleValue(group: SettingGroup, knob: SettingKnob): boolean {
    if (isClient(group, knob)) return clientValue(knob) === true;
    return serverValue(knob) === true;
  }

  function selectValue(group: SettingGroup, knob: SettingKnob): string {
    // the shell picker shows the platform default when config.yaml leaves the key unset
    if (knob.key === "shell") return shellKnobValue(knob);
    const v = isClient(group, knob) ? clientValue(knob) : serverValue(knob);
    return typeof v === "string" ? v : String(v);
  }

  function setToggle(group: SettingGroup, knob: SettingKnob, on: boolean) {
    if (isClient(group, knob)) {
      if (knob.key === "chat.show_thinking") emit("update:showThinking", on);
      else if (knob.key === "developer.panel") emit("update:developerPanel", on);
      return;
    }
    writeDraft(knob.key, on);
  }

  function setSelect(group: SettingGroup, knob: SettingKnob, value: string) {
    if (isClient(group, knob)) {
      if (knob.key === "chat.color_mode")
        emit("set-color-mode", value as ColorMode);
      else if (knob.key === "chat.theme") emit("set-theme", value);
      else if (knob.key === "chat.appearance")
        emit("update:appearance", value as Appearance);
      else if (knob.key === "chat.tool_display")
        emit("update:toolDisplay", value as ToolDisplay);
      else if (knob.key === "chat.thinking_display")
        emit("update:thinkingDisplay", value as ThinkingDisplay);
      else if (knob.key === "dock.bottom_width")
        setBottomWidthMode(value === "full" ? "full" : "aligned");
      return;
    }
    writeDraft(knob.key, value);
  }

  // setServer stores text verbatim; numeric inputs parse what the number field yields
  // ("12" -> 12, "12abc" stays a string so the server validation surfaces it instead of
  // silently rounding).
  function setServer(knob: SettingKnob, raw: string, numeric = false) {
    let value: unknown = raw;
    if (numeric) {
      const n = Number(raw);
      value = raw === "" ? "" : Number.isFinite(n) ? n : raw;
    }
    writeDraft(knob.key, value);
  }

  const knobValue = (group: SettingGroup, knob: SettingKnob): unknown =>
    isClient(group) ? clientValue(knob) : serverValue(knob);

  // isModified is the VS Code marker. Main compares against the knob's default (a knob
  // with no default, like provider.model_name, never shows the dot); an agent tab marks
  // "differs from MAIN", using the override flag where the value cannot answer.
  const scopeOverriddenKeys = computed<Set<string>>(() => {
    const out = new Set<string>();
    const scope = activeScopeData.value;
    if (!scope) return out;
    for (const group of scope.groups)
      for (const knob of group.knobs) if (knob.overridden) out.add(knob.key);
    return out;
  });

  const scopeDiffersFromMain = (knob: SettingKnob): boolean => {
    const state = activeState.value;
    if (!state) return false;
    const main = mainValues.value[knob.key];
    // A knob the main registry does not carry (system_prompt: the prompt is inspected, not
    // edited) has no main value on the wire. The scope's LOADED value IS main's while the
    // row carries no override, so that loaded value is the base a draft edit measures against.
    return scopeKnobDiffersFromMain(
      knob.key,
      state.draft[knob.key],
      main === undefined ? state.loaded[knob.key] : main,
      scopeOverriddenKeys.value.has(knob.key),
      state.unset,
    );
  };

  const isModified = (group: SettingGroup, knob: SettingKnob): boolean =>
    activeScope.value === null
      ? knobDiffersFromDefault(knobValue(group, knob), knob.default)
      : scopeDiffersFromMain(knob);

  // canReset: Main - a modified row resets to the config default; agent tab - reset is
  // the OVERRIDE REMOVAL, so it exists exactly while the row differs from main.
  const canReset = (group: SettingGroup, knob: SettingKnob): boolean =>
    activeScope.value === null ? isModified(group, knob) : scopeDiffersFromMain(knob);


  // THE COLUMN SEARCH: the query searches every setting and lists the matching knobs in
  // the column; a click opens the page that holds the setting (openHit).
  const placeLabelOf = (pageId: string): string => {
    const place = pagePlace(pageId);
    return place.kind === "module" ? moduleLabel(place.id) : place.label;
  };
  const searchHits = computed<ColumnHit[]>(() => {
    if (query.value.trim() === "") return [];
    return columnHits(
      filterSettingGroups(allGroups.value, query.value),
      nav.value,
      placeLabelOf,
    );
  });
  const searching = computed(() => query.value.trim() !== "");

  // The page the right side renders: a picked page opens that category as it exists
  // today; a picked module opens its own options (its pages). A group and the landing
  // render their page lists instead, so the knob document is empty there.
  const docOnly = computed<string[] | null>(() => {
    const p = pick.value;
    if (p.kind === "page") {
      const category = parseSelection(p.id).category;
      if (category === MODULES_CATEGORY || category === SENDS_CATEGORY) return null;
      return [category];
    }
    if (p.kind === "module") return modulePageIds(p.id, nav.value);
    return null;
  });
  const filterSection = computed<string | null>(() => {
    const p = pick.value;
    if (p.kind === "page") return parseSelection(p.id).category;
    if (p.kind === "module") return p.id;
    return null;
  });

  // the MODULES page is CONFIGURATION over persisted module state, not a knob.
  const modulesShown = computed(
    () => pick.value.kind === "page" && parseSelection(pick.value.id).category === MODULES_CATEGORY,
  );

  // the "What omega sends" page is a reference page, not a knob.
  const sendsShown = computed(
    () => pick.value.kind === "page" && parseSelection(pick.value.id).category === SENDS_CATEGORY,
  );

  // predicate: the SAME modified test the rows carry, asked through the knob's own
  // domain (the dot and the switch can never disagree about which knobs are modified).
  const knobModified = (knob: SettingKnob): boolean =>
    isModified(owner(knob), knob);

  const docSections = computed<DocSection[]>(() => {
    const only = docOnly.value;
    if (only === null || only.length === 0) return [];
    return documentFor(nav.value, {
      modifiedOnly: modifiedOnly.value,
      isModified: knobModified,
      only,
    });
  });
  const docGroups = computed<SurfaceGroup<DocSection>[]>(() =>
    groupBySurface(docSections.value, (section) => section.surface),
  );

  const totalCount = computed(() =>
    docSections.value.reduce((n, section) => n + section.count, 0),
  );

  // The remembered selection survives as an ANCHOR: on open the pane restores the pick
  // (a group, a module or a page). An id the live pane cannot show opens the landing.
  let restored = false;
  function restoreAnchor() {
    if (restored || typeof window === "undefined") return;
    restored = true;
    // an in-app deep link (`?settings=<id>`) is the EXPLICIT door: it outranks the anchor.
    const fromUrl = urlSectionSelection();
    if (fromUrl) {
      selection.value = fromUrl;
      persistAnchor(fromUrl);
      return;
    }
    let stored: string | null = null;
    try {
      stored = localStorage.getItem(NAV_STORAGE_KEY);
    } catch {
      return;
    }
    const id = resolvePick(nav.value, stored);
    if (id) selection.value = id;
  }

  // The pane keeps ONE thing in the URL - the pick (a group, a module or a page) - on the
  // QUERY axis (`?settings=<id>`), because the PATH already owns the focused chat session.

  /** resolves the pick a deep link names against the LIVE column and nav. */
  function urlSectionSelection(): string | null {
    const id = parseSettingsSection(window.location.href);
    if (!id) return null;
    return resolvePick(nav.value, id);
  }

  function writeUrlSection(section: string | null) {
    try {
      history.replaceState(
        {},
        "",
        withSettingsSection(window.location.href, section),
      );
    } catch {
      // a sandboxed host can refuse replaceState.
    }
  }

  // a scope that cannot show the pick (an agent tab carries no module list and no omega
  // groups): the selection clears rather than filtering a document the live nav cannot
  // render. A scope switch also drops a module or group pick: those are global settings.
  watch(nav, (next) => {
    const current = pick.value;
    if (current.kind === "page" && selectionLost(next, [selection.value])) selection.value = null;
    if (activeScope.value !== null && current.kind !== "page") selection.value = null;
  });

  const emptyText = computed(() => {
    if (modifiedOnly.value) return "no modified settings";
    return "no settings here";
  });

  onBeforeUnmount(() => {
    document.removeEventListener("click", onDocumentClick);
  });

  // resetKnob writes the default down the control's OWN set path; a no-default knob has
  // no button, but the guard stays - the reset never invents a value. On an agent tab the
  // target is MAIN and the verb is the wire's `unset` (delete the key), never a write of
  // main's value: that would pin a phantom override and, on provider.api_key, persist the
  // read mask.
  function resetKnob(group: SettingGroup, knob: SettingKnob) {
    if (activeScope.value !== null) {
      const state = activeState.value;
      if (!state) return;
      // A knob MAIN does not carry falls back to the scope's loaded (inherited) value:
      // reset restores what the row showed before the edit, never a blank.
      const main = mainValues.value[knob.key] ?? state.loaded[knob.key];
      state.draft = { ...state.draft, [knob.key]: main === undefined ? "" : main };
      if (
        scopeOverriddenKeys.value.has(knob.key) &&
        !state.unset.includes(knob.key)
      )
        state.unset = [...state.unset, knob.key];
      return;
    }
    if (!knobHasDefault(knob.default)) return;
    const def = knob.default;
    if (isClient(group)) {
      if (knob.type === "toggle") setToggle(group, knob, def === true);
      else setSelect(group, knob, String(def));
      return;
    }
    writeDraft(knob.key, def);
  }

  const serverKnobDirty = (knob: SettingKnob): boolean => {
    if (activeScope.value !== null) {
      const state = activeState.value;
      if (!state) return false;
      return (
        state.unset.includes(knob.key) ||
        !valuesEqual(state.draft[knob.key], state.loaded[knob.key])
      );
    }
    return !valuesEqual(draft.value[knob.key], loaded.value[knob.key]);
  };

  // the agent tab's pending save: ONE derivation (the pure helper the
  // save ships) so the button's count can never drift from the wire.
  const scopePending = computed(() => {
    const state = activeState.value;
    if (!state)
      return { body: {} as Record<string, unknown>, invalid: undefined as string | undefined, count: 0 };
    const diff = scopeConfigDiff(
      state.loaded,
      state.draft,
      state.unset,
      scopeOverriddenKeys.value,
    );
    const unset = (diff.body.unset as string[] | undefined) ?? [];
    const count = Object.keys(diff.body).filter((k) => k !== "unset").length + unset.length;
    return { ...diff, count };
  });

  const dirtyCount = computed(() => {
    if (activeScope.value !== null) return scopePending.value.count;
    return Object.keys(settingsDiff(loaded.value, draft.value)).length;
  });

  // the save seat's name and its visible text are ONE string, so the button cannot
  // announce a different count than it prints
  const saveLabel = computed(() =>
    saving.value
      ? "saving…"
      : `save ${dirtyCount.value} change${dirtyCount.value === 1 ? "" : "s"}`,
  );

  function resetDraft() {
    setSaveError(null);
    if (activeScope.value !== null) {
      const state = activeState.value;
      if (state) {
        state.draft = { ...state.loaded };
        state.unset = [];
      }
      return;
    }
    draft.value = { ...loaded.value };
  }

  async function save() {
    if (activeScope.value !== null) {
      await saveScope(activeScope.value);
      return;
    }
    const changes = settingsDiff(loaded.value, draft.value);
    if (Object.keys(changes).length === 0) return;
    // The connection list is the APP's list inside a desktop window: the page may be
    // served by a build whose config.yaml is not where the rows live, so that one knob is
    // written through the host. A browser tab keeps the /settings door for every knob.
    const appRows =
      instancesAreAppOwned() && "desktop.instances" in changes
        ? (changes["desktop.instances"] as SavedInstance[])
        : null;
    if (appRows !== null) delete changes["desktop.instances"];
    saving.value = true;
    setSaveError(null);
    let hostSaved: SavedInstance[] | null = null;
    try {
      if (appRows !== null) {
        try {
          hostSaved = await saveInstancesInApp(appRows);
        } catch (err) {
          setSaveError(err instanceof Error ? err.message : String(err), "desktop.instances");
          return;
        }
      }
      if (Object.keys(changes).length > 0) applyPayload(await saveSettings(changes));
      // A save that also landed other knobs re-reads the ACTIVE server's copy of this
      // list: the app's own rows stay what the pane shows, or the row reads dirty again.
      if (hostSaved !== null) {
        loaded.value = { ...loaded.value, "desktop.instances": hostSaved };
        draft.value = { ...draft.value, "desktop.instances": hostSaved };
      }
      // A save that landed this list announces it in BOTH modes: the bar re-reads the
      // list, and the open panel/pane re-reads the per-row states.
      if ("desktop.instances" in changes) {
        window.dispatchEvent(new CustomEvent(INSTANCE_CHANGED_EVENT));
      }
    } catch (err) {
      const keys = Object.keys(changes).filter((k) => k !== "unset");
      setSaveError(
        err instanceof Error ? err.message : String(err),
        keys.length === 1 ? keys[0]! : null,
      );
    } finally {
      saving.value = false;
    }
  }

  // saveScope ships one agent tab through the EXISTING agents edit endpoint: one write
  // path, one call per save. The endpoint's answer IS the error mapping - any refusal
  // pins its words on the scope and renders the tab read-only, never a silent edit.
  async function saveScope(name: string) {
    const diff = scopePending.value;
    if (diff.invalid) {
      setSaveError(diff.invalid);
      return;
    }
    if (diff.count === 0) return;
    saving.value = true;
    setSaveError(null);
    try {
      await updateAgentConfig(name, diff.body);
    } catch (err) {
      scopeLocks[name] = err instanceof Error ? err.message : String(err);
      saving.value = false;
      return;
    }
    // the save landed: adopt the draft as the local truth FIRST, so the markers clear even
    // when the refresh below cannot reach the host - and no queued removal survives a save
    // that already deleted the key.
    const state = scopeStates[name];
    if (state) {
      state.loaded = { ...state.draft };
      state.unset = [];
    }
    try {
      applyScopes(await fetchSettingsScopes());
    } catch (err) {
      setSaveError(err instanceof Error ? err.message : String(err));
    } finally {
      saving.value = false;
    }
  }


  const configMenuEl = ref<HTMLElement | null>(null);
  const configMenuOpen = ref(false);
  /** the reset action's arm: the FIRST click asks, the second applies */
  const resetArmed = ref(false);
  const configBusy = ref(false);

  const resetHint = computed(() =>
    resetArmed.value
      ? "click again to restore every knob that has a default"
      : "restore every knob that has a default; the api key, bind addresses and named instances are kept",
  );

  // The chip and all three actions act on the MAIN config.yaml. An agent scope tab edits
  // its OWN layer file, so a menu opened from that tab must say which document it is
  // about - otherwise the reset/edit visibly does nothing to the tab on screen.
  const configTargetLabel = computed(() =>
    activeScope.value
      ? `main config.yaml (not the ${activeScope.value} scope)`
      : "main config.yaml",
  );
  const configChipHint = computed(() => `config file actions - ${configTargetLabel.value}`);

  function toggleConfigMenu() {
    configMenuOpen.value = !configMenuOpen.value;
    resetArmed.value = false;
  }

  function closeConfigMenu() {
    configMenuOpen.value = false;
    resetArmed.value = false;
  }

  function onDocumentClick(event: MouseEvent) {
    if (!configMenuOpen.value) return;
    const el = configMenuEl.value;
    if (el && event.target instanceof Node && el.contains(event.target)) return;
    closeConfigMenu();
  }

  /** restores the host's defaults. The client ships NO values: the defaults are the
      host's (the same `default` field the per-knob reset compares against). */
  async function onResetToDefaults() {
    if (!resetArmed.value) {
      resetArmed.value = true;
      return;
    }
    resetArmed.value = false;
    configBusy.value = true;
    setSaveError(null);
    try {
      applyPayload(await resetSettings());
      closeConfigMenu();
    } catch (err) {
      setSaveError(err instanceof Error ? err.message : String(err));
    } finally {
      configBusy.value = false;
    }
  }

  async function onExportYaml() {
    closeConfigMenu();
    configBusy.value = true;
    setSaveError(null);
    try {
      downloadText(configExportFilename(), await fetchConfigYaml());
    } catch (err) {
      setSaveError(err instanceof Error ? err.message : String(err));
    } finally {
      configBusy.value = false;
    }
  }

  function downloadText(name: string, text: string) {
    const url = URL.createObjectURL(new Blob([text], { type: "application/yaml" }));
    const a = document.createElement("a");
    a.href = url;
    a.download = name;
    a.style.display = "none";
    document.body.appendChild(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(url), 0);
  }


  const yamlDialogEl = ref<HTMLDialogElement | null>(null);
  const yamlOpen = ref(false);
  const yamlText = ref("");
  const yamlLoaded = ref("");
  const yamlSaving = ref(false);
  const yamlError = ref<string | null>(null);
  const yamlDirty = computed(() => yamlText.value !== yamlLoaded.value);

  async function onEditYaml() {
    closeConfigMenu();
    setSaveError(null);
    yamlError.value = null;
    configBusy.value = true;
    try {
      const text = await fetchConfigYaml();
      yamlText.value = text;
      yamlLoaded.value = text;
    } catch (err) {
      setSaveError(err instanceof Error ? err.message : String(err));
      return;
    } finally {
      configBusy.value = false;
    }
    yamlOpen.value = true;
    await nextTick();
    yamlDialogEl.value?.showModal();
  }

  function closeYamlEditor() {
    yamlDialogEl.value?.close();
    yamlOpen.value = false;
    yamlError.value = null;
  }

  /** writes the document through the server's config path, then re-reads it. */
  async function saveYaml() {
    if (yamlSaving.value || !yamlDirty.value) return;
    yamlSaving.value = true;
    yamlError.value = null;
    try {
      applyPayload(await saveConfigYaml(yamlText.value));
      const persisted = await fetchConfigYaml();
      yamlText.value = persisted;
      yamlLoaded.value = persisted;
    } catch (err) {
      yamlError.value = err instanceof Error ? err.message : String(err);
    } finally {
      yamlSaving.value = false;
    }
  }
</script>

<style scoped>
  .settings-scopes {
    flex: none;
    display: flex;
    align-items: stretch;
    overflow-x: auto;
    overflow-y: hidden;
    scrollbar-width: none;
    border-bottom: 1px solid var(--stroke);
  }
  .settings-scopes::-webkit-scrollbar { display: none; }
  .settings-scope-tab {
    flex: none;
    max-width: 160px;
    padding: 5px 10px;
    border: 0;
    background: transparent;
    color: var(--text-dim);
    font: inherit;
    font-size: 12px;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    cursor: pointer;
  }
  .settings-scope-tab:hover { color: var(--text); }
  .settings-scope-tab.active {
    color: var(--text);
    background: var(--z1);
    box-shadow: inset 0 2px 0 var(--accent);
  }
  .settings-scope-tab:focus-visible {
    outline: 1px solid var(--accent);
    outline-offset: -1px;
  }
  .settings-readonly {
    opacity: 0.7;
  }
  .settings-readonly :deep(input),
  .settings-readonly :deep(textarea),
  .settings-readonly :deep(.setting-select) {
    pointer-events: none;
  }

  /* the bar is a flex child above .settings-body, so it never scrolls; it carries the
     band's own 14px lead-in (TabBand's margin-top), NOT its 22px title row. */
  .settings-filterbar {
    flex: none;
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 14px 10px 6px;
    border-bottom: 1px solid var(--stroke);
  }
  .settings-filterbar > :first-child {
    flex: 1;
    min-width: 0;
  }
  /* narrow only: the drawer's toggle - the document never leaves the screen */
  .settings-jump {
    flex: none;
    display: flex;
    align-items: center;
    gap: 4px;
    padding: 4px 8px;
    border: 1px solid var(--stroke);
    border-radius: var(--r-chip);
    background: var(--z0);
    color: var(--text-dim);
    font: inherit;
    font-size: 11px;
    white-space: nowrap;
    cursor: pointer;
  }
  .settings-jump:hover,
  .settings-jump[aria-expanded="true"] {
    color: var(--text);
    border-color: var(--accent);
  }
  .settings-jump-icon {
    transform: rotate(90deg);
  }
  /*
   * the chip wears the settings-jump chip shape; the menu rides under it so the three
   * actions never push the filter row wider than the column.
   */
  .settings-config {
    flex: none;
    position: relative;
  }
  .settings-config-btn {
    display: flex;
    align-items: center;
    gap: 4px;
    padding: 2px 6px;
    border: 1px solid var(--stroke);
    border-radius: var(--r-chip);
    background: var(--z0);
    color: var(--text-dim);
    font: inherit;
    font-size: 10.5px;
    white-space: nowrap;
    cursor: pointer;
  }
  .settings-config-btn:hover,
  .settings-config-btn[aria-expanded="true"] {
    color: var(--text);
    border-color: var(--accent);
  }
  /* the kit's seat reports disabled as aria-disabled (it keeps focus), so the
     :disabled face is spelled for both shapes */
  .settings-config-btn:disabled,
  .settings-config-btn[aria-disabled="true"] {
    opacity: 0.5;
    cursor: default;
  }
  .settings-config-caret {
    transform: rotate(0deg);
  }
  .settings-config-btn[aria-expanded="true"] .settings-config-caret {
    transform: rotate(180deg);
  }
  .settings-config-menu {
    position: absolute;
    top: calc(100% + 4px);
    right: 0;
    z-index: 40;
    min-width: 150px;
    padding: 4px;
    display: flex;
    flex-direction: column;
    gap: 2px;
    background: var(--z1-raised);
    border: 1px solid var(--stroke);
    border-radius: 6px;
    box-shadow: var(--shadow-1);
  }
  .settings-config-target {
    margin: 0;
    padding: 2px 8px 4px;
    border-bottom: 1px solid var(--stroke);
    color: var(--text-dim);
    font-size: 10px;
    white-space: nowrap;
  }
  .settings-config-items {
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .settings-config-item {
    display: flex;
    align-items: center;
    padding: 6px 8px;
    border: 0;
    border-radius: 4px;
    background: none;
    color: var(--text);
    font: inherit;
    font-size: 11.5px;
    text-align: left;
    white-space: nowrap;
    cursor: pointer;
  }
  .settings-config-item:hover {
    background: var(--z2);
  }
  .settings-config-item:disabled {
    opacity: 0.5;
    cursor: default;
  }
  .settings-yaml {
    width: min(760px, 92vw);
    max-height: 86vh;
    padding: 0;
    display: flex;
    flex-direction: column;
    border: 1px solid var(--stroke);
    border-radius: 8px;
    background: var(--z1-raised);
    color: var(--text);
    box-shadow: var(--shadow-1);
  }
  .settings-yaml:not([open]) {
    display: none;
  }
  .settings-yaml::backdrop {
    background: rgba(0, 0, 0, 0.5);
  }
  .settings-yaml-head {
    flex: none;
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 8px 10px;
    border-bottom: 1px solid var(--stroke);
  }
  .settings-yaml-title {
    flex: 1;
    font-family: var(--mono);
    font-size: 12px;
  }
  .settings-yaml-close {
    flex: none;
    padding: 2px 6px;
    border: 1px solid var(--stroke);
    border-radius: var(--r-chip);
    background: var(--z0);
    color: var(--text-dim);
    font: inherit;
    font-size: 10.5px;
    cursor: pointer;
  }
  .settings-yaml-close:hover {
    color: var(--text);
  }
  .settings-yaml-editor {
    flex: 1;
    min-height: 320px;
    margin: 8px 10px;
    padding: 8px;
    border: 1px solid var(--stroke);
    border-radius: 6px;
    background: var(--z0);
    color: var(--text);
    font-family: var(--mono);
    font-size: 12px;
    line-height: 1.45;
    tab-size: 2;
    resize: vertical;
  }
  .settings-yaml-editor:focus-visible {
    outline: 1px solid var(--accent);
    outline-offset: -1px;
  }
  .settings-yaml-error {
    flex: none;
    margin: 0 10px 6px;
    color: var(--err, var(--accent));
    font-size: 11px;
  }
  .settings-yaml-actions {
    flex: none;
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 0 10px 10px;
  }
  /*
   * the pane's .settings-save/.settings-revert are flex:1; inside the dialog's action row
   * they keep their own width instead of stretching across it.
   */
  .settings-yaml-actions > button {
    flex: none;
    min-width: 88px;
  }
  .settings-yaml-hint {
    margin-left: auto;
    color: var(--text-dim);
    font-size: 10.5px;
  }
  /*
   * the shared sheet's .settings-save/.settings-revert pairs match :disabled; the kit's
   * seat reports aria-disabled instead (it stays focusable), so the dim face and the
   * hover guard are mirrored for that shape here.
   */
  .settings-save[aria-disabled="true"],
  .settings-revert[aria-disabled="true"],
  .settings-save[aria-disabled="true"]:hover,
  .settings-revert[aria-disabled="true"]:hover {
    opacity: 0.5;
    cursor: default;
  }
  .settings-save[aria-disabled="true"]:hover {
    border-color: var(--accent);
    color: var(--accent);
  }
  .settings-revert[aria-disabled="true"]:hover {
    border-color: var(--stroke);
    color: var(--text);
  }

  /* the knob select is the shared BandSelect chip - never wider than its row */
  .setting-select {
    max-width: 100%;
  }

  /* the dot is "differs from the default" (persistent, survives reload); the star
     (main.css .setting-dirty) is an unsaved draft edit - two meanings, never one shape. */
  .setting-badges {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    flex: none;
  }
  .setting-dot {
    width: 6px;
    height: 6px;
    border-radius: 50%;
    background: var(--accent);
    display: inline-block;
  }
  .setting-reset {
    background: none;
    border: 0;
    padding: 0;
    /* the kit seat's 20px floor would grow this text link inside the row */
    min-height: 0;
    font: inherit;
    font-size: 11px;
    line-height: 1.2;
    color: var(--text-dim);
    cursor: pointer;
    text-decoration: underline;
    text-underline-offset: 2px;
  }
  .setting-reset:hover,
  .setting-reset:focus-visible {
    color: var(--accent);
  }
  /* the label carries the row's click target; badges sit outside it so reset never flips
     the checkbox */
  .setting-toggle {
    cursor: default;
    gap: 8px;
  }
  .setting-toggle-main {
    display: flex;
    align-items: center;
    gap: 10px;
    flex: 1;
    min-width: 0;
    cursor: pointer;
  }

  /* LEFT is the jump-link nav, RIGHT the single document */
  .settings-split {
    flex: 1;
    min-height: 0;
    display: flex;
  }
  .settings-nav {
    flex: none;
    width: 200px;
    overflow-y: auto;
    overflow-x: hidden;
    padding: 4px 0 6px;
    border-right: 1px solid var(--stroke);
  }
  /* the category row: TWO hit targets, never one - the chevron toggles the children, the
     label still selects, so a parent can be picked without being expanded. */
  .settings-nav-row {
    display: flex;
    align-items: center;
  }
  .settings-nav-surface {
    margin: 10px 0 2px;
    padding: 6px 10px 2px;
    border-top: 1px solid var(--stroke);
    font-size: 10px;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 1px;
    color: var(--text-dim);
  }
  .settings-nav-chev {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: center;
    width: 20px;
    padding: 4px 0;
    /* the kit seat's 20px floor would lift the 18px row glyph */
    min-height: 0;
    border: 0;
    background: transparent;
    color: var(--text-dim);
    cursor: pointer;
  }
  .settings-nav-chev:hover {
    color: var(--text);
  }
  .settings-nav-chev[aria-expanded="false"] .settings-nav-chevron {
    transform: rotate(-90deg);
  }
  .settings-nav-chev-gap {
    flex: none;
    width: 20px;
  }
  .settings-nav-row .settings-nav-cat {
    flex: 1;
    min-width: 0;
  }
  .settings-nav-cat,
  .settings-nav-sub {
    display: flex;
    align-items: baseline;
    gap: 6px;
    width: 100%;
    padding: 4px 10px;
    border: 0;
    background: transparent;
    color: var(--text-dim);
    font: inherit;
    font-size: 12px;
    text-align: left;
    cursor: pointer;
  }
  .settings-nav-sub {
    padding-left: 30px;
    font-size: 11.5px;
  }
  .settings-nav-cat:hover,
  .settings-nav-sub:hover,
  .settings-nav-cat.active,
  .settings-nav-sub.active {
    color: var(--text);
    background: var(--z1-raised);
  }
  .settings-nav-cat.active,
  .settings-nav-sub.active {
    box-shadow: inset 2px 0 0 var(--accent);
  }
  /* a live query GREYS the categories with no hit. */
  .settings-nav-cat.dim,
  .settings-nav-sub.dim {
    opacity: 0.38;
  }
  /* a module that is OFF greys its entry and marks it; the entry still opens - its page
     carries the one line and the switch back on. */
  .settings-nav-cat.off,
  .settings-nav-sub.off {
    opacity: 0.6;
  }
  .settings-nav-off {
    flex: none;
    padding: 0 4px;
    border: 1px solid var(--stroke);
    border-radius: var(--r-chip);
    font-size: 9px;
    line-height: 13px;
    text-transform: uppercase;
    letter-spacing: 0.5px;
    color: var(--text-dim);
  }
  .settings-nav-label {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .settings-nav-count {
    flex: none;
    font-family: var(--mono);
    font-size: 10px;
  }
  .settings-nav-cat:focus-visible,
  .settings-nav-sub:focus-visible,
  .settings-nav-chev:focus-visible,
  .settings-modified:focus-visible,
  .settings-jump:focus-visible {
    outline: 1px solid var(--accent);
    outline-offset: -1px;
  }

  .settings-content {
    flex: 1;
    min-width: 0;
    min-height: 0;
    display: flex;
    flex-direction: column;
  }
  .settings-content-head {
    flex: none;
  }
  .settings-knob-count {
    margin-left: 6px;
    font-family: var(--mono);
    font-size: 10px;
    font-weight: 400;
    color: var(--text-dim);
  }
  .settings-modified {
    flex: none;
    border: 1px solid var(--stroke);
    border-radius: var(--r-chip);
    background: var(--z0);
    color: var(--text-dim);
    font: inherit;
    font-size: 10.5px;
    padding: 2px 6px;
    cursor: pointer;
  }
  .settings-modified:hover {
    color: var(--text);
    border-color: var(--accent);
  }
  .settings-modified.on {
    color: var(--accent);
    border-color: var(--accent);
  }
  /* Two traps: a sticky box pins its BORDER box at top 0, so any top margin leaves a
     sliver for rows to scroll through; and the heading must be OPAQUE or rows show
     through. */
  .settings-section-title {
    position: sticky;
    top: 0;
    z-index: 1;
    margin: 0 0 2px;
    padding: 20px 0 6px;
    border-top: 1px solid var(--stroke);
    background: var(--z1);
    font-size: 11px;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 1px;
    color: var(--text);
  }
  .settings-category:first-of-type .settings-section-title {
    margin-top: 0;
    border-top: 0;
    padding-top: 4px;
  }
  /* a SURFACE GROUP header in the document - the band between "frontend" and "backend" */
  .settings-surface-title {
    margin: 16px 0 0;
    padding: 0;
    font-size: 10px;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 1.4px;
    color: var(--text-dim);
  }
  .settings-subgroup-title {
    margin: 8px 0 0;
    font-size: 10.5px;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 1px;
    color: var(--text-dim);
  }

  /* the off page: ONE line and the switch back on, where the rows would be */
  .settings-module-off-line {
    display: flex;
    align-items: center;
    gap: 10px;
    margin: 6px 0;
    font-size: var(--row-desc);
    color: var(--text-dim);
  }
  .settings-module-enable {
    flex: none;
    padding: 2px 8px;
    border: 1px solid var(--stroke);
    border-radius: var(--r-chip);
    background: var(--z0);
    color: var(--text);
    font: inherit;
    font-size: 11px;
    cursor: pointer;
  }
  .settings-module-enable:hover,
  .settings-module-enable:focus-visible {
    border-color: var(--accent);
    color: var(--accent);
  }
  /* the kit's seat reports disabled as aria-disabled (it keeps focus) */
  .settings-module-enable[aria-disabled="true"] {
    opacity: 0.5;
    cursor: default;
  }

  /* (WCAG 2.2 SC 2.4.11) the pane's ONE heading STICKS. The pinned block measures 42px on
     the lane (20px padding-top + 6px padding-bottom + the 11px heading's 15px line box +
     the 1px rule), so 44px lands a target two pixels clear of it. */
  .settings-body {
    scroll-padding-top: 44px;
  }

  /* narrow: the SAME document, the nav as a drawer over it - it jumps, then closes. */
  .settings {
    position: relative;
  }
  .settings-scrim {
    position: absolute;
    inset: 0;
    z-index: 4;
    background: rgba(0, 0, 0, 0.45);
  }
  .settings-nav.drawer {
    position: absolute;
    top: 0;
    bottom: 0;
    left: 0;
    z-index: 5;
    width: 220px;
    max-width: 82%;
    background: var(--z1);
    border-right: 1px solid var(--stroke);
    box-shadow: 4px 0 12px rgba(0, 0, 0, 0.35);
  }
  .settings.narrow .settings-split {
    flex-direction: column;
  }
  .settings.narrow .settings-content {
    flex: 1;
  }

  /* the column: search, the OMEGA heading and its four groups, the MODULES heading and
     every module row with its switch (or the always-on chip in place of a switch). */
  .settings-band-name {
    font-size: 12.5px;
    font-weight: 600;
    color: var(--text);
  }
  .settings-tech {
    flex: none;
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }
  .settings-tech-label {
    font-size: 11px;
    color: var(--text-dim);
  }
  .settings-nav-search {
    padding: 2px 4px 8px;
  }
  .settings-nav-heading {
    display: flex;
    align-items: center;
    justify-content: space-between;
    margin: 10px 0 2px;
    padding: 6px 10px 2px;
    border-top: 1px solid var(--stroke);
    font-size: 10px;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 1px;
    color: var(--text-dim);
  }
  .settings-nav-module {
    display: flex;
    align-items: center;
    gap: 6px;
    padding-right: 8px;
    border-radius: var(--r-chip);
  }
  .settings-nav-module.active {
    background: var(--z1-raised);
    box-shadow: inset 2px 0 0 var(--accent);
  }
  .settings-nav-module .settings-nav-cat {
    flex: 1;
    min-width: 0;
  }
  .settings-nav-module.active .settings-nav-cat {
    background: transparent;
    box-shadow: none;
  }
  .settings-nav-module .module-toggle,
  .settings-nav-module .module-alwayson {
    flex: none;
  }
  .settings-nav-module.module-off .settings-nav-label {
    color: var(--text-dim);
  }
  .settings-search-hit {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 1px;
    width: 100%;
    padding: 4px 10px;
    border: 0;
    background: transparent;
    color: var(--text-dim);
    font: inherit;
    font-size: 12px;
    text-align: left;
    cursor: pointer;
  }
  .settings-search-hit:hover,
  .settings-search-hit:focus-visible {
    color: var(--text);
    background: var(--z1-raised);
    outline: none;
  }
  .settings-search-place {
    font-family: var(--mono);
    font-size: 10px;
    color: var(--text-dim);
  }
  .settings-nav-empty {
    margin: 4px 10px;
    font-size: 11.5px;
    color: var(--text-dim);
  }
  .settings-nav-error {
    margin: 6px 10px 0;
    font-size: 11px;
    color: var(--err);
  }

  /* the right side: the landing, a group's pages, a module's facts and options */
  .settings-page-title {
    margin: 4px 0 2px;
    font-size: 15px;
    font-weight: 600;
    color: var(--text);
  }
  .settings-page-line {
    margin: 0 0 10px;
    font-size: 11.5px;
    color: var(--text-dim);
  }
  .settings-page-list {
    display: flex;
    flex-direction: column;
    border: 1px solid var(--stroke);
    border-radius: var(--rc);
    overflow: hidden;
  }
  .settings-page-row {
    display: grid;
    grid-template-columns: 1fr auto;
    gap: 2px 12px;
    align-items: center;
    padding: 9px 14px;
    border: 0;
    border-top: 1px solid var(--stroke);
    background: transparent;
    color: var(--text);
    font: inherit;
    text-align: left;
    cursor: pointer;
  }
  .settings-page-row:first-child {
    border-top: 0;
  }
  .settings-page-row:hover {
    background: var(--z2);
  }
  .settings-page-row .settings-page-name {
    grid-column: 1;
    grid-row: 1;
    font-size: 12.5px;
    color: var(--text);
  }
  .settings-page-row .settings-page-line {
    grid-column: 1;
    grid-row: 2;
    margin: 0;
    font-size: 11px;
  }
  .settings-page-count {
    grid-column: 2;
    grid-row: 1 / 3;
    font-family: var(--mono);
    font-size: 10.5px;
    color: var(--text-dim);
  }
  .settings-page-row.off .settings-page-name {
    color: var(--text-dim);
  }
  .settings-module-facts {
    display: flex;
    flex-direction: column;
    margin: 8px 0 14px;
    border: 1px solid var(--stroke);
    border-radius: var(--rc);
    overflow: hidden;
  }
  .settings-fact {
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: 12px;
    padding: 10px 14px;
    border-top: 1px solid var(--stroke);
  }
  .settings-fact:first-child {
    border-top: 0;
  }
  .settings-fact-text {
    display: flex;
    flex-direction: column;
    gap: 2px;
    min-width: 0;
  }
  .settings-fact-label {
    font-size: 12px;
    color: var(--text);
  }
  .settings-fact-line {
    font-size: 10.5px;
    color: var(--text-dim);
  }
  .settings-no-options {
    margin: 8px 0 0;
    font-size: 12px;
    color: var(--text-dim);
  }
</style>