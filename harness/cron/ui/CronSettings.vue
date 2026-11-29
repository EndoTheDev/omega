<template>
  <!-- one document, one editor: the tab lists the jobs the scheduler holds and hands the
       whole crons.yaml to the shared editor - no field is hidden or reordered here -->
  <div
    class="settings-cron"
    :class="{ narrow: narrow }">
    <p
      v-if="caption"
      class="settings-cron-caption">
      {{ caption }}
    </p>
    <p
      v-if="loadError"
      class="settings-cron-error"
      role="alert">
      {{ loadError }}
    </p>
    <template v-else-if="loaded">
      <p
        v-if="actionFault"
        class="settings-cron-error"
        role="alert">
        {{ actionFault }}
      </p>
      <ul
        v-if="rows.length"
        class="settings-cron-rows">
        <li
          v-for="row in rows"
          :key="jobKey(row)"
          class="settings-cron-row">
          <span class="settings-cron-name">
            {{ row.name }}
            <span
              v-if="row.agent_owned"
              class="settings-cron-agent">{{ row.agent }} home</span>
          </span>
          <span class="settings-cron-when">{{ cadenceOf(row) }}</span>
          <span
            class="settings-cron-result"
            :class="`is-${rowState(row)}`">{{ triggerLine(row) }}</span>
          <button
            class="settings-cron-trigger"
            type="button"
            :aria-label="`instant trigger ${row.name}`"
            :disabled="busy !== null || row.running === true"
            @click="trigger(row)">
            instant trigger
          </button>
        </li>
      </ul>
      <p
        v-else
        class="settings-cron-empty">
        no jobs configured
      </p>
      <div class="settings-cron-editor">
        <YamlEditor
          v-model="text"
          :label="editorLabel"
          :writer="writer"
          hint="ctrl+enter saves; the scheduler reloads on save"
          @saved="onSaved" />
      </div>
    </template>
    <p
      v-else
      class="panel-status">
      loading
    </p>
  </div>
</template>

<script setup lang="ts">
  import { computed, onBeforeUnmount, onMounted, ref } from "vue";
  import YamlEditor from "../../../webui/app/components/settings/YamlEditor.vue";
  import { cronDotOf } from "./statusDot";
  import { cronKeyOf, type CronJobWire } from "./toggle";
  import { triggerJob, triggerLine } from "./settingsTrigger";

  /** the wire body of GET/PUT /cron/yaml (harness/cron/rawdoc.go) */
  interface RawDocumentWire {
    path: string;
    source: string;
    writable: boolean;
    reason?: string;
    text: string;
  }

  defineProps<{ narrow?: boolean }>();

  const emit = defineEmits<{
    (e: "count", count: number): void;
  }>();

  const text = ref("");
  const rows = ref<CronJobWire[]>([]);
  const meta = ref<RawDocumentWire | null>(null);
  const loaded = ref(false);
  const loadError = ref<string | null>(null);
  const actionFault = ref<string | null>(null);
  const busy = ref<string | null>(null);

  const writable = computed(() => meta.value?.writable === true);
  const editorLabel = computed(() => meta.value?.source ?? "crons.yaml");
  const caption = computed(() => {
    const doc = meta.value;
    if (!doc) return "";
    if (doc.reason) return doc.reason;
    return doc.path ? `${doc.source} - ${doc.path}` : "";
  });

  // reactive: the document arrives AFTER setup, so a plain const would pin the editor
  // read-only for the life of the tab
  const writer = computed(() => (writable.value ? saveDocument : null));

  function jobKey(job: CronJobWire): string {
    return cronKeyOf(job);
  }

  function cadenceOf(job: CronJobWire): string {
    if (!job.enabled) return "disabled";
    return job.schedule || (job.minutes ? `every ${job.minutes}m` : "");
  }

  function rowState(job: CronJobWire): string {
    return job.running ? "live" : cronDotOf(job);
  }

  /** saveDocument is the editor's only door out: the shared save path parse-checks the
      text before this runs, and a refusal comes back as one line. */
  async function saveDocument(value: string): Promise<RawDocumentWire> {
    const res = await fetch("/cron/yaml", {
      method: "PUT",
      headers: { "Content-Type": "text/yaml" },
      body: value,
    });
    if (!res.ok) {
      const sentence = (await res.text()).trim().split("\n")[0];
      throw new Error(sentence || `PUT /cron/yaml: ${res.status}`);
    }
    return (await res.json()) as RawDocumentWire;
  }

  async function loadJobs(): Promise<CronJobWire[]> {
    const res = await fetch("/cron/jobs", { cache: "no-store" });
    if (!res.ok) {
      const sentence = (await res.text()).trim().split("\n")[0];
      throw new Error(sentence || `GET /cron/jobs: ${res.status}`);
    }
    return (await res.json()) as CronJobWire[];
  }

  async function adoptJobs(): Promise<void> {
    rows.value = await loadJobs();
    emit("count", rows.value.length);
  }

  async function load(): Promise<void> {
    try {
      const res = await fetch("/cron/yaml", { cache: "no-store" });
      if (!res.ok) {
        const sentence = (await res.text()).trim().split("\n")[0];
        throw new Error(sentence || `GET /cron/yaml: ${res.status}`);
      }
      const doc = (await res.json()) as RawDocumentWire;
      meta.value = doc;
      text.value = doc.text;
      loaded.value = true;
      await adoptJobs();
    } catch (err) {
      loadError.value = err instanceof Error ? err.message : String(err);
    }
  }

  /** onSaved adopts the document as the file now reads it, and re-reads the job set the
      save just landed (the runner hot-reloaded, so the rows are the new truth). */
  function onSaved(value: unknown): void {
    const doc = value as RawDocumentWire | null;
    if (doc && typeof doc.text === "string") {
      meta.value = doc;
      text.value = doc.text;
    }
    actionFault.value = null;
    void adoptJobs();
  }

  // the fire is detached on the host, so the outcome arrives after the run route answers:
  // the row re-reads on a short ladder while THIS tab's fire is in flight, then shows it.
  let pollTimer: ReturnType<typeof setTimeout> | undefined;
  function pollRunning(): void {
    if (pollTimer) clearTimeout(pollTimer);
    pollTimer = undefined;
    if (!rows.value.some((job) => job.running)) return;
    pollTimer = setTimeout(async () => {
      pollTimer = undefined;
      try {
        rows.value = await loadJobs();
      } catch {
        return;
      }
      pollRunning();
    }, 2000);
  }
  onBeforeUnmount(() => {
    if (pollTimer) clearTimeout(pollTimer);
  });

  /** trigger fires one job now - the operator's click IS the decision, so there is no
      confirmation step and no dial: the row's result line reports what happened. */
  async function trigger(job: CronJobWire): Promise<void> {
    if (busy.value !== null) return;
    busy.value = jobKey(job);
    actionFault.value = null;
    try {
      rows.value = await triggerJob(job);
      emit("count", rows.value.length);
      pollRunning();
    } catch (err) {
      actionFault.value = err instanceof Error ? err.message : String(err);
    } finally {
      busy.value = null;
    }
  }

  onMounted(() => {
    void load();
  });
