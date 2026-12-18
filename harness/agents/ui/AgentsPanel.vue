<template>
  <!-- the panel is two faces of one component: the roster list (no formAgent prop), and the
       agent form pane (formAgent set: "" = create, a name = edit). The form opens in a
       second split pane beside the list, the way files and skills open - the list never
       carries an inline form. The default agent is LOCKED - it can never be disabled. -->
  <section
    class="pane agents"
    :class="{ 'agents-formpane': formMode }">
    <template v-if="formMode">
      <p class="agents-editor-title agents-form-title">{{ formModeTitle }}</p>
      <!-- THE ONE CREATE FORM: the kind decides the wire; model, the mode and one switch
           per feature ride the same save. -->
      <form
        v-if="!formName"
        class="agents-create"
        @submit.prevent="submitCreate">
        <div class="agents-form-scroll">
          <div class="agents-editor-grid">
            <label class="agents-editor-field">
              <span class="agents-field-label">name</span>
              <input
                v-model="create.name"
                placeholder="scout"
                aria-label="agent name" />
            </label>
            <label class="agents-editor-field">
              <span class="agents-field-label">kind</span>
              <select
                v-model="create.kind"
                aria-label="agent kind">
                <option
                  v-for="k in AGENT_KINDS"
                  :key="k"
                  :value="k"
                  :disabled="kindNeedsWake(k) && !wakeAvailable">{{ agentKindOption(k) }}</option>
              </select>
            </label>
            <label class="agents-editor-field agents-editor-wide">
              <span class="agents-field-label">description</span>
              <input
                v-model="create.description"
                placeholder="one line about what this agent is for (optional)"
                aria-label="agent description" />
            </label>
            <template v-if="create.kind === 'wake'">
              <label class="agents-editor-field agents-editor-wide">
                <span class="agents-field-label">directive</span>
                <input
                  v-model="create.directive"
                  placeholder="the standing intent this agent wakes to"
                  aria-label="directive" />
              </label>
              <label class="agents-editor-field">
                <span class="agents-field-label">wake schedule</span>
                <input
                  v-model="create.schedule"
                  placeholder="17 * * * *"
                  aria-label="wake schedule" />
              </label>
            </template>
            <template v-else-if="create.kind === 'clone'">
              <label class="agents-editor-field">
                <span class="agents-field-label">copy from</span>
                <select
                  v-model="create.inherit_from"
                  aria-label="inherit from agent">
                  <option value="">choose the agent to copy</option>
                  <option
                    v-for="p in cloneCandidates"
                    :key="p.name"
                    :value="p.name">{{ p.name }}</option>
                </select>
              </label>
              <p class="agents-field-note agents-editor-wide">
                a full materialized copy at birth - definition, skills, toggles,
                persona files and the session store. The copy diverges freely and
                the source may be deleted afterwards: clone + delete IS the rename
                path.
              </p>
            </template>
            <p
              v-else
              class="agents-field-note agents-editor-wide">
              an empty home: nothing enabled, no skills - an agent never inherits
              main's feature set.
            </p>
            <div class="agents-editor-field">
              <div class="agents-field-head">
                <span class="agents-field-label">model</span>
                <span
                  v-if="!create.model_name"
                  class="agents-inherit-chip">inherited from main</span>
              </div>
              <ModelSelect
                class="agents-model-picker"
                :model="createModelValue"
                :models="modelNames"
                :groups="modelGroups"
                :inherit-row="true"
                inherit-label="inherit from main"
                inherit-chip="main"
                inherit-title="follow the model the main agent runs"
                label="model name"
                aria-label="model name"
                drop="down"
                @update:model="onCreateModelPick"
                @refresh-models="loadModels" />
              <p
                v-if="!create.model_name"
                class="agents-field-note">{{ createModelNote }}</p>
              <button
                v-else
                type="button"
                class="agents-reset"
                aria-label="inherit model from main"
                @click="create.model_name = ''">inherit from main</button>
            </div>
            <div class="agents-editor-field">
              <span class="agents-field-label">one-tool mode</span>
              <div class="agents-switch-row">
                <SwitchControl
                  class="agents-switch"
                  :checked="create.mode === 'one-tool'"
                  aria-label="one-tool mode"
                  @update:checked="setCreateOneTool" />
              </div>
              <p class="agents-field-note">off means the normal mode with the selected tools</p>
            </div>
            <div class="agents-editor-field agents-editor-wide">
              <span class="agents-field-label">features</span>
              <div
                class="agents-check-list"
                role="group"
                aria-label="feature switches">
                <label
                  v-for="f in createFeatures"
                  :key="f"
                  class="agents-check">
                  <input
                    v-model="create.switches[f]"
                    type="checkbox" />{{ f }}
                </label>
              </div>
            </div>
          </div>
        </div>
        <div class="agents-savebar">
          <button
            class="agents-editor-btn primary"
            type="submit"
            :disabled="!create.name.trim() || creating">{{ creating ? "creating…" : "create agent" }}</button>
          <button
            class="agents-editor-btn"
            type="button"
            @click="cancelForm">cancel</button>
          <p
            v-if="createError"
            class="agents-editor-error">{{ createError }}</p>
        </div>
      </form>
      <!-- THE SAME PANE for an existing agent: the definition-layer editor, pre-filled. -->
      <template v-else>
        <p
          v-if="formName === DefaultAgentName"
          class="agents-readonly-note">the default agent's config is the home config - edit it there; it is read-only here</p>
        <form
          v-else-if="editDraft[formName]"
          class="agents-edit"
          @submit.prevent="saveAgentEdit(formName)">
          <div class="agents-form-scroll">
            <div class="agents-editor-grid">
              <div class="agents-editor-field agents-editor-wide">
                <span class="agents-field-label">description</span>
                <input
                  v-model="editDraft[formName].description"
                  class="agents-edit-input"
                  placeholder="one-line description"
                  aria-label="agent description" />
              </div>

              <div class="agents-editor-field agents-editor-wide">
                <div class="agents-field-head">
                  <span class="agents-field-label">system prompt</span>
                  <span
                    v-if="chipInherited(formName, 'system_prompt')"
                    class="agents-inherit-chip"
                    :title="chipNote(formName, 'system_prompt')">{{ chipText(formName, "system_prompt") }}</span>
                </div>
                <textarea
                  v-model="editDraft[formName].system_prompt"
                  class="agents-edit-input agents-edit-prompt"
                  rows="3"
                  aria-label="system prompt"></textarea>
                <p
                  v-if="chipInherited(formName, 'system_prompt')"
                  class="agents-field-note">{{ fieldNote(formName, "system_prompt") }}</p>
                <button
                  v-else
                  type="button"
                  class="agents-reset"
                  aria-label="inherit system prompt from main"
                  @click="resetField(formName, 'system_prompt')">inherit from main</button>
              </div>

              <div class="agents-editor-field">
                <div class="agents-field-head">
                  <span class="agents-field-label">provider instance</span>
                  <span
                    v-if="chipInherited(formName, 'provider.instance')"
                    class="agents-inherit-chip"
                    :title="chipNote(formName, 'provider.instance')">{{ chipText(formName, "provider.instance") }}</span>
                </div>
                <!-- a REFERENCED instance from settings. -->
                <select
                  v-model="editDraft[formName].provider_instance"
                  class="agents-edit-input"
                  aria-label="provider instance">
                  <option value="default">default - the host's own provider</option>
                  <option
                    v-for="inst in providerInstances"
                    :key="inst"
                    :value="inst">{{ inst }}</option>
                </select>
                <p
                  v-if="chipInherited(formName, 'provider.instance')"
                  class="agents-field-note">{{ fieldNote(formName, "provider.instance") }}</p>
                <button
                  v-else
                  type="button"
                  class="agents-reset"
                  aria-label="inherit provider from main"
                  @click="resetField(formName, 'provider.instance')">inherit from main</button>
              </div>

              <div class="agents-editor-field">
                <div class="agents-field-head">
                  <span class="agents-field-label">model</span>
                  <span
                    v-if="chipInherited(formName, 'provider.model_name')"
                    class="agents-inherit-chip"
                    :title="chipNote(formName, 'provider.model_name')">{{ chipText(formName, "provider.model_name") }}</span>
                </div>
                <ModelSelect
                  class="agents-model-picker"
                  :model="editModelValue(formName)"
                  :models="modelNames"
                  :groups="modelGroups"
                  :inherit-row="true"
                  inherit-label="inherit from main"
                  inherit-chip="main"
                  inherit-title="follow the model the main agent runs"
                  label="model name"
                  aria-label="model name"
                  drop="down"
                  @update:model="onEditModelPick(formName, $event)"
                  @refresh-models="loadModels" />
                <p
                  v-if="chipInherited(formName, 'provider.model_name')"
                  class="agents-field-note">{{ fieldNote(formName, "provider.model_name") }}</p>
                <button
                  v-else
                  type="button"
                  class="agents-reset"
                  aria-label="inherit model from main"
                  @click="resetField(formName, 'provider.model_name')">inherit from main</button>
              </div>

              <div class="agents-editor-field">
                <div class="agents-field-head">
                  <span class="agents-field-label">maximum turns</span>
                  <span
                    v-if="chipInherited(formName, 'max_turns')"
                    class="agents-inherit-chip"
                    :title="chipNote(formName, 'max_turns')">{{ chipText(formName, "max_turns") }}</span>
                </div>
                <input
                  v-model="editDraft[formName].max_turns"
                  class="agents-edit-input"
                  type="number"
                  min="0"
                  aria-label="max turns" />
                <p
                  v-if="chipInherited(formName, 'max_turns')"
                  class="agents-field-note">{{ fieldNote(formName, "max_turns") }}</p>
                <button
                  v-else
                  type="button"
                  class="agents-reset"
                  aria-label="inherit max turns from main"
                  @click="resetField(formName, 'max_turns')">inherit from main</button>
              </div>

              <div class="agents-editor-field">
                <span class="agents-field-label">one-tool mode</span>
                <div class="agents-switch-row">
                  <SwitchControl
                    class="agents-switch"
                    :checked="editDraft[formName].mode === 'one-tool'"
                    aria-label="one-tool mode"
                    @update:checked="setEditOneTool(formName, $event)" />
                </div>
                <p class="agents-field-note">off means the normal mode with the selected tools</p>
              </div>

              <!-- one switch per feature: off removes the feature from this agent -->
              <div class="agents-editor-field agents-editor-wide">
                <span class="agents-field-label">features</span>
                <div
                  class="agents-check-list"
                  role="group"
                  aria-label="feature switches">
                  <label
                    v-for="f in editFeatures"
                    :key="f"
                    class="agents-check">
                    <input
                      v-model="editDraft[formName].switches[f]"
                      type="checkbox" />{{ f }}
                  </label>
                </div>
                <p class="agents-field-note">off hides the feature from this agent - its command, help and server routes</p>
              </div>

              <!-- ALWAYS OFF: an agent runs only the toggles it names here. -->
              <div class="agents-editor-field agents-editor-wide">
                <span class="agents-field-label">toggles</span>
                <div
                  class="agents-check-list"
                  role="group"
                  aria-label="toggles">
                  <label
                    v-for="m in toggleChoicesFor(formName)"
                    :key="m"
                    :class="['agents-check', { 'agents-check-off': !toggleNames.includes(m) }]"
                    :title="toggleNames.includes(m) ? '' : `${m} is off on the host - uncheck it here, or re-enable the capsule in settings`">
                    <input
                      v-model="editDraft[formName].toggles"
                      type="checkbox"
                      :value="m" />{{ m }}
                  </label>
                </div>
                <p class="agents-field-note">{{ agentTogglesNote(editDraft[formName].toggles) }}</p>
              </div>

              <!-- the explicit allowlist over the agent's VISIBLE registry: empty means no skills,
                   never main's. -->
              <div class="agents-editor-field agents-editor-wide">
                <span class="agents-field-label">skills</span>
                <div
                  v-if="skillOptionsFor(formName).length"
                  class="agents-check-list"
                  role="group"
                  aria-label="skills">
                  <label
                    v-for="s in skillOptionsFor(formName)"
                    :key="s"
                    class="agents-check">
                    <input
                      v-model="editDraft[formName].skills_allow"
                      type="checkbox"
                      :value="s" />{{ s }}
                  </label>
                </div>
                <p class="agents-field-note">{{ agentSkillsNote(editDraft[formName].skills_allow) }}</p>
              </div>

              <!-- inherit-as-disabled: main's artifacts stay visible and inert until the kind is
                   switched on; enabling copies the artifact into this home, never a live link. -->
              <div class="agents-editor-field agents-editor-wide">
                <span class="agents-field-label">inherit from main</span>
                <div
                  class="agents-check-list"
                  role="group"
                  aria-label="inherit from main">
                  <label
                    v-for="kind in AGENT_INHERIT_KINDS"
                    :key="kind"
                    class="agents-check">
                    <input
                      v-model="editDraft[formName].inherit[kind]"
                      type="checkbox" />{{ kind }}
                  </label>
                </div>
                <p class="agents-field-note">on = materialize a copy into this home at the next save</p>
              </div>
            </div>
          </div>
          <div class="agents-savebar">
            <button
              class="agents-editor-btn primary agents-edit-save"
              type="submit"
              :disabled="saving === formName">{{ saving === formName ? "saving…" : "save agent" }}</button>
            <button
              class="agents-editor-btn"
              type="button"
              @click="cancelForm">cancel</button>
            <button
              class="agents-editor-btn danger"
              type="button"
              aria-label="delete agent"
              @click="onDeleteFromForm">{{ formDeleteArmed ? "confirm delete?" : "delete agent" }}</button>
            <span
              v-if="formDeleteArmed"
              class="agents-delete-confirm">{{ agentDeleteConfirm(formName, sessionCountOf(formName)) }}</span>
            <p
              v-if="editMsg[formName]"
              class="agents-edit-msg">{{ editMsg[formName] }}</p>
            <span
              v-if="deleteError[formName]"
              class="agents-editor-error">{{ deleteError[formName] }}</span>
          </div>
        </form>
        <p
          v-else-if="loadError"
          class="settings-error agents-error">{{ loadError }}</p>
        <p
          v-else
          class="agents-status">loading…</p>
      </template>
    </template>
    <template v-else>
      <!-- the UNIVERSAL band: the create "+" rides it, and it renders BEFORE the scrollport, so
           scrolling the list never moves it. -->
      <TabBand title="Agents">
        <div class="agents-actions">
          <!-- the band tool rides the icon law: a lucide glyph through the shared ui/Icon at
               band-tool size, never a bare "+" text run. -->
          <button
            class="agents-new band-tool"
            title="create an agent"
            aria-label="create an agent"
            @click="openAgentForm()">
            <Icon
              name="plus"
              :size="13" />
          </button>
        </div>
      </TabBand>
      <div
        class="agents-body"
        @contextmenu="onListMenu">
      <p
        v-if="notice"
        class="agents-status">{{ notice }}</p>

      <p
        v-if="loadError"
        class="settings-error agents-error">{{ loadError }}</p>
      <p
        v-else-if="loading"
        class="agents-status">loading…</p>
      <RegistryList
        v-else
        ref="listEl"
        kind="agents"
        :rows="rows"
        :busy="busy"
        :error="toggleError"
        :loaded="loaded"
        :toggleable="toggleable"
        :openable="true"
        feel="sessions"
        expander="chevron"
        :active-name="activeAgentName"
        :row-menu="rowMenu"
        empty-text="no agents registered"
        @toggle="onToggle"
        @open="openAgentChat"
        @expand="onExpand">
        <template #name-side="{ row }">
          <span
            v-if="row.name === DefaultAgentName"
            class="agents-main-badge"
            title="the main agent - the home at the daemon's root, always on, so it carries no toggle">main</span>
        </template>
        <template #detail="{ row }">
          <p
            v-if="row.name === DefaultAgentName"
            class="agents-readonly-note">the default agent's config is the home config - edit it there; it is read-only here</p>
          <template v-else>
            <!-- the row's EDIT ACTION opens the SAME form pane the "+" opens, pre-filled:
                 the inline definition editor that used to live here is retired. -->
            <div class="agents-detail-actions">
              <button
                type="button"
                class="agents-edit-open"
                :aria-label="`edit ${row.name}`"
                @click="openAgentForm(row.name)">edit agent</button>
            </div>

            <!-- delete = delete the HOME, sessions included. -->
            <div class="agents-danger">
              <button
                v-if="deleting !== row.name"
                type="button"
                class="agents-delete"
                :aria-label="agentDeleteLabel(row.name)"
                @click="deleting = row.name">{{ agentDeleteLabel(row.name) }}</button>
              <template v-else>
                <p class="agents-delete-confirm">{{ agentDeleteConfirm(row.name, sessionCountOf(row.name)) }}</p>
                <div class="agents-delete-go">
                  <button
                    type="button"
                    class="agents-delete-go-btn"
                    :disabled="removing === row.name"
                    @click="deleteHome(row.name)">delete the home</button>
                  <button
                    type="button"
                    class="agents-cancel"
                    @click="deleting = null">cancel</button>
                </div>
              </template>
              <p
                v-if="deleteError[row.name]"
                class="settings-error agents-error">{{ deleteError[row.name] }}</p>
            </div>
          </template>

          <template v-if="rosterOf(row.name)">
            <h4 class="agents-cont-sub">wake controls</h4>
            <div class="agents-cont-actions">
              <button
                class="agents-cont-wake"
                title="wake this agent now (one budgeted run)"
                :disabled="waking === row.name"
                @click="wake(row.name, wakeInput[row.name] || '')">wake</button>
              <button
                class="agents-cont-sleep"
                title="sleep this agent (ends a running wake)"
                @click="sleep(row.name)">sleep</button>
            </div>
            <input
              v-model="wakeInput[row.name]"
              class="agents-cont-message"
              placeholder="optional wake message (goes into the canonical chat)"
              aria-label="wake message" />
            <p
              v-if="wakeMsg[row.name]"
              class="agents-status">{{ wakeMsg[row.name] }}</p>

            <h4 class="agents-cont-sub">canonical chat</h4>
            <ol
              v-if="chatByAgent[row.name]?.length"
              class="agents-cont-chat"
              role="list">
              <li
                v-for="(m, i) in chatByAgent[row.name]"
                :key="i"
                class="agents-cont-chat-row">{{ m.content }}</li>
            </ol>
            <p
              v-else
              class="agents-status">no messages yet</p>

            <h4 class="agents-cont-sub">evidence</h4>
            <p class="agents-cont-evidence-sum">{{ evidenceSummaryText(row.name) }}</p>
            <ol
              v-if="evidenceByAgent[row.name]?.length"
              class="agents-cont-evidence"
              role="list">
              <li
                v-for="e in evidenceByAgent[row.name]"
                :key="e.id"
                class="agents-cont-evidence-row">
                <span
                  :class="['agents-cont-evidence-ok', e.ok ? 'ok' : 'failed']">{{ e.ok ? "ok" : "failed" }}</span>
                <span class="agents-cont-evidence-tool">{{ e.tool }}</span>
                <span class="agents-cont-evidence-verifier">{{ e.verifier || "-" }}</span>
                <span class="agents-cont-evidence-hash">{{ e.args_hash.slice(0, 8) }}</span>
              </li>
            </ol>
            <p
              v-else
              class="agents-status">no tool calls recorded</p>
          </template>

          <!-- FULL SEPARATION: the agent's own WORK sessions, inspected from the
               expanded row - never the human's sessions sidebar. -->
          <template v-if="sessionsByAgent[row.name]">
            <h4 class="agents-cont-sub">sessions</h4>
            <p
              v-if="!sessionsByAgent[row.name]?.length"
              class="agents-status">no sessions</p>
            <ol
              v-else
              class="agents-session-list"
              role="list">
              <li
                v-for="s in sessionsByAgent[row.name]"
                :key="s.id"
                class="agents-session-row">
                <button
                  type="button"
                  class="agents-session-open"
                  :title="`open ${s.id}`"
                  @click="openSession(s.id)">{{ agentSessionTitle(s) }}</button>
                <span class="agents-session-when">{{ agentActivityText(s.updated_at) }}</span>
              </li>
            </ol>
          </template>
        </template>
      </RegistryList>
      </div>
    </template>
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref, watch } from "vue";
import {
  AGENT_FORM_CLOSE_EVENT,
  AGENT_FORM_OPEN_EVENT,
  AGENT_INHERIT_KINDS,
  AGENT_KINDS,
  AGENTS_CHANGED_EVENT,
  agentActivityText,
  agentDeleteConfirm,
  agentDeleteLabel,
  agentFeatures,
  agentKindOption,
  agentPreview,
  agentRosterSubtitle,
  agentSessionTitle,
  agentSkillsNote,
  agentStatusFor,
  agentTogglesNote,
  chipOf,
  cloneSources,
  wakeIndex,
  createFollowUp,
  createRequest,
  DefaultAgentName,
  editDraftFrom,
  editRequest,
  emptyCreateDraft,
  fieldChips,
  kindNeedsWake,
  mergedRowDetail,
  seedCloneFromSource,
  skillOptions,
  toggleChoices,
  toggleOptions,
} from "./agentsRows.ts";
import type {
  AgentEditDraft,
  OmegaAgent,
  OmegaAgentSession,
  SettingsScope,
} from "./agentsRows.ts";
import {
  evidenceSummary,
  rowStatus,
  type OmegaChatMessage,
  type OmegaWakeRow,
  type OmegaEvidenceRow,
} from "./wakeRows.ts";
import type { ModelProviderSection, RegistryRow } from "~/composables/omega";
import { AUX_DEFAULT_VALUE, knobModelValue } from "~/composables/modelCatalog";
import { openContextMenu, type ContextMenuEntry } from "~/composables/contextMenu";
import Icon from "~/components/ui/Icon.vue";
import ModelSelect from "~/components/chat/ModelSelect.vue";
import SwitchControl from "~/components/ui/SwitchControl.vue";
import { agentEmptyMenuItems, agentMenuItems } from "./agentMenu";
import {
  PANEL_JSON_HEADERS,
  panelCheck,
  readPanelJSON,
} from "./panelJson.ts";

