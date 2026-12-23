<template>
  <div
    :class="['msg', role]"
    @contextmenu="onContextMenu">
    <div
      class="bubble"
      :title="timeTitle" >
      <div
        v-if="role === 'assistant'"
        ref="mdEl"
        class="md"
        v-html="rendered" />
      <template v-else-if="msgParts">
        <template
          v-for="(seg, i) in msgParts"
          :key="i">
          <template v-if="seg.text">{{ seg.text }}</template>
          <ReferencePill
            v-else-if="seg.token"
            :pill="seg.token"
            @open="openRef(seg.token!)" />
        </template>
      </template>
      <div
        v-if="images?.length"
        class="msg-images">
        <img
          v-for="(img, i) in images"
          :key="i"
          class="msg-image"
          :src="dataUrl(img)"
          :alt="'attached image ' + (i + 1)"
          @click="openImage(img, i)" />
      </div>
      <!-- attachments: type glyph + name + size, never an inline render -->
      <div
        v-if="attachments?.length"
        class="msg-files">
        <span
          v-for="(f, i) in attachments"
          :key="'file-' + i"
          class="msg-file"
          :title="f.name + ' - ' + attachmentSizeLabel(f.size)">
          <Icon
            :name="attachmentIcon(f.kind)"
            :size="14" />
          <span class="msg-file-name">{{ f.name }}</span>
          <span class="msg-file-size">{{ attachmentSizeLabel(f.size) }}</span>
        </span>
      </div>
      <span
        v-if="role === 'assistant' && streaming && elapsedLabel"
        class="msg-elapsed">{{ elapsedLabel }}</span
      >
      <span
        v-if="streaming"
        class="cursor" />
      <div
        v-if="!streaming && role === 'assistant'"
        class="msg-actions">
        <VariantSwitcher
          v-if="variant"
          :variant="variant"
          :item-id="itemId"
          @select="$emit('select', $event)" />
        <!-- fork: carried by any HISTORICAL message (itemId), never a streaming one -->
        <BandButton
          v-if="itemId && !streaming"
          class="msg-fork"
          label="fork"
          title="fork from here - the next send continues from this message"
          @click.stop="emit('fork')">fork</BandButton>
        <BandButton
          class="msg-copy"
          :label="copyFailed ? 'copy failed' : copied ? 'copied' : 'copy message'"
          :title="copyFailed ? 'copy failed' : copied ? 'copied' : 'copy message'"
          @click.stop="copyMessage">{{ copyFailed ? "failed" : copied ? "copied" : "copy" }}</BandButton>
        <!-- retry rides only the NEWEST assistant response (the parent sets retryable) -->
        <BandButton
          v-if="retryable && itemId"
          class="msg-retry"
          label="retry"
          title="retry - re-run the last user message, the fresh response becomes a sibling variant"
          @click.stop="emit('retry')">retry</BandButton>
        <span
          v-if="elapsedLabel"
          class="msg-elapsed">{{ elapsedLabel }}</span>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
  import { computed, inject, nextTick, onUnmounted, ref, watch } from "vue";

  import { decorateCodeblocks } from "../../composables/codeblocks";
  import { decorateTableResize, reshareTableResize } from "../../composables/mdtableresize";
  import { chatTableWidthMemory } from "../../composables/tableWidths";
  // the ONE copy path - insecure-context-proof
  import { copyText } from "../../composables/clipboard";
  import {
    codeMenuItems,
    imageExtension,
    imageMenuItems,
    isSelectionDrag,
    linkMenuItems,
    messageMenuItems,
    selectedText,
    selectionInside,
    selectionMenuItems,
  } from "../../composables/contentMenus";
  import {
    closeContextMenu,
    CONTEXT_MENU_KEY,
    type ContextMenuEntry,
  } from "../../composables/contextMenu";
  import VariantSwitcher from "./VariantSwitcher.vue";
  import ReferencePill from "./ReferencePill.vue";
  import Icon from "../ui/Icon.vue";
  import BandButton from "../ui/BandButton.vue";
  import {
    splitRefSegments,
    type RefToken,
  } from "../../composables/pills";
  import { stripDayStamp } from "../../composables/datestamp";
  import {
    attachmentIcon,
    attachmentSizeLabel,
  } from "../../composables/attachments";
  import { DOCK_VIEWER_OPEN_KEY } from "../../composables/viewer";
  import {
    createRenderScheduler,
    dataUrl,
    formatMsgTime,
    renderMarkdown,
    type OmegaAttachment,
    type OmegaImage,
    type VariantBlock,
  } from "../../composables/omega";
  import { useElapsed } from "../../composables/useElapsed";

  const props = defineProps<{
    role: "user" | "assistant";
    content: string;
    streaming?: boolean;
    itemId?: string;
    variant?: VariantBlock | null;
    time?: string;
    images?: OmegaImage[];
    // non-image attachments: type-glyph chips, never the bytes
    attachments?: OmegaAttachment[];
    // server-measured, from restored history: beats the live meter
    finalMs?: number;
    turnMs?: number;
    elapsedMs?: number;
    retryable?: boolean;
    // the row before this one on the active path; Edit branches from it
    prevId?: string;
  }>();

  const emit = defineEmits<{
    (e: "select", index: number): void;
    (e: "fork"): void;
    (e: "retry"): void;
    (e: "quote", text: string): void;
    (e: "continue"): void;
    (e: "edit"): void;
  }>();

  // The wire's day stamp is history, not prose: the bubble renders and copies the text
  // WITHOUT it (the transcript draws it as the day divider), and a leading /skill pills
  // at text start again. The assistant path never strips - markdown reads the raw content.
  const userText = computed(() =>
    props.role === "user" ? stripDayStamp(props.content) : props.content,
  );
  // Pills are USER-only, and the scan is the shared token model (pills.ts), not
  // a transcript heuristic: pills exist exactly where the invocation grammar is.
  const msgParts = computed(() =>
    props.role === "user" ? splitRefSegments(userText.value) : null,
  );
  // the pill's open: the app always provides the viewer opener (FilesTab rides it).
  const openViewerRef = inject(DOCK_VIEWER_OPEN_KEY, null);
  function openRef(t: RefToken) {
    // a URL token is text, not a document - the viewer only opens file-shaped refs
    if (t.kind === "url") return;
    openViewerRef?.({ kind: t.kind, name: t.name });
  }

  function openImage(img: OmegaImage, index: number) {
    // the viewer's image kind: the data URL is the subject, the tab is named for it. Never
    // a new window - the desktop shell renders a blank one for a data: URL.
    openViewerRef?.({
      kind: "image",
      name: `attached image ${index + 1}`,
      src: dataUrl(img),
    });
  }

  const rendered = ref("");
  const scheduler = createRenderScheduler((src) => {
    rendered.value = renderMarkdown(src);
  });

  watch(
    () => [props.content, props.streaming] as const,
    ([content, streaming]) => {
      if (!streaming) {
        rendered.value = renderMarkdown(content);
        scheduler.cancel();
        return;
      }
      scheduler.schedule(content);
    },
    { immediate: true },
  );

  onUnmounted(() => {
    scheduler.cancel();
  });

  // Bubbles that arrive already-final (user messages, restored history) never
  // start a meter and render nothing.
  const elapsedLabel = useElapsed(
    () => props.turnMs ?? props.finalMs,
    () => props.streaming ?? false,
    () => props.elapsedMs ?? 0,
  );

  const timeTitle = computed(() => (props.time ? formatMsgTime(props.time) : null));

  // The bubble's RAW text reaches the clipboard - markdown source for assistant
  // bubbles, plain text (stamp-free) for user ones - never the rendered HTML (codeblock
  // copy already handles its own raw source).
  const copied = ref(false);
  const copyFailed = ref(false);
  let copyTimer: number | undefined;
  async function copyMessage() {
    // the ONE copy path: report the real verdict, never a blind "copied"
    const raw = await copyText(userText.value);
    if (!raw) {
      copyFailed.value = true;
      window.clearTimeout(copyTimer);
      copyTimer = window.setTimeout(() => {
        copyFailed.value = false;
      }, 1200);
      return;
    }
    copied.value = true;
    window.clearTimeout(copyTimer);
    copyTimer = window.setTimeout(() => {
      copied.value = false;
    }, 1200);
  }
  onUnmounted(() => window.clearTimeout(copyTimer));

  const mdEl = ref<HTMLElement | null>(null);
  const collapsed = new Set<number>();
  const tableWidthMemory = chatTableWidthMemory();
  // a pane that changes width re-shares every table at its new width: an undragged one runs
  // its first share again, a dragged one keeps its remembered column shares
  let tableResizeObserver: ResizeObserver | null = null;
  let observedRoot: HTMLElement | null = null;
  function observeTablePane(root: HTMLElement): void {
    if (typeof ResizeObserver === "undefined" || observedRoot === root) return;
    tableResizeObserver?.disconnect();
    observedRoot = root;
    tableResizeObserver = new ResizeObserver(() => {
      reshareTableResize(root, { memory: tableWidthMemory });
    });
    tableResizeObserver.observe(root);
  }
  watch(rendered, () => {
    void nextTick(() => {
      const root = mdEl.value;
      if (!root) return;
      decorateCodeblocks(root, collapsed);
      decorateTableResize(root, undefined, {
        share: { memory: tableWidthMemory },
      });
      observeTablePane(root);
    });
  }, { immediate: true });
  onUnmounted(() => {
    tableResizeObserver?.disconnect();
    tableResizeObserver = null;
    observedRoot = null;
  });

  // THE CONTENT SURFACES: one right-click on a bubble resolves the innermost surface first
  // (a selection, a link, a code block, an image), then the message itself. A surface that
  // registers no rows leaves the event alone.
  const contextMenu = inject(CONTEXT_MENU_KEY, null);

  function openRows(rows: readonly ContextMenuEntry[], at: MouseEvent): void {
    if (!contextMenu) return;
    if (contextMenu.open(rows, at)) at.preventDefault();
  }

  function onContextMenu(e: MouseEvent): void {
    if (e.defaultPrevented) return;
    // a right-click mid-drag is part of the selection gesture, not a menu request
    if (isSelectionDrag(e)) {
      e.preventDefault();
      closeContextMenu();
      return;
    }
    const root = e.currentTarget as HTMLElement;
    const target = e.target instanceof Element ? e.target : null;
    if (selectionInside(root)) {
      const text = selectedText();
      openRows(
        selectionMenuItems({
          text,
          copy: () => void copyText(text),
          ask: () => emit("quote", text),
        }),
        e,
      );
      return;
    }
    const link = target?.closest("a[href]") as HTMLAnchorElement | null;
    if (link?.href) {
      const href = link.href;
      openRows(
        linkMenuItems({ href, open: () => window.open(href, "_blank", "noopener") }),
        e,
      );
      return;
    }
    const box = target?.closest(".codeblock");
    if (box) {
      const code = box.querySelector("pre code") as HTMLElement | null;
      const language = box.querySelector(".codeblock-lang")?.textContent ?? "";
      openRows(codeMenuItems({ language, source: code?.textContent ?? "" }), e);
      return;
    }
    const img = target?.closest("img") as HTMLImageElement | null;
    if (img) {
      const src = img.src;
      openRows(
        imageMenuItems({
          src,
          // images go through the viewer too - window.open stays for external links only
          open: () => openViewerRef?.({ kind: "image", name: `image.${imageExtension(src)}`, src }),
        }),
        e,
      );
      return;
    }
    const text = userText.value;
    openRows(
      messageMenuItems({
        canQuote: text.trim() !== "",
        canBranch: !!props.itemId && !props.streaming,
        canContinue: props.role === "assistant" && !!props.itemId && !props.streaming,
        canEdit: props.role === "user" && !!props.itemId && !!props.prevId && !props.streaming,
        copy: copyMessage,
        quote: () => emit("quote", text),
        branch: () => emit("fork"),
        resume: () => emit("continue"),
        edit: () => emit("edit"),
      }),
      e,
    );
  }
</script>

<style scoped>
  /* the kit button's 20px floor would grow the 16px transcript chips */
  .msg-copy,
  .msg-fork,
  .msg-retry {
    min-height: 16px;
  }
  /* the kit hover outranks main.css: fork and retry keep their accent hover ink */
  .msg-fork:hover:not(:disabled):not([aria-disabled="true"]),
  .msg-retry:hover:not(:disabled):not([aria-disabled="true"]) {
    color: var(--accent);
  }
</style>