</script>

<style scoped>
  .settings-cron {
    display: flex;
    flex-direction: column;
    gap: 8px;
    min-width: 0;
  }
  .settings-cron-caption {
    margin: 0;
    overflow: hidden;
    color: var(--text-dim);
    font-family: var(--mono);
    font-size: 10.5px;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .settings-cron.narrow .settings-cron-caption {
    overflow-wrap: anywhere;
    white-space: normal;
  }
  .settings-cron-rows {
    margin: 0;
    padding: 0;
    list-style: none;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .settings-cron-row {
    display: flex;
    gap: 8px;
    align-items: baseline;
    min-width: 0;
    padding: 2px 0;
  }
  .settings-cron-name {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    font-family: var(--mono);
    font-size: 11.5px;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .settings-cron-agent {
    margin-left: 6px;
    color: var(--text-dim);
    font-size: 10px;
  }
  .settings-cron-when,
  .settings-cron-result {
    flex: none;
    color: var(--text-dim);
    font-size: 10.5px;
  }
  .settings-cron-when {
    font-family: var(--mono);
  }
  .settings-cron-result.is-ok {
    color: var(--ok, var(--accent));
  }
  .settings-cron-result.is-error {
    color: var(--err, var(--accent));
  }
  .settings-cron-trigger {
    flex: none;
    padding: 2px 10px;
    border: 1px solid var(--stroke);
    border-radius: var(--r-chip);
    background: var(--z1);
    color: var(--text);
    font: inherit;
    font-size: 10.5px;
    cursor: pointer;
  }
  .settings-cron-trigger:hover:not(:disabled) {
    border-color: var(--accent);
  }
  .settings-cron-trigger:disabled {
    color: var(--text-dim);
    cursor: default;
  }
  .settings-cron-empty {
    margin: 0;
    color: var(--text-dim);
    font-size: 11.5px;
  }
  .settings-cron-error {
    margin: 0;
    overflow: hidden;
    color: var(--err, var(--accent));
    font-size: 11px;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .settings-cron.narrow .settings-cron-error {
    overflow-wrap: anywhere;
    white-space: normal;
  }
  .settings-cron-editor {
    min-width: 0;
  }
</style>