// the pane's two faces: the list mounts with no formAgent prop, the agent form pane mounts
// with it ("" = create, a name = edit that agent). The component instance is the same, so
// the pane carries no second state tree.
const props = defineProps<{ formAgent?: string }>();
const formMode = computed(() => props.formAgent !== undefined);
const formName = computed(() => props.formAgent ?? "");
const formModeTitle = computed(() =>
  formName.value ? `edit ${formName.value}` : "new agent",
);

const profiles = ref<OmegaAgent[]>([]);
const fold = ref<string[]>([]);
// the wake roster, joined into the agent rows by name.
const roster = ref<OmegaWakeRow[]>([]);
const wakeAvailable = ref(false);
// loadError covers the LIST fetch; toggleError covers a refused toggle
const loading = ref(false);
const loadError = ref("");
// notice is the panel's own record line (a delete's outcome, "deleted
// scout's home - 3 sessions went with it") - never an error lane.
const notice = ref("");
const loaded = ref(false);
const toggleError = ref<string | null>(null);
const busy = ref<string | null>(null);
// the row whose canonical open is in flight: the mint round trip, then its WORK sessions.
const opening = ref<string | null>(null);
const sessionsByAgent = reactive<Record<string, OmegaAgentSession[]>>({});

const creating = ref(false);
const create = reactive(emptyCreateDraft());
const createError = ref("");

