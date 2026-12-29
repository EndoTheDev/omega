<template>
  <!--
    fragment (no wrapper element): renders EXACTLY the DOM the flat transcript v-for.
  -->
  <ChatMessage
    v-if="item.kind === 'message'"
    :role="item.role"
    :content="item.content"
    :images="item.images"
    :attachments="item.attachments"
    :time="item.time"
    :item-id="item.id"
    :variant="item.role === 'assistant' ? variant : null"
    :final-ms="item.finalMs"
    :turn-ms="item.turnMs"
    :elapsed-ms="item.elapsedMs"
    :streaming="item.streaming"
    :retryable="retryable && item.role === 'assistant'"
    :prev-id="prevId"
    @select="(i) => item.id && variant && $emit('select', variant.message_id, i)"
    @fork="item.id && $emit('fork', item.id)"
    @retry="$emit('retry')"
    @quote="(text) => $emit('quote', text)"
    @continue="item.id && $emit('continue', item.id)"
    @edit="item.id && $emit('edit', item.id)" />
  <ThinkingBlock
    v-else-if="item.kind === 'thinking' && showThinking"
    :content="item.content"
    :final-ms="item.finalMs"
    :elapsed-ms="item.elapsedMs"
    :streaming="item.streaming"
    :variant="variant"
    @select="(i) => variant && $emit('select', variant.message_id, i)" />
  <CompactBlock
    v-else-if="item.kind === 'tool' && item.name === 'compress'"
    :status="item.status"
    :text="item.text"
    :summary="item.result"
    :file="item.file"
    :folded="item.folded"
    :final-ms="item.finalMs"
    :live="isLive(item.status)" />
  <ToolCallLine
    v-else-if="item.kind === 'tool'"
    :name="item.name"
    :status="item.status"
    :intent="toolCallIntent(item)"
    :hide-input="!!gateCard"
    :final-ms="item.finalMs"
    :elapsed-ms="item.elapsedMs"
    :answer-ms="item.answerMs"
    :output="item.output"
    :result="item.result"
    :call-id="item.callId"
    :fold-key="foldKey"
    :gate="item.gate"
    :variant="variant"
    @select="(i) => variant && $emit('select', variant.message_id, i)" />
  <GateCard
    v-if="item.kind === 'tool' && gateCard"
    :card="gateCard"
    :session-id="sessionId" />
  <VerdictCard
    v-else-if="item.kind === 'verdict'"
    :item="item"
    :session-id="sessionId" />
  <CutLine v-else-if="item.kind === 'cut'" />
  <RunNotice
    v-else-if="item.kind === 'files'"
    :files="item.files"
    :session="sessionId" />
</template>

<script setup lang="ts">
  import type { PendingVerdictCard, TranscriptItem, VariantBlock } from "../composables/omega";
  import { toolCallIntent } from "../composables/omega";
  import { isLive } from "../composables/toolStatus";
  import CompactBlock from "./chat/CompactBlock.vue";
  import GateCard from "./chat/GateCard.vue";
  import CutLine from "./chat/CutLine.vue";
  import RunNotice from "./chat/RunNotice.vue";

  defineProps<{
    item: TranscriptItem;
    showThinking: boolean;
    variant?: VariantBlock | null;
    retryable?: boolean;
    sessionId?: string;
    gateCard?: PendingVerdictCard | null;
    foldKey?: string;
    prevId?: string;
  }>();
  const emit = defineEmits<{
    (e: "select", messageId: string, index: number): void;
    (e: "fork", messageId: string): void;
    (e: "retry"): void;
    (e: "quote", text: string): void;
    (e: "continue", messageId: string): void;
    (e: "edit", messageId: string): void;
  }>();
</script>
