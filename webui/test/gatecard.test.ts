// omega webui: unit tests for the approval card's head, facts row and folded command.
// Layers, matching the house patterns:
// the pure helpers (omega.ts): gateCardLine, gateCardCommand, gateCommandOpen;
// the Go sentence cross-check: approval.NoIntentLine in harness/trust/approval/gate.go;
// source pins: GateCard.vue's wiring (components are not importable in node).
// Run: node --test webui/test/ (node >= 23 runs TS natively)
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";

import {
  GATE_NO_INTENT_LINE,
  gateCardCommand,
  gateCardLine,
  gateCommandOpen,
  type PendingVerdictCard,
} from "../app/composables/omega.ts";

const here = dirname(fileURLToPath(import.meta.url));
const webui = join(here, "..");
const repo = join(webui, "..");

function card(over: Partial<PendingVerdictCard> = {}): PendingVerdictCard {
  return {
    id: "c1",
    session_id: "s1",
    title: "remove the build output folder",
    options: [
      { label: "approve", description: "run the command" },
      { label: "deny", description: "refuse; the agent is told the command did not run" },
    ],
    allow_text: true,
    expires_at: 1893456000000,
    ...over,
  };
}

// the line first

test("gateCardLine: the agent's line is the head, as written", () => {
  const c = card({ intent: "Remove the generated build output folder", command: "rm -rf build" });
  assert.equal(gateCardLine(c), "Remove the generated build output folder");
});

test("gateCardLine: no line reads the one clear sentence of spec 7", () => {
  assert.equal(GATE_NO_INTENT_LINE, "The agent gave no line for this call.");
  assert.equal(gateCardLine(card({ intent: "", title: GATE_NO_INTENT_LINE, command: "rm build" })), GATE_NO_INTENT_LINE);
  assert.equal(gateCardLine(card({ title: GATE_NO_INTENT_LINE, command: "rm build" })), GATE_NO_INTENT_LINE);
  assert.equal(gateCardLine(card({ intent: "   ", command: "rm build" })), GATE_NO_INTENT_LINE);
});

test("the sentence matches the one the gate writes on the card", () => {
  const goGate = readFileSync(join(repo, "harness/trust/approval/gate.go"), "utf8");
  assert.ok(
    goGate.includes(`NoIntentLine = "${GATE_NO_INTENT_LINE}"`),
    "approval.NoIntentLine and GATE_NO_INTENT_LINE must be the same words",
  );
});

// the command stands once, folded

test("gateCardCommand: the command field is the block's text, never the line", () => {
  const c = card({ intent: "Remove the build folder", command: "rm -rf build" });
  assert.equal(gateCardCommand(c), "rm -rf build");
  assert.notEqual(gateCardCommand(c), gateCardLine(c));
});

test("gateCardCommand: a card from before the command field keeps its title as the head and shows no command block", () => {
  const old = card({ title: "rm -rf build" });
  assert.equal(old.intent, undefined);
  assert.equal(old.command, undefined);
  assert.equal(gateCardLine(old), "rm -rf build", "the old card is headed by its title, as it always was");
  assert.equal(gateCardCommand(old), "", "no command field, no folded block");
  assert.equal(gateCommandOpen(old), false);
});

test("a card that is not about a tool call keeps its title as the head - the dry-run plan", () => {
  const plan = card({ title: "dry run plan", body: "1. shell.run: echo hello", command: undefined, intent: undefined });
  assert.equal(gateCardLine(plan), "dry run plan", "the plan card's title is the head");
  assert.notEqual(gateCardLine(plan), GATE_NO_INTENT_LINE, "no no-line sentence on a card that asks nothing about a call");
  assert.equal(gateCardCommand(plan), "", "the title is not a command");
  assert.equal(gateCommandOpen(plan), false);
  const verdictCard = card({ title: "Ship the change?", body: "two ways forward" });
  assert.equal(gateCardLine(verdictCard), "Ship the change?");
  assert.equal(gateCardCommand(verdictCard), "");
});

test("gateCardCommand: a card with a line and no command shows no command block", () => {
  assert.equal(gateCardCommand(card({ intent: "Just read the notes", command: "" })), "");
});

test("gateCommandOpen: closed with the agent's line, open when the line is missing", () => {
  assert.equal(gateCommandOpen(card({ intent: "Remove the build folder", command: "rm -rf build" })), false);
  assert.equal(gateCommandOpen(card({ intent: "", command: "rm -rf build" })), true);
  assert.equal(gateCommandOpen(card({ command: "rm -rf build" })), true);
});

// source pins: GateCard.vue

test("GateCard renders the line first, the facts row second, the folded command third", () => {
  const vue = readFileSync(join(webui, "app/components/chat/GateCard.vue"), "utf8");
  assert.match(vue, /\{\{ line \}\}/, "the head renders the gateCardLine helper, not card.title");
  assert.doesNotMatch(vue, /verdict-title">\{\{ card\.title \}\}/, "the raw title is no longer the head");
  assert.match(vue, /v-if="card\.facts"[^>]*class="verdict-facts"/, "the facts row renders only when the gate checked a fact");
  assert.match(vue, /<details\s+v-if="command"[\s\S]*?:open="commandOpen"/, "the command is folded and opens by default with no line");
  assert.match(vue, /<summary class="gate-command-summary">command<\/summary>/, "a click opens the command through the details summary");
  assert.match(vue, /<pre class="gate-command-text">\{\{ command \}\}<\/pre>/, "the command stands once in the folded block");
  assert.match(vue, /gateCardLine/, "the head comes from the pure helper");
  assert.match(vue, /gateCardCommand/, "the command block comes from the pure helper");
  assert.match(vue, /gateCommandOpen/, "the open default comes from the pure helper");

  const head = vue.indexOf("verdict-head");
  const facts = vue.indexOf("verdict-facts");
  const folded = vue.indexOf("gate-command");
  assert.ok(head > 0 && facts > head, "the facts row follows the head");
  assert.ok(folded > facts, "the folded command follows the facts row");
});

test("GateCard keeps the three buttons and the follow-up prompt as they were", () => {
  const vue = readFileSync(join(webui, "app/components/chat/GateCard.vue"), "utf8");
  assert.match(vue, /act\('approve'\)/);
  assert.match(vue, /act\('deny'\)/);
  assert.match(vue, /mode = 'followup'/);
  assert.match(vue, /<span class="verdict-label">approve<\/span>/);
  assert.match(vue, /<span class="verdict-label">deny<\/span>/);
  assert.match(vue, /<span class="verdict-label">follow-up prompt<\/span>/);
  assert.match(vue, /verdict-input/, "the follow-up input surface is unchanged");
});