/** the feature switches the create form renders: the host's closed vocabulary, carried on
 *  every roster row (the first row answers for the host). */
const createFeatures = computed<string[]>(() => agentFeatures(profiles.value[0] ?? {}));

/** the feature switches the edit form renders: this agent's own row. */
const editFeatures = computed<string[]>(() => {
  const p = profiles.value.find((a) => a.name === formName.value);
  return p ? agentFeatures(p) : [];
});

/** the door the plus button and the row's edit action ride: the shell opens the agent form
 *  pane in the second split pane (the empty name = create). */
function openAgentForm(name = ""): void {
  window.dispatchEvent(new CustomEvent(AGENT_FORM_OPEN_EVENT, { detail: { name } }));
}

/** a save, a delete or a cancel closes its own form pane so the list stands again. */
function closeFormPane(): void {
  window.dispatchEvent(
    new CustomEvent(AGENT_FORM_CLOSE_EVENT, { detail: { name: formName.value } }),
  );
}

function cancelForm(): void {
  if (!formName.value) {
    Object.assign(create, emptyCreateDraft());
    createError.value = "";
  }
  closeFormPane();
}

/**
 * cloneCandidates is every OTHER agent home (main included) - the create form's own
 * name never offers itself as a copy source.
 */
const cloneCandidates = computed<OmegaAgent[]>(() =>
  cloneSources(profiles.value, create.name),
);

