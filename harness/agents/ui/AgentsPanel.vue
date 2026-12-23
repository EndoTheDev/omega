<template>
  <!-- the agent form pane: "" = create, a name = edit that agent. The chats list's New
       agent and a row's edit action open it in the second split pane beside the chat, the
       same seat files and skills take. -->
  <section class="pane agents agents-formpane">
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
            starts with the main agent's lists on - the new agent owns its own
            lists from then on.
          </p>
          <p class="agents-group-title agents-editor-wide">Settings of this agent</p>
          <label class="agents-editor-field agents-editor-wide">
            <span class="agents-field-label">description</span>
            <input
              v-model="create.description"
              placeholder="one line about what this agent is for (optional)"
              aria-label="agent description" />
          </label>
          <div class="agents-editor-field agents-editor-wide">
            <div class="agents-field-head">
              <span class="agents-field-label">system prompt</span>
              <span
                v-if="!create.system_prompt"
                class="agents-inherit-chip">inherited from main</span>
            </div>
            <textarea
              v-model="create.system_prompt"
              class="agents-edit-input agents-edit-prompt"
              rows="3"
              aria-label="system prompt"></textarea>
            <p
              v-if="!create.system_prompt"
              class="agents-field-note">{{ createInheritNote(mainScope, "system_prompt") }}</p>
            <BandButton
              v-else
              class="agents-reset"
              label="inherit system prompt from main"
              @click="create.system_prompt = ''">inherit from main</BandButton>
          </div>
          <div class="agents-editor-field">
            <div class="agents-field-head">
              <span class="agents-field-label">provider instance</span>
              <span
                v-if="!create.provider_instance"
                class="agents-inherit-chip">inherited from main</span>
            </div>
            <select
              v-model="create.provider_instance"
              class="agents-edit-input"
              aria-label="provider instance">
              <option value="">inherit from main ({{ scopeValue(mainScope, "provider.instance") || "default" }})</option>
              <option value="default">default - the host's own provider</option>
              <option
                v-for="inst in providerInstances"
                :key="inst"
                :value="inst">{{ inst }}</option>
            </select>
            <p
              v-if="!create.provider_instance"
              class="agents-field-note">{{ createInheritNote(mainScope, "provider.instance") }}</p>
            <BandButton
              v-else
              class="agents-reset"
              label="inherit provider from main"
              @click="create.provider_instance = ''">inherit from main</BandButton>
          </div>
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
            <BandButton
              v-else
              class="agents-reset"
              label="inherit model from main"
              @click="create.model_name = ''">inherit from main</BandButton>
          </div>
          <div class="agents-editor-field">
            <div class="agents-field-head">
              <span class="agents-field-label">maximum turns</span>
              <span
                v-if="!String(create.max_turns ?? '').trim()"
                class="agents-inherit-chip">inherited from main</span>
            </div>
            <input
              v-model="create.max_turns"
              class="agents-edit-input"
              type="number"
              min="0"
              aria-label="max turns" />
            <p
              v-if="!String(create.max_turns ?? '').trim()"
              class="agents-field-note">{{ createInheritNote(mainScope, "max_turns") }}</p>
            <BandButton
              v-else
              class="agents-reset"
              label="inherit max turns from main"
              @click="create.max_turns = ''">inherit from main</BandButton>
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
          <label class="agents-editor-field">
            <span class="agents-field-label">acting mode</span>
            <select
              v-model="create.acting_mode"
              class="agents-edit-input"
              aria-label="acting mode">
              <option
                v-for="m in AGENT_ACTING_MODES"
                :key="m"
                :value="m">{{ agentActingModeLabel(m) }}</option>
            </select>
            <p class="agents-field-note">explain only answers in words; dry run shows the plan first</p>
          </label>
          <div class="agents-editor-field agents-editor-wide">
            <div class="agents-field-head">
              <span class="agents-field-label">features</span>
              <span class="agents-list-count">{{ agentCountLine("Features", createFeatureOn, createFeatures.length) }}</span>
              <span class="agents-list-actions">
                <BandButton class="agents-mini-btn" label="all on" @click="setCreateFeatures(true)">all on</BandButton>
                <BandButton class="agents-mini-btn" label="all off" @click="setCreateFeatures(false)">all off</BandButton>
              </span>
            </div>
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
            <p class="agents-field-note">{{ agentFeaturesNote() }}</p>
          </div>
          <div class="agents-editor-field agents-editor-wide">
            <div class="agents-field-head">
              <span class="agents-field-label">tools</span>
              <span class="agents-list-count">{{ agentCountLine("Tools", createToolOn, createToolChoices.length) }}</span>
              <span class="agents-list-actions">
                <BandButton class="agents-mini-btn" label="all on" @click="setCreateTools(true)">all on</BandButton>
                <BandButton class="agents-mini-btn" label="all off" @click="setCreateTools(false)">all off</BandButton>
              </span>
            </div>
            <div
              class="agents-check-list"
              role="group"
              aria-label="tools">
              <label
                v-for="m in createToolChoices"
                :key="m"
                class="agents-check">
                <input
                  v-model="create.toggles"
                  type="checkbox"
                  :value="m" />{{ m }}
              </label>
            </div>
            <p class="agents-field-note">{{ agentTogglesNote(create.toggles) }}</p>
          </div>
          <div class="agents-editor-field agents-editor-wide">
            <div class="agents-field-head">
              <span class="agents-field-label">skills</span>
              <span class="agents-list-count">{{ agentCountLine("Skills", createSkillOn, createSkills.length) }}</span>
              <span class="agents-list-actions">
                <BandButton class="agents-mini-btn" label="all on" @click="setCreateSkills(true)">all on</BandButton>
                <BandButton class="agents-mini-btn" label="all off" @click="setCreateSkills(false)">all off</BandButton>
              </span>
            </div>
            <div
              v-if="createSkills.length"
              class="agents-check-list"
              role="group"
              aria-label="skills">
              <label
                v-for="s in createSkills"
                :key="s"
                class="agents-check">
                <input
                  v-model="create.skills_allow"
                  type="checkbox"
                  :value="s" />{{ s }}
              </label>
            </div>
            <p class="agents-field-note">{{ agentSkillsNote(create.skills_allow) }}</p>
          </div>
          <div class="agents-editor-field agents-editor-wide">
            <div class="agents-field-head">
              <span class="agents-field-label">copy from the main agent</span>
              <span class="agents-list-count">{{ agentCountLine("Copy", createCopyOn, AGENT_INHERIT_KINDS.length) }}</span>
              <span class="agents-list-actions">
                <BandButton class="agents-mini-btn" label="all on" @click="setCreateCopy(true)">all on</BandButton>
                <BandButton class="agents-mini-btn" label="all off" @click="setCreateCopy(false)">all off</BandButton>
              </span>
            </div>
            <div
              class="agents-check-list"
              role="group"
              aria-label="copy from the main agent">
              <label
                v-for="kind in AGENT_INHERIT_KINDS"
                :key="kind"
                class="agents-check">
                <input
                  v-model="create.inherit[kind]"
                  type="checkbox" />{{ kind }}
              </label>
            </div>
            <p class="agents-field-note">{{ agentCopyNote() }}</p>
          </div>
        </div>
      </div>
      <div class="agents-savebar">
        <BandButton
          class="agents-editor-btn primary"
          type="submit"
          :label="creating ? 'creating…' : 'create agent'"
          :disabled="!create.name.trim() || creating">{{ creating ? "creating…" : "create agent" }}</BandButton>
        <BandButton
          class="agents-editor-btn"
          label="cancel"
          @click="cancelForm">cancel</BandButton>
        <p
          v-if="createError"
          class="agents-editor-error">{{ createError }}</p>
      </div>
    </form>
    <!-- THE SAME PANE for an existing agent: the definition-layer editor, pre-filled.
         The default agent reads and writes the home config (its form save rides the
         settings path); it is the source, so its inherit rows never render. -->
    <template v-else>
      <form
        v-if="editDraft[formName]"
        class="agents-edit"
        @submit.prevent="saveAgentEdit(formName)">
        <div class="agents-form-scroll">
          <p
            v-if="isDefaultForm"
            class="agents-field-note agents-home-config-note">values are saved in the home config: {{ defaultConfigLabel }}</p>
          <div class="agents-editor-grid">
            <p class="agents-group-title agents-editor-wide">Settings of this agent</p>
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
                  v-if="!isDefaultForm && chipInherited(formName, 'system_prompt')"
                  class="agents-inherit-chip"
                  :title="chipNote(formName, 'system_prompt')">{{ chipText(formName, "system_prompt") }}</span>
              </div>
              <textarea
                v-model="editDraft[formName].system_prompt"
                class="agents-edit-input agents-edit-prompt"
                rows="3"
                aria-label="system prompt"></textarea>
              <p
                v-if="!isDefaultForm && chipInherited(formName, 'system_prompt')"
                class="agents-field-note">{{ fieldNote(formName, "system_prompt") }}</p>
              <BandButton
                v-else-if="!isDefaultForm"
                class="agents-reset"
                label="inherit system prompt from main"
                @click="resetField(formName, 'system_prompt')">inherit from main</BandButton>
            </div>

            <div class="agents-editor-field">
              <div class="agents-field-head">
                <span class="agents-field-label">provider instance</span>
                <span
                  v-if="!isDefaultForm && chipInherited(formName, 'provider.instance')"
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
                v-if="!isDefaultForm && chipInherited(formName, 'provider.instance')"
                class="agents-field-note">{{ fieldNote(formName, "provider.instance") }}</p>
              <BandButton
                v-else-if="!isDefaultForm"
                class="agents-reset"
                label="inherit provider from main"
                @click="resetField(formName, 'provider.instance')">inherit from main</BandButton>
            </div>

            <div class="agents-editor-field">
              <div class="agents-field-head">
                <span class="agents-field-label">model</span>
                <span
                  v-if="!isDefaultForm && chipInherited(formName, 'provider.model_name')"
                  class="agents-inherit-chip"
                  :title="chipNote(formName, 'provider.model_name')">{{ chipText(formName, "provider.model_name") }}</span>
              </div>
              <ModelSelect
                class="agents-model-picker"
                :model="editModelValue(formName)"
                :models="modelNames"
                :groups="modelGroups"
                :inherit-row="!isDefaultForm"
                inherit-label="inherit from main"
                inherit-chip="main"
                inherit-title="follow the model the main agent runs"
                label="model name"
                aria-label="model name"
                drop="down"
                @update:model="onEditModelPick(formName, $event)"
                @refresh-models="loadModels" />
              <p
                v-if="!isDefaultForm && chipInherited(formName, 'provider.model_name')"
                class="agents-field-note">{{ fieldNote(formName, "provider.model_name") }}</p>
              <BandButton
                v-else-if="!isDefaultForm"
                class="agents-reset"
                label="inherit model from main"
                @click="resetField(formName, 'provider.model_name')">inherit from main</BandButton>
            </div>

            <div class="agents-editor-field">
              <div class="agents-field-head">
                <span class="agents-field-label">maximum turns</span>
                <span
                  v-if="!isDefaultForm && chipInherited(formName, 'max_turns')"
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
                v-if="!isDefaultForm && chipInherited(formName, 'max_turns')"
                class="agents-field-note">{{ fieldNote(formName, "max_turns") }}</p>
              <BandButton
                v-else-if="!isDefaultForm"
                class="agents-reset"
                label="inherit max turns from main"
                @click="resetField(formName, 'max_turns')">inherit from main</BandButton>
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

            <label class="agents-editor-field">
              <span class="agents-field-label">acting mode</span>
              <select
                v-model="editDraft[formName].acting_mode"
                class="agents-edit-input"
                aria-label="acting mode">
                <option
                  v-for="m in AGENT_ACTING_MODES"
                  :key="m"
                  :value="m">{{ agentActingModeLabel(m) }}</option>
              </select>
              <p class="agents-field-note">explain only answers in words; dry run shows the plan first</p>
            </label>

            <!-- one switch per feature: off removes the feature from this agent -->
            <div class="agents-editor-field agents-editor-wide">
              <div class="agents-field-head">
                <span class="agents-field-label">features</span>
                <span class="agents-list-count">{{ agentCountLine("Features", editFeatureOn(formName), editFeatures.length) }}</span>
                <span class="agents-list-actions">
                  <BandButton class="agents-mini-btn" label="all on" @click="setEditFeatures(formName, true)">all on</BandButton>
                  <BandButton class="agents-mini-btn" label="all off" @click="setEditFeatures(formName, false)">all off</BandButton>
                </span>
              </div>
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
              <p class="agents-field-note">{{ agentFeaturesNote() }}</p>
            </div>

            <!-- ALWAYS OFF: an agent runs only the tools it names here. The default agent's
                 tools are the host's modules (settings), so the list is not on its form. -->
            <div
              v-if="!isDefaultForm"
              class="agents-editor-field agents-editor-wide">
              <div class="agents-field-head">
                <span class="agents-field-label">tools</span>
                <span class="agents-list-count">{{ agentCountLine("Tools", editToolOn(formName), toggleChoicesFor(formName).length) }}</span>
                <span class="agents-list-actions">
                  <BandButton class="agents-mini-btn" label="all on" @click="setEditTools(formName, true)">all on</BandButton>
                  <BandButton class="agents-mini-btn" label="all off" @click="setEditTools(formName, false)">all off</BandButton>
                </span>
              </div>
              <div
                class="agents-check-list"
                role="group"
                aria-label="tools">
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
                 never main's. The default agent's skills are its own registry (all visible). -->
            <div
              v-if="!isDefaultForm"
              class="agents-editor-field agents-editor-wide">
              <div class="agents-field-head">
                <span class="agents-field-label">skills</span>
                <span class="agents-list-count">{{ agentCountLine("Skills", editSkillOn(formName), skillOptionsFor(formName).length) }}</span>
                <span class="agents-list-actions">
                  <BandButton class="agents-mini-btn" label="all on" @click="setEditSkills(formName, true)">all on</BandButton>
                  <BandButton class="agents-mini-btn" label="all off" @click="setEditSkills(formName, false)">all off</BandButton>
                </span>
              </div>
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

            <!-- copy-as-disabled: main's artifacts stay visible and inert until the kind is
                 switched on; enabling copies the artifact into this home, never a live link.
                 The default agent IS the main agent, so it carries no copy rows. -->
            <div
              v-if="!isDefaultForm"
              class="agents-editor-field agents-editor-wide">
              <div class="agents-field-head">
                <span class="agents-field-label">copy from the main agent</span>
                <span class="agents-list-count">{{ agentCountLine("Copy", editCopyOn(formName), AGENT_INHERIT_KINDS.length) }}</span>
                <span class="agents-list-actions">
                  <BandButton class="agents-mini-btn" label="all on" @click="setEditCopy(formName, true)">all on</BandButton>
                  <BandButton class="agents-mini-btn" label="all off" @click="setEditCopy(formName, false)">all off</BandButton>
                </span>
              </div>
              <div
                class="agents-check-list"
                role="group"
                aria-label="copy from the main agent">
                <label
                  v-for="kind in AGENT_INHERIT_KINDS"
                  :key="kind"
                  class="agents-check">
                  <input
                    v-model="editDraft[formName].inherit[kind]"
                    type="checkbox" />{{ kind }}
                </label>
              </div>
              <p class="agents-field-note">{{ agentCopyNote() }}</p>
            </div>
          </div>
        </div>
        <div class="agents-savebar">
          <BandButton
            class="agents-editor-btn primary agents-edit-save"
            type="submit"
            :label="saving === formName ? 'saving…' : 'save agent'"
            :disabled="saving === formName">{{ saving === formName ? "saving…" : "save agent" }}</BandButton>
          <BandButton
            class="agents-editor-btn"
            label="cancel"
            @click="cancelForm">cancel</BandButton>
          <BandButton
            v-if="!isDefaultForm"
            class="agents-editor-btn danger"
            label="delete agent"
            :title="'delete agent'"
            @click="onDeleteFromForm">{{ formDeleteArmed ? "confirm delete?" : "delete agent" }}</BandButton>
          <span
            v-if="!isDefaultForm && formDeleteArmed"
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
  </section>
