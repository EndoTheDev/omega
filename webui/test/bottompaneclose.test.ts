// omega webui: the bottom pane's own X. The edge is pinned, so its close is the
// menubar toggle's hide - the same door that records the closed edge in the layout
// record - never a pane remove. The glyph and class are the strip's existing close,
// so the shell keeps ONE close control.
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

import { createDock, findEdgePane, DOCK_LAYOUT_KEY } from "../app/composables/dock.ts";

const root = fileURLToPath(new URL("..", import.meta.url));
const read = (rel: string) => readFileSync(`${root}/${rel}`, "utf8");

class MemoryStorage {
  private m = new Map<string, string>();
  getItem(k: string): string | null {
    return this.m.get(k) ?? null;
  }
  setItem(k: string, v: string): void {
    this.m.set(k, String(v));
  }
  removeItem(k: string): void {
    this.m.delete(k);
  }
  get length(): number {
    return this.m.size;
  }
  key(): string | null {
    return null;
  }
  clear(): void {
    this.m.clear();
  }
}

const flush = () => new Promise((r) => setTimeout(r, 0));

describe("the bottom pane's X", () => {
  const pane = read("app/components/DockPane.vue");

  it("exists on the bottom pane and nowhere the shell already carries a close", () => {
    // ONE close glyph (×) sits in the band, and it is the bottom edge's own button:
    // the menubar toggle's hide, which is what remembers the closed edge.
    assert.match(
      pane,
      /v-if="node\.edge === 'bottom'"\s+class="dock-tab-btn dock-pane-close"\s+aria-label="close bottom panel"\s+title="close bottom panel"\s+@click\.stop="api\.toggleBottom\(\)">\s+×\s+<\/button>/,
      "the bottom band carries the X, wired to the edge hide",
    );
    const glyphs = pane.match(/>\s*×\s*</g) ?? [];
    assert.equal(glyphs.length, 2, "two X doors: the empty-pane remove and the bottom close");
    // the OTHER X stays the removable-pane door; a pinned side pane never reaches it
    // (canRemovePane refuses pinned panes), so no side pane gains a second close.
    assert.match(pane, /v-if="api\.canRemovePane\(node\.id\)"\s+class="dock-tab-btn"\s+aria-label="remove pane"/);
    assert.doesNotMatch(
      pane,
      /v-if="node\.edge === 'bottom'"[^>]*api\.remove/,
      "the bottom X never routes through the remove door",
    );
  });

  it("closes the pane and the layout record boots it closed", async () => {
    const store = new MemoryStorage();
    const dock = createDock(store);
    assert.ok(findEdgePane(dock.tree.value, "bottom"), "the bottom shell is up");

    dock.toggleBottom();
    await flush();

    assert.equal(findEdgePane(dock.tree.value, "bottom"), null, "the bottom pane is gone");
    const record = JSON.parse(store.getItem(DOCK_LAYOUT_KEY) ?? "{}") as { closedEdges?: string[] };
    assert.deepEqual(record.closedEdges, ["bottom"], "the record remembers the closed edge");

    const reloaded = createDock(store);
    assert.equal(findEdgePane(reloaded.tree.value, "bottom"), null, "a reload boots it closed");
  });
});
