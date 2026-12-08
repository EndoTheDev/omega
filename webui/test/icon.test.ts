// omega webui: THE ICONSET TEST. One iconset, one
// wrapper, one import path - structural pins, since the node suite has
// no DOM:
//   1. every dockable-registry icon name exists in the iconset;
//   2. the Icon wrapper is the ONLY component importing lucide-vue-next;
//   3. the composables map is the only place a lucide component is
//      named, and no app source ships a hand-rolled inline <svg> any
//      more (the grep-checkable acceptance: zero icons outside the
//      wrapper's chain);
//   4. the sidebar tab strips are icon-only chips with accessible names.
// Run: node --test webui/test/
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

const root = fileURLToPath(new URL("..", import.meta.url));
const read = (rel: string) => readFileSync(`${root}/${rel}`, "utf8");

import { DOCKABLES } from "../app/composables/dockables.ts";
import { ICON_NAMES } from "../app/composables/icons.ts";

test("every dockable icon is a name in the iconset", () => {
  const set = ICON_NAMES as readonly string[];
  for (const d of DOCKABLES) {
    assert.ok(
      set.includes(d.icon),
      `${d.id}: icon "${d.icon}" is not a vocabulary entry`,
    );
  }
});

test("the sidebar vocabulary covers the tab strip (one name one meaning)", () => {
  const set = new Set(ICON_NAMES as readonly string[]);
  for (const expected of [
    "sidebar", "files", "cron", "logs", "skills", "tools", "agents",
    "settings", "kanban", "insights", "inbox",
  ]) {
    assert.ok(set.has(expected), `the tab vocabulary carries "${expected}"`);
  }
  assert.ok(!set.has("bell"), "the bell is not a vocabulary entry");
  assert.ok(!set.has("extensions"), "the puzzle left with the retired modules tab");
  assert.ok(set.has("brain"), "thinking block glyph exists");
  assert.equal(
    read("app/composables/icons.ts").includes("tools: Wrench"),
    true,
    "tools (tab AND tool-call block) is the wrench",
  );
});

test("lucide-vue-next is imported ONLY by the iconset composable", () => {
  // grep the SPA source: the vocabulary composable is the ONLY import surface.
  const scan = [
    "app/app.vue",
    "app/composables/compose.ts",
    "app/composables/dockables.ts",
    "app/composables/icons.ts",
    "app/components/DockPane.vue",
    "app/components/DockGhost.vue",
    "app/components/ChatItem.vue",
    "app/components/ChatTab.vue",
    "app/components/chat/AppComposer.vue",
    "app/components/chat/ChatMessage.vue",
    "app/components/chat/ModelSelect.vue",
    "app/components/chat/ThinkingBlock.vue",
    "app/components/chat/ToolCallLine.vue",
    "app/components/chat/VariantSwitcher.vue",
    "app/components/chat/WorkspaceSelect.vue",
    "../harness/files/ui/FileTree.vue",
    "../harness/files/ui/FilesTab.vue",
    "app/components/InspectorPanel.vue",
    "../harness/files/ui/rowicon.ts",
    "../harness/notifications/ui/NotificationsPanel.vue",
    "app/components/shell/NotificationToasts.vue",
    "app/components/settings/SettingsTab.vue",
    "app/components/settings/ModulesSection.vue",
    "app/components/shell/MenuBar.vue",
    "../harness/store/ui/AppSidebar.vue",
  ];
  const offenders = scan
    .filter((f) => read(f).includes('from "lucide-vue-next"'))
    .sort();
  assert.deepEqual(offenders, ["app/composables/icons.ts"]);
  assert.equal(
    read("app/components/ui/Icon.vue").includes('"../../composables/icons"'),
    true,
    "the wrapper resolves names through the iconset composable",
  );
});

test("zero hand-rolled inline SVG in application components", () => {
  for (const f of [
    "app/components/DockPane.vue",
    "app/components/DockGhost.vue",
    "../harness/files/ui/FileTree.vue",
    "../harness/files/ui/rowicon.ts",
    "../harness/notifications/ui/NotificationsPanel.vue",
    "app/components/shell/NotificationToasts.vue",
    "app/components/settings/SettingsTab.vue",
    "app/components/settings/ModulesSection.vue",
    "app/components/shell/MenuBar.vue",
    "../harness/store/ui/AppSidebar.vue",
    "app/components/chat/ToolCallLine.vue",
    "app/components/chat/ThinkingBlock.vue",
  ]) {
    assert.ok(!read(f).includes("<svg"), `${f}: no inline svg`);
  }
});