</template>


<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from "vue";
import {
  AGENT_ACTING_MODES,
  AGENT_FORM_CLOSE_EVENT,
  AGENT_INHERIT_KINDS,
  AGENT_KINDS,
  AGENTS_CHANGED_EVENT,
  agentActingModeLabel,
  agentCopyNote,
  agentCountLine,
  agentDeleteConfirm,
  agentFeatures,
  agentFeaturesNote,
  agentKindOption,
  agentSkillsNote,
  agentTogglesNote,
  chipOf,
  cloneSources,
  createAgentSettings,
  createFollowUp,
  createInheritNote,
  createRequest,
  DefaultAgentName,
  defaultAgentDraft,
  defaultAgentSaved,
  editDraftFrom,
  editRequest,
  emptyCreateDraft,
  fieldChips,
  kindNeedsWake,
  listAll,
  scopeValue,
  seedCloneFromSource,
  seedCreateFromMain,
  skillOptions,
  switchesAll,
  toggleChoices,
  toggleOptions,
} from "./agentsRows.ts";
import type { AgentEditDraft, OmegaAgent, SettingsScope } from "./agentsRows.ts";
import type { ModelProviderSection } from "~/composables/omega";
import { AUX_DEFAULT_VALUE, knobModelValue } from "~/composables/modelCatalog";
import ModelSelect from "~/components/chat/ModelSelect.vue";
import SwitchControl from "~/components/ui/SwitchControl.vue";
import BandButton from "~/components/ui/BandButton.vue";
import { PANEL_JSON_HEADERS, panelCheck, readPanelJSON } from "./panelJson.ts";