// picking a clone source seeds the draft's mode and switches from that row
watch(
  () => [create.kind, create.inherit_from] as const,
  ([kind, from]) => {
    if (kind !== "clone" || !from) return;
    const row = profiles.value.find((p) => p.name === from);
    if (row) seedCloneFromSource(create, row);
  },
);

/** routes the ONE form by its KIND (createRequest): scaffold and clone POST /agents, wake POST /agents/wake. */
async function submitCreate(): Promise<void> {
  const req = createRequest(create);
  if (!req) {
    createError.value =
      create.kind === "clone"
        ? "choose the agent to copy - a clone needs its source"
        : "an agent needs a name";
    return;
  }
  creating.value = true;
  createError.value = "";
  try {
    const res = await fetch(req.path, {
      method: "POST",
      headers: { ...PANEL_JSON_HEADERS, "content-type": "application/json" },
      body: JSON.stringify(req.body),
    });
    await panelCheck(req.path, res, modules.value);
    // the wake create lands first; the definition fields ride the PUT on the new agent.
    const follow = createFollowUp(create);
    if (follow) {
      const path = follow.path;
      const fres = await fetch(path, {
        method: "PUT",
        headers: { ...PANEL_JSON_HEADERS, "content-type": "application/json" },
        body: JSON.stringify(follow.body),
      });
      await panelCheck(path, fres, modules.value);
    }
    window.dispatchEvent(new CustomEvent(AGENTS_CHANGED_EVENT));
    // the pane closes itself after a create: the roster is what stands again
    window.dispatchEvent(new CustomEvent(AGENT_FORM_CLOSE_EVENT, { detail: { name: "" } }));
    Object.assign(create, emptyCreateDraft());
  } catch (e) {
    createError.value = e instanceof Error ? e.message : String(e);
  } finally {
    creating.value = false;
  }
}

const waking = ref<string | null>(null);
const wakeInput = reactive<Record<string, string>>({});
const wakeMsg = reactive<Record<string, string>>({});
const chatByAgent = reactive<Record<string, OmegaChatMessage[]>>({});
const evidenceByAgent = reactive<Record<string, OmegaEvidenceRow[]>>({});

// the panel never carries a secret: description, prompt, provider, model and turns only.
const editDraft = reactive<Record<string, AgentEditDraft>>({});
const editMsg = reactive<Record<string, string>>({});
const saving = ref<string | null>(null);

// both host definitions the edit form reads come from GET /settings.
const scopes = ref<SettingsScope[]>([]);
const providerInstances = ref<string[]>([]);
const modules = ref<Array<{ name: string; state?: string; toggleable?: boolean }>>([]);

// the model picker's catalog: the same GET /models answer the composer reads.
const modelGroups = ref<ModelProviderSection[]>([]);
const modelNames = ref<string[]>([]);
const mainModel = ref("");

const toggleNames = computed<string[]>(() => toggleOptions(modules.value));
const sectionNames = computed<string[]>(() => modelGroups.value.map((g) => g.name));

const createModelValue = computed<string>(() =>
  create.model_name ? create.model_name : AUX_DEFAULT_VALUE,
);
const createModelNote = computed<string>(() =>
  mainModel.value
    ? `model inherited from main (${mainModel.value})`
    : "model inherited from main",
);

/** the union of the offered capsules and the ones this agent's file enables: a host-side
 * disable stays visible (dimmed), or the next toggle save is a 400 the operator cannot explain. */
function toggleChoicesFor(name: string): string[] {
  return toggleChoices(toggleNames.value, editDraft[name]?.toggles ?? []);
}

function scopeOf(name: string): SettingsScope | undefined {
  return scopes.value.find((s) => s.name === name);
}

/** chipFor resolves one knob's authored-vs-inherited state for a row. */
function chipFor(name: string, key: string) {
  return chipOf(fieldChips(scopeOf(name)), key);
}

/** the template's reads of one knob's state: a draft that differs from the inherited
 *  value is authored already, so the badge and the grey note leave before the save. */
function chipInherited(name: string, key: string): boolean {
  const chip = chipFor(name, key);
  if (!chip?.inherited) return false;
  const d = editDraft[name];
  if (!d) return false;
  if (key === "system_prompt") return d.system_prompt === chip.value;
  if (key === "provider.instance") {
    return d.provider_instance.trim() === (chip.value || "default");
  }
  if (key === "provider.model_name") return d.model_name === chip.value;
  if (key === "max_turns") return String(d.max_turns ?? "") === chip.value;
  return false;
}

function chipText(name: string, key: string): string {
  return chipFor(name, key)?.chip ?? "";
}

function chipNote(name: string, key: string): string {
  return chipFor(name, key)?.note ?? "";
}

/** the grey line under an inherited field, with the full label voice. */
function fieldNote(name: string, key: string): string {
  return chipNote(name, key).replace(/^max turns/, "maximum turns");
}

/** a pick emits the picker's slot grammar; an agent stores the bare model name. */
function bareModel(raw: string): string {
  return knobModelValue(raw, false, sectionNames.value);
}

function onCreateModelPick(raw: string): void {
  create.model_name = raw === AUX_DEFAULT_VALUE ? "" : bareModel(raw);
}

