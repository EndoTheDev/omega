<template>
  <section
    ref="rootEl"
    class="cron-list"
    :class="{ narrow: narrow, 'cron-formpane': formMode }">
    <!-- the panel is two faces of one component: the Crons list (no formJob prop) and the
         cron job form pane (formJob set: "" = create, a name = edit). The form opens in a
         second split pane beside the list, the way files and skills open - the list never
         carries an inline form above its rows. -->
    <template v-if="formMode">
      <!-- the editor: the form pane's whole face, one job at a time. -->
      <div
        v-if="editor"
        class="cron-editor">
        <p class="cron-editor-title">{{ editor.creating ? "add cron job" : `edit ${editor.draft.name}` }}</p>
        <div class="cron-editor-grid">
          <label class="cron-editor-field">
            <span>name</span>
            <KitInput
              v-model="editor.draft.name"
              :disabled="!editor.creating"
              placeholder="my-job" />
          </label>
          <div class="cron-editor-field">
            <span>kind</span>
            <SegmentedControl
              class="cron-kind"
              label="kind"
              :model-value="editor.draft.kind"
              :options="KIND_OPTIONS"
              @update:model-value="setEditorKind" />
          </div>
          <label
            v-if="editor.draft.kind === 'cron'"
            class="cron-editor-field">
            <span>schedule</span>
            <KitInput
              v-model="editor.draft.schedule"
              placeholder="0 8 * * *" />
          </label>
          <label
            v-if="editor.draft.kind === 'interval'"
            class="cron-editor-field">
            <span>minutes</span>
            <KitNumber
              v-model="editor.draft.minutes"
              :min="1"
              placeholder="5" />
          </label>
          <div class="cron-editor-field">
            <span>deliver</span>
            <SegmentedControl
              class="cron-deliver"
              label="deliver"
              :model-value="editor.draft.deliver"
              :options="DELIVER_OPTIONS"
              @update:model-value="setEditorDeliver" />
          </div>
          <label
            v-if="editor.draft.deliver === 'append-to-file'"
            class="cron-editor-field">
            <span>file</span>
            <KitInput
              v-model="editor.draft.file"
              placeholder="journal (empty = dated journal file)" />
          </label>
          <!-- the same-chat choice rides the new-session deliver alone: the other deliver
            kinds keep their own session rule, so the choice is hidden there and saved as
            off. -->
          <div
            v-if="editor.draft.deliver === 'new-session'"
            class="cron-editor-field">
            <span>chat</span>
            <SegmentedControl
              class="cron-chat"
              label="chat"
              :model-value="editor.draft.sameSession ? 'same' : 'new'"
              :options="CHAT_OPTIONS"
              @update:model-value="setEditorChat" />
          </div>
          <label class="cron-editor-field">
            <span>max turns</span>
            <KitNumber
              v-model="editor.draft.maxTurns"
              :min="1"
              placeholder="empty = the agent's own cap" />
          </label>
          <!--
            agent and model are SUGGESTIONS fields: picking is the fast path, typing stays
            legal (a job may reference an agent home or a model that no longer exists), and
            an EMPTY field is the inheritance chain - agent from main, model from the
            agent's own.
          -->
          <div
            v-for="f in COMBO_FIELDS"
            :key="f.field"
            class="cron-editor-field">
            <div class="cron-field-head">
              <span>{{ f.label }}</span>
              <span
                v-if="chainOf(f.field).inherited"
                class="cron-inherited-chip"
                :class="{ blocked: chainOf(f.field).blocked }"
                :title="chainOf(f.field).note">inherited</span>
            </div>
            <div class="cron-combo">
              <KitAutocomplete
                v-model="editor.draft[f.field]"
                class="cron-combo-input"
                :aria-label="f.label"
                :placeholder="f.placeholder"
                :items="fieldOptions(f.field)"
                :empty-text="optionStatus(f.field)"
                open-on-focus />
            </div>
            <p
              v-if="chainOf(f.field).inherited"
              class="cron-field-note cron-chain-note"
              :class="{ blocked: chainOf(f.field).blocked }">
              {{ chainOf(f.field).note }}
            </p>
            <p
              v-if="unknownNote(f.field)"
              class="cron-field-note">{{ unknownNote(f.field) }}</p>
          </div>
          <div class="cron-editor-field cron-editor-wide">
            <span>skills</span>
            <div
              class="cron-skills"
              :class="{ open: skillsOpen }">
              <div
                class="cron-skills-control"
                role="button"
                tabindex="0"
                aria-haspopup="listbox"
                :aria-expanded="skillsOpen"
                aria-label="choose skills"
                @click="toggleSkillsPanel"
                @keydown.enter.prevent="toggleSkillsPanel"
                @keydown.space.prevent="toggleSkillsPanel">
                <span
                  v-if="!skillChips.length"
                  class="cron-skills-placeholder">choose skills</span>
                <BandButton
                  v-for="s in skillChips"
                  :key="s"
                  class="cron-skill-chip"
                  :label="`remove skill ${s}`"
                  @click.stop="removeSkill(s)">
                  {{ s }}<span
                    class="cron-skill-x"
                    aria-hidden="true">&times;</span>
                </BandButton>
                <Icon
                  class="cron-skills-caret"
                  name="chevron-down"
                  :size="11" />
              </div>
              <div
                v-if="skillsOpen"
                class="cron-skills-panel">
                <KitInput
                  v-model="skillQuery"
                  class="cron-skills-search"
                  aria-label="search skills"
                  placeholder="search skills"
                  autocomplete="off"
                  spellcheck="false" />
                <ul
                  class="cron-skills-list"
                  role="listbox"
                  aria-multiselectable="true">
                  <li
                    v-for="o in skillList"
                    :key="o.value">
                    <label
                      class="cron-skill-row"
                      :title="o.hint || o.value">
                      <KitCheckbox
                        :checked="skillChips.includes(o.value)"
                        @update:checked="toggleSkill(o.value)" />
                      <span class="cron-skill-name">{{ o.value }}</span>
                      <span
                        v-if="o.hint"
                        class="cron-skill-hint">{{ o.hint }}</span>
                    </label>
                  </li>
                  <li
                    v-if="!skillList.length"
                    class="cron-combo-empty">
                    {{ optionStatus("skills") }}
                  </li>
                </ul>
              </div>
            </div>
            <p
              v-if="skillsDropped.length"
              class="cron-field-note">
              dropped (not in the skills registry): {{ skillsDropped.join(", ") }}
            </p>
          </div>
          <label class="cron-editor-field cron-editor-wide">
            <span>prompt</span>
            <KitTextarea
              v-model="editor.draft.prompt"
              rows="4"
              placeholder="the user message the fire sends" />
          </label>
        </div>
        <p
          v-if="editor.error"
          class="cron-editor-error">{{ editor.error }}</p>
        <div class="cron-editor-actions">
          <BandButton
            class="cron-editor-btn primary"
            :label="editor.busy ? 'saving...' : 'save job'"
            :disabled="editor.busy"
            @click="commitEditor">
            {{ editor.busy ? "saving..." : "save job" }}
          </BandButton>
          <BandButton
            class="cron-editor-btn"
            label="cancel"
            :disabled="editor.busy"
            @click="cancelEditor">
            cancel
          </BandButton>
          <BandButton
            v-if="!editor.creating"
            class="cron-editor-btn danger"
            :label="editor.armedDelete ? 'confirm delete?' : 'delete job'"
            :disabled="editor.busy"
            @click="onDeleteFromEditor">
            {{ editor.armedDelete ? "confirm delete?" : "delete job" }}
          </BandButton>
        </div>
      </div>
      <p
        v-if="formError"
        class="panel-status">
        {{ formError }}
      </p>
      <p
        v-else-if="!editor"
        class="panel-status">
        loading
      </p>
    </template>
    <template v-else>
      <!-- the UNIVERSAL band: rendered BEFORE the scroll body, so scrolling never moves it. -->
      <TabBand title="Cron">
        <span
          v-if="waitingCount > 0"
          class="cron-waiting"
          role="status"
          :aria-label="`${waitingCount} cron chat${waitingCount === 1 ? '' : 's'} waiting for an answer`"
          :title="`${waitingCount} cron chat${waitingCount === 1 ? '' : 's'} waiting for an answer`">{{ waitingCount }}</span>
        <div class="band-search">
          <SearchInput
            v-model="query"
            placeholder="Search cron jobs" />
        </div>
        <BandButton
          class="band-tool"
          label="refresh cron jobs"
          title="refresh"
          icon="refresh"
          :icon-size="13"
          :disabled="refreshing"
          @click="refresh" />
        <SplitButton
          class="cron-new"
          label="New cron job"
          menu-label="New cron job options"
          text="New"
          :menu-open="newMenuOpen"
          @primary="openCronForm()"
          @menu="openNewMenu" />
      </TabBand>
      <div
        class="cron-body"
        @contextmenu="onListMenu">
        <!-- the run view: one fire's record over the listing, in this pane (a back chip
             returns to the jobs - no second surface, no second tab). -->
        <div
          v-if="openedRun"
          class="cron-run-view">
          <div class="cron-run-head">
            <BandButton
              class="cron-editor-btn cron-run-back"
              label="back to cron jobs"
              title="back to cron jobs"
              @click="closeRun">
              back
            </BandButton>
            <span class="cron-run-job">{{ openedRun.job }}</span>
          </div>
          <p
            class="cron-run-meta"
            :class="`is-${runStatusOf(openedRun)}`">
            {{ runHeadline(openedRun) }}
          </p>
          <p
            v-if="runTruncatedNote(openedRun)"
            class="cron-field-note">{{ runTruncatedNote(openedRun) }}</p>
          <pre class="cron-run-output">{{ runOutputText(openedRun) }}</pre>
        </div>
        <p
          v-else-if="error"
          class="panel-status">
          {{ error }}
        </p>
        <p
          v-else-if="!loaded"
          class="panel-status">
          loading
        </p>
        <ul
          v-else-if="filteredJobs.length"
          class="cron-jobs">
        <li
          v-for="j in filteredJobs"
          :key="cronKeyOf(j)"
          class="cron-row reg-row"
          :class="{ disabled: !j.enabled }"
          @contextmenu="onRowMenu($event, j)">
          <div class="cron-head reg-row-head">
            <!-- the runs expander: the row's leading arrow, in the registry lead slot the
                 Chats row's expander uses. One click opens the job's recent fires. -->
            <BandButton
              class="band-tool cron-runs-ctrl reg-row-lead"
              :label="`${expanded === cronKeyOf(j) ? 'hide' : 'show'} runs for ${j.name}`"
              :title="`${expanded === cronKeyOf(j) ? 'hide' : 'show'} runs for ${j.name}`"
              :aria-expanded="expanded === cronKeyOf(j)"
              @click.stop="toggleRuns(j)">
              <Icon
                name="chevron-down"
                :size="12"
                :class="{ 'cron-caret-open': expanded === cronKeyOf(j) }" />
            </BandButton>
            <div class="reg-row-main">
              <span class="cron-name reg-row-name">
                <i
                  class="cron-dot"
                  :class="[`cron-dot-${cronDotOf(j)}`, { live: cronDotLive(j) }]"
                  :title="cronDotLabel(j)"
                  :aria-label="cronDotLabel(j)"
                  role="img"></i>{{ j.name }}</span>
              <span class="reg-row-sub">
                <span class="cron-meta reg-row-sub-text">
                  {{ cadenceOf(j) }}<template v-if="j.next"> - next {{ shortTime(j.next) }}</template>{{ jobMeta(j) }}
                </span>
                <span
                  class="cron-result"
                  :class="`is-${cronRowState(j)}`"
                  :title="triggerLine(j)">{{ triggerLine(j) }}</span>
              </span>
            </div>
            <BandButton
              v-if="editableOf(j)"
              class="band-tool cron-edit-ctrl"
              :label="`edit cron job ${j.name}`"
              :title="`edit cron job ${j.name}`"
              icon="pencil"
              :icon-size="13"
              @click="openCronForm(j.name)" />
            <TogglePill
              class="cron-toggle reg-row-ctrl"
              :state="j.enabled"
              :disabled="busy !== null"
              :label="`${j.enabled ? 'disable' : 'enable'} ${j.name}`"
              @click="onToggle(j)" />
          </div>
          <!-- the job's recent fires: one row per record, newest first. A click opens the
               record in this pane's run view (no new surface). -->
          <ul
            v-if="expanded === cronKeyOf(j)"
            class="cron-runs">
            <li
              v-if="runsError(cronKeyOf(j))"
              class="cron-runs-note">{{ runsError(cronKeyOf(j)) }}</li>
            <li
              v-else-if="runsLoading(cronKeyOf(j)) && !runsOf(cronKeyOf(j)).length"
              class="cron-runs-note">loading runs</li>
            <li
              v-else-if="!runsOf(cronKeyOf(j)).length"
              class="cron-runs-note">no fires recorded yet</li>
            <li
              v-for="run in runsOf(cronKeyOf(j))"
              :key="run.id">
              <button
                type="button"
                class="cron-run-row"
                :aria-label="`open run ${runTimeLabel(run.started)} of ${j.name}`"
                @click="openRun(j, run.id)">
                <i
                  class="cron-dot"
                  :class="[`cron-dot-${runStatusOf(run)}`, { live: runStatusOf(run) === 'running' }]"
                  aria-hidden="true"></i>
                <span class="cron-run-time">{{ runTimeLabel(run.started) }}</span>
                <span
                  v-if="runStatusOf(run) !== 'running'"
                  class="cron-run-dur">{{ runDurationLabel(run.duration_ms) }}</span>
                <span
                  v-if="run.error"
                  class="cron-run-note"
                  :title="run.error">{{ run.error }}</span>
                <span
                  v-else-if="run.manual"
                  class="cron-run-note">manual</span>
              </button>
            </li>
          </ul>
        </li>
        </ul>
        <!-- the row anatomy law: the filter HIDES rows, it never changes their shape. -->
        <p
          v-else-if="query.trim()"
          class="panel-status">
          no matching jobs
        </p>
        <div
          v-else
          class="cron-empty">
          <Icon
            class="cron-empty-icon"
            name="cron"
            :size="20" />
          <p class="cron-empty-text">{{ CRON_EMPTY_TEXT }}</p>
          <p class="cron-empty-hint">{{ CRON_EMPTY_HINT }}</p>
        </div>
      </div>
    </template>
  </section>
