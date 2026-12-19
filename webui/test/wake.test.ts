// omega webui: the agent wake-state surface. The tombstones below keep the retired
// shell tab's name on purpose: a re-add of that outlet or opener reds here.
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { existsSync, readFileSync } from "node:fs";
import { fileURLToPath, URL } from "node:url";
import {
  evidenceSummary,
  rowStatus,
  shortWhen,
  verifierVoice,
  type OmegaWakeRow,
  type OmegaEvidenceRow,
} from "../../harness/agents/ui/wakeRows.ts";
import {
  wakeIndex,
  mergedRowDetail,
} from "../../harness/agents/ui/agentsRows.ts";
import { DOCK_COMPONENTS, DOCKABLES } from "../app/composables/dockables.ts";

const root = fileURLToPath(new URL("..", import.meta.url));
const src = (p: string): string => readFileSync(`${root}${p}`, "utf8");
const agentsPanel = src("../harness/agents/ui/AgentsPanel.vue");
const registryList = src("app/components/RegistryList.vue");
const chatList = src("../harness/store/ui/AgentChatList.vue");
const app = src("app/app.vue");
const panelGone = !existsSync(`${root}app/components/agents/ContinuousPanel.vue`);

function row(overrides: Partial<OmegaWakeRow> = {}): OmegaWakeRow {
  return {
    name: "scout",
    skill_count: 0,
    memory_size: 0,
    dir: "/nonexistent",
    unread: false,
    ...overrides,
  };
}

describe("wake view-model helpers", () => {
  it("rowStatus never invents a wake: unread, next wake, or sleeping", () => {
    assert.equal(rowStatus(row({ unread: true })), "unread report");
    assert.equal(rowStatus(row({ next_wake: "2026-10-28T12:34:00Z" })), "next wake 12:34");
    assert.equal(rowStatus(row()), "sleeping");
  });

  // previewLine DIED: the row renders no third line, so the helper is gone entirely.
  it("previewLine is deleted from the module (the row carries no preview)", () => {
    assert.doesNotMatch(src("../harness/agents/ui/wakeRows.ts"), /previewLine/, "the preview helper is gone");
  });

  it("evidenceSummary counts without fabricating a verdict on zero rows", () => {
    assert.equal(evidenceSummary([]), "no evidence rows");
    assert.equal(evidenceSummary([{ id: 1, ts: "t", run_id: "r", tool: "shell", args_hash: "h", ok: true }]), "1 ok");
    assert.equal(evidenceSummary([
      { id: 1, ts: "t", run_id: "r", tool: "shell", args_hash: "h", ok: true },
      { id: 2, ts: "t", run_id: "r", tool: "read", args_hash: "h", ok: false },
    ]), "1 ok, 1 failed");
  });

  it("verifierVoice renders the cheap verifier or a dash", () => {
    assert.equal(verifierVoice({ id: 1, ts: "t", run_id: "r", tool: "x", args_hash: "h", ok: true, verifier: "file:exists" }), "file:exists");
    assert.equal(verifierVoice({ id: 1, ts: "t", run_id: "r", tool: "x", args_hash: "h", ok: true }), "-");
  });

  it("shortWhen cuts the local time-of-day", () => {
    assert.equal(shortWhen("2026-10-28T12:34:00Z"), "12:34");
    assert.equal(shortWhen(""), "-");
  });
});

