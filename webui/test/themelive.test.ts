// omega webui: the theme list loads LIVE. The server re-reads themes/*.yaml on every
// GET /themes; the client used to fetch once at boot, so a file dropped while omega ran
// only appeared after a restart. The settings tab is a persistent dock tab, so "open" is
// its on-screen EDGE (the active tab of its pane), never its mere presence.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { nextTick, watch } from "vue";

import { createThemeList, themePaint } from "../app/composables/themeList.ts";
import { makePane, openTab, focusTab, findComponentPane } from "../app/composables/dock.ts";
import {
  applyThemeTokens,
  normalizeThemesPayload,
  themePickOptions,
  DEFAULT_THEME_ID,
} from "../app/composables/omega.ts";

const root = fileURLToPath(new URL("..", import.meta.url));
const read = (rel: string) => readFileSync(`${root}/${rel}`, "utf8");

const wire = (themes: unknown[]) => normalizeThemesPayload({ themes });

const palm = { id: "palm", name: "Midnight Palm", base: "light", tokens: { accent: "#ff0000" } };
const jade = { id: "jade", name: "Jade", base: "dark", tokens: { accent: "#00ff00" } };

type FakeStyle = Map<string, string>;

function fakeStyle(): FakeStyle {
  const map: FakeStyle = new Map();
  const asDecl = map as unknown as CSSStyleDeclaration;
  (asDecl as Record<string, unknown>).setProperty = (k: string, v: string) => map.set(k, v);
  (asDecl as Record<string, unknown>).removeProperty = (k: string) => map.delete(k);
  return map;
}

test("the settings-open edge refetches: a file added while omega runs grows the picker", async () => {
  let calls = 0;
  const list = createThemeList(async () => {
    calls += 1;
    return wire(calls === 1 ? [palm] : [palm, jade]);
  });

  await list.refresh();
  assert.deepEqual(themePickOptions(list.themes.value), [
    "default",
    { value: "palm", label: "Midnight Palm" },
  ]);

  await list.noteOpen(true);
  assert.equal(calls, 2, "opening settings refetches the list");
  assert.deepEqual(themePickOptions(list.themes.value), [
    "default",
    { value: "palm", label: "Midnight Palm" },
    { value: "jade", label: "Jade" },
  ]);
});

test("only a RISING edge refetches: a re-focus while open, and a close, fetch nothing", async () => {
  let calls = 0;
  const list = createThemeList(async () => {
    calls += 1;
    return wire([palm]);
  });

  await list.noteOpen(false);
  assert.equal(calls, 0, "a closed tab asks for nothing");
  await list.noteOpen(true);
  assert.equal(calls, 1);
  await list.noteOpen(true);
  assert.equal(calls, 1, "already open: no second fetch");
  await list.noteOpen(false);
  await list.noteOpen(true);
  assert.equal(calls, 2, "a fresh look after leaving refetches");
});

test("the new theme paints in place - the token set swaps with no reload", async () => {
  const list = createThemeList(async () => wire([jade]));
  await list.refresh();

  const paint = themePaint("jade", list.themes.value);
  assert.ok(paint, "the just-listed theme resolves");
  assert.equal(paint!.base, "dark");
  const style = fakeStyle();
  applyThemeTokens(style as unknown as CSSStyleDeclaration, paint!.tokens);
  assert.equal(style.get("--accent"), "#00ff00");

  assert.equal(themePaint(DEFAULT_THEME_ID, list.themes.value), null, "default keeps the built-in palette");
});

test("the seeded default.yaml never paints over the built-in palette", () => {
  // seedDefaultTheme writes this file into every themes dir (base: dark), so it is
  // ALWAYS in the list - its id names the built-in palettes and must stay unpainted
  const seeded = wire([
    { id: "default", name: "Default", base: "dark", tokens: { accent: "#7aa2f7" } },
    jade,
  ]);
  assert.equal(themePaint(DEFAULT_THEME_ID, seeded), null);
  assert.equal(themePaint("jade", seeded)?.base, "dark", "a user theme still paints");
});

test("the load gate opens with the list, not after it: the boot watcher sees a settled load", async () => {
  const list = createThemeList(async () => wire([palm]));
  let seen: boolean | null = null;
  const stop = watch(
    list.themes,
    () => {
      seen = list.loaded.value;
    },
    { deep: true },
  );
  await list.refresh();
  await nextTick();
  stop();
  assert.equal(seen, true, "the assignment watcher runs with loaded already true");
});

test("a server-flagged broken theme never enters the options and never paints", async () => {
  const themes = wire([palm, { id: "junk", name: "Junk", error: "unknown token" }]);
  assert.deepEqual(themePickOptions(themes), [
    "default",
    { value: "palm", label: "Midnight Palm" },
  ]);
  assert.equal(themePaint("junk", themes), null);
});

test("a failed refresh keeps the palette in use (a blip is not a deletion)", async () => {
  let up = true;
  const list = createThemeList(async () => {
    if (!up) throw new Error("themes: 502");
    return wire([palm]);
  });

  await list.refresh();
  up = false;
  await list.noteOpen(true);
  assert.deepEqual(list.themes.value.map((t) => t.id), ["palm"]);
  assert.equal(list.loaded.value, true);
});

test("the on-screen edge is the ACTIVE tab of its pane, not the tab's presence", () => {
  const pane = makePane("chat");
  const withSettings = openTab(pane, pane.id, { component: "settings", key: "k-settings" });
  assert.ok(findComponentPane(withSettings, "settings"), "a freshly opened settings tab is on screen");

  const backgrounded = focusTab(withSettings, pane.id, 0);
  assert.equal(
    findComponentPane(backgrounded, "settings"),
    null,
    "still in the dock, but a chat tab owns the pane - no refetch edge",
  );

  const again = focusTab(backgrounded, pane.id, 1);
  assert.ok(findComponentPane(again, "settings"), "coming back is a fresh edge");
});

test("the app keys the refetch on that edge and the picker reads the refreshed prop", () => {
  const app = read("app/app.vue");
  const settings = read("app/components/settings/SettingsTab.vue");

  assert.match(app, /findComponentPane\(dock\.tree\.value, "settings"\) !== null/);
  assert.match(app, /watch\(settingsOnScreen, \(on\) => void noteSettingsThemes\(on\)\)/);
  // the boot load and every explicit open intent both go through the same refresher
  const refreshes = app.match(/void refreshUserThemes\(\)/g) ?? [];
  assert.ok(refreshes.length >= 2, `expected boot + open call sites, got ${refreshes.length}`);
  assert.doesNotMatch(app, /loadUserThemes/, "the boot-only loader is gone");

  assert.match(settings, /const themeOptions = computed\(\(\) => themePickOptions\(props\.userThemes\)\)/);
});