const props = defineProps<{ formAgent?: string }>();
const formName = computed(() => props.formAgent ?? "");
const formModeTitle = computed(() =>
  formName.value ? `edit ${formName.value}` : "new agent",
);

/** the default agent's form: it reads and writes the home config - the same fields as
 *  every other agent, and no inherit rows (the default agent is the source). */
const isDefaultForm = computed(() => formName.value === DefaultAgentName);

/** where the default agent's values are saved: the resolved home config path. */
const defaultConfigPath = ref("");
const defaultConfigLabel = computed(() => defaultConfigPath.value || "config/config.yaml");

const profiles = ref<OmegaAgent[]>([]);
const wakeAvailable = ref(false);
const loading = ref(false);
const loadError = ref("");

const creating = ref(false);
const create = reactive(emptyCreateDraft());
const createError = ref("");
/** main's lists seed the create draft once, when the form opens; a later reload of the
 *  roster never overwrites the operator's unsaved boxes. */
const createSeeded = ref(false);

/** the main agent's row: the create form reads its four lists when it opens. */
const mainRow = computed<Partial<OmegaAgent>>(
  () => profiles.value.find((a) => a.name === DefaultAgentName) ?? profiles.value[0] ?? {},
);

/** the feature switches the create form renders: the host's closed vocabulary, carried on
 *  the main row like every other roster row. */
