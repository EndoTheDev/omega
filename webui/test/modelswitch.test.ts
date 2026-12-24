// omega webui: the model-switch dialog's rules. The trigger arithmetic and the three
// outcomes are pinned here as pure functions (no DOM); the SFC pins then prove the wiring
// - the probe runs before any switch, the dialog is a real alertdialog with exactly three
// outcomes, and no "don't ask again" escape hatch exists.
// Run: node --test test/modelswitch.test.ts
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath, URL } from "node:url";

import {
  closeModelSwitchDialog,
  modelSwitchDialogOpen,
  openModelSwitchDialog,
  planModelSwitch,
  runModelSwitchChoice,
  type ModelSwitchIO,
} from "../app/composables/modelSwitch.ts";

const root = fileURLToPath(new URL("..", import.meta.url));
const read = (...parts: string[]) => readFileSync(join(root, ...parts), "utf8");

const chatTab = read("app", "components", "ChatTab.vue");
const dialog = read("app", "components", "chat", "ModelSwitchDialog.vue");
const app = read("app", "app.vue");

describe("the trigger: only a smaller window prompts", () => {
  it("a target that fits applies with no dialog", () => {
    assert.deepEqual(planModelSwitch({ tokens: 8000, context_window: 128000 }), {
      kind: "apply",
    });
    assert.deepEqual(planModelSwitch({ tokens: 8000, context_window: 8000 }), {
      kind: "apply",
    });
  });

  it("a smaller window prompts and carries the numbers", () => {
    assert.deepEqual(planModelSwitch({ tokens: 12000, context_window: 8192 }), {
      kind: "prompt",
      tokens: 12000,
      window: 8192,
      loss: 3808,
    });
  });

  it("no probe (no session, failed call) applies silently", () => {
    assert.deepEqual(planModelSwitch(null), { kind: "apply" });
  });

  it("an unreported window never prompts on its own", () => {
    assert.deepEqual(planModelSwitch({ tokens: 50000, context_window: 0 }), {
      kind: "apply",
    });
  });
});

describe("the three outcomes", () => {
  function io(
    log: string[],
    opts?: { failCompact?: boolean; after?: { tokens: number; context_window: number } | null },
  ): ModelSwitchIO {
    return {
      compact: async () => {
        log.push("compact");
        if (opts?.failCompact) throw new Error("compactor offline");
        return "compacted this conversation - 12 rows folded";
      },
      report: (line) => log.push(`report:${line}`),
      probe: async () => {
        log.push("probe");
        return opts?.after ?? null;
      },
      apply: () => log.push("apply"),
    };
  }

  it("compact and switch: the answer lands BEFORE the switch, after the re-probe", async () => {
    const log: string[] = [];
    const out = await runModelSwitchChoice(
      "compact",
      io(log, { after: { tokens: 4000, context_window: 8192 } }),
    );
    assert.deepEqual(log, [
      "compact",
      "report:compacted this conversation - 12 rows folded",
      "probe",
      "apply",
    ]);
    assert.equal(out.applied, true);
    assert.match(out.report ?? "", /compacted/);
  });

  it("a compact that frees too little HOLDS the switch and reports the overflow", async () => {
    const log: string[] = [];
    const out = await runModelSwitchChoice(
      "compact",
      io(log, { after: { tokens: 12000, context_window: 8192 } }),
    );
    assert.deepEqual(log, ["compact", "report:compacted this conversation - 12 rows folded", "probe"]);
    assert.equal(out.applied, false);
    assert.deepEqual(out.stillOver, { tokens: 12000, window: 8192, loss: 3808 });
  });

  it("switch anyway: applies, never compacts", async () => {
    const log: string[] = [];
    const out = await runModelSwitchChoice("anyway", io(log));
    assert.deepEqual(log, ["apply"]);
    assert.equal(out.applied, true);
  });

  it("cancel: touches nothing", async () => {
    const log: string[] = [];
    const out = await runModelSwitchChoice("cancel", io(log));
    assert.deepEqual(log, []);
    assert.equal(out.applied, false);
  });

  it("a failed compact NEVER applies the switch (no silent truncation)", async () => {
    const log: string[] = [];
    const out = await runModelSwitchChoice(
      "compact",
      io(log, { failCompact: true }),
    );
    assert.deepEqual(log, ["compact"]);
    assert.equal(out.applied, false);
    assert.match(out.error ?? "", /compactor offline/);
  });
});

