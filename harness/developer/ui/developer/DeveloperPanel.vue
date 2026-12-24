<template>
  <section class="dev-panel" aria-label="developer panel">
    <header class="dev-head">
      <span class="dev-title">developer panel</span>
      <BandButton
        v-for="v in VIEWS"
        :key="v"
        class="dev-view"
        :class="{ on: view === v }"
        :label="VIEW_LABELS[v]"
        :pressed="view === v"
        @click="view = v">
        {{ VIEW_LABELS[v] }}
      </BandButton>
      <span class="dev-readonly">read-only</span>
    </header>

    <p v-if="readError" class="dev-error">{{ readError }}</p>

    <div v-if="view === 'received'" class="dev-body">
      <p v-if="!captures.length" class="dev-empty">
        no captures yet - the ring fills as runs execute
      </p>
      <template v-else-if="current">
        <div class="dev-callbar">
          <BandButton
            class="dev-pick"
            label="previous call"
            title="previous call"
            :disabled="!canBack"
            @click="step(-1)">
            back
          </BandButton>
          <span class="dev-pos">{{ barLabel }}</span>
          <BandButton
            class="dev-pick"
            label="next call"
            title="next call"
            :disabled="!canForward"
            @click="step(1)">
            forward
          </BandButton>
          <BandButton
            class="dev-pick"
            label="newest"
            :disabled="onNewest"
            @click="pickNewest">
            newest
          </BandButton>
        </div>
        <p v-if="windowLine" class="dev-meta">{{ windowLine }}</p>
        <p class="dev-meta">
          {{ captureTotals(current) }}
          <span v-if="source"> · source: {{ source }}</span>
        </p>
        <section
          v-for="(s, index) in parts"
          :key="index"
          class="dev-section">
          <BandButton
            class="dev-sec-head"
            :label="s.name"
            :aria-expanded="isOpen(s.name)"
            @click="togglePart(s.name)">
            <strong>{{ s.name }}</strong>
            <span>~{{ s.tokens }} tokens · {{ formatBytes(s.bytes) }}</span>
            <span v-if="s.truncated" class="dev-trunc">truncated (live copy)</span>
            <span class="dev-fold">{{ isOpen(s.name) ? "-" : "+" }}</span>
          </BandButton>
          <pre v-if="isOpen(s.name)" class="dev-pre" :class="{ 'dev-missing': s.textMissing }">{{ sectionText(s) }}</pre>
        </section>

        <section class="dev-section dev-history">
          <p class="dev-sec-head dev-static">
            <strong>history</strong>
            <span v-if="historyRow">~{{ historyRow.tokens }} tokens · {{ formatBytes(historyRow.bytes) }}</span>
            <span v-if="historyRow?.truncated" class="dev-trunc">truncated (live copy)</span>
          </p>
          <p v-if="historyRow?.textMissing" class="dev-pre dev-missing">{{ TEXT_NOT_STORED }}</p>
          <div v-else class="dev-turns">
            <p v-if="!turns.length" class="dev-empty">this call carries no message in its history yet</p>
            <div v-for="t in turns" :key="t.number" class="dev-turn">
              <BandButton
                class="dev-turn-head"
                :label="`turn ${t.number}`"
                :aria-expanded="isOpenKey(turnKey(t.number))"
                @click="toggleKey(turnKey(t.number))">
                <strong>turn {{ t.number }}</strong>
                <span>{{ t.at ? formatEventTime(t.at) : NOT_RECORDED }}</span>
                <span class="dev-dim">{{ t.title }}</span>
                <span class="dev-fold">{{ isOpenKey(turnKey(t.number)) ? "-" : "+" }}</span>
              </BandButton>
              <div v-if="isOpenKey(turnKey(t.number))" class="dev-entries">
                <div
                  v-for="e in t.entries"
                  :key="e.key"
                  class="dev-entry"
                  :class="'dev-entry-' + e.kind">
                  <BandButton
                    class="dev-entry-head"
                    :label="e.label"
                    :aria-expanded="isOpenKey(e.key)"
                    @click="toggleKey(e.key)">
                    <strong>{{ e.label }}</strong>
                    <span class="dev-dim">{{ e.oneLine }}</span>
                    <span class="dev-fold">{{ isOpenKey(e.key) ? "-" : "+" }}</span>
                  </BandButton>
                  <pre v-if="isOpenKey(e.key)" class="dev-pre">{{ e.text }}</pre>
                </div>
              </div>
            </div>
          </div>
          <p v-if="approvals.length" class="dev-note">{{ DECIDER_NOTE }}</p>
          <p v-if="unattached" class="dev-meta">
            {{ unattached }} verdict(s) on record belong to turns this view does not hold
          </p>
          <p v-if="approvalError" class="dev-error">{{ approvalError }}</p>
        </section>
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
            <td>{{ usageText(r.usage) }}</td>
          </tr>
        </tbody>
      </table>
    </div>

    <div v-else-if="view === 'trace'" class="dev-body dev-trace">
      <p v-if="!trace.length" class="dev-empty">{{ TRACE_EMPTY }}</p>
      <KitWaterfall
        v-else
        :label="VIEW_LABELS.trace"
        :items="trace"
        :range="traceAxis"
        :expanded="traceOpen"
        :value="tracePicked"
        :bar-label="traceBarLabel"
        @value-change="onTraceValue"
        @expanded-change="traceOpen = $event" />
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
  import BandButton from "~/components/ui/BandButton.vue";
  import {
    APPROVALS_PATH,
    APPROVAL_PAGE,
    approvalsQuery,
    attachApprovals,
    CAPTURES_PATH,
    CAPTURE_PAGE,
    CAPTURE_WINDOW,
    callBarLabel,
    callPosition,
    captureQuery,
    captureTurns,
    captureTotals,
    DECIDER_NOTE,
    defaultOpenKeys,
    delegateChildren,
    describePanelError,
    ENV_PATH,
    envQuery,
    envRows,
    flatSpans,
    formatBytes,
    HISTORY_PART,
    isNewest,
    NOT_RECORDED,
    OPEN_PARTS_KEY,
    parseApprovalsPayload,
    parseCapturesPayload,
    parseEnvPayload,
    parseOpenParts,
    parseRequestsPayload,
    parseSessionsPayload,
    parseTranscriptPayload,
    requestStatus,
    REQUESTS_PATH,
    SESSIONS_PATH,
    sectionRows,
    sectionText,
    stepCall,
    stepFields,
    stepRows,
    TEXT_NOT_STORED,
    toggleOpen,
    TRACE_EMPTY,
    traceRange,
    traceSpans,
    transcriptPath,
    turnKey,
    usageText,
    VIEW_LABELS,
    VIEWS,
    windowNote,
    type ApprovalRow,
    type CapturesPayload,
    type DeveloperView,
    type EnvPayload,
    type EnvRow,
    type ModelCapture,
    type RequestRow,
    type RequestsPayload,
    type SectionRow,
    type TraceChild,
    type TraceItem,
    type Turn,
    type WaterfallSpan,
  } from "./developer";
  import {
    eventsQuery,
    EVENTS_PATH,
    formatDuration,
    formatEventTime,
    parseEventsPayload,
    REFRESH_MS,
  } from "../events";
  import KitWaterfall from "~/components/ui/KitWaterfall.vue";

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

  /** the trace view's own reads: the session's transcript, its delegate children, the clock */
  const traceItems = ref<TraceItem[]>([]);
  const traceChildren = ref<TraceChild[]>([]);
  const traceOpen = ref<string[]>([]);
  const tracePicked = ref<string | null>(null);
  const traceNow = ref(Date.now());

  const approvals = ref<ApprovalRow[]>([]);
  const approvalError = ref("");
  /** the open keys of the history: turns and the entries inside them. Panel state, no
   *  second storage mechanism beside the prompt parts' OPEN_PARTS_KEY. */
  const openKeys = ref<string[]>([]);
  /** once the reader flips a turn or an entry, the default is theirs to keep */
  let keysTouched = false;
  /** the call whose open state the keys belong to: a reader's state belongs to its call */
  let keysCall = "";
  /** the entry a trace bar asked for: opened once its call's turns land */
  let pendingOpenKey = "";

  const scopedSession = computed(() => props.session ?? "");

  const current = computed<ModelCapture | undefined>(() => {
    const list = captures.value;
    if (picked.value) return list.find((c) => c.id === picked.value);
    return list[list.length - 1];
  });
  const sections = computed<SectionRow[]>(() => (current.value ? sectionRows(current.value) : []));
  const parts = computed<SectionRow[]>(() => sections.value.filter((s) => s.name !== HISTORY_PART));
  const historyRow = computed<SectionRow | undefined>(() =>
    sections.value.find((s) => s.name === HISTORY_PART),
  );
  const grouped = computed<{ turns: Turn[]; unattached: number }>(() => {
    const shown = current.value;
    if (!shown) return { turns: [], unattached: 0 };
    return attachApprovals(captureTurns(shown, captures.value), approvals.value, captures.value);
  });
  const turns = computed<Turn[]>(() => grouped.value.turns);
  const unattached = computed(() => grouped.value.unattached);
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
  const envValues = computed<EnvRow[]>(() => (env.value ? envRows(env.value) : []));

  // the picked run's steps as spans: the picked capture names the run, the transcript
  // gives its steps, the approvals give the waits and the captures give the row links
  const trace = computed<WaterfallSpan[]>(() =>
    traceSpans({
      capture: current.value,
      captures: captures.value,
      approvals: approvals.value,
      items: traceItems.value,
      children: traceChildren.value,
      now: traceNow.value,
    }),
  );
  const traceAxis = computed<[number, number]>(() => traceRange(trace.value));

  function traceBarLabel(
    item: { label: string },
    details: { start: string; duration: string },
  ): string {
    return `${item.label}, starts at ${details.start}, lasts ${details.duration}`;
  }

  function isOpen(name: string): boolean {
    return openParts.value.includes(name);
  }

  function isOpenKey(key: string): boolean {
    return openKeys.value.includes(key);
  }

  /** toggleKey flips one turn or one entry. The reader's click outranks the default. */
  function toggleKey(key: string): void {
    keysTouched = true;
    openKeys.value = toggleOpen(openKeys.value, key);
  }

  // Every part starts closed; a click flips one, and the list outlives the panel (a
  // remount reopens what the reader had open). A denied localStorage keeps the toggle
  // working for the session - the memory is the part that is lost, never the control.
  function togglePart(name: string): void {
    openParts.value = toggleOpen(openParts.value, name);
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

  async function readApprovals(): Promise<void> {
    try {
      const body = parseApprovalsPayload(
        await getJSON(`${APPROVALS_PATH}?${approvalsQuery(scopedSession.value, APPROVAL_PAGE)}`),
      );
      approvals.value = body.approvals;
      approvalError.value = "";
    } catch (e) {
      // The verdict trail is a second read: a server without it must not blank the view.
      approvals.value = [];
      approvalError.value = e instanceof Error ? e.message : String(e);
    }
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
    await readApprovals();
    if (!keysTouched) openKeys.value = defaultOpenKeys(grouped.value.turns);
    if (pendingOpenKey) {
      keysTouched = true;
      if (!openKeys.value.includes(pendingOpenKey)) openKeys.value = [...openKeys.value, pendingOpenKey];
      pendingOpenKey = "";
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

  async function readTranscript(session: string): Promise<TraceItem[]> {
    return parseTranscriptPayload(await getJSON(transcriptPath(session))).items;
  }

  // the sessions this chat handed work to: a delegate child is its own session, found by
  // delegate_parent and read for its own steps
  async function readTraceChildren(session: string): Promise<TraceChild[]> {
    const rows = parseSessionsPayload(await getJSON(SESSIONS_PATH));
    const out: TraceChild[] = [];
    for (const kid of delegateChildren(rows, session)) {
      try {
        out.push({ session: kid.id, label: kid.label ?? kid.id, items: await readTranscript(kid.id) });
      } catch {
        // a child the read cannot reach leaves the handed-off bar with no children
      }
    }
    return out;
  }

  /** the session and call the cached children belong to: the list and the child reads
   *  do not move under a beat that only refreshes the run's own steps */
  let traceChildrenKey = "";

  async function readTrace(): Promise<void> {
    const session = scopedSession.value;
    if (!session) {
      traceItems.value = [];
      traceChildren.value = [];
      traceChildrenKey = "";
      return;
    }
    await readReceived();
    traceItems.value = await readTranscript(session);
    const key = `${session}|${current.value?.id ?? ""}`;
    if (key !== traceChildrenKey) {
      traceChildren.value = await readTraceChildren(session);
      traceChildrenKey = key;
    }
    traceNow.value = Date.now();
  }

  /** onTraceValue is the waterfall's click or Enter/Space: it opens the step's received row */
  function onTraceValue(value: string | null): void {
    tracePicked.value = value;
    if (!value) return;
    const row = flatSpans(trace.value).find((s) => s.value === value)?.row;
    if (!row) return;
    pendingOpenKey = row.key ?? "";
    picked.value = row.call;
    view.value = "received";
    void load();
  }

  async function load(): Promise<void> {
    readError.value = "";
    try {
      if (view.value === "received") await readReceived();
      else if (view.value === "steps") await readSteps();
      else if (view.value === "requests") await readRequests();
      else if (view.value === "trace") await readTrace();
      else await readEnv();
    } catch (e) {
      fail(e);
    }
  }

  // The ruled default open state: of the history only the LAST turn is open, and inside it
  // only the request and the answer. The prompt parts stay closed (their own stored list).
  // The keys live in panel state, not a second storage mechanism: each shown call opens at
  // the default until the reader flips one, and a step to another call starts there again.
  watch(current, (shown) => {
    if (!shown || keysCall === shown.id) return;
    keysCall = shown.id;
    keysTouched = false;
    openKeys.value = defaultOpenKeys(grouped.value.turns);
  });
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
  .dev-pick:disabled,
  .dev-pick[aria-disabled="true"] {
    opacity: 0.45;
    cursor: default;
  }
  /* the fold heads are left-aligned rows; the kit button centers its content */
  .dev-sec-head,
  .dev-turn-head,
  .dev-entry-head {
    justify-content: flex-start;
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
  .dev-missing {
    opacity: 0.7;
    font-style: italic;
  }
  .dev-turns {
    display: flex;
    flex-direction: column;
    gap: 4px;
    padding: 4px 6px 6px;
  }
  .dev-turn {
    border: 1px solid var(--stroke);
    border-radius: 4px;
  }
  .dev-turn-head,
  .dev-entry-head {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: 8px;
    width: 100%;
    margin: 0;
    padding: 3px 6px;
    font: inherit;
    color: inherit;
    text-align: left;
    background: transparent;
    border: 0;
    cursor: pointer;
  }
  .dev-entries {
    border-top: 1px solid var(--stroke);
  }
  .dev-entry {
    border-top: 1px solid var(--stroke);
  }
  .dev-entry:first-child {
    border-top: 0;
  }
  /* an approval is a marked tool call, not prose: it sits in the turn's flow and shows */
  .dev-entry-approval {
    background: var(--z2);
  }
  .dev-note {
    margin: 0;
    padding: 0 6px 6px;
    opacity: 0.7;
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