/** the picker reads "main" while the field inherits, the stored name once authored. */
function editModelValue(name: string): string {
  if (chipInherited(name, "provider.model_name")) return AUX_DEFAULT_VALUE;
  return editDraft[name]?.model_name ?? "";
}

function onEditModelPick(name: string, raw: string): void {
  if (raw === AUX_DEFAULT_VALUE) {
    if (!chipInherited(name, "provider.model_name")) {
      void resetField(name, "provider.model_name");
    }
    return;
  }
  const d = editDraft[name];
  if (d) d.model_name = bareModel(raw);
}

function setCreateOneTool(checked: boolean): void {
  create.mode = checked ? "one-tool" : "normal";
}

function setEditOneTool(name: string, checked: boolean): void {
  const d = editDraft[name];
  if (d) d.mode = checked ? "one-tool" : "normal";
}

function skillOptionsFor(name: string): string[] {
  const p = profiles.value.find((a) => a.name === name);
  return p ? skillOptions(p) : [];
}

function sessionCountOf(name: string): number {
  const p = profiles.value.find((a) => a.name === name);
  return p?.session_count ?? 0;
}

const deleting = ref<string | null>(null);
const removing = ref<string | null>(null);
const deleteError = reactive<Record<string, string>>({});

// the list's exposed fold, so the menu's Delete can land on the row's own confirm
const listEl = ref<{ openDetail: (name: string) => void } | null>(null);

/** THE ROW MENU: Edit agent opens the panel's edit form; Delete opens the row's own
    confirm (never a second confirm), and the locked default agent offers neither danger nor
    a duplicate home. */
function rowMenu(row: RegistryRow): ContextMenuEntry[] {
  const roster = rosterOf(row.name);
  return agentMenuItems(
    {
      name: row.name,
      deletable: row.name !== DefaultAgentName,
      awake: !!roster && rowStatusOf(row.name) !== "sleeping",
    },
    {
      edit: () => openAgentForm(row.name),
      stop: () => void sleep(row.name),
      remove: () => {
        listEl.value?.openDetail(row.name);
        deleting.value = row.name;
      },
    },
  );
}

/** THE EMPTY-SPACE MENU: a right-click off every row opens the panel's create form. */
function onListMenu(e: MouseEvent) {
  const target = e.target as Element | null;
  if (target?.closest?.(".reg-row, button, input, select, textarea, a")) return;
  e.preventDefault();
  void openContextMenu(
    e.clientX,
    e.clientY,
    agentEmptyMenuItems({
      newAgent: () => {
        openAgentForm();
        createError.value = "";
      },
    }),
  );
}

/** voices the delete's own count - the same number the confirm dialog promised. */
function agentSessionReceipt(n?: number): string {
  if (!Number.isFinite(n) || (n ?? 0) <= 0) return "no sessions were stored";
  return n === 1 ? "1 session went with it" : `${n} sessions went with it`;
}

const formDeleteArmed = ref(false);

async function onDeleteFromForm(): Promise<void> {
  const name = formName.value;
  if (!name) return;
  if (!formDeleteArmed.value) {
    formDeleteArmed.value = true;
    return;
  }
  await deleteHome(name);
  if (deleteError[name]) {
    formDeleteArmed.value = false;
    return;
  }
  closeFormPane();
}

async function deleteHome(name: string): Promise<void> {
  removing.value = name;
  deleteError[name] = "";
  try {
    const path = `/agents/${encodeURIComponent(name)}`;
    const res = await fetch(path, {
      method: "DELETE",
      headers: PANEL_JSON_HEADERS,
    });
    const receipt = await readPanelJSON<{ sessions?: number }>(path, res, modules.value);
    deleting.value = null;
    delete editDraft[name];
    delete editMsg[name];
    await load(true);
    notice.value = `deleted ${name}'s home - ${agentSessionReceipt(receipt.sessions)}`;
    window.dispatchEvent(new CustomEvent(AGENTS_CHANGED_EVENT));
  } catch (e) {
    deleteError[name] = e instanceof Error ? e.message : String(e);
  } finally {
    removing.value = null;
  }
}

// false when the host serves no toggle seam (501 on /disabled).
const toggleable = ref(false);

// the row model: name, description, config detail, fold state and wake state merged by
// name; the DEFAULT agent is LOCKED - `disabled` never renders true for it.
const rows = computed<RegistryRow[]>(() => {
  const set = new Set(fold.value);
  const idx = wakeIndex(roster.value);
  return profiles.value.map((a) => {
    const c = idx[a.name] ?? null;
    const pv = agentPreview(a);
    return {
      name: a.name,
      description: agentRosterSubtitle(a),
      detail: mergedRowDetail(a, c),
      disabled: a.name === DefaultAgentName ? false : set.has(a.name),
      noToggle: a.name === DefaultAgentName,
      // what the agent last SAID, one line under the row name.
      ...(pv.text ? { preview: pv.text, previewAt: pv.at } : {}),
      ...(agentStatusFor(c) ? { status: agentStatusFor(c) } : {}),
    };
  });
});

// the row click opens the CANONICAL chat: the mint is a POST because it WRITES, and the
// answer is the session row the chat tab binds to - the panel never guesses an id.
const CHAT_SESSION_OPEN_EVENT = "omega:open-chat-session";

// the shell broadcasts the session id its focused chat tab is on.
const FOCUSED_SESSION_EVENT = "omega:focused-session";
const focusedSessionId = ref("");

const FOCUSED_SESSION_QUERY_EVENT = "omega:query-focused-session";

function onFocusedSession(e: Event): void {
  const detail = (e as CustomEvent).detail;
  focusedSessionId.value = typeof detail === "string" ? detail : "";
}

/** activeAgentName is the roster row that wears the active treatment. */
const activeAgentName = computed<string>(() => {
  const id = focusedSessionId.value;
  if (!id) return "";
  const p = profiles.value.find((a) => canonicalOf(a.name) === id);
  return p?.name ?? "";
});

/** the canonical ids this panel has opened (or just minted). */
const openedCanonical = ref<Record<string, string>>({});

function canonicalOf(name: string): string {
  const opened = openedCanonical.value[name];
  if (opened) return opened;
  return profiles.value.find((a) => a.name === name)?.canonical_session_id ?? "";
}

/** a failed mint renders on the panel's own status line - never a silent no-op. */
async function openAgentChat(row: RegistryRow): Promise<void> {
  if (opening.value) return; // one mint at a time - a double click must not race two opens
  const name = row.name;
  opening.value = name;
  try {
    const path = `/agents/${encodeURIComponent(name)}/canonical`;
    const res = await fetch(path, {
      method: "POST",
      headers: PANEL_JSON_HEADERS,
    });
    const sess = await readPanelJSON<{ id?: string }>(path, res, modules.value);
    const id = sess.id ?? "";
    if (!id) throw new Error("the canonical chat came back without an id");
    openedCanonical.value = { ...openedCanonical.value, [name]: id };
    notice.value = "";
    window.dispatchEvent(new CustomEvent(CHAT_SESSION_OPEN_EVENT, { detail: id }));
  } catch (e) {
    notice.value = `open ${name}'s chat failed: ${e instanceof Error ? e.message : String(e)}`;
  } finally {
    opening.value = null;
  }
}

function rosterOf(name: string): OmegaWakeRow | null {
  const idx = wakeIndex(roster.value);
  return idx[name] ?? null;
}

