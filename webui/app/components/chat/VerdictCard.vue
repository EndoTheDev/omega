<template>
  <div
    class="verdict-card"
    :class="{ settled: item.status === 'settled' }">
    <div class="verdict-head">
      <span class="verdict-mark">?</span>
      <span class="verdict-title">{{ item.title }}</span>
      <span
        v-if="item.status === 'pending' && countdown"
        class="verdict-countdown">{{ countdown }}</span>
    </div>
    <p
      v-if="item.body"
      class="verdict-body">{{ item.body }}</p>

    <template v-if="item.status === 'pending'">
      <div
        v-if="item.options.length"
        class="verdict-options">
        <BandButton
          v-for="(opt, i) in item.options"
          :key="opt.label"
          class="verdict-option-row"
          :class="{ selected: item.multi && selected.has(i + 1) }"
          :label="opt.label"
          :disabled="answering"
          :pressed="item.multi ? selected.has(i + 1) : undefined"
          @click="item.multi ? toggle(i + 1) : pick(i + 1)">
          <span
            v-if="item.multi"
            class="verdict-check">{{ selected.has(i + 1) ? "[x]" : "[ ]" }}</span>
          <span class="verdict-row-text">
            <span class="verdict-label">{{ opt.label }}</span>
            <span
              v-if="opt.description"
              class="verdict-desc">{{ opt.description }}</span>
          </span>
        </BandButton>
      </div>
      <BandButton
        v-if="item.multi && item.options.length"
        class="verdict-confirm"
        label="confirm"
        :disabled="answering || !selected.size"
        @click="confirmMulti">confirm</BandButton>
      <div
        v-if="item.allowText"
        class="verdict-free">
        <span class="verdict-free-label">type your own answer</span>
        <KitInput
          v-model="draft"
          class="verdict-input"
          aria-label="your answer"
          :disabled="answering"
          placeholder="your answer"
          @keyup.enter="sendFree" />
        <BandButton
          class="verdict-free-send"
          label="answer"
          :disabled="answering || !draft.trim()"
          @click="sendFree">answer</BandButton>
      </div>
      <BandButton
        class="verdict-skip"
        label="skip"
        :disabled="answering"
        @click="skip">skip</BandButton>
      <p
        v-if="error"
        class="verdict-error">{{ error }}</p>
    </template>

    <template v-else>
      <p class="verdict-outcome">{{ outcomeText }}</p>
    </template>
  </div>
</template>

<script setup lang="ts">
  import { computed, onBeforeUnmount, onMounted, ref } from "vue";

  import BandButton from "../ui/BandButton.vue";
  import KitInput from "../ui/KitInput.vue";
  import type { VerdictItem } from "../../composables/omega";
  import { postVerdict } from "../../composables/omega";

  const props = defineProps<{
    item: VerdictItem;
    sessionId?: string;
  }>();

  const draft = ref("");
  const answering = ref(false);
  const error = ref("");
  const selected = ref(new Set<number>());
  const now = ref(Date.now());
  let ticker: ReturnType<typeof setInterval> | null = null;

  onMounted(() => {
    ticker = setInterval(() => {
      now.value = Date.now();
    }, 1000);
  });
  onBeforeUnmount(() => {
    if (ticker) clearInterval(ticker);
  });

  const countdown = computed(() => {
    if (!props.item.issuedAt) return "";
    const timeoutS = props.item.timeoutS && props.item.timeoutS > 0 ? props.item.timeoutS : 1200;
    const left = props.item.issuedAt + timeoutS * 1000 - now.value;
    if (left <= 0) return "expiring…";
    const m = Math.floor(left / 60000);
    const s = Math.floor((left % 60000) / 1000);
    return `${m}:${String(s).padStart(2, "0")}`;
  });

  const outcomeText = computed(() => {
    const i = props.item;
    switch (i.verdictKind) {
      case "answer":
        return i.picked
          ? `answered: ${i.picked}`
          : i.answerText
            ? `answered: ${i.answerText}`
            : "answered";
      case "skip":
        return "skipped";
      case "expired":
        return "no answer (card expired)";
      default:
        return "no answer recorded";
    }
  });

  async function send(body: Parameters<typeof postVerdict>[1]) {
    if (!props.sessionId) {
      error.value = "no session yet - send a message first";
      return;
    }
    answering.value = true;
    error.value = "";
    try {
      await postVerdict(props.sessionId, body);
      // the run's tool_result frame settles the card from the server;
      // no local flip (the frame is the truth, the race is server-side)
    } catch (e) {
      error.value = e instanceof Error ? e.message : String(e);
    } finally {
      answering.value = false;
    }
  }

  function pick(index: number) {
    void send({ option_index: index });
  }

  function toggle(index: number) {
    const next = new Set(selected.value);
    if (!next.delete(index)) next.add(index);
    selected.value = next;
  }

  function confirmMulti() {
    if (!selected.value.size) return;
    void send({ option_indexes: [...selected.value].sort((a, b) => a - b) });
  }

  function sendFree() {
    const text = draft.value.trim();
    if (!text) return;
    void send({ text });
  }

  function skip() {
    void send({ skip: true });
  }