const createFeatures = computed<string[]>(() => agentFeatures(mainRow.value));

/** the tools the create form offers: the mounted, toggleable capsules plus any the main
 *  agent enables so an off-host entry stays visible. */
const createToolChoices = computed<string[]>(() =>
  toggleChoices(toggleNames.value, mainRow.value.toggles ?? []),
);

/** the skills the create form offers: the main agent's visible registry. */
const createSkills = computed<string[]>(() => skillOptions(mainRow.value));

const createFeatureOn = computed<number>(() =>
  createFeatures.value.filter((f) => create.switches[f] !== false).length,
);
const createToolOn = computed<number>(() =>
  createToolChoices.value.filter((m) => create.toggles.includes(m)).length,
);
const createSkillOn = computed<number>(() =>
  createSkills.value.filter((s) => create.skills_allow.includes(s)).length,
);
const createCopyOn = computed<number>(() =>
  AGENT_INHERIT_KINDS.filter((kind) => create.inherit[kind]).length,
);

/** the feature switches the edit form renders: this agent's own row. */
const editFeatures = computed<string[]>(() => {
  const p = profiles.value.find((a) => a.name === formName.value);
  return p ? agentFeatures(p) : [];
});

/** a save, a delete or a cancel closes its own form pane. */
function closeFormPane(): void {
  window.dispatchEvent(
    new CustomEvent(AGENT_FORM_CLOSE_EVENT, { detail: { name: formName.value } }),
  );
}

