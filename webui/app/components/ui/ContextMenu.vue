<template>
  <!--
    omega webui: THE context menu surface. ONE instance for the window (app.vue mounts it);
    every surface feeds the store, so no component ever owns a private menu. The behavior
    (role=menu, items, Escape, outside press) is the foundation's Menu; the store keeps the
    placement input and the keyboard grammar so a focused terminal cannot swallow Escape.
  -->
  <Teleport to="body">
    <Menu
      v-if="contextMenuOpen"
      :open="contextMenuOpen"
      :modal="'pointer'"
      @update:open="onMenuOpen">
      <MenuContent
        :anchor="anchor"
        side="bottom"
        align="start"
        :side-offset="0"
        :collision-padding="CONTEXT_MENU_MARGIN_PX">
        <template #render="sp">
          <div
            v-bind="sp.props"
            ref="rootEl"
            class="context-menu"
            :class="{ measured: contextMenuMeasured }"
            aria-label="context menu"
            @contextmenu.prevent
            @pointerdown.stop>
            <p
              v-if="contextMenuCaption"
              class="context-menu-caption">
              {{ contextMenuCaption }}
            </p>
            <template
              v-for="(entry, i) in contextMenuEntries"
              :key="entryKey(entry, i)">
              <MenuSeparator
                v-if="isSeparator(entry)"
                class="context-menu-sep" />
              <MenuCheckboxItem
                v-else-if="entry.checked !== undefined"
                :value="entry.id"
                :label="entry.label"
                :checked="entry.checked"
                :disabled="entry.disabled"
                @update:checked="runContextMenuItem(i)">
                <template #render="ip">
                  <button
                    v-bind="ip.props"
                    type="button"
                    class="context-menu-item"
                    :class="{ active: i === contextMenuActive, danger: entry.danger, nested: entry.nested }"
                    :disabled="entry.disabled"
                    @mouseenter="setContextMenuActive(i)">
                    <span
                      class="context-menu-check"
                      aria-hidden="true">{{ entry.checked ? "✓" : "" }}</span>
                    <Icon
                      v-if="entry.icon"
                      class="context-menu-icon"
                      :name="entry.icon"
                      :size="13" />
                    <span class="context-menu-label">{{ entry.label }}</span>
                    <span
                      v-if="entry.shortcut"
                      class="context-menu-shortcut">{{ entry.shortcut }}</span>
                  </button>
                </template>
              </MenuCheckboxItem>
              <MenuItem
                v-else
                :value="entry.id"
                :label="entry.label"
                :disabled="entry.disabled"
                :destructive="entry.danger"
                :shortcut="entry.shortcut"
                @select="runContextMenuItem(i)">
                <template #render="ip">
                  <button
                    v-bind="ip.props"
                    type="button"
                    class="context-menu-item"
                    :class="{ active: i === contextMenuActive, danger: entry.danger, nested: entry.nested }"
                    :disabled="entry.disabled"
                    @mouseenter="setContextMenuActive(i)">
                    <Icon
                      v-if="entry.icon"
                      class="context-menu-icon"
                      :name="entry.icon"
                      :size="13" />
                    <span class="context-menu-label">{{ entry.label }}</span>
                    <span
                      v-if="entry.shortcut"
                      class="context-menu-shortcut">{{ entry.shortcut }}</span>
                  </button>
                </template>
              </MenuItem>
            </template>
          </div>
        </template>
      </MenuContent>
    </Menu>
  </Teleport>
</template>

