<template>
  <section class="dev-panel" aria-label="developer panel">
    <header class="dev-head">
      <span class="dev-title">developer panel</span>
      <button
        v-for="v in VIEWS"
        :key="v"
        class="dev-view"
        :class="{ on: view === v }"
        type="button"
        :aria-pressed="view === v"
        @click="view = v">
        {{ VIEW_LABELS[v] }}
      </button>
      <span class="dev-readonly">read-only</span>
    </header>

    <p v-if="readError" class="dev-error">{{ readError }}</p>

    <div v-if="view === 'received'" class="dev-body">
      <p v-if="!captures.length" class="dev-empty">
        no captures yet - the ring fills as runs execute
      </p>
      <template v-else-if="current">
        <div class="dev-callbar">
          <button
            class="dev-pick"
            type="button"
            :disabled="!canBack"
            aria-label="previous call"
            @click="step(-1)">
            back
          </button>
          <span class="dev-pos">{{ barLabel }}</span>
          <button
            class="dev-pick"
            type="button"
            :disabled="!canForward"
            aria-label="next call"
            @click="step(1)">
            forward
          </button>
          <button
            class="dev-pick"
            type="button"
            :disabled="onNewest"
            @click="pickNewest">
            newest
          </button>
        </div>
        <p v-if="windowLine" class="dev-meta">{{ windowLine }}</p>
        <p class="dev-meta">
          {{ captureTotals(current) }}
          <span v-if="source"> · source: {{ source }}</span>
        </p>
        <section
          v-for="(s, index) in sections"
          :key="index"
          class="dev-section">
          <button
            class="dev-sec-head"
            type="button"
            :aria-expanded="isOpen(s.name)"
            @click="togglePart(s.name)">
            <strong>{{ s.name }}</strong>
            <span>~{{ s.tokens }} tokens · {{ formatBytes(s.bytes) }}</span>
            <span v-if="s.truncated" class="dev-trunc">truncated (live copy)</span>
            <span class="dev-fold">{{ isOpen(s.name) ? "-" : "+" }}</span>
          </button>
          <pre v-if="isOpen(s.name)" class="dev-pre">{{ s.text }}</pre>
        </section>
        <section v-if="answer" class="dev-section dev-answer">
          <p class="dev-sec-head dev-static">
            <strong>answer of this call</strong>
            <span v-if="current.answer_truncated" class="dev-trunc">truncated (live copy)</span>
          </p>
          <pre class="dev-pre">{{ answer }}</pre>
        </section>
        <p v-else class="dev-empty">no answer recorded for this call (it may still be running)</p>
      </template>
    </div>

    <div v-else-if="view === 'steps'" class="dev-body">
      <p v-if="!steps.length" class="dev-empty">no tool steps recorded yet</p>
      <div v-for="row in steps" :key="row.seq" class="dev-step">
        <p class="dev-step-head">
          <strong>{{ row.tool }}</strong>
          <span>{{ formatDuration(row.duration_ms) }}</span>
          <span>{{ row.level }}</span>
        </p>
        <dl class="dev-fields">
          <template v-for="f in stepFields(row)" :key="f.label">
            <dt>{{ f.label }}</dt>
            <dd :class="{ missing: f.missing }">{{ f.value }}</dd>
          </template>
        </dl>
      </div>
    </div>

    <div v-else-if="view === 'requests'" class="dev-body">
      <p v-if="!requests.length" class="dev-empty">no model calls recorded yet</p>
      <table v-else class="dev-table">
        <thead>
          <tr>
            <th>time</th>
            <th>model</th>
            <th>status</th>
            <th>size</th>
            <th>duration</th>
            <th>usage</th>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="r in requests"
            :key="r.id"
            class="dev-row"
            :class="{ on: r.id === picked }"
            :aria-current="r.id === picked ? 'true' : undefined"
            @click="openCall(r.id)">
            <td>{{ formatEventTime(r.at) }}</td>
            <td>{{ r.model }} <span class="dev-dim">turn {{ r.turn }}</span></td>
            <td :class="{ bad: r.status === 'error' }">{{ requestStatus(r) }}</td>
            <td>{{ formatBytes(r.bytes) }}</td>
            <td>{{ formatDuration(r.duration_ms) }}</td>
            <td>{{ r.usage.prompt_tokens }} / {{ r.usage.completion_tokens }}</td>
          </tr>
        </tbody>
      </table>
    </div>

    <dl v-else class="dev-fields dev-env">
      <template v-for="row in envValues" :key="row.label">
        <dt>{{ row.label }}</dt>
        <dd>{{ row.value }}</dd>
      </template>
    </dl>
  </section>
</template>