</template>

<script setup lang="ts">
  import { computed, onBeforeUnmount, onMounted, ref } from "vue";
  import BandButton from "~/components/ui/BandButton.vue";
  import KitAutocomplete from "~/components/ui/KitAutocomplete.vue";
  import KitCheckbox from "~/components/ui/KitCheckbox.vue";
  import KitInput from "~/components/ui/KitInput.vue";
  import KitNumber from "~/components/ui/KitNumber.vue";
  import KitSelect from "~/components/ui/KitSelect.vue";
  import KitTextarea from "~/components/ui/KitTextarea.vue";
  import SegmentedControl from "~/components/ui/SegmentedControl.vue";
  import SplitButton from "~/components/ui/SplitButton.vue";
  import { isNarrowWidth } from "./narrow";
  import { contextMenuOpen, openContextMenu } from "~/composables/contextMenu";
  import { openConfigDocument } from "~/composables/configDocument";
  import { waitingCronChats } from "./waiting";
  import { cronEmptyMenuItems, cronMenuItems } from "./cronMenu";
  // the empty-state copy lives in its own PURE module.
  import { CRON_EMPTY_HINT, CRON_EMPTY_TEXT } from "./emptyState";
  import {
    cronKeyOf,
    setCronJobEnabled,
    stopCronRun,
    type CronJobWire,
  } from "./toggle";
  import { triggerJob, triggerLine } from "./settingsTrigger";
  import { cronDotLabel, cronDotLive, cronDotOf, cronRowState } from "./statusDot";
  import {
    JOBS_VIEW,
    openRunView,
    runDurationLabel,
    runHeadline,
    runOutputText,
    runStatusOf,
    runsUrl,
    runTimeLabel,
    runTruncatedNote,
    runUrl,
    type CronRunDetail,
    type CronRunSummary,
    type CronView,
  } from "./runs";
  import { filterCronJobs } from "./search";
  import {
    CRON_FORM_CLOSE_EVENT,
    CRON_FORM_OPEN_EVENT,
    CRONS_CHANGED_EVENT,
    DELIVER_TARGETS,
    agentChain,
    cadenceOf,
    deleteCronJob,
    draftOf,
    editableOf,
    emptyDraft,
    fetchAgentOptions,
    fetchModelOptions,
    fetchSkillOptions,
    filterFieldOptions,
    jobMeta,
    mainAgentOf,
    modelChain,
    optionKnown,
    parseSkills,
    saveCronJob,
    skillsVoice,
    strictSkills,
    validateDraft,
    withSkill,
    withoutSkill,
    type ChainDraft,
    type ChainValue,
    type FieldOption,
    type JobDraft,
    type ModelCatalog,
  } from "./edit";

  // the pane's two faces: the list mounts with no formJob prop, the job form pane mounts
  // with it ("" = create, a name = edit that job). The component instance is the same, so
  // the pane carries no second state tree.
  const props = defineProps<{ formJob?: string }>();
  const formMode = computed(() => props.formJob !== undefined);
  const formName = computed(() => props.formJob ?? "");
  const formError = ref("");

  /** the door the band's New button, the caret's row and a job row's edit action ride: the
   *  shell opens the cron form pane in the second split pane (the empty name = create). */
  function openCronForm(name = ""): void {
    window.dispatchEvent(new CustomEvent(CRON_FORM_OPEN_EVENT, { detail: { name } }));
  }

  // the New button's caret: the tab's one create row, in the kit's menu under the caret.
  const newMenuOpen = computed(() => contextMenuOpen.value);
  function openNewMenu(ev?: MouseEvent): void {
    const el = (ev?.currentTarget as HTMLElement | null) ?? null;
    let x = 0;
    let y = 0;
    if (el && typeof el.getBoundingClientRect === "function") {
      const rect = el.getBoundingClientRect();
      x = rect.left;
      y = rect.bottom + 4;
    }
    openContextMenu(x, y, cronEmptyMenuItems({ newJob: () => openCronForm() }));
  }

  /** a save, a delete or a cancel closes its own pane so the list is what stands again. */
  function closeFormPane(): void {
    window.dispatchEvent(
      new CustomEvent(CRON_FORM_CLOSE_EVENT, { detail: { name: formName.value } }),
    );
  }

  /** a saved or deleted job asks a mounted Crons list to reload (another instance). */
  function announceCronsChanged(): void {
    window.dispatchEvent(new CustomEvent(CRONS_CHANGED_EVENT));
  }

  const jobs = ref<(CronJobWire & { kind?: string; minutes?: number; deliver?: string; model?: string; file?: string })[]>([]);
  const loaded = ref(false);
  const error = ref("");

  // output viewing: the expanded job row's recent fires and the pane's run view. One
  // view at a time - the pane's own detail, never a new surface.
  const expanded = ref("");
  const runView = ref<CronView>(JOBS_VIEW);
  type RunsState = { loading: boolean; error: string; runs: CronRunSummary[] };
  const runsByJob = ref<Record<string, RunsState>>({});

  const openedRun = computed<CronRunDetail | null>(() =>
    runView.value.kind === "run" ? runView.value.run : null,
  );

  function runsOf(key: string): CronRunSummary[] {
    return runsByJob.value[key]?.runs ?? [];
  }
  function runsLoading(key: string): boolean {
    return runsByJob.value[key]?.loading ?? false;
  }
  function runsError(key: string): string {
    return runsByJob.value[key]?.error ?? "";
  }

  // loadRuns reads one job's records. A failed read degrades THIS row's list, never the
  // console; the previous rows stay on screen while a refresh is in flight.
  async function loadRuns(key: string): Promise<void> {
    const previous = runsByJob.value[key];
    runsByJob.value[key] = { loading: true, error: "", runs: previous?.runs ?? [] };
    try {
      const res = await fetch(runsUrl(key));
      if (!res.ok) throw new Error(`GET /cron/runs: ${res.status}`);
      const body = (await res.json()) as { job: string; runs: CronRunSummary[] };
      runsByJob.value[key] = { loading: false, error: "", runs: body.runs ?? [] };
    } catch (e) {
      runsByJob.value[key] = {
        loading: false,
        error: e instanceof Error ? e.message : String(e),
        runs: [],
      };
    }
  }

  function toggleRuns(j: CronJobWire): void {
    const key = cronKeyOf(j);
    if (expanded.value === key) {
      expanded.value = "";
      return;
    }
    expanded.value = key;
    void loadRuns(key);
  }

  // openRun is the row -> pane step: the record route's answer becomes the pane's view.
  async function openRun(j: CronJobWire, id: string): Promise<void> {
    const key = cronKeyOf(j);
    try {
      const res = await fetch(runUrl(key, id));
      if (!res.ok) throw new Error(`GET /cron/run: ${res.status}`);
      const detail = (await res.json()) as CronRunDetail;
      runView.value = openRunView(key, detail);
      error.value = "";
    } catch (e) {
      error.value = e instanceof Error ? e.message : String(e);
    }
  }

  function closeRun(): void {
    runView.value = JOBS_VIEW;
  }

  // the in-band search - CLIENT-SIDE on the loaded listing.
  const query = ref("");
  const filteredJobs = computed(() => filterCronJobs(jobs.value, query.value));

  const refreshing = ref(false);

  // the small number on the panel: cron chats whose pending question/approval card waits
  // for the operator. It disappears when no chat waits. Module UI reads the wire directly
  // (no shell composable import).
  const waitingCount = ref(0);
  let waitingTimer: ReturnType<typeof setInterval> | undefined;
  async function loadWaiting(): Promise<void> {
    try {
      const [cardsRes, sessionsRes] = await Promise.all([
        fetch("/verdicts"),
        fetch("/sessions?archived=include"),
      ]);
      const cards = cardsRes.ok
        ? (((await cardsRes.json()) as { cards?: { session_id?: string }[] }).cards ?? [])
        : [];
      const sessions = sessionsRes.ok
        ? ((await sessionsRes.json()) as { id?: string; label?: string }[])
        : [];
      waitingCount.value = waitingCronChats(
        Array.isArray(cards) ? (cards as { session_id: string }[]) : [],
        Array.isArray(sessions) ? (sessions as { id: string; label?: string }[]) : [],
      );
    } catch {
      // a failed read keeps the last known count; the panel itself stands
    }
  }

  const editor = ref<{
    creating: boolean;
    draft: JobDraft;
    error: string;
    busy: boolean;
    armedDelete: boolean;
  } | null>(null);
  // editorSeq invalidates an in-flight options callback when the open editor changes.
  let editorSeq = 0;

  // each option source loads once per mount (re-armed on a failed answer); a source that
  // is down degrades its ONE control, never the edit.
  type ComboField = "agent" | "model";

  const agentOptions = ref<FieldOption[]>([]);
  const modelOptions = ref<FieldOption[]>([]);
  const skillOptions = ref<FieldOption[]>([]);
  // the model this omega RUNS (GET /models' `current`); empty when the catalog never
  // answered, so the chain names the source without inventing a value.
  const modelCurrent = ref("");
  const optionErrors = ref<Record<"agent" | "model" | "skills", string>>({
    agent: "",
    model: "",
    skills: "",
  });
  const optionsReady = ref(false);
  let optionsInflight: Promise<void> | null = null;

  function applySource(
    settled: PromiseSettledResult<FieldOption[]>,
    target: typeof agentOptions,
    key: "agent" | "model" | "skills",
  ): boolean {
    if (settled.status === "fulfilled") {
      target.value = settled.value;
      optionErrors.value[key] = "";
      return true;
    }
    target.value = [];
    const reason = settled.reason;
    optionErrors.value[key] =
      reason instanceof Error ? reason.message : String(reason);
    return false;
  }

  function applyModelSource(settled: PromiseSettledResult<ModelCatalog>): boolean {
    if (settled.status === "fulfilled") {
      modelOptions.value = settled.value.options;
      modelCurrent.value = settled.value.current;
      optionErrors.value.model = "";
      return true;
    }
    modelOptions.value = [];
    modelCurrent.value = "";
    const reason = settled.reason;
    optionErrors.value.model =
      reason instanceof Error ? reason.message : String(reason);
    return false;
  }

  function ensureOptions(): Promise<void> {
    if (optionsInflight) return optionsInflight;
    if (optionsReady.value) return Promise.resolve();
    optionsInflight = Promise.allSettled([
      fetchAgentOptions(),
      fetchModelOptions(),
      fetchSkillOptions(),
    ])
      .then(([agents, models, skills]) => {
        const all =
          applySource(agents, agentOptions, "agent") &&
          applyModelSource(models) &&
          applySource(skills, skillOptions, "skills");
        optionsReady.value = all;
      })
      .finally(() => {
        optionsInflight = null;
      });
    return optionsInflight;
  }

  // one open control at a time; the typed text IS the field's value, so picking is only a
  // shortcut and a value the registry does not list still saves.
  const COMBO_FIELDS: { field: ComboField; label: string; placeholder: string }[] = [
    { field: "agent", label: "agent", placeholder: "the main agent" },
    {
      field: "model",
      label: "model",
      placeholder: "the agent's model",
    },
  ];

  // the two list knobs' rows (the values and labels the wire names)
  const KIND_OPTIONS = [
    { value: "cron", label: "cron (5-field)" },
    { value: "interval", label: "interval" },
  ];
  const DELIVER_OPTIONS = DELIVER_TARGETS.map((t) => ({ value: t, label: t }));
  // the new-session deliver's chat choice: a new chat for each fire, or one chat the job
  // keeps across its fires.
  const CHAT_OPTIONS = [
    { value: "new", label: "new chat each fire" },
    { value: "same", label: "same chat" },
  ];

  // the two segmented picks write the draft through typed setters: the wire vocabulary
  // stays the closed list, so a stray value can never enter the draft.
  function setEditorKind(value: string): void {
    if (!editor.value) return;
    editor.value.draft.kind = value === "interval" ? "interval" : "cron";
  }
  function setEditorDeliver(value: string): void {
    if (!editor.value) return;
    if ((DELIVER_TARGETS as readonly string[]).includes(value)) editor.value.draft.deliver = value;
  }
  function setEditorChat(value: string): void {
    if (!editor.value) return;
    editor.value.draft.sameSession = value === "same";
  }

  // the suggestions' rows: the whole registry, filtered by the suggestions field itself.
  function fieldOptions(field: ComboField): FieldOption[] {
    return field === "agent" ? agentOptions.value : modelOptions.value;
  }

  function optionStatus(field: "agent" | "model" | "skills"): string {
    const err = optionErrors.value[field];
    if (err) {
      return field === "skills"
        ? `${err} - skill names come from the registry`
        : `${err} - type it instead`;
    }
    return "no match";
  }

  // free text is legal here, so a typed value the registry does not list is noted without
  // blocking the save.
  function unknownNote(field: ComboField): string {
    if (!editor.value || optionErrors.value[field]) return "";
    const value = (
      field === "agent" ? editor.value.draft.agent : editor.value.draft.model
    ).trim();
    const options = field === "agent" ? agentOptions.value : modelOptions.value;
    if (value === "" || options.length === 0) return "";
    if (optionKnown(options, value)) return "";
    return "not in the registry - kept as typed";
  }

  // the inheritance chain: one mechanism for both combo surfaces.
  const CHAIN_IDLE: ChainValue = {
    inherited: false,
    value: "",
    source: "",
    note: "",
    blocked: false,
  };

  function chainOf(field: ComboField): ChainValue {
    const draft = editor.value?.draft;
    if (!draft) return CHAIN_IDLE;
    const chain: ChainDraft = {
      agent: draft.agent,
      model: draft.model,
      deliver: draft.deliver,
    };
    return field === "agent"
      ? agentChain(chain, agentOptions.value)
      : modelChain(chain, agentOptions.value, modelCurrent.value);
  }

  // STRICT: a job's pinned skill the registry cannot serve is dropped from the draft and
  // NAMED on screen - visible, never silent.
  const skillsOpen = ref(false);
  const skillQuery = ref("");
  const skillsDropped = ref<string[]>([]);

  const skillChips = computed(() =>
    parseSkills(editor.value?.draft.skills ?? ""),
  );
  const skillList = computed(() =>
    filterFieldOptions(skillOptions.value, skillQuery.value),
  );

  function toggleSkillsPanel() {
    skillsOpen.value = !skillsOpen.value;
    if (skillsOpen.value) skillQuery.value = "";
  }

  function setChips(next: string[]) {
    if (!editor.value) return;
    editor.value.draft.skills = skillsVoice(next);
  }

  function toggleSkill(name: string) {
    const chips = skillChips.value;
    setChips(
      chips.includes(name)
        ? withoutSkill(chips, name)
        : withSkill(chips, name),
    );
  }

  function removeSkill(name: string) {
    setChips(withoutSkill(skillChips.value, name));
  }

  // runs once the registry answers, so a strict load never races the fetch; an unanswered
  // registry leaves the value exactly as loaded.
  function applyStrictSkills() {
    if (!editor.value || optionErrors.value.skills) return;
    const chips = parseSkills(editor.value.draft.skills);
    if (chips.length === 0) {
      skillsDropped.value = [];
      return;
    }
    const { kept, dropped } = strictSkills(chips, skillOptions.value);
    skillsDropped.value = dropped;
    if (dropped.length) editor.value.draft.skills = skillsVoice(kept);
  }

  // the form pane's load: the create draft (empty) or the job's own row re-read from the
  // listing, pre-filled. The options load once behind it; a strict-skills callback must
  // land on THIS editor only - a sequence token, not an object identity (editor is a ref,
  // so its value is a reactive PROXY, never ===).
  async function loadForm(): Promise<void> {
    formError.value = "";
    editorSeq += 1;
    const token = editorSeq;
    skillsOpen.value = false;
    skillsDropped.value = [];
    try {
      if (formName.value) {
        const res = await fetch("/cron/jobs");
        if (!res.ok) throw new Error(`GET /cron/jobs: ${res.status}`);
        const rows = (await res.json()) as (CronJobWire & {
          kind?: string;
          minutes?: number;
          deliver?: string;
          model?: string;
          file?: string;
        })[];
        const row = rows.find((j) => j.name === formName.value);
        if (!row) throw new Error(`no cron job named "${formName.value}"`);
        editor.value = {
          creating: false,
          draft: draftOf(row),
          error: "",
          busy: false,
          armedDelete: false,
        };
      } else {
        editor.value = {
          creating: true,
          draft: emptyDraft(),
          error: "",
          busy: false,
          armedDelete: false,
        };
      }
    } catch (e) {
      formError.value = e instanceof Error ? e.message : String(e);
      return;
    }
    await ensureOptions();
    if (editorSeq === token) applyStrictSkills();
  }

  function cancelEditor() {
    editor.value = null;
    skillsOpen.value = false;
    skillsDropped.value = [];
    closeFormPane();
  }

  async function commitEditor() {
    if (!editor.value || editor.value.busy) return;
    // the chain's law needs the roster's main agent (a wake may not lean on it).
    const msg = validateDraft(
      editor.value.draft,
      mainAgentOf(agentOptions.value),
    );
    if (msg) {
      editor.value.error = msg;
      return;
    }
    editor.value.busy = true;
    editor.value.error = "";
    try {
      jobs.value = await saveCronJob(editor.value.draft, editor.value.creating);
      editor.value = null;
      error.value = "";
      announceCronsChanged();
      closeFormPane();
    } catch (e) {
      if (editor.value) {
        editor.value.error = e instanceof Error ? e.message : String(e);
        editor.value.busy = false;
      }
    }
  }

  async function onDeleteFromEditor() {
    if (!editor.value || editor.value.busy) return;
    if (!editor.value.armedDelete) {
      editor.value.armedDelete = true; // two-step: the delete guard
      return;
    }
    editor.value.busy = true;
    try {
      if (editor.value.draft.name) {
        jobs.value = await deleteCronJob(editor.value.draft.name);
      }
      editor.value = null;
      error.value = "";
      announceCronsChanged();
      closeFormPane();
    } catch (e) {
      if (editor.value) {
        editor.value.error = e instanceof Error ? e.message : String(e);
        editor.value.busy = false;
        editor.value.armedDelete = false;
      }
    }
  }

  async function load(): Promise<void> {
    const res = await fetch("/cron/jobs");
    if (!res.ok) throw new Error(`GET /cron/jobs: ${res.status}`);
    jobs.value = (await res.json()) as CronJobWire[];
  }

  async function refresh(): Promise<void> {
    if (refreshing.value) return;
    refreshing.value = true;
    try {
      await load();
      void loadWaiting();
      // the records are server truth: a refresh re-reads the expanded row's list too.
      runsByJob.value = {};
      if (expanded.value) void loadRuns(expanded.value);
      error.value = "";
    } catch (e) {
      error.value = e instanceof Error ? e.message : String(e);
    } finally {
      refreshing.value = false;
    }
  }

  // one click commits; busy holds the committing key so a stacked double-click cannot
  // overlap writes.
  const busy = ref<string | null>(null);

  function onToggle(j: CronJobWire) {
    if (busy.value !== null) return;
    apply(j);
  }

  // the row's right-click: Edit cron job opens the job's form pane, Run now is the
  // settings section's own instant trigger (one fire, no confirmation), Edit as yaml opens
  // the crons.yaml tab through the ONE config-document door, Pause/Resume IS the pill and
  // Delete opens the job's form pane, where the pane's own armed confirm guards the delete.
  function onRowMenu(e: MouseEvent, j: CronJobWire) {
    e.preventDefault();
    void openContextMenu(
      e.clientX,
      e.clientY,
      cronMenuItems(j, {
        editJob: () => openCronForm(j.name),
        runNow: () => void applyRun(j, triggerJob),
        stopRun: () => void applyRun(j, (job) => stopCronRun(cronKeyOf(job))),
        editYaml: () => openConfigDocument("cron"),
        toggle: () => onToggle(j),
        remove: () => openCronForm(j.name),
      }),
    );
  }

  // the empty space's right-click: off every row and control, one create row opens the
  // job form pane (the New button's door).
  function onListMenu(e: MouseEvent) {
    const target = e.target as Element | null;
    if (target?.closest?.(".cron-row, .cron-run-view, button, input, select, textarea, a")) return;
    e.preventDefault();
    void openContextMenu(
      e.clientX,
      e.clientY,
      cronEmptyMenuItems({ newJob: () => openCronForm() }),
    );
  }

  // applyRun commits one run-control verb and paints the fresh job set, then keeps the
  // live mark honest: while any fire is in flight the console re-reads on a short ladder,
  // so Stop run appears and disappears with the fire itself (never a stale row).
  let runPollTimer: ReturnType<typeof setTimeout> | undefined;
  function pollRunning(): void {
    if (runPollTimer) clearTimeout(runPollTimer);
    runPollTimer = undefined;
    if (!jobs.value.some((j) => j.running)) return;
    runPollTimer = setTimeout(async () => {
      runPollTimer = undefined;
      try {
        await load();
      } catch {
        return;
      }
      // a fire that just ended lands its record: the expanded row re-reads it here.
      if (expanded.value) void loadRuns(expanded.value);
      pollRunning();
    }, 2000);
  }
  onBeforeUnmount(() => {
    if (runPollTimer) clearTimeout(runPollTimer);
    if (waitingTimer) clearInterval(waitingTimer);
  });

  async function applyRun(
    j: CronJobWire,
    act: (job: CronJobWire) => Promise<CronJobWire[]>,
  ): Promise<void> {
    if (busy.value !== null) return;
    busy.value = cronKeyOf(j);
    try {
      jobs.value = await act(j);
      error.value = "";
      pollRunning();
    } catch (e) {
      error.value = e instanceof Error ? e.message : String(e);
    } finally {
      busy.value = null;
    }
  }

  async function apply(j: CronJobWire) {
    const target = !j.enabled;
    busy.value = cronKeyOf(j);
    try {
      jobs.value = await setCronJobEnabled(cronKeyOf(j), target);
      error.value = "";
    } catch (e) {
      error.value = e instanceof Error ? e.message : String(e);
    } finally {
      busy.value = null;
    }
  }

  // the module-UI narrow recipe: this component measures itself, then flips the flag.
  const rootEl = ref<HTMLElement | null>(null);
  const narrow = ref(false);
  let resizeObs: ResizeObserver | null = null;
  onMounted(() => {
    if (typeof ResizeObserver === "undefined" || !rootEl.value) return;
    // rAF deferred: the flip changes the observed layout, so the callback must not
    // mutate this frame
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
    // mount measures NOW: an in-place remount produces no resize entry, so the class
    // cannot wait for a width change
    narrow.value = isNarrowWidth(Math.round(rootEl.value.getBoundingClientRect().width));
  });
  onBeforeUnmount(() => {
    resizeObs?.disconnect();
    resizeObs = null;
  });

  function shortTime(rfc3339: string): string {
    const t = new Date(rfc3339);
    if (Number.isNaN(t.getTime())) return rfc3339;
    const pad = (n: number) => String(n).padStart(2, "0");
    return `${pad(t.getMonth() + 1)}/${pad(t.getDate())} ${pad(t.getHours())}:${pad(t.getMinutes())}`;
  }

  onMounted(async () => {
    if (formMode.value) {
      void loadForm();
      return;
    }
    try {
      await load();
    } catch (e) {
      error.value = e instanceof Error ? e.message : String(e);
    }
    loaded.value = true;
    // a panel opened onto a fire already in flight keeps the live mark (and the quiet
    // mark's age) honest without a manual refresh.
    pollRunning();
    void loadWaiting();
    waitingTimer = setInterval(() => void loadWaiting(), 5000);
  });

  // a save or a delete in the form pane asks the mounted list to reload (another instance
  // of this component); the list face never listens on itself.
  function onCronsChanged(): void {
    if (!formMode.value) void refresh();
  }
  onMounted(() => {
    if (typeof window !== "undefined")
      window.addEventListener(CRONS_CHANGED_EVENT, onCronsChanged);
  });
  onBeforeUnmount(() => {
    if (typeof window !== "undefined")
      window.removeEventListener(CRONS_CHANGED_EVENT, onCronsChanged);
  });
