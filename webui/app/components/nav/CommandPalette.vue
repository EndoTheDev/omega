<template>
  <!--
    the command palette: fixed top-center above every chrome, and it never touches the
    agent. Its FIELD is not rendered here - it teleports into the top bar's palette
    seat, leaving this panel as the results dropdown hanging below the bar. The dialog
    behavior (role, Escape, outside press) comes from the kit's Dialog wrapper.
  -->
  <KitDialog
    :open="open"
    :modal="false"
    :dismissible="true"
    :close-on-outside-press="true"
    :persistent-elements="persistent"
    initial-focus="none"
    content-class="command-palette"
    aria-label="Command palette"
    @close="$emit('close')">
    <!--
      the seat swap: `disabled` is the mobile fallback - below 768px the nav cluster is
      display:none, so there is no seat to fill and the input renders here in the panel.
    -->
    <Teleport
      to="#nav-palette-slot"
      :disabled="!inPlace">
      <KitAutocomplete
        ref="inputEl"
        :class="inPlace ? 'nav-palette-input is-live' : 'command-palette-input'"
        :model-value="query"
        placeholder="Type a command..."
        aria-label="Command palette search"
        @update:model-value="onQuery"
        @keydown="onKey" />
    </Teleport>
    <ul
      ref="listEl"
      class="command-palette-list"
      role="listbox"
      aria-label="commands">
      <li
        v-for="(c, i) in visible"
        :key="c.id"
        :class="{ active: i === active, dimmed: c.dimmed }"
        role="option"
        :aria-selected="i === active"
        :aria-disabled="c.dimmed || undefined"
        @mouseenter="active = i"
        @click="run(c)">
        <span class="command-text">
          <span class="command-title">{{ c.title }}</span>
          <span
            v-if="c.description"
            class="command-desc">{{ c.description }}</span>
        </span>
        <!-- the keybinding-hint column: the layout stays VS Code's two-column row, so a
             hint lands without churn -->
        <span
          v-if="c.hint"
          class="command-hint">{{ c.hint }}</span>
      </li>
      <li
        v-if="visible.length === 0"
        class="command-none">
        no matching command
      </li>
    </ul>
  </KitDialog>
</template>

<script setup lang="ts">
  import {
    Teleport,
    computed,
    nextTick,
    ref,
    watch,
  } from "vue";
  import {
    clampIndex,
    filterPaletteCommands,
    type PaletteCommand,
  } from "../../composables/commandRegistry";
  import KitAutocomplete from "../ui/KitAutocomplete.vue";
  import KitDialog from "../ui/KitDialog.vue";

  const props = defineProps<{
    open: boolean;
    commands: readonly PaletteCommand[];
    // the top bar's palette seat is real estate this panel borrows: true on desktop, false
    // below the drawer breakpoint where the cluster is display:none and the field stays here
    inPlace: boolean;
  }>();

  const emit = defineEmits<{
    (e: "close"): void;
  }>();

  const query = ref("");
  const active = ref(0);
  const inputEl = ref<{ focus: () => void; contains: (node: Node | null) => boolean } | null>(null);
  const listEl = ref<HTMLUListElement | null>(null);

  const visible = computed(() =>
    props.open ? filterPaletteCommands(query.value, props.commands) : [],
  );

  watch(
    () => props.open,
    (o) => {
      if (!o) return;
      query.value = "";
      active.value = 0;
      void nextTick(() => inputEl.value?.focus());
    },
  );

  // crossing the drawer breakpoint moves the field between the bar's seat and the panel (the
  // Teleport re-mounts it), so the palette carries its caret across - a live resize must
  // never leave a field on screen that typing cannot reach.
  watch(
    () => props.inPlace,
    () => {
      if (!props.open) return;
      void nextTick(() => inputEl.value?.focus());
    },
  );

  function onQuery(value: string) {
    query.value = value;
    active.value = 0;
  }

  // the row under the selection stays visible - the list scrolls, the selection never.
  watch(active, () => {
    const list = listEl.value;
    if (!list) return;
    list.children[active.value]?.scrollIntoView({ block: "nearest" });
  });

  function onKey(e: KeyboardEvent) {
    if (e.key === "ArrowDown") {
      e.preventDefault();
      active.value = clampIndex(active.value, 1, visible.value.length);
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      active.value = clampIndex(active.value, -1, visible.value.length);
    } else if (e.key === "Enter") {
      e.preventDefault();
      const c = visible.value[active.value];
      if (c) run(c);
    } else if (e.key === "Escape") {
      e.preventDefault();
      emit("close");
    }
  }

  function run(c: PaletteCommand) {
    emit("close");
    void c.run();
  }

  // the teleported field and the shell trigger are the palette's own surfaces even
  // though they sit outside the results panel; every other press is outside.
  function persistent(): Element[] {
    if (typeof document === "undefined") return [];
    const out: Element[] = [];
    const seat = document.querySelector("#nav-palette-slot");
    if (seat) out.push(seat);
    out.push(...document.querySelectorAll("[data-palette-trigger]"));
    return out;
  }
</script>