<script setup lang="ts">
  import { nextTick, onBeforeUnmount, onMounted, ref, watch } from "vue";
  import { Menu, MenuCheckboxItem, MenuContent, MenuItem, MenuSeparator } from "@ui-sdk/vue/menu";
  import Icon from "./Icon.vue";
  import {
    CONTEXT_MENU_MARGIN_PX,
    closeContextMenu,
    contextMenuActive,
    contextMenuCaption,
    contextMenuEntries,
    contextMenuMeasured,
    contextMenuOpen,
    contextMenuPlacement,
    handleContextMenuKey,
    isSeparator,
    runContextMenuItem,
    setContextMenuActive,
    setContextMenuSize,
    type ContextMenuEntry,
  } from "../../composables/contextMenu.ts";
  import { installContentMenuFallback } from "../../composables/contentMenus.ts";

  const rootEl = ref<HTMLElement | null>(null);
  const anchor = ref<{ x: number; y: number }>({ x: 0, y: 0 });

  function entryKey(entry: ContextMenuEntry, index: number): string {
    return isSeparator(entry) ? "sep-" + index : entry.id;
  }

  function onMenuOpen(open: boolean) {
    if (!open) closeContextMenu();
  }

  // the store's placement at open time is the click point; the kit flips and clamps from it
  // while the real box is measured for the store's pure placement contract
  watch(contextMenuOpen, async (o) => {
    if (!o) return;
    const p = contextMenuPlacement.value;
    anchor.value = { x: p?.left ?? 0, y: p?.top ?? 0 };
    await nextTick();
    const el = rootEl.value;
    if (!el) return;
    setContextMenuSize(el.offsetWidth, el.offsetHeight);
  });

  // Escape / arrows / Enter ride the window in the CAPTURE phase: a menu never steals the
  // caret from the composer, but a focused child that owns its keys - a terminal's xterm
  // forwards the key to the shell and stops it from bubbling - cannot swallow the menu's
  // own grammar on its way up. A consumed chord stops there.
  function onKey(e: KeyboardEvent) {
    if (!contextMenuOpen.value) return;
    if (!handleContextMenuKey(e.key)) return;
    e.preventDefault();
    e.stopPropagation();
  }

  // click anywhere outside closes. pointerdown, not click: it lands before the opening
  // gesture's own click, so the right-click that opened the menu cannot close it on the way
  // out. The surface stops its own pointerdown, so an in-menu press never reaches this.
  function onDocPointer(e: PointerEvent) {
    if (!contextMenuOpen.value) return;
    const target = e.target as Node | null;
    if (target && rootEl.value?.contains(target)) return;
    handleContextMenuKey("Escape");
  }

  // the window's last contextmenu listener: an editable field and a stray selection answer
  // even where no surface wired them. Surfaces that register rows preventDefault first, so
  // the fallback never competes with them.
  let removeFallback: (() => void) | null = null;

  onMounted(() => {
    window.addEventListener("keydown", onKey, true);
    document.addEventListener("pointerdown", onDocPointer);
    removeFallback = installContentMenuFallback();
  });
  onBeforeUnmount(() => {
    window.removeEventListener("keydown", onKey, true);
    document.removeEventListener("pointerdown", onDocPointer);
    removeFallback?.();
    removeFallback = null;
  });
</script>

<style scoped>
  .context-menu {
    position: fixed;
    z-index: 250;
    min-width: 170px;
    max-width: 280px;
    padding: 4px;
    display: flex;
    flex-direction: column;
    gap: 2px;
    background: var(--z2);
    border: 1px solid var(--stroke);
    border-radius: var(--r-card);
    box-shadow: var(--shadow-2);
    user-select: none;
    visibility: hidden;
  }
  .context-menu.measured {
    visibility: visible;
  }
  .context-menu-caption {
    margin: 0;
    padding: 2px 8px 4px;
    border-bottom: 1px solid var(--stroke);
    color: var(--text-dim);
    font-size: 10px;
    white-space: nowrap;
  }
  .context-menu-item {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 18px;
    width: 100%;
    padding: 6px 10px;
    background: none;
    border: none;
    border-radius: var(--r-chip);
    color: var(--text);
    font-family: var(--sans);
    font-size: 13px;
    text-align: left;
    cursor: pointer;
    white-space: nowrap;
  }
  .context-menu-item:hover:not(:disabled),
  .context-menu-item.active {
    background: var(--z1-raised);
  }
  .context-menu-item.danger {
    color: var(--err);
  }
  /* a tree child (the restore list's member under its host): one indent step */
  .context-menu-item.nested {
    padding-left: 26px;
  }
  /* the state column: an empty cell still holds its width, so the labels align */
  .context-menu-check {
    flex: none;
    width: 11px;
    color: var(--accent);
    font-size: 12px;
    text-align: center;
  }
  .context-menu-label {
    flex: 1 1 auto;
  }
  /* a declared glyph: 13px, the row-action size, and it never takes the label's room */
  .context-menu-icon {
    flex: none;
    color: var(--text-dim);
  }
  .context-menu-item:disabled {
    opacity: 0.4;
    cursor: default;
  }
  .context-menu-shortcut {
    color: var(--text-dim);
    font-family: var(--mono);
    font-size: 11px;
  }
  .context-menu-sep {
    height: 1px;
    margin: 4px 2px;
    background: var(--stroke);
  }
  .context-menu-sep:empty {
    display: block;
  }
</style>