describe("the wiring (SFC source pins)", () => {
  it("the pick is probed, and only a fitting plan applies", () => {
    assert.match(chatTab, /fetchSessionContext\(id, v\)/, "the probe carries the target slot");
    assert.match(chatTab, /planModelSwitch\(await fetchSessionContext/, "the plan reads the probe");
    assert.match(
      chatTab,
      /if \(plan\.kind === "apply"\) \{\s*\n\s*applyModel\(v\);/,
      "the silent path applies through the plan, never around it",
    );
    const emits = chatTab.match(/emit\("update:model", v\)/g) ?? [];
    assert.equal(emits.length, 1, "one apply door (applyModel) in the whole tab");
  });

  it("the compact rides the existing /compact path", () => {
    assert.match(chatTab, /dispatchCommand\("\/compact", "", id\)/, "one compact door");
    assert.match(chatTab, /report: \(line\)/, "the answer is landed, not dropped");
  });

  it("the compact is re-probed, and a short compact HOLDS the switch", () => {
    assert.match(chatTab, /probe: async \(\) =>/, "the tab re-reads the context after the compact");
    assert.match(chatTab, /result\.stillOver/, "the overflow keeps the dialog up");
  });

  it("the dialog is a modal alertdialog with exactly three outcomes", () => {
    assert.match(dialog, /import KitAlertDialog from "\.\.\/ui\/KitAlertDialog\.vue"/);
    assert.match(dialog, /<KitAlertDialog\b/);
    assert.match(dialog, /:open="true"/);
    assert.match(dialog, /compact and switch/);
    assert.match(dialog, /switch anyway/);
    assert.match(dialog, /\n\s+cancel\n/, "the third outcome is a Cancel button");
    assert.match(dialog, /@cancel="\$emit\('cancel'\)"/, "Escape cancels through the wrapper");
  });

  it("the dialog shows current, window, and the loss", () => {
    assert.match(dialog, /\{\{ short\(tokens\) \}\}/);
    assert.match(dialog, /\{\{ short\(window\) \}\}/);
    assert.match(dialog, /\{\{ short\(loss\) \}\}/);
  });

  it("no 'don't ask again' preference exists anywhere in the path", () => {
    for (const src of [dialog, chatTab]) {
      assert.doesNotMatch(src, /don'?t ask/i);
      assert.doesNotMatch(src, /localStorage/, "the condition decides, never a stored choice");
    }
  });

  it("type-to-capture yields to the open model dialog", () => {
    assert.match(app, /modalOpen: !!deleteId\.value \|\| modelSwitchDialogOpen\.value/);
    assert.match(chatTab, /openModelSwitchDialog\(\)/, "a pane claims its gate slot on open");
    assert.match(chatTab, /closeModelSwitchDialog\(\)/, "and gives it back on close");
    assert.doesNotMatch(
      chatTab,
      /modelSwitchDialogOpen\.value\s*=/,
      "panes never assign the shared gate directly",
    );
  });
});

describe("the shell gate counts one slot per open pane", () => {
  it("stays closed while a second pane's dialog is still up", () => {
    assert.equal(modelSwitchDialogOpen.value, false);
    openModelSwitchDialog();
    openModelSwitchDialog();
    assert.equal(modelSwitchDialogOpen.value, true);
    closeModelSwitchDialog();
    assert.equal(
      modelSwitchDialogOpen.value,
      true,
      "one pane closing must not re-arm type-to-capture behind another modal",
    );
    closeModelSwitchDialog();
    assert.equal(modelSwitchDialogOpen.value, false);
  });

  it("never goes below closed", () => {
    closeModelSwitchDialog();
    assert.equal(modelSwitchDialogOpen.value, false);
  });
});