// the roster row's word: awake / "next wake HH:MM" / "sleeping".
function rowStatusVoice(name: string): { on: boolean; label: string } | undefined {
  return agentStatusFor(rosterOf(name));
}
function rowStatusOf(name: string): string {
  const c = rosterOf(name);
  return c ? rowStatus(c) : "";
}

async function fetchDisabledAgents(): Promise<string[] | null> {
  const res = await fetch("/disabled", { headers: PANEL_JSON_HEADERS });
  if (res.status === 501) {
    toggleable.value = false; // no seam: read-only
    return null;
  }
  if (!res.ok) return null;
  toggleable.value = true;
  const body = (await readPanelJSON<{ agents?: unknown }>("/disabled", res))?.agents;
  return Array.isArray(body)
    ? body.filter((n): n is string => typeof n === "string")
    : [];
}

/** both host definitions the edit form references. */
async function loadSettings(): Promise<void> {
  try {
    const res = await fetch("/settings", { headers: PANEL_JSON_HEADERS });
    const body = await readPanelJSON<{
      groups?: Array<{ key?: string; knobs?: Array<{ key?: string; value?: unknown }> }>;
      scopes?: SettingsScope[];
    }>("/settings", res, modules.value);
    scopes.value = body.scopes ?? [];
    const providerGroup = (body.groups ?? []).find((g) => g.key === "provider");
    const instancesKnob = (providerGroup?.knobs ?? []).find(
      (k) => k.key === "provider.instances",
    );
    const rows = Array.isArray(instancesKnob?.value) ? instancesKnob.value : [];
    providerInstances.value = rows
      .map((r) => (r && typeof r === "object" ? (r as { name?: unknown }).name : null))
      .filter((n): n is string => typeof n === "string" && n !== "");
  } catch {
    /* a settings read that never landed leaves the inherited floor */
  }
}

/** the model catalog the form's picker reads; a failed read leaves the inherit row alone. */
async function loadModels(): Promise<void> {
  try {
    const res = await fetch("/models", { headers: PANEL_JSON_HEADERS });
    const body = await readPanelJSON<{
      models?: string[];
      providers?: ModelProviderSection[];
      current?: string;
    }>("/models", res, modules.value);
    modelNames.value = Array.isArray(body?.models) ? body.models : [];
    modelGroups.value = Array.isArray(body?.providers) ? body.providers : [];
    mainModel.value = typeof body?.current === "string" ? body.current : "";
  } catch {
    modelNames.value = [];
    modelGroups.value = [];
    mainModel.value = "";
  }
}

/** the capsule names a toggle may turn on. */
async function loadModules(): Promise<void> {
  try {
    const res = await fetch("/modules", { headers: PANEL_JSON_HEADERS });
    const body = await readPanelJSON<{
      modules?: Array<{ name?: string; state?: string; toggleable?: boolean }>;
    }>("/modules", res);
    modules.value = (body.modules ?? []).filter(
      (m): m is { name: string; state?: string; toggleable?: boolean } =>
        typeof m.name === "string",
    );
  } catch {
    modules.value = [];
  }
}

/** `quiet` reloads without the loading beat: the swap unmounts RegistryList and collapses the
 * operator's expansion (with the form they were using), so a save, reset or delete must not take it. */
async function load(quiet = false): Promise<void> {
  if (!quiet) loading.value = true;
  loadError.value = "";
  try {
    // the module rows run FIRST: a dead /agents read is voiced by them (module off).
    await loadModules();
    const res = await fetch("/agents", { headers: PANEL_JSON_HEADERS });
    profiles.value = (await readPanelJSON<OmegaAgent[]>("/agents", res, modules.value)) ?? [];
    const agents = await fetchDisabledAgents();
    if (agents !== null) fold.value = agents;
    await loadRoster();
    await loadSettings();
  } catch (e) {
    loadError.value = e instanceof Error ? e.message : String(e);
  } finally {
    loading.value = false;
    loaded.value = true;
  }
}

async function loadRoster(): Promise<void> {
  try {
    const res = await fetch("/agents/roster", { headers: PANEL_JSON_HEADERS });
    roster.value =
      (await readPanelJSON<OmegaWakeRow[]>(
        "/agents/roster",
        res,
        modules.value,
      )) ?? [];
    wakeAvailable.value = true;
  } catch {
    wakeAvailable.value = false;
    roster.value = [];
  }
}

// expand: the detail reads its wake rows; editing rides the form pane's own door.
function onExpand(row: RegistryRow): void {
  const name = row.name;
  void loadAgentSessions(name);
  if (!rosterOf(name)) return;
  void loadWakeDetail(name);
}

/** a dead read renders the empty beat, never a stale list. */
async function loadAgentSessions(name: string): Promise<void> {
  if (name === DefaultAgentName) {
    sessionsByAgent[name] = [];
    return;
  }
  try {
    const path = `/agents/${encodeURIComponent(name)}/sessions`;
    const res = await fetch(path, { headers: PANEL_JSON_HEADERS });
    const rows = await readPanelJSON<OmegaAgentSession[]>(path, res, modules.value);
    sessionsByAgent[name] = Array.isArray(rows) ? rows : [];
  } catch {
    sessionsByAgent[name] = [];
  }
}

/** openSession binds a chat tab to one of the agent's own sessions. */
function openSession(id: string): void {
  if (!id) return;
  window.dispatchEvent(new CustomEvent(CHAT_SESSION_OPEN_EVENT, { detail: id }));
}

/** the pane's pre-fill: the draft seeds from the roster row and the layer's EFFECTIVE
 *  values (the settings scope), so an untouched inherited knob is never written back. */
function seedEdit(name: string): void {
  const p = profiles.value.find((a) => a.name === name);
  if (!p) return;
  editDraft[name] = editDraftFrom(p, fieldChips(scopeOf(name)));
  editMsg[name] = "";
  deleteError[name] = "";
  formDeleteArmed.value = false;
}

/** the form pane's load: ONE agent (edit) or the roster (create: clone sources and the
 *  feature vocabulary) plus the host definitions the editor reads. */
async function loadForm(): Promise<void> {
  loading.value = true;
  loadError.value = "";
  try {
    await loadModules();
    await loadModels();
    if (formName.value) {
      const path = `/agents/${encodeURIComponent(formName.value)}`;
      const res = await fetch(path, { headers: PANEL_JSON_HEADERS });
      profiles.value = [await readPanelJSON<OmegaAgent>(path, res, modules.value)];
      await loadSettings();
      seedEdit(formName.value);
    } else {
      const res = await fetch("/agents", { headers: PANEL_JSON_HEADERS });
      profiles.value = (await readPanelJSON<OmegaAgent[]>("/agents", res, modules.value)) ?? [];
      await loadSettings();
      seedCreateSwitches();
    }
  } catch (e) {
    loadError.value = e instanceof Error ? e.message : String(e);
  } finally {
    loading.value = false;
    loaded.value = true;
  }
}

/** every feature starts ON in the create draft; only a switch the user turns off travels. */
function seedCreateSwitches(): void {
  for (const f of createFeatures.value) {
    if (!(f in create.switches)) create.switches[f] = true;
  }
}

// the expanded row's two wake reads.
async function loadWakeDetail(name: string): Promise<void> {
  const enc = encodeURIComponent(name);
  try {
    const path = `/agents/${enc}/chat`;
    const res = await fetch(path, { headers: PANEL_JSON_HEADERS });
    chatByAgent[name] =
      (await readPanelJSON<{ messages?: OmegaChatMessage[] }>(path, res, modules.value))
        ?.messages ?? [];
  } catch {
    chatByAgent[name] = []; // the detail stays; the chat is a read
  }
  try {
    const path = `/agents/${enc}/evidence`;
    const res = await fetch(path, { headers: PANEL_JSON_HEADERS });
    evidenceByAgent[name] =
      (await readPanelJSON<OmegaEvidenceRow[]>(path, res, modules.value)) ?? [];
  } catch {
    evidenceByAgent[name] = [];
  }
}