</script>

<style scoped>
  .verdict-card {
    margin: 8px 0;
    padding: 10px 12px;
    background: var(--z1-raised, var(--z1, transparent));
    border: 1px solid var(--stroke, #444);
    border-radius: 8px;
    border-left: 3px solid var(--accent, #e8833a);
  }
  .verdict-card.settled {
    border-left-color: var(--stroke, #444);
    opacity: 0.85;
  }
  .verdict-head {
    display: flex;
    align-items: baseline;
    gap: 8px;
  }
  .verdict-mark {
    color: var(--accent, #e8833a);
    font-weight: 700;
  }
  .verdict-title {
    font-weight: 600;
  }
  .verdict-countdown {
    margin-left: auto;
    color: var(--text-dim);
    font-variant-numeric: tabular-nums;
    font-size: 0.85em;
  }
  .verdict-body {
    margin: 6px 0 4px;
    color: var(--text-dim);
    white-space: pre-wrap;
  }
  .verdict-options {
    display: flex;
    flex-direction: column;
    gap: 4px;
    margin: 8px 0 2px;
  }
  .verdict-option-row {
    display: flex;
    align-items: baseline;
    justify-content: flex-start;
    gap: 6px;
    padding: 5px 10px;
    border: 1px solid var(--stroke, #444);
    border-radius: 6px;
    background: var(--z0);
    color: var(--text);
    cursor: pointer;
    text-align: left;
    font: inherit;
  }
  .verdict-option-row:hover:not(:disabled):not([aria-disabled="true"]) {
    border-color: var(--accent, #e8833a);
    background: var(--z0);
    color: var(--text);
  }
  .verdict-option-row:disabled,
  .verdict-option-row[aria-disabled="true"] {
    opacity: 0.5;
    cursor: default;
  }
  .verdict-option-row.selected {
    border-color: var(--accent, #e8833a);
    background: var(--accent-dim, var(--z0));
  }
  .verdict-option-row.selected:hover:not(:disabled):not([aria-disabled="true"]) {
    background: var(--accent-dim, var(--z0));
  }
  .verdict-check {
    color: var(--accent, #e8833a);
    font-variant-numeric: tabular-nums;
  }
  .verdict-row-text {
    display: flex;
    flex-direction: column;
    gap: 1px;
  }
  .verdict-label {
    white-space: pre-wrap;
  }
  .verdict-desc {
    color: var(--text-dim);
    font-size: 0.85em;
    white-space: pre-wrap;
  }
  .verdict-confirm {
    margin-top: 4px;
    align-self: flex-start;
    padding: 4px 12px;
    border: 1px solid var(--accent, #e8833a);
    border-radius: 6px;
    background: var(--z0);
    color: var(--text);
    cursor: pointer;
    font: inherit;
  }
  .verdict-confirm:hover:not(:disabled):not([aria-disabled="true"]) {
    background: var(--z0);
    color: var(--text);
  }
  .verdict-confirm:disabled,
  .verdict-confirm[aria-disabled="true"] {
    opacity: 0.5;
    cursor: default;
  }
  .verdict-free {
    display: flex;
    align-items: center;
    gap: 6px;
    margin-top: 6px;
  }
  .verdict-free-label {
    color: var(--text-dim);
    font-size: 0.85em;
    white-space: nowrap;
  }
  .verdict-input {
    flex: 1;
    padding: 4px 8px;
    border: 1px solid var(--stroke, #444);
    border-radius: 6px;
    background: var(--z0);
    color: var(--text);
  }
  .verdict-free-send {
    display: inline-flex;
    align-items: center;
    padding: 4px 12px;
    border: 1px solid var(--stroke, #444);
    border-radius: 6px;
    background: var(--z0);
    color: var(--text);
    cursor: pointer;
    font: inherit;
  }
  .verdict-free-send:hover:not(:disabled):not([aria-disabled="true"]) {
    background: var(--z0);
    color: var(--text);
  }
  .verdict-free-send:disabled,
  .verdict-free-send[aria-disabled="true"] {
    opacity: 0.5;
    cursor: default;
  }
  .verdict-skip {
    display: inline-flex;
    align-items: center;
    justify-content: flex-start;
    min-height: 0;
    margin-top: 6px;
    background: none;
    border: none;
    padding: 0;
    color: var(--text-dim);
    text-decoration: underline;
    cursor: pointer;
    font: inherit;
    font-size: 0.85em;
  }
  .verdict-skip:hover:not(:disabled):not([aria-disabled="true"]) {
    background: none;
    color: var(--text-dim);
  }
  .verdict-skip[aria-disabled="true"] {
    opacity: 0.5;
    cursor: default;
  }
  .verdict-error {
    margin: 6px 0 0;
    color: var(--error, #e5534b);
    font-size: 0.85em;
  }
  .verdict-outcome {
    margin: 6px 0 0;
    color: var(--text-dim);
    font-style: italic;
  }
</style>