function cancelForm(): void {
  if (!formName.value) {
    Object.assign(create, emptyCreateDraft());
    createError.value = "";
    createSeeded.value = false;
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
    if (row) seedCloneFromSource(create, row, toggleNames.value);
  },
);

/** routes the ONE form by its KIND (createRequest): scaffold and clone POST /agents, wake POST /agents/wake. */
async function submitCreate(): Promise<void> {
  const settings = createAgentSettings(create);
  if (settings.invalid) {
    createError.value = settings.invalid;
    return;
  }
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
    // the pane closes itself after a create: the list stands again
    window.dispatchEvent(new CustomEvent(AGENT_FORM_CLOSE_EVENT, { detail: { name: "" } }));
    Object.assign(create, emptyCreateDraft());
    createSeeded.value = false;
  } catch (e) {
    createError.value = e instanceof Error ? e.message : String(e);
  } finally {
    creating.value = false;
  }
}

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

/** the default agent's own values: main's values the create form's inherit notes name. */
const mainScope = computed<SettingsScope | undefined>(() => scopeOf(DefaultAgentName));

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

function setCreateFeatures(on: boolean): void {
  create.switches = switchesAll(createFeatures.value, on);
}

function setCreateTools(on: boolean): void {
  create.toggles = listAll(createToolChoices.value, on);
}