function evidenceSummaryText(name: string): string {
  return evidenceSummary(evidenceByAgent[name] ?? []);
}

// wake is human trigger: the typed message (or the standing directive) wakes the agent.
async function wake(name: string, message: string): Promise<void> {
  waking.value = name;
  wakeMsg[name] = "";
  try {
    const path = `/agents/${encodeURIComponent(name)}/chat`;
    const res = await fetch(path, {
      method: "POST",
      headers: { ...PANEL_JSON_HEADERS, "content-type": "application/json" },
      body: JSON.stringify({ message }),
    });
    await panelCheck(path, res, modules.value);
    wakeMsg[name] = "wake sent - the report lands in the canonical chat";
    wakeInput[name] = "";
    await loadRoster();
  } catch (e) {
    wakeMsg[name] = e instanceof Error ? e.message : String(e);
  } finally {
    waking.value = null;
  }
}

async function sleep(name: string): Promise<void> {
  try {
    const path = `/agents/${encodeURIComponent(name)}/sleep`;
    const res = await fetch(path, { method: "POST", headers: PANEL_JSON_HEADERS });
    await panelCheck(path, res, modules.value);
  } catch {
  }
  wakeMsg[name] = "sleep sent";
  await loadRoster();
}

// the soft toggle never touches agent home data. The default agent never reaches here (its
// row carries no toggle), and the handler refuses a curl too - the UI law mirrors the backend.
async function onToggle(name: string, enabled: boolean): Promise<void> {
  if (busy.value !== null) return;
  if (name === DefaultAgentName && !enabled) return; // never
  busy.value = name;
  toggleError.value = null;
  try {
    const path = "/disabled/agents";
    const res = await fetch(path, {
      method: "PUT",
      headers: { ...PANEL_JSON_HEADERS, "Content-Type": "application/json" },
      body: JSON.stringify({ name, enabled }),
    });
    const body = (await readPanelJSON<{ agents?: unknown }>(path, res, modules.value))?.agents;
    if (Array.isArray(body)) {
      fold.value = body.filter((n): n is string => typeof n === "string");
    } else {
      await load();
    }
  } catch (e) {
    toggleError.value = e instanceof Error ? e.message : String(e);
    try {
      const agents = await fetchDisabledAgents();
      if (agents !== null) fold.value = agents;
    } catch {
    }
  } finally {
    busy.value = null;
  }
}

/** PUTs the DIFF the draft carries - never a full write. */
async function saveAgentEdit(name: string): Promise<void> {
  const d = editDraft[name];
  const p = profiles.value.find((a) => a.name === name);
  if (!d || !p) return;
  const body = editRequest(d, p, fieldChips(scopeOf(name)));
  if (!body) {
    editMsg[name] = "no changes";
    return;
  }
  saving.value = name;
  editMsg[name] = "";
  try {
    const path = `/agents/${encodeURIComponent(name)}`;
    const res = await fetch(path, {
      method: "PUT",
      headers: { ...PANEL_JSON_HEADERS, "Content-Type": "application/json" },
      body: JSON.stringify(body),
    });
    await panelCheck(path, res, modules.value);
    await loadForm();
    seedEdit(name);
    editMsg[name] = "saved";
    window.dispatchEvent(new CustomEvent(AGENTS_CHANGED_EVENT));
  } catch (e) {
    editMsg[name] = e instanceof Error ? e.message : String(e);
  } finally {
    saving.value = null;
  }
}

/** PUTs the key in `unset`, which drops the override so the layer inherits again. */
async function resetField(name: string, key: string): Promise<void> {
  editMsg[name] = "";
  try {
    const path = `/agents/${encodeURIComponent(name)}`;
    const res = await fetch(path, {
      method: "PUT",
      headers: { ...PANEL_JSON_HEADERS, "Content-Type": "application/json" },
      body: JSON.stringify({ unset: [key] }),
    });
    await panelCheck(path, res, modules.value);
    await loadForm();
    seedEdit(name);
    editMsg[name] = `${key} inherits from main again`;
  } catch (e) {
    editMsg[name] = e instanceof Error ? e.message : String(e);
  }
}

/** a saved form asks a mounted roster to reload: the list is another instance of this
 *  component, so the seam is the window event, never shared state. */
function onAgentsChanged(): void {
  if (!formMode.value) void load(true);
}

onMounted(() => {
  // the listener FIRST, then the pull: a reply that lands before the listener is lost.
  window.addEventListener(FOCUSED_SESSION_EVENT, onFocusedSession);
  window.dispatchEvent(new CustomEvent(FOCUSED_SESSION_QUERY_EVENT));
  window.addEventListener(AGENTS_CHANGED_EVENT, onAgentsChanged);
  if (formMode.value) {
    void loadForm();
    return;
  }
  void load();
});
onUnmounted(() => {
  window.removeEventListener(FOCUSED_SESSION_EVENT, onFocusedSession);
  window.removeEventListener(AGENTS_CHANGED_EVENT, onAgentsChanged);
});

defineExpose({ load, profiles, fold, rows, roster, rowStatusOf, rowStatusVoice });
</script>

