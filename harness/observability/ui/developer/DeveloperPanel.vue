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
      <div class="dev-picker">
        <button
          v-for="c in captures"
          :key="c.id"
          class="dev-pick"
          :class="{ on: c.id === selected }"
          type="button"
          @click="selected = c.id">
          {{ captureLabel(c) }}
        </button>
        <p v-if="!captures.length" class="dev-empty">
          no captures yet - the ring fills as runs execute
        </p>
      </div>
      <div v-if="current" class="dev-received">
        <p class="dev-meta">
          {{ captureTotals(current) }}
          <span v-if="source"> · source: {{ source }}</span>
        </p>
        <div v-for="s in sectionRows(current)" :key="s.name" class="dev-section">
          <p class="dev-sec-head">
            <strong>{{ s.name }}</strong>
            <span>~{{ s.tokens }} tokens · {{ formatBytes(s.bytes) }}</span>
            <span v-if="s.truncated" class="dev-trunc">truncated (live copy)</span>
          </p>
          <pre class="dev-pre">{{ s.text }}</pre>
        </div>
      </div>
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
          <tr v-for="r in requests" :key="r.id">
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
    captureLabel,
    captureQuery,
    captureTotals,
    describePanelError,
    ENV_PATH,
    envQuery,
    envRows,
    formatBytes,
    parseCapturesPayload,
    parseEnvPayload,
    parseRequestsPayload,
    requestStatus,
    REQUESTS_PATH,
    sectionRows,
    stepFields,
    stepRows,
    VIEW_LABELS,
    VIEWS,
    type DeveloperView,
    type EnvPayload,
    type EnvRow,
    type ModelCapture,
    type RequestRow,
    type RequestsPayload,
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

  const captures = ref<ModelCapture[]>([]);
  const source = ref("");
  const selected = ref("");

  const steps = ref(stepRows([]));
  const requests = ref<RequestRow[]>([]);
  const env = ref<EnvPayload | null>(null);

  const scopedSession = computed(() => props.session ?? "");

  const current = computed(
    () => captures.value.find((c) => c.id === selected.value) ?? captures.value[captures.value.length - 1],
  );
  const envValues = computed<EnvRow[]>(() => (env.value ? envRows(env.value) : []));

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
      await getJSON(`${CAPTURES_PATH}?${captureQuery(scopedSession.value, CAPTURE_PAGE)}`),
    );
    captures.value = body.captures;
    source.value = body.source;
    if (!body.captures.some((c) => c.id === selected.value)) {
      selected.value = body.captures.length ? body.captures[body.captures.length - 1]!.id : "";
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
    void load();
    timer = setInterval(() => void load(), REFRESH_MS);
  });
  onBeforeUnmount(() => {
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
    padding: 6px 8px 10px;
    border-top: 1px solid var(--stroke);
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
  .dev-picker {
    display: flex;
    flex-wrap: wrap;
    gap: 4px;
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
    gap: 8px;
    margin: 0;
    padding: 4px 6px;
    border-bottom: 1px solid var(--stroke);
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
  .dev-dim {
    opacity: 0.6;
  }
</style>