function setCreateSkills(on: boolean): void {
  create.skills_allow = listAll(createSkills.value, on);
}

function setCreateCopy(on: boolean): void {
  for (const kind of AGENT_INHERIT_KINDS) create.inherit[kind] = on;
}

function setEditFeatures(name: string, on: boolean): void {
  const d = editDraft[name];
  if (!d) return;
  const p = profiles.value.find((a) => a.name === name);
  d.switches = switchesAll(p ? agentFeatures(p) : [], on);
}

function setEditTools(name: string, on: boolean): void {
  const d = editDraft[name];
  if (!d) return;
  d.toggles = listAll(toggleChoicesFor(name), on);
}

function setEditSkills(name: string, on: boolean): void {
  const d = editDraft[name];
  if (!d) return;
  d.skills_allow = listAll(skillOptionsFor(name), on);
}

function setEditCopy(name: string, on: boolean): void {
  const d = editDraft[name];
  if (!d) return;
  for (const kind of AGENT_INHERIT_KINDS) d.inherit[kind] = on;
}

function editFeatureOn(name: string): number {
  const d = editDraft[name];
  if (!d) return 0;
  const p = profiles.value.find((a) => a.name === name);
  const features = p ? agentFeatures(p) : [];
  return features.filter((f) => d.switches[f] !== false).length;
}