<style scoped>
/* the main-agent row badge - a quiet chip on line 1, beside the name. */
.agents-main-badge {
  align-self: center;
  background: var(--z2, rgba(128, 128, 128, 0.12));
  border-radius: 4px;
  color: var(--text-dim, #8a8a92);
  font-size: 9px;
  letter-spacing: 0.04em;
  padding: 1px 5px;
  text-transform: lowercase;
}
/* the root is a band + scroll body. */
.pane.agents {
  flex: 1;
  min-height: 0;
  min-width: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  padding: 0 0 6px;
}
.agents-body {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  overflow-x: hidden;
  padding: 4px 12px 14px;
}
/* the create door's band action group. */
.agents-actions {
  display: flex;
  gap: 4px;
}
/* the form pane: the cron editor's grid, full width, with the save bar pinned at the
   foot while the lists scroll behind it. */
.pane.agents.agents-formpane {
  padding: 0;
  overflow: hidden;
  container-type: inline-size;
}
.agents-form-title {
  flex: none;
  padding: 8px 12px 4px;
}
.agents-formpane > .agents-readonly-note,
.agents-formpane > .agents-status {
  padding: 4px 12px 14px;
}
.agents-create,
.agents-edit {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  padding: 0;
  margin: 0;
  border-bottom: none;
  max-width: none;
  width: 100%;
}
.agents-form-scroll {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  overflow-x: hidden;
  padding: 4px 12px 14px;
}
.agents-savebar {
  flex: none;
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 10px 12px;
  border-top: 1px solid var(--stroke);
  background: var(--z1);
}
.agents-detail-actions {
  display: flex;
  gap: 6px;
  margin: 4px 0 6px 10px;
}
.agents-edit-open {
  background: var(--z2);
  border: 1px solid var(--z3);
  border-radius: 6px;
  color: var(--text);
  cursor: pointer;
  font: inherit;
  font-size: 10px;
  padding: 3px 8px;
}
.agents-editor-title {
  margin: 0;
  font-size: 12px;
  font-weight: 600;
  opacity: 0.85;
}
/* two captioned columns over the full pane width; one below 760px. */
.agents-editor-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 6px 10px;
}
.agents-editor-field {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
  font-size: 11px;
}
.agents-editor-wide {
  grid-column: 1 / -1;
}
.agents-field-head {
  display: flex;
  align-items: center;
  gap: 5px;
  min-width: 0;
}
.agents-field-label {
  opacity: 0.6;
}
.agents-editor-field input,
.agents-editor-field select,
.agents-editor-field textarea,
.agents-edit-input {
  font: inherit;
  color: inherit;
  background: var(--bg-elev, rgba(128, 128, 128, 0.08));
  border: 1px solid var(--border, rgba(128, 128, 128, 0.25));
  border-radius: 4px;
  padding: 3px 6px;
  min-width: 0;
  box-sizing: border-box;
}
.agents-edit-prompt {
  font-family: var(--mono);
  resize: vertical;
}
.agents-field-note {
  margin: 2px 0 0;
  font-size: 10.5px;
  color: var(--text-dim, #8a8a92);
}
.agents-editor-error {
  margin: 0;
  font-size: 11px;
  color: var(--danger, #e5484d);
}
.agents-editor-btn {
  font: inherit;
  font-size: 11px;
  color: inherit;
  background: none;
  border: 1px solid var(--border, rgba(128, 128, 128, 0.25));
  border-radius: 4px;
  padding: 3px 10px;
  cursor: pointer;
}
.agents-editor-btn:hover {
  border-color: var(--text, currentColor);
}
.agents-editor-btn.primary {
  background: var(--bg-elev, rgba(128, 128, 128, 0.12));
}
.agents-editor-btn.danger {
  color: var(--err);
}
.agents-editor-btn:disabled {
  opacity: 0.5;
  cursor: default;
}
.agents-readonly-note {
  color: var(--text-dim, #8a8a92);
  font-size: 11px;
  margin: 4px 0;
}
.agents-edit-msg {
  color: var(--text-dim, #8a8a92);
  font-size: 10px;
  margin: 0;
  flex: 1;
  min-width: 0;
}
/* the picker wears the cron field's paint: the chat pill's own width is not this form's. */
.agents-model-picker {
  width: 100%;
}
.agents-model-picker :deep(.model-chip) {
  width: 100%;
  max-width: none;
  display: flex;
  justify-content: space-between;
  align-items: center;
  background: var(--z1-raised);
  border: 1px solid var(--stroke);
  border-radius: 4px;
  padding: 3px 6px;
  font: inherit;
  font-size: 11px;
  color: inherit;
}
.agents-model-picker :deep(.model-chip .chip-name) {
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.agents-switch-row {
  display: flex;
  align-items: center;
  min-height: 24px;
}
/* the inherited chip + its one grey line. */
.agents-inherit-chip {
  flex: none;
  font-size: 9.5px;
  font-family: var(--mono);
  line-height: 1.5;
  color: var(--text-dim, #8a8a92);
  background: var(--z1-raised);
  border: 1px solid var(--stroke);
  border-radius: var(--r-chip, 4px);
  padding: 0 4px;
  opacity: 1;
  white-space: nowrap;
}
.agents-reset {
  align-self: flex-start;
  background: none;
  border: none;
  color: var(--text-dim, #8a8a92);
  cursor: pointer;
  font: inherit;
  font-size: 10px;
  padding: 0;
  text-decoration: underline dotted;
}
.agents-reset:hover {
  color: var(--text);
}
/* the toggle + skills checkbox sets: columns across the form, fewer on a narrow pane. */
.agents-check-list {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 3px 22px;
}
.agents-check {
  align-items: center;
  display: flex;
  font-size: 11px;
  gap: 6px;
  min-width: 0;
}
.agents-check input {
  accent-color: var(--accent);
  margin: 0;
}
.agents-check-off {
  color: var(--text-dim, #8a8a92);
}
@container (max-width: 760px) {
  .agents-editor-grid {
    grid-template-columns: 1fr;
  }
  .agents-check-list {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
@container (max-width: 560px) {
  .agents-check-list {
    grid-template-columns: 1fr;
  }
}
.agents-danger {
  border-top: 1px solid var(--z2, rgba(128, 128, 128, 0.12));
  display: flex;
  flex-direction: column;
  gap: 4px;
  margin: 8px 0 4px 10px;
  max-width: 420px;
  padding-top: 6px;
}
.agents-delete {
  align-self: flex-start;
  background: none;
  border: 1px solid var(--z3, rgba(128, 128, 128, 0.3));
  border-radius: 6px;
  color: var(--err, #f66);
  cursor: pointer;
  font: inherit;
  font-size: 10px;
  padding: 3px 8px;
}
.agents-delete-confirm {
  color: var(--err, #f66);
  font-size: 10px;
  line-height: 1.4;
  margin: 0;
}
.agents-delete-go {
  display: flex;
  gap: 6px;
}
.agents-delete-go-btn {
  background: var(--err, #f66);
  border: 1px solid var(--err, #f66);
  border-radius: 6px;
  color: var(--bg, #111);
  cursor: pointer;
  font: inherit;
  font-size: 10px;
  padding: 3px 10px;
}
.agents-cancel {
  background: none;
  border: 1px solid var(--z3, rgba(128, 128, 128, 0.3));
  border-radius: 6px;
  color: var(--text-dim, #8a8a92);
  cursor: pointer;
  font: inherit;
  font-size: 10px;
  padding: 3px 10px;
}
/* the wake strip in the expanded detail. */
.agents-cont-sub {
  color: var(--text-dim);
  font-size: 11px;
  margin: 6px 0 0;
  text-transform: lowercase;
}
.agents-cont-actions {
  display: flex;
  gap: 6px;
  margin-top: 4px;
}
.agents-cont-actions button {
  background: var(--z2);
  border: 1px solid var(--z3);
  border-radius: 6px;
  color: var(--text);
  cursor: pointer;
  font: inherit;
  padding: 4px 10px;
}
.agents-cont-message {
  background: var(--z2);
  border: 1px solid var(--z3);
  border-radius: 6px;
  color: var(--text);
  font: inherit;
  padding: 6px 8px;
}
.agents-cont-chat,
.agents-cont-evidence {
  list-style: none;
  display: flex;
  flex-direction: column;
  gap: 3px;
  margin: 0;
  max-height: 220px;
  overflow-y: auto;
  padding: 0;
}
.agents-cont-chat-row {
  border-bottom: 1px solid var(--z2);
  font-size: 11px;
  padding: 3px 0;
  white-space: pre-wrap;
}
.agents-session-list {
  list-style: none;
  margin: 0;
  max-height: 220px;
  overflow-y: auto;
  padding: 0;
}
.agents-session-row {
  align-items: baseline;
  border-bottom: 1px solid var(--z2);
  display: flex;
  gap: 8px;
  justify-content: space-between;
  padding: 3px 0;
}
.agents-session-open {
  background: none;
  border: none;
  color: inherit;
  cursor: pointer;
  font-family: inherit;
  font-size: 11px;
  min-width: 0;
  overflow: hidden;
  padding: 0;
  text-align: left;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.agents-session-open:hover {
  color: var(--accent);
}
.agents-session-when {
  color: var(--text-dim);
  flex: none;
  font-size: 10px;
}
.agents-cont-evidence-row {
  display: flex;
  gap: 6px;
  font-size: 11px;
}
.agents-cont-evidence-ok.ok {
  color: var(--ok, #3f9);
}
.agents-cont-evidence-ok.failed {
  color: var(--err, #f66);
}
.agents-cont-evidence-hash {
  color: var(--text-dim);
  font-family: monospace;
}
.agents-cont-evidence-sum {
  color: var(--text-dim);
  font-size: 11px;
  margin: 0;
}
</style>