</script>

<style scoped>
  .cron-list {
    flex: 1;
    min-height: 0;
    min-width: 0;
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }
  .cron-body {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    overflow-x: hidden;
    padding: 4px 12px 14px;
    display: flex;
    flex-direction: column;
    box-sizing: border-box;
  }
  .panel-status {
    margin: 0;
    font-size: 11px;
    opacity: 0.6;
  }
  .cron-empty {
    flex: 1;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 2px;
    padding: 24px 12px;
    text-align: center;
  }
  .cron-empty-icon {
    color: var(--text-dim, #8a8a92);
    opacity: 0.8;
    margin-bottom: 6px;
  }
  .cron-empty-text {
    margin: 0;
    font-size: 12.5px;
    opacity: 0.75;
  }
  .cron-empty-hint {
    margin: 2px 0 0;
    font-size: 11px;
    color: var(--text-dim, #8a8a92);
  }
  .cron-jobs {
    list-style: none;
    margin: 0;
    padding: 0;
  }
  /* the New split button holds its own width at the band's right end. */
  .cron-new {
    flex: none;
  }
  /* rows lift under the mouse as Chats rows do; the 4px side padding matches theirs so the
     leading arrow stands at the same x in both tabs, and the hairline fades under the chip. */
  .cron-row {
    border-radius: var(--r-card);
    padding: var(--row-pad) 4px;
    transition: background-color 0.12s ease;
  }
  .cron-row:hover {
    background: var(--z1-raised);
    border-bottom-color: transparent;
  }
  .cron-row:has(+ .cron-row:hover) {
    border-bottom-color: transparent;
  }
  /* the narrow registry rhythm: the row chip's own padding above would win the cascade
     over `.narrow .reg-row` at equal specificity, so the narrow width is scoped here - the
     4px vertical rhythm returns and the 4px side inset keeps the leading arrow aligned. */
  .cron-list.narrow .cron-row {
    padding: 4px 4px;
  }
  /* the 4px lead gap (with the row's 4px inset) puts the runs arrow and the name at the x
     the Chats row uses: 4 + 16 + 4 = 24 from the row's left edge. */
  .cron-head {
    gap: 4px;
  }
  .cron-waiting {
    flex: none;
    min-width: 16px;
    padding: 0 4px;
    border-radius: var(--r-chip);
    background: var(--accent);
    color: var(--z0);
    font-size: 10px;
    line-height: 16px;
    text-align: center;
  }
  /* the job editor panel: in the form pane it IS the pane's whole face and scrolls with
     it; the list face never renders it. */
  .cron-editor {
    padding: 8px 12px;
    border-bottom: 1px solid var(--border, rgba(128, 128, 128, 0.25));
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  /* the form pane: the band and body rules do not apply - the editor fills the pane. */
  .cron-list.cron-formpane {
    display: block;
    overflow-y: auto;
    overflow-x: hidden;
    padding: 0 0 14px;
  }
  .cron-list.cron-formpane .cron-editor {
    border-bottom: none;
  }
  .cron-editor-title {
    margin: 0;
    font-size: 12px;
    font-weight: 600;
    opacity: 0.85;
  }
  .cron-editor-grid {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 6px 10px;
  }
  .cron-editor-field {
    display: flex;
    flex-direction: column;
    gap: 2px;
    min-width: 0;
    font-size: 11px;
  }
  .cron-editor-field.wide,
  .cron-editor-field.cron-editor-wide {
    grid-column: 1 / -1;
  }
  .cron-editor-field > span,
  .cron-field-head > span {
    opacity: 0.6;
  }
  .cron-editor-field input,
  .cron-editor-field select,
  .cron-editor-field textarea,
  .cron-editor-field .model-chip {
    font: inherit;
    color: inherit;
    background: var(--bg-elev, rgba(128, 128, 128, 0.08));
    border: 1px solid var(--border, rgba(128, 128, 128, 0.25));
    border-radius: 4px;
    padding: 3px 6px;
    min-width: 0;
    box-sizing: border-box;
  }
  .cron-editor-field textarea {
    font-family: var(--mono, monospace);
    resize: vertical;
  }
  .cron-editor-error {
    margin: 0;
    font-size: 11px;
    color: var(--danger, #e5484d);
  }
  .cron-editor-actions {
    display: flex;
    gap: 6px;
    align-items: center;
  }
  .cron-editor-btn {
    font: inherit;
    font-size: 11px;
    color: inherit;
    background: none;
    border: 1px solid var(--border, rgba(128, 128, 128, 0.25));
    border-radius: 4px;
    padding: 3px 10px;
    cursor: pointer;
  }
  .cron-editor-btn:hover:not(:disabled):not([aria-disabled="true"]) {
    background: none;
    color: inherit;
    border-color: var(--text, currentColor);
  }
  .cron-editor-btn.primary {
    background: var(--bg-elev, rgba(128, 128, 128, 0.12));
  }
  .cron-editor-btn.primary:hover:not(:disabled):not([aria-disabled="true"]) {
    background: var(--z2);
    color: var(--text);
  }
  .cron-editor-btn.danger {
    --band-tool-tone: var(--danger, currentColor);
    color: var(--danger, #e5484d);
  }
  .cron-editor-btn.danger:hover:not(:disabled):not([aria-disabled="true"]) {
    color: var(--danger, currentColor);
  }
  .cron-editor-btn[aria-disabled="true"] {
    opacity: 0.5;
    cursor: default;
  }
  .cron-edit-ctrl {
    margin-right: 2px;
    flex: none;
    align-self: flex-start;
  }
  .cron-row.disabled {
    opacity: 0.5;
  }
  .cron-meta {
    font-family: var(--mono, monospace);
  }
  /* the result line caps itself: an error note runs to kilobytes, the row stays a row */
  .cron-result {
    flex: 0 1 auto;
    min-width: 0;
    max-width: 55%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-family: var(--mono, monospace);
  }
  .cron-result.is-ok {
    color: var(--ok);
  }
  .cron-result.is-error {
    color: var(--err);
  }
  /* a quiet fire: the row's own state word, painted the same orange as the dot */
  .cron-result.is-stale {
    color: var(--warn);
  }
  /* the runs expander: the row's leading arrow (the registry row's lead slot), flipped while
     the list is open. */
  .cron-runs-ctrl {
    flex: none;
    align-self: flex-start;
    align-items: center;
    width: 16px;
    padding: 0;
  }
  .cron-runs-ctrl .cron-caret-open {
    transform: rotate(180deg);
  }
  /* the expanded job's recent fires: one button per record, the row vocabulary reused
     (the same dot colors, the console's mono stamps). */
  .cron-runs {
    list-style: none;
    margin: 0;
    padding: 1px 0 6px 12px;
    display: flex;
    flex-direction: column;
    gap: 1px;
  }
  .cron-runs-note {
    padding: 2px 4px;
    font-size: 10.5px;
    color: var(--text-dim, #8a8a92);
  }
  .cron-run-row {
    display: flex;
    align-items: baseline;
    gap: 8px;
    width: 100%;
    min-width: 0;
    padding: 2px 4px;
    font: inherit;
    font-size: 11px;
    color: inherit;
    text-align: left;
    background: none;
    border: none;
    border-radius: 3px;
    cursor: pointer;
  }
  .cron-run-row:hover {
    background: rgba(128, 128, 128, 0.12);
  }
  .cron-run-row .cron-dot {
    margin-inline-end: 0;
  }
  .cron-run-time,
  .cron-run-dur {
    flex: none;
    font-family: var(--mono, monospace);
  }
  .cron-run-dur {
    color: var(--text-dim, #8a8a92);
  }
  .cron-run-note {
    flex: 1 1 auto;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--text-dim, #8a8a92);
  }
  /* the pane's run view: one fire's record over the listing. The body is mono - the
     output is the text the fire produced, so it reads as text. */
  .cron-run-view {
    display: flex;
    flex-direction: column;
    gap: 4px;
    min-height: 0;
  }
  .cron-run-head {
    display: flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
  }
  .cron-run-job {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-family: var(--mono, monospace);
    font-size: 11.5px;
    font-weight: 600;
  }
  .cron-run-meta {
    margin: 0;
    font-family: var(--mono, monospace);
    font-size: 11px;
    overflow-wrap: anywhere;
  }
  .cron-run-meta.is-ok {
    color: var(--ok);
  }
  .cron-run-meta.is-error {
    color: var(--err);
  }
  .cron-run-meta.is-running {
    color: var(--accent);
  }
  .cron-run-meta.is-stopped {
    color: var(--text-dim, #8a8a92);
  }
  .cron-run-output {
    margin: 0;
    padding: 6px 8px;
    font-family: var(--mono, monospace);
    font-size: 11.5px;
    line-height: 1.5;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    background: var(--bg-elev, rgba(128, 128, 128, 0.08));
    border: 1px solid var(--border, rgba(128, 128, 128, 0.25));
    border-radius: 4px;
    user-select: text;
  }
  /*
   * THE STATUS DOT: the last fire's outcome, one word per color (green ok / red error /
   * amber never fired). A live fire pulses the same dot; the color still tells the last
   * outcome, the pulse tells the present. A fire that stops reporting past the quiet
   * window turns ORANGE and stops pulsing - the one state that outranks the outcome,
   * because a wedged run is the thing the last-fire colors cannot show.
   */
  .cron-dot {
    display: inline-block;
    width: 6px;
    height: 6px;
    margin-inline-end: 6px;
    border-radius: 50%;
    vertical-align: middle;
    background: var(--text-dim, #8a8a92);
  }
  .cron-dot-ok {
    background: var(--ok);
  }
  .cron-dot-error {
    background: var(--err);
  }
  .cron-dot-never {
    background: var(--accent);
  }
  .cron-dot-running {
    background: var(--accent);
  }
  .cron-dot-stopped {
    background: var(--text-dim, #8a8a92);
  }
  .cron-dot-stale {
    background: var(--warn);
  }
  .cron-dot.live {
    animation: cron-dot-pulse 1.1s ease-in-out infinite;
  }
  @keyframes cron-dot-pulse {
    0%,
    100% {
      opacity: 1;
    }
    50% {
      opacity: 0.35;
    }
  }
  .cron-field-note {
    margin: 2px 0 0;
    font-size: 10.5px;
    color: var(--text-dim, #8a8a92);
  }
  /* the inheritance chain's visible half: `blocked` is the chain the fire can never satisfy (a wake
     leaning on the main agent, which never wakes) - the same state save.go refuses. */
  .cron-field-head {
    display: flex;
    align-items: center;
    gap: 5px;
    min-width: 0;
  }
  .cron-editor-field .cron-inherited-chip {
    flex: none;
    font-size: 9.5px;
    font-family: var(--mono, monospace);
    line-height: 1.5;
    color: var(--text-dim, #8a8a92);
    background: var(--z1-raised, rgba(128, 128, 128, 0.14));
    border: 1px solid var(--stroke, rgba(128, 128, 128, 0.25));
    border-radius: var(--r-chip, 4px);
    padding: 0 4px;
    opacity: 1;
  }
  .cron-editor-field .cron-inherited-chip.blocked {
    color: var(--danger, #e5484d);
    border-color: var(--danger, #e5484d);
  }
  .cron-chain-note.blocked {
    color: var(--danger, #e5484d);
  }
  .cron-combo {
    position: relative;
    min-width: 0;
  }
  .cron-combo input {
    width: 100%;
  }
  .cron-combo-empty {
    padding: 3px 6px;
    font-size: 10.5px;
    color: var(--text-dim, #8a8a92);
  }
  .cron-skills {
    position: relative;
  }
  .cron-skills-control {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 4px;
    min-height: 24px;
    padding: 2px 6px;
    font: inherit;
    font-size: 11px;
    color: inherit;
    background: var(--bg-elev, rgba(128, 128, 128, 0.08));
    border: 1px solid var(--border, rgba(128, 128, 128, 0.25));
    border-radius: 4px;
    cursor: pointer;
  }
  .cron-skills.open .cron-skills-control,
  .cron-skills-control:focus-visible {
    border-color: var(--accent, #e8833a);
    outline: none;
  }
  .cron-skills-placeholder {
    color: var(--text-dim, #8a8a92);
  }
  .cron-skill-chip {
    display: inline-flex;
    align-items: center;
    gap: 3px;
    min-height: 0;
    font: inherit;
    font-size: 10.5px;
    font-family: var(--mono, monospace);
    color: inherit;
    background: var(--z1-raised, rgba(128, 128, 128, 0.14));
    border: 1px solid var(--stroke, rgba(128, 128, 128, 0.25));
    border-radius: var(--r-chip, 4px);
    padding: 0 4px;
    cursor: pointer;
  }
  .cron-skill-chip:hover:not(:disabled):not([aria-disabled="true"]) {
    background: var(--z1-raised, var(--z2));
    color: inherit;
  }
  .cron-skill-x {
    opacity: 0.55;
  }
  .cron-skill-chip:hover .cron-skill-x {
    opacity: 1;
    color: var(--accent, #e8833a);
  }
  .cron-skills-caret {
    margin-left: auto;
    opacity: 0.6;
  }
  .cron-skills-panel {
    position: absolute;
    top: calc(100% + 2px);
    left: 0;
    right: 0;
    z-index: 30;
    display: flex;
    flex-direction: column;
    gap: 4px;
    padding: 6px;
    background: var(--z2, #26262a);
    border: 1px solid var(--stroke, #2e2e31);
    border-radius: var(--r-chip, 4px);
    box-shadow: var(--shadow-2, 0 8px 30px rgba(0, 0, 0, 0.5));
  }
  .cron-skills-list {
    list-style: none;
    margin: 0;
    padding: 0;
    max-height: 180px;
    overflow-y: auto;
  }
  /* the row checkboxes are SELECTION boxes, not switches. */
  .cron-editor-field .cron-skill-row input {
    margin: 0;
    padding: 0;
    background: none;
    border: none;
    accent-color: var(--accent, #e8833a);
  }
  .cron-skill-row {
    display: flex;
    align-items: baseline;
    gap: 6px;
    padding: 2px 4px;
    border-radius: 3px;
    cursor: pointer;
  }
  .cron-skill-row:hover {
    background: rgba(128, 128, 128, 0.12);
  }
  .cron-skill-name {
    flex: 0 0 auto;
    font-size: 11px;
    font-family: var(--mono, monospace);
  }
  .cron-skill-hint {
    flex: 1 1 auto;
    min-width: 0;
    font-size: 10px;
    color: var(--text-dim, #8a8a92);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  /* narrow: the module-UI recipe. The rows are already single-column; what dies first at
     ~300px is horizontal breathing room - the head's name/sub pair wraps so a long schedule
     line never elides. */
  .cron-list.narrow .cron-body {
    padding: 4px 8px 10px;
  }
  .cron-list.narrow .cron-editor-grid {
    grid-template-columns: 1fr;
  }
</style>