function editToolOn(name: string): number {
  const d = editDraft[name];
  if (!d) return 0;
  return toggleChoicesFor(name).filter((m) => d.toggles.includes(m)).length;
}

function editSkillOn(name: string): number {
  const d = editDraft[name];
  if (!d) return 0;
  return skillOptionsFor(name).filter((s) => d.skills_allow.includes(s)).length;
}

function editCopyOn(name: string): number {
  const d = editDraft[name];
  if (!d) return 0;
  return AGENT_INHERIT_KINDS.filter((kind) => d.inherit[kind]).length;
}

function sessionCountOf(name: string): number {
  const p = profiles.value.find((a) => a.name === name);
  return p?.session_count ?? 0;
}

const deleteError = reactive<Record<string, string>>({});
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
  deleteError[name] = "";
  try {
    const path = `/agents/${encodeURIComponent(name)}`;
    const res = await fetch(path, {
      method: "DELETE",
      headers: PANEL_JSON_HEADERS,
    });
    await readPanelJSON<{ sessions?: number }>(path, res, modules.value);
    delete editDraft[name];
    delete editMsg[name];
    window.dispatchEvent(new CustomEvent(AGENTS_CHANGED_EVENT));
  } catch (e) {
    deleteError[name] = e instanceof Error ? e.message : String(e);
  }
}

/** both host definitions the edit form references. The default agent's own values ride
 *  the ?default=1 read of the same seam (the home config is its definition layer); the
 *  create form reads the same slice for the values its inherit notes name. */