<script setup lang="ts">
  import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
  import {
    CAPTURES_PATH,
    CAPTURE_PAGE,
    CAPTURE_WINDOW,
    callBarLabel,
    callPosition,
    captureAnswer,
    captureQuery,
    captureTotals,
    describePanelError,
    ENV_PATH,
    envQuery,
    envRows,
    formatBytes,
    isNewest,
    OPEN_PARTS_KEY,
    parseCapturesPayload,
    parseEnvPayload,
    parseOpenParts,
    parseRequestsPayload,
    requestStatus,
    REQUESTS_PATH,
    sectionRows,
    stepCall,
    stepFields,
    stepRows,
    toggleOpenPart,
    VIEW_LABELS,
    VIEWS,
    windowNote,
    type CapturesPayload,
    type DeveloperView,
    type EnvPayload,
    type EnvRow,
    type ModelCapture,
    type RequestRow,
    type RequestsPayload,
    type SectionRow,
  } from "./developer";
  import {
    eventsQuery,
    EVENTS_PATH,
    formatDuration,
    formatEventTime,
    parseEventsPayload,
    REFRESH_MS,
  } from "../rows";

  const props = defineProps<{ session?: string | null }>();

  const view = ref<DeveloperView>("received");
  const readError = ref("");

  const page = ref<CapturesPayload>(parseCapturesPayload(null));
  const captures = computed<ModelCapture[]>(() => page.value.captures);
  const source = ref("");
  /** the call the reader opened, "" = follow the newest. It survives new calls landing. */
  const picked = ref("");
  const openParts = ref<string[]>([]);

  const steps = ref(stepRows([]));
  const requests = ref<RequestRow[]>([]);
  const env = ref<EnvPayload | null>(null);

  const scopedSession = computed(() => props.session ?? "");

  const current = computed<ModelCapture | undefined>(() => {
    const list = captures.value;
    if (picked.value) return list.find((c) => c.id === picked.value);
    return list[list.length - 1];
  });
  const sections = computed<SectionRow[]>(() => (current.value ? sectionRows(current.value) : []));
  const onNewest = computed(
    () => !current.value || isNewest(page.value, current.value.id),
  );
  const barLabel = computed(() =>
    current.value ? callBarLabel(callPosition(page.value, current.value.id)) : "",
  );
  const canBack = computed(() => {
    if (!current.value) return false;
    return callPosition(page.value, current.value.id).index > 0;
  });
  const canForward = computed(() => {
    if (!current.value) return false;
    const pos = callPosition(page.value, current.value.id);
    return pos.index < pos.total - 1;
  });
  const windowLine = computed(() => windowNote(captures.value));
  const answer = computed(() => (current.value ? captureAnswer(current.value) : ""));
  const envValues = computed<EnvRow[]>(() => (env.value ? envRows(env.value) : []));

  function isOpen(name: string): boolean {
    return openParts.value.includes(name);
  }

  // Every part starts closed; a click flips one, and the list outlives the panel (a
  // remount reopens what the reader had open). A denied localStorage keeps the toggle
  // working for the session - the memory is the part that is lost, never the control.
  function togglePart(name: string): void {
    openParts.value = toggleOpenPart(openParts.value, name);
    try {
      localStorage.setItem(OPEN_PARTS_KEY, JSON.stringify(openParts.value));
    } catch {
      return;
    }
  }

  /** openCall is the request log's row click: that call becomes the shown one. */
  function openCall(id: string): void {
    picked.value = id;
    view.value = "received";
    void load();
  }

  function pickNewest(): void {
    picked.value = "";
  }

  /** step moves the replay one call back (-1) or forward (1), clamped at both ends. */
  function step(delta: number): void {
    const shown = current.value;
    if (!shown) return;
    const next = stepCall(page.value, shown.id, delta);
    if (next && next !== shown.id) picked.value = next;
  }

  // The arrow keys are the bar's second hand: left = back, right = forward. A reader typing
  // in a field keeps their caret - the bar yields to an input.
  function onKey(e: KeyboardEvent): void {
    if (view.value !== "received") return;
    if (e.key !== "ArrowLeft" && e.key !== "ArrowRight") return;
    const target = e.target as HTMLElement | null;
    const tag = target?.tagName;
    if (tag === "INPUT" || tag === "TEXTAREA" || target?.isContentEditable) return;
    step(e.key === "ArrowLeft" ? -1 : 1);
    e.preventDefault();
  }

  async function getJSON(path: string): Promise<unknown> {
    const res = await fetch(path);
    if (!res.ok) throw new Error(describePanelError(path.split("?")[0] ?? path, res.status));
    return res.json();
  }

  function fail(e: unknown): void {
    readError.value = e instanceof Error ? e.message : String(e);
  }

  async function readReceived(): Promise<void> {
    const body = parseCapturesPayload(
      await getJSON(`${CAPTURES_PATH}?${captureQuery(scopedSession.value, CAPTURE_WINDOW)}`),
    );
    page.value = body;
    source.value = body.source;
    // A picked call that left the ring falls back to the newest - a dead id would blank
    // the view. A picked call still in the page stays picked as new calls land.
    if (picked.value && !body.captures.some((c) => c.id === picked.value)) {
      picked.value = "";
    }
  }

  async function readSteps(): Promise<void> {
    const body = parseEventsPayload(
      await getJSON(`${EVENTS_PATH}?${eventsQuery(scopedSession.value)}`),
    );
    steps.value = stepRows(body.events).reverse();
  }

  async function readRequests(): Promise<void> {
    const body: RequestsPayload = parseRequestsPayload(
      await getJSON(`${REQUESTS_PATH}?${captureQuery(scopedSession.value, CAPTURE_PAGE)}`),
    );
    requests.value = body.requests;
  }

  async function readEnv(): Promise<void> {
    env.value = parseEnvPayload(await getJSON(`${ENV_PATH}?${envQuery(scopedSession.value)}`));
  }

  async function load(): Promise<void> {
    readError.value = "";
    try {
      if (view.value === "received") await readReceived();
      else if (view.value === "steps") await readSteps();
      else if (view.value === "requests") await readRequests();
      else await readEnv();
    } catch (e) {
      fail(e);
    }
  }

  watch(view, () => void load());
  watch(scopedSession, () => void load());
  // the panel owns its beat now that it is its own tab: the same interval the Logs tab
  // used to hand it, so a new call lands without a view switch.
  let timer: ReturnType<typeof setInterval> | null = null;
  onMounted(() => {
    openParts.value = parseOpenParts(localStorage.getItem(OPEN_PARTS_KEY));
    window.addEventListener("keydown", onKey);
    void load();
    timer = setInterval(() => void load(), REFRESH_MS);
  });
  onBeforeUnmount(() => {
    window.removeEventListener("keydown", onKey);
    if (timer !== null) clearInterval(timer);
    timer = null;
  });