test("the Icon wrapper renders a named icon through the wrapper contract", () => {
  const icon = read("app/components/ui/Icon.vue");
  assert.match(icon, /defineProps<\{/, "props declaration");
  assert.match(icon, /name: string/, "the semantic NAME prop");
  assert.match(icon, /:size="size"/, "size flows through the wrapper");
  assert.match(icon, /:stroke-width="strokeWidth"/, "stroke flows through the wrapper");
  assert.match(icon, /aria-hidden="true"/, "glyphs are decoration");
  assert.match(
    read("app/composables/icons.ts"),
    /throw new Error\(\`iconset: unknown icon/,
    "a typo renders a build bug, not a blank box",
  );
});

test("the chat blocks wear their vocabulary glyphs", () => {
  const tool = read("app/components/chat/ToolCallLine.vue");
  assert.match(tool, /class="tool-ic"/, "the tool call row's icon slot");
  assert.match(tool, /name="tools"/, "tool calls share the tools-tab wrench");
  const think = read("app/components/chat/ThinkingBlock.vue");
  assert.match(think, /name="brain"/, "the thinking block's brain glyph");
});

test("sidebar tab strips are ICON-ONLY chips with accessible names", () => {
  const pane = read("app/components/DockPane.vue");
  const strip = read("app/components/ui/TabStrip.vue");
  assert.match(pane, /iconTabs\s*=/, "the icon-tabs rule exists");
  // canvas C2: the ZONE decides (a sidebar stack leaf takes the same strip), not.
  assert.match(pane, /inSidebarZone/, "the sidebar zone drives the strip");
  assert.match(pane, /const pinned = computed\(\(\) => props\.node\.edge !== undefined \|\| inSidebarZone\.value\)/,
    "both sidebars - and their stack leaves - iconified");
  // the chips are the kit's data read: the host still passes the resolved glyph, and the
  // KIT gates its rendering on the icon-only flag (a text chip renders no glyph).
  assert.match(pane, /icon: tabIcon\(t\)/, "the chip gets the resolved glyph");
  assert.match(strip, /v-if="tab\.icon && tab\.iconOnly"/, "the glyph rides the icon-only chip only");
  assert.match(pane, /iconOnly: iconTabs\.value/, "the pinned rule reaches the kit");
  assert.match(strip, /:aria-label="tab\.iconOnly \? tab\.title : undefined"/,
    "aria-label carries the tab name");
  assert.match(strip, /:title="tab\.title"/, "the tooltip stays");
});

test("a TEXT chip renders the title and no glyph; an ICON-ONLY chip the reverse", () => {
  const strip = read("app/components/ui/TabStrip.vue");
  assert.match(strip, /v-if="!tab\.iconOnly"\s*class="dock-tab-title"/s,
    "text chips keep the label");
  assert.match(strip, /v-if="tab\.icon && tab\.iconOnly"/,
    "the glyph rides the icon-only chip alone - no icon + title pair ever renders");
});

test("sidebar icon chips are 32px centered (t_a3b28c37, tuned t_b53dc6e0)", () => {
  const pane = read("app/components/DockPane.vue");
  const strip = read("app/components/ui/TabStrip.vue");
  const css = read("app/assets/css/main.css");
  // the chip shape rides the ICON-ONLY flag only: main/bottom text tabs never take.
  assert.match(strip, /'ic-only':\s*tab\.iconOnly/,
    "the ic-only class is gated on the kit's icon-only flag");
  assert.match(pane, /iconOnly: iconTabs\.value/, "resolved from the pin predicate");
  // the css companion: fixed width, symmetric (zero) padding, centered packing.
  const rule = css.match(/\.dock-pane\.pinned \.dock-tab\.ic-only\s*\{[^}]*\}/);
  assert.ok(rule, "the ic-only css companion exists");
  for (const needle of ["flex: none", "width: 32px", "padding: 0",
    "justify-content: center"]) {
    assert.match(rule[0], new RegExp(needle.replace(/[:()]/g, "\\$&")),
      `the chip rule carries "${needle}"`);
  }
  // one pinned shape: the pinned text-tab block the ic-only rule used to outrank is gone with
  // the unified predicate (a pinned strip renders no label, so no text shape is needed)
  assert.doesNotMatch(css, /\.dock-pane\.pinned \.dock-tab\s*\{/,
    "no pinned text-tab shape survives");
  assert.match(css, /\.dock-tab\s*\{[^}]*min-width: 72px/,
    "the base tab keeps its 72px text-tab min-width");
});
