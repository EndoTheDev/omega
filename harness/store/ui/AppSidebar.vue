<template>
  <aside class="sessions" :class="{ open: open }">
    <AgentChatList
      :sessions="sessions"
      :active-id="activeId"
      :streaming-ids="streamingIds"
      :open="open"
      :draft-focused="draftFocused"
      :store-off="storeOff"
      @open="forward.open"
      @new="forward.new"
      @ephemeral="forward.ephemeral"
      @pin="forward.pin"
      @archive="forward.archive"
      @branch="forward.branch"
      @rename="forward.rename"
      @remove="forward.remove" />
  </aside>
</template>

<script setup lang="ts">
  import AgentChatList from "./AgentChatList.vue";
  import type { Session } from "~/composables/omega";

  defineProps<{
    sessions: Session[];
    activeId: string | null;
    streamingIds: ReadonlySet<string>;
    open: boolean;
    draftFocused?: boolean;
    /** the store module is off: the list shows the not-saved notice, never rows. */
    storeOff?: boolean;
  }>();

  const emit =
    defineEmits<{
    (e: "open", id: string): void;
    (e: "new"): void;
    (e: "ephemeral"): void;
    (e: "pin", id: string, pinned: boolean): void;
    (e: "archive", id: string, archived: boolean): void;
    (e: "branch", id: string): void;
    (e: "rename", id: string, label: string): void;
    (e: "remove", id: string): void;
  }>();

  const forward = {
    open: (id: string) => emit("open", id),
    new: () => emit("new"),
    ephemeral: () => emit("ephemeral"),
    pin: (id: string, pinned: boolean) => emit("pin", id, pinned),
    archive: (id: string, archived: boolean) => emit("archive", id, archived),
    branch: (id: string) => emit("branch", id),
    rename: (id: string, label: string) => emit("rename", id, label),
    remove: (id: string) => emit("remove", id),
  };
</script>