describe("the merge: one Agents tab (card t_c7222095, deletability law)", () => {
  it("the dock registry carries NO retired tab entry - no alias, no hidden tab", () => {
    const ids: readonly string[] = DOCK_COMPONENTS;
    assert.ok(!ids.includes("continuous"), "the component id left DOCK_COMPONENTS");
    assert.ok(!DOCKABLES.some((x) => x.id === "continuous"), "the registry carries no dockable");
  });

  it("ContinuousPanel.vue is deleted and app.vue has zero retired-tab vocabulary", () => {
    assert.equal(panelGone, true, "the panel file is gone");
    assert.doesNotMatch(app, /ContinuousPanel/, "no mount, no import");
    assert.doesNotMatch(app, /#pane-continuous/, "the outlet dropped");
    assert.doesNotMatch(app, /openContinuousTab/, "the opener dropped");
    assert.doesNotMatch(app, /new-continuous/, "the sidebar emit wiring dropped");
    assert.doesNotMatch(src("../harness/store/ui/AppSidebar.vue"), /new-continuous|"Continuous"/, "the picker entry dropped");
    assert.doesNotMatch(src("app/composables/icons.ts"), /continuous: CircleDot/, "the icon vocabulary entry dropped");
  });

  it("the merged row renders config + status word in the row-law anatomy", () => {
    // the Agents tab's roster (its RegistryList) is gone: the merged list renders the rows.
    assert.doesNotMatch(agentsPanel, /agents-badge/, "the inline badge died");
    assert.doesNotMatch(agentsPanel, /<RegistryList/, "the roster list left the form pane");
    assert.match(registryList, /reg-row-status/, "RegistryList seats the subtitle status");
    assert.match(registryList, /reg-row-dot/, "the live dot rides the row law's css");
    assert.match(registryList, /registry-preview/, "RegistryList seats the preview line");
    assert.match(chatList, /agentDescriptionText\(group\.agent\)/, "the merged row carries the agent's description");
    assert.match(chatList, /rowStatus\(r\) !== "sleeping"/, "the merged list reads the roster status");
  });

  it("the merged list and the form pane ride the agents REST surface exactly (ruling 5 + 11)", () => {
    assert.match(chatList, /fetch\("\/agents\/roster", \{ headers: PANEL_JSON_HEADERS \}\)/, "GET roster");
    assert.match(chatList, /\/agents\/\$\{encodeURIComponent\(name\)\}\/sessions`/, "per-agent paths encode the name");
    assert.match(chatList, /\/sleep`/, "the sleep verb rides POST sleep");
    assert.match(agentsPanel, /method: "POST"/, "the create POST exists");
    assert.match(agentsPanel, /\/agents\/\$\{encodeURIComponent\(/, "per-agent paths encode the name");
    assert.ok(!agentsPanel.includes("\/evidence`"), "the evidence read left with the roster detail");
  });

  it("the ONE create door routes by the kind chosen inside it (ruling 1)", () => {
    assert.match(agentsPanel, /create\.directive/, "directive field");
    assert.match(agentsPanel, /create\.schedule/, "schedule field");
    assert.match(agentsPanel, /createRequest\(/, "the routing is the pure createRequest");
    assert.match(agentsPanel, /fetch\(req\.path,\s*\{[\s\S]*?method: "POST"/, "one POST, the path from the kind");
    assert.match(agentsPanel, /aria-label="agent kind"/, "the kind choice lives INSIDE the form");
    assert.match(src("../harness/agents/ui/agentsRows.ts"), /path: "\/agents\/wake"/, "the wake kind targets POST /agents/wake");
    assert.match(src("../harness/agents/ui/agentsRows.ts"), /inherit_from: from/, "the clone kind targets the inherited-create door");
  });

  it("the agent row menu keeps the Sleep verb and its feedback (the wake strip died with the tab)", () => {
    assert.match(chatList, /rowMsg\[name\] = "sleep sent"/, "sleep feedback");
    assert.match(chatList, /\/agents\/\$\{encodeURIComponent\(name\)\}\/sleep`/, "the sleep verb POSTs the agent's sleep route");
    assert.match(src("../harness/agents/ui/agentsRows.ts"), /label !== "sleeping"/, "the on/dim split is the vocabulary");
    assert.ok(!agentsPanel.includes("wake sent - the report lands"), "the wake strip left with the roster detail");
  });

  it("a host without the module keeps the form honest: no wake kind, and no invented wake state", () => {
    assert.match(agentsPanel, /wakeAvailable/, "the availability gate exists");
    // (0.17.3): the ONE create door is a scaffold door first.
    assert.match(agentsPanel, /kindNeedsWake\(k\) && !wakeAvailable/, "the wake kind disables without the module");
    assert.match(src("../harness/agents/ui/agentsRows.ts"), /return kind === "wake"/, "one predicate, one kind");
    assert.match(chatList, /return !!r && rowStatus\(r\) !== "sleeping";/, "a config-only agent reads asleep, never awake");
  });
});

describe("the merge, pure: joined row model (agentsRows.ts)", () => {
  it("wakeIndex joins the roster by name", () => {
    const idx = wakeIndex([row(), row({ name: "coder", unread: true })]);
    assert.equal(idx["scout"]?.name, "scout");
    assert.equal(idx["coder"]?.unread, true);
  });

  it("mergedRowDetail appends the wake line only for rostered agents", () => {
    const a = { name: "scout", skill_count: 0, memory_size: 0, dir: "/x" } as any;
    const bare = mergedRowDetail(a, null);
    assert.ok(bare.every((l) => !/wake: /.test(l)), "no phantom wake for a config-only agent");
    assert.ok(bare.length >= 6, "the config summary stands alone (t_2d8deb8c dropped the sessions line)");
    const merged = mergedRowDetail(a, row({ next_wake: "2026-10-28T12:34:00Z" }));
    assert.equal(merged[merged.length - 1], "wake: next wake 12:34");
    assert.equal(merged.length, bare.length + 1);
  });
});