<template>
  <div
    class="verdict-card gate-card"
    :class="{ settled: resolved }">
    <div class="verdict-head">
      <span class="verdict-mark">?</span>
      <span class="verdict-title">{{ line }}</span>
    </div>
    <p
      v-if="card.facts"
      class="verdict-facts">{{ card.facts }}</p>
    <KitFold
      v-if="command"
      class="gate-command"
      summary="command"
      summary-class="gate-command-summary"
      :open="commandOpen">
      <pre class="gate-command-text">{{ command }}</pre>
    </KitFold>
    <p
      v-if="card.body"
      class="verdict-body">{{ card.body }}</p>

    <template v-if="resolved">
      <p class="verdict-outcome">{{ resolvedText }}</p>
    </template>
    <template v-else-if="mode === 'followup'">
      <div class="verdict-free">
        <KitInput
          v-model="draft"
          class="verdict-input"
          aria-label="what should happen instead"
          :disabled="answering"
          placeholder="what should happen instead"
          @keyup.enter="sendFollowup" />
        <BandButton
          class="verdict-free-send"
          label="send"
          :disabled="answering"
          @click="sendFollowup">send</BandButton>
      </div>
      <p
        v-if="error"
        class="verdict-error">{{ error }}</p>
    </template>
    <template v-else>
      <div class="verdict-options">
        <BandButton
          class="verdict-option-row"
          label="approve"
          :disabled="answering"
          @click="act('approve')">
          <span class="verdict-label">approve</span>
          <span class="verdict-desc">run the command</span>
        </BandButton>
        <BandButton
          class="verdict-option-row"
          label="deny"
          :disabled="answering"
          @click="act('deny')">
          <span class="verdict-label">deny</span>
          <span class="verdict-desc">skip the command</span>
        </BandButton>
        <BandButton
          class="verdict-option-row"
          label="follow-up prompt"
          :disabled="answering"
          @click="mode = 'followup'">
          <span class="verdict-label">follow-up prompt</span>
          <span class="verdict-desc">deny, then tell the agent what to do instead</span>
        </BandButton>
      </div>
      <p
        v-if="error"
        class="verdict-error">{{ error }}</p>
    </template>
  </div>
</template>

<script setup lang="ts">
  import { computed, ref } from "vue";

  import BandButton from "../ui/BandButton.vue";
  import KitInput from "../ui/KitInput.vue";
  import KitFold from "../ui/KitFold.vue";
  import type { PendingVerdictCard } from "../../composables/omega";
  import {
    gateAnswerBody,
    gateCardCommand,
    gateCardLine,
    gateCommandOpen,
    isSettledRace,
    postVerdict,
  } from "../../composables/omega";

  const props = defineProps<{
    card: PendingVerdictCard;
    sessionId?: string;
  }>();

  // the head is the agent's line, the no-line sentence on a tool-call card that gave
  // none, or the title for a card not about a tool call; the facts row what omega
  // checked itself; the command stands once, folded, and opens by default with no line.
  const line = computed(() => gateCardLine(props.card));
  const command = computed(() => gateCardCommand(props.card));
  const commandOpen = computed(() => gateCommandOpen(props.card));

  const draft = ref("");
  const answering = ref(false);
  const error = ref("");
  const mode = ref<"choose" | "followup">("choose");
  // the resolution holder: set by this client's own POST, or by a lost race.
  const resolved = ref<"" | "approve" | "deny" | "race">("");
  const resolvedText = computed(() => {
    switch (resolved.value) {
      case "approve": return "resolved: approved";
      case "deny": return "resolved: denied";
      default: return "resolved (another surface answered)";
    }
  });

  async function act(kind: "approve" | "deny" | "followup", text = "") {
    if (!props.sessionId) {
      error.value = "no session yet - send a message first";
      return;
    }
    answering.value = true;
    error.value = "";
    try {
      await postVerdict(props.sessionId, gateAnswerBody(props.card, kind, text));
      resolved.value = kind === "approve" ? "approve" : "deny";
    } catch (e) {
      const msg = e instanceof Error ? e.message : String(e);
      if (isSettledRace(msg)) {
        resolved.value = "race"; // first resolution won somewhere else
      } else {
        error.value = msg;
      }
    } finally {
      answering.value = false;
    }
  }

  // the follow-up send: empty input IS the plain deny
  function sendFollowup() {
    const text = draft.value;
    if (!text.trim()) {
      mode.value = "choose";
      void act("deny");
      return;
    }
    void act("followup", text);
  }
</script>

<style scoped>
  /* the VerdictCard.vue vocabulary, rehomed at the tool call row */
  .gate-card {
    margin: 8px 0;
    padding: 10px 12px;
    background: var(--z1-raised, var(--z1, transparent));
    border: 1px solid var(--stroke, #444);
    border-radius: 8px;
    border-left: 3px solid var(--accent, #e8833a);
  }
  .gate-card.settled {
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
    overflow-wrap: anywhere;
  }
  .verdict-body {
    margin: 6px 0 4px;
    color: var(--text-dim);
    white-space: pre-wrap;
  }
  .verdict-facts {
    margin: 4px 0;
    color: var(--text-dim);
    font-size: 0.85em;
    white-space: pre-wrap;
  }
  .gate-command {
    margin: 6px 0 4px;
  }
  .gate-command-text {
    margin: 4px 0 0;
    padding: 6px 8px;
    background: var(--z0);
    border: 1px solid var(--stroke);
    border-radius: 6px;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    font-size: 0.85em;
  }
  .verdict-options {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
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
  .verdict-desc {
    color: var(--text-dim);
    font-size: 0.85em;
    white-space: pre-wrap;
  }
  .verdict-free {
    display: flex;
    align-items: center;
    gap: 6px;
    margin-top: 4px;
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
    justify-content: flex-start;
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