async function loadSettings(forName = ""): Promise<void> {
  const wantsDefault = forName === "" || forName === DefaultAgentName;
  const path = wantsDefault ? "/settings?default=1" : "/settings";
  try {
    const res = await fetch(path, { headers: PANEL_JSON_HEADERS });
    const body = await readPanelJSON<{
      groups?: Array<{ key?: string; knobs?: Array<{ key?: string; value?: unknown }> }>;
      scopes?: SettingsScope[];
    }>(path, res, modules.value);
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

/** the default agent's values live in the home config: the note names its path. */
async function loadDefaultConfigPath(): Promise<void> {
  try {
    const res = await fetch("/config/resolved", { headers: PANEL_JSON_HEADERS });
    const body = await readPanelJSON<{ config_path?: string }>(
      "/config/resolved",
      res,
      modules.value,
    );
    defaultConfigPath.value = typeof body?.config_path === "string" ? body.config_path : "";
  } catch {
    defaultConfigPath.value = "";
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

/** the wake kind is offered only while the host answers the roster read. */
async function probeWake(): Promise<void> {
  try {
    const res = await fetch("/agents/roster", { headers: PANEL_JSON_HEADERS });
    wakeAvailable.value = res.ok;
  } catch {
    wakeAvailable.value = false;
  }
}

/** the pane's pre-fill: the draft seeds from the roster row and the layer's EFFECTIVE
 *  values (the settings scope), so an untouched inherited knob is never written back.
 *  The default agent's values are its own (the home config scope): never inherited. */
function seedEdit(name: string): void {
  const p = profiles.value.find((a) => a.name === name);
  if (!p) return;
  const scope = scopeOf(name);
  editDraft[name] =
    name === DefaultAgentName ? defaultAgentDraft(p, scope) : editDraftFrom(p, fieldChips(scope));
  editMsg[name] = "";
  deleteError[name] = "";
  formDeleteArmed.value = false;
}

/** the form pane's load: ONE agent (edit) or the create draft's sources plus the host
 *  definitions the editor reads. */
async function loadForm(): Promise<void> {
  loading.value = true;
  loadError.value = "";
  try {
    await loadModules();
    await loadModels();
    await probeWake();
    if (formName.value) {
      const path = `/agents/${encodeURIComponent(formName.value)}`;
      const res = await fetch(path, { headers: PANEL_JSON_HEADERS });
      profiles.value = [await readPanelJSON<OmegaAgent>(path, res, modules.value)];
      await loadSettings(formName.value);
      if (formName.value === DefaultAgentName) await loadDefaultConfigPath();
      seedEdit(formName.value);
    } else {
      const res = await fetch("/agents", { headers: PANEL_JSON_HEADERS });
      profiles.value = (await readPanelJSON<OmegaAgent[]>("/agents", res, modules.value)) ?? [];
      await loadSettings();
      if (!createSeeded.value && profiles.value.length) {
        seedCreateFromMain(create, mainRow.value, toggleNames.value);
        createSeeded.value = true;
      }
    }
  } catch (e) {
    loadError.value = e instanceof Error ? e.message : String(e);
  } finally {
    loading.value = false;
  }
}

/** PUTs the DIFF the draft carries - never a full write. The default agent's diff rides
 *  the same wire; the shell maps its fields onto the home config's settings keys. */
async function saveAgentEdit(name: string): Promise<void> {
  const d = editDraft[name];
  const p = profiles.value.find((a) => a.name === name);
  if (!d || !p) return;
  const scope = scopeOf(name);
  const saved = name === DefaultAgentName ? defaultAgentSaved(p, scope) : p;
  const body = editRequest(d, saved, fieldChips(scope));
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

onMounted(() => {
  void loadForm();
});
</script>

<style scoped>
/* the form pane's root: a title, the scrolling form, the save bar pinned at the foot. */
.pane.agents {
  flex: 1;
  min-height: 0;
  min-width: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  padding: 0 0 6px;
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
.agents-list-count {
  margin-left: auto;
  font-size: 10px;
  color: var(--text-dim, #8a8a92);
  white-space: nowrap;
}
.agents-list-actions {
  display: inline-flex;
  gap: 4px;
}
.agents-mini-btn {
  min-height: 0;
  font: inherit;
  font-size: 10px;
  color: inherit;
  background: none;
  border: 1px solid var(--border, rgba(128, 128, 128, 0.25));
  border-radius: 4px;
  padding: 1px 6px;
  cursor: pointer;
}
.agents-mini-btn:hover:not(:disabled):not([aria-disabled="true"]) {
  background: none;
  color: inherit;
  border-color: var(--text, currentColor);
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
.agents-group-title {
  margin: 6px 0 0;
  font-size: 11px;
  font-weight: 600;
  opacity: 0.75;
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
.agents-editor-btn:hover:not(:disabled):not([aria-disabled="true"]) {
  background: none;
  color: inherit;
  border-color: var(--text, currentColor);
}
.agents-editor-btn.primary {
  background: var(--bg-elev, rgba(128, 128, 128, 0.12));
}
.agents-editor-btn.primary:hover:not(:disabled):not([aria-disabled="true"]) {
  background: var(--z2);
  color: var(--text);
}
.agents-editor-btn.danger {
  --band-tool-tone: var(--err);
  color: var(--err);
}
.agents-editor-btn.danger:hover:not(:disabled):not([aria-disabled="true"]) {
  color: var(--err);
}
.agents-editor-btn:disabled,
.agents-editor-btn[aria-disabled="true"] {
  opacity: 0.5;
  cursor: default;
}
.agents-home-config-note {
  margin: 0 0 6px;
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
  display: inline-flex;
  align-items: center;
  justify-content: flex-start;
  min-height: 0;
  background: none;
  border: none;
  color: var(--text-dim, #8a8a92);
  cursor: pointer;
  font: inherit;
  font-size: 10px;
  padding: 0;
  text-decoration: underline dotted;
}
.agents-reset:hover:not(:disabled):not([aria-disabled="true"]) {
  background: none;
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
</style>
