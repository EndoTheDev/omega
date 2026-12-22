<template>
  <!-- one finished round: its steps fold into this grey line; a click opens them,
       one line each. The line stands where the first step stood, above the answer. -->
  <details
    ref="el"
    class="roundfold"
    :data-round="entry.key">
    <summary @click="onSummaryClick">
      <span class="roundfold-label">{{ line }}</span>
      <Icon
        name="chevron-right"
        class="roundfold-chevron" />
    </summary>
    <div class="roundfold-body">
      <template
        v-for="step in steps"
        :key="step.key">
        <details
          v-if="step.children"
          class="roundstep roundstep-group"
          :class="'kind-' + step.kind">
          <summary>
            <Icon
              :name="step.icon"
              class="roundstep-ic"
              :class="{ error: step.failed }" />
            <span class="roundstep-label">{{ step.label }}</span>
            <span
              v-if="step.text"
              class="roundstep-text">{{ step.text }}</span>
            <span
              v-if="step.added != null"
              class="roundstep-added">+{{ step.added }}</span>
            <span
              v-if="step.removed != null"
              class="roundstep-removed">-{{ step.removed }}</span>
            <span
              v-if="step.others"
              class="roundstep-others">+ {{ step.others }} commands</span>
            <span
              v-if="step.failed"
              class="roundstep-failed">failed</span>
            <span
              v-if="step.elapsed"
              class="roundstep-elapsed">{{ step.elapsed }}</span>
          </summary>
          <div class="roundstep-children">
            <details
              v-for="child in step.children"
              :key="child.key"
              class="roundstep roundstep-child"
              :class="'kind-' + child.kind">
              <summary>
                <Icon
                  :name="child.icon"
                  class="roundstep-ic"
                  :class="{ error: child.failed }" />
                <span class="roundstep-label">{{ child.label }}</span>
                <span
                  v-if="child.text"
                  class="roundstep-text">{{ child.text }}</span>
                <span
                  v-if="child.added != null"
                  class="roundstep-added">+{{ child.added }}</span>
                <span
                  v-if="child.removed != null"
                  class="roundstep-removed">-{{ child.removed }}</span>
                <span
                  v-if="child.failed"
                  class="roundstep-failed">failed</span>
                <span
                  v-if="child.elapsed"
                  class="roundstep-elapsed">{{ child.elapsed }}</span>
              </summary>
              <pre
                v-if="child.detail"
                class="roundstep-detail">{{ child.detail }}</pre>
            </details>
          </div>
        </details>
        <details
          v-else
          class="roundstep"
          :class="'kind-' + step.kind">
          <summary>
            <Icon
              :name="step.icon"
              class="roundstep-ic"
              :class="{ error: step.failed }" />
            <span class="roundstep-label">{{ step.label }}</span>
            <span
              v-if="step.text"
              class="roundstep-text">{{ step.text }}</span>
            <span
              v-if="step.added != null"
              class="roundstep-added">+{{ step.added }}</span>
            <span
              v-if="step.removed != null"
              class="roundstep-removed">-{{ step.removed }}</span>
            <span
              v-if="step.failed"
              class="roundstep-failed">failed</span>
            <span
              v-if="step.elapsed"
              class="roundstep-elapsed">{{ step.elapsed }}</span>
          </summary>
          <pre
            v-if="step.detail"
            class="roundstep-detail">{{ step.detail }}</pre>
        </details>
      </template>
    </div>
  </details>
</template>

<script setup lang="ts">
  import { computed, nextTick, onMounted, ref, watch } from "vue";

  import Icon from "../ui/Icon.vue";
  import {
    readRoundFolds,
    rememberRoundFold,
    roundFoldLine,
    roundStepOf,
    type RoundFoldEntry,
  } from "../../composables/roundFold";

  const props = defineProps<{
    entry: RoundFoldEntry;
    sessionId?: string | null;
  }>();

  const line = computed(() => roundFoldLine(props.entry));
  const steps = computed(() => props.entry.steps.map((step, i) => roundStepOf(step, i)));

  const el = ref<HTMLDetailsElement | null>(null);

  function rememberedOpen(): boolean {
    const key = props.entry.key;
    const session = props.sessionId ?? "";
    if (!key || !session) return false;
    return readRoundFolds(session).get(key) === true;
  }

  function applyRemembered() {
    if (el.value) el.value.open = rememberedOpen();
  }

  onMounted(applyRemembered);
  watch(
    () => [props.entry.key, props.sessionId] as const,
    () => void nextTick(applyRemembered),
  );

  // Click fires BEFORE the toggle default, so !open is the state it will produce.
  function onSummaryClick() {
    if (!el.value) return;
    const open = !el.value.open;
    rememberRoundFold(props.sessionId ?? "", props.entry.key ?? "", open);
  }
</script>

<style scoped>
  .roundfold {
    max-width: 70%;
    color: var(--text-dim);
    font-family: var(--mono);
    font-size: 12px;
  }
  .messages.stacked .roundfold {
    max-width: 100%;
  }
  .roundfold > summary {
    display: flex;
    align-items: center;
    gap: 6px;
    min-height: 32px;
    padding: 4px 10px;
    border-radius: var(--r-chip);
    cursor: pointer;
    list-style: none;
  }
  .roundfold > summary::-webkit-details-marker {
    display: none;
  }
  .roundfold > summary:hover {
    background: var(--z1-raised);
  }
  .roundfold-label {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .roundfold-chevron {
    flex: none;
    transition: transform 0.12s ease;
  }
  .roundfold[open] > summary .roundfold-chevron {
    transform: rotate(90deg);
  }
  .roundfold-body {
    display: flex;
    flex-direction: column;
    gap: 2px;
    padding: 2px 0 4px 10px;
  }
  .roundstep > summary {
    display: flex;
    align-items: center;
    gap: 6px;
    min-height: 24px;
    padding: 2px 8px;
    border-radius: var(--r-chip);
    cursor: pointer;
    list-style: none;
  }
  .roundstep > summary::-webkit-details-marker {
    display: none;
  }
  .roundstep > summary:hover {
    background: var(--z1-raised);
  }
  .roundstep-ic {
    flex: none;
    opacity: 0.7;
  }
  .roundstep-ic.error {
    color: var(--err);
    opacity: 1;
  }
  .roundstep-label {
    flex: none;
  }
  .roundstep-text {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .roundstep-others {
    flex: none;
    opacity: 0.7;
  }
  .roundstep-added {
    flex: none;
    color: var(--ok);
  }
  .roundstep-removed {
    flex: none;
    color: var(--err);
  }
  .roundstep-failed {
    flex: none;
    color: var(--err);
  }
  .roundstep-elapsed {
    flex: none;
    margin-left: auto;
    font-variant-numeric: tabular-nums;
  }
  .roundstep-detail {
    margin: 2px 8px 6px 24px;
    padding: 8px 10px;
    max-height: 60vh;
    overflow-y: auto;
    border: 1px solid var(--stroke);
    border-radius: var(--r-card);
    background: var(--z1-raised);
    white-space: pre-wrap;
    word-break: break-word;
  }
  .roundstep-children {
    display: flex;
    flex-direction: column;
    gap: 2px;
    padding-left: 12px;
  }
  @media (max-width: 768px) {
    .roundfold {
      max-width: 88%;
    }
  }
</style>