</script>

<style scoped>
  .dev-panel {
    display: flex;
    flex-direction: column;
    min-height: 0;
    gap: 6px;
    /* The header row keeps the chat tab's room under the tab band (the .messages 16px
       lead-in): the pane's own border already draws the edge, so no second line here. */
    padding: 16px 8px 10px;
  }
  .dev-head {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 6px;
  }
  .dev-title {
    font-weight: 600;
    margin-right: 6px;
  }
  .dev-view,
  .dev-pick {
    font: inherit;
    color: inherit;
    background: transparent;
    border: 1px solid var(--stroke);
    border-radius: 4px;
    padding: 2px 8px;
    cursor: pointer;
  }
  .dev-view.on,
  .dev-pick.on {
    border-color: currentColor;
    font-weight: 600;
  }
  .dev-readonly {
    margin-left: auto;
    opacity: 0.6;
    font-size: 0.85em;
  }
  .dev-error {
    color: var(--err);
  }
  .dev-body {
    display: flex;
    flex-direction: column;
    gap: 6px;
    min-height: 0;
    overflow: auto;
  }
  .dev-callbar {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .dev-pos {
    min-width: 9ch;
    text-align: center;
  }
  .dev-pick:disabled {
    opacity: 0.45;
    cursor: default;
  }
  .dev-static {
    cursor: default;
  }
  .dev-empty,
  .dev-meta {
    opacity: 0.75;
  }
  .dev-meta {
    margin: 0;
  }
  .dev-section {
    border: 1px solid var(--stroke);
    border-radius: 4px;
  }
  .dev-sec-head {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: 8px;
    width: 100%;
    margin: 0;
    padding: 4px 6px;
    font: inherit;
    color: inherit;
    text-align: left;
    background: transparent;
    border: 0;
    cursor: pointer;
  }
  .dev-section .dev-pre {
    border-top: 1px solid var(--stroke);
  }
  .dev-fold {
    margin-left: auto;
    opacity: 0.7;
  }
  .dev-trunc {
    color: var(--warn);
  }
  .dev-pre {
    margin: 0;
    padding: 6px;
    max-height: 320px;
    overflow: auto;
    white-space: pre-wrap;
    word-break: break-word;
    font-size: 0.9em;
  }
  .dev-step {
    border: 1px solid var(--stroke);
    border-radius: 4px;
    padding: 4px 6px;
  }
  .dev-step-head {
    display: flex;
    gap: 8px;
    margin: 0 0 4px;
  }
  .dev-fields {
    display: grid;
    grid-template-columns: max-content 1fr;
    gap: 2px 10px;
    margin: 0;
  }
  .dev-fields dt {
    opacity: 0.7;
  }
  .dev-fields dd {
    margin: 0;
    word-break: break-word;
  }
  .dev-fields dd.missing {
    opacity: 0.55;
    font-style: italic;
  }
  .dev-table {
    border-collapse: collapse;
    width: 100%;
    font-size: 0.9em;
  }
  .dev-table th,
  .dev-table td {
    text-align: left;
    padding: 3px 6px;
    border-bottom: 1px solid var(--stroke);
  }
  .dev-table td.bad {
    color: var(--err);
  }
  .dev-table .dev-row {
    cursor: pointer;
  }
  .dev-table .dev-row.on {
    background: var(--z2);
  }
  .dev-dim {
    opacity: 0.6;
  }
</style>
