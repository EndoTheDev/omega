// omega webui: the left bar's ruled top-to-bottom order. The merged agents-and-chats
// list replaced the old chats list (the switch is gone): AppSidebar is the pane and the
// list is AgentChatList.
//   band [title + search + New] -> agent rows -> chat rows
// The band's 8px inset is the single inset for the whole stack. The node suite has no
// DOM, so the order AND the geometry are pinned structurally on the source - the same
// contract style tabband.test.ts uses. The mobile drawer renders the SAME component
// (app.vue mounts AppSidebar twice), so one source order covers both surfaces.
// Run: node --test test/sidebar-order.test.ts
import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath, URL } from "node:url";

const root = fileURLToPath(new URL("..", import.meta.url));
const src = (p: string): string => readFileSync(`${root}${p}`, "utf8");

const sidebar = src("../harness/store/ui/AppSidebar.vue");
const list = src("../harness/store/ui/AgentChatList.vue");
const mainCss = src("app/assets/css/main.css");
const tabband = src("app/components/ui/TabBand.vue");
const dockSection = src("app/components/DockSection.vue");
const dockPane = src("app/components/DockPane.vue");

// template landmarks, in SOURCE order (the file renders top-to-bottom)
const indexOf = (re: RegExp): number => list.search(re);

describe("AppSidebar: the merged list is the left bar's only list", () => {
  it("mounts AgentChatList unconditionally - the old chats list and its switch are gone", () => {
    assert.match(sidebar, /<AgentChatList/, "the merged list renders");
    assert.doesNotMatch(sidebar, /v-if="agentChatList"/, "no switch guards the list");
    assert.doesNotMatch(sidebar, /omega\.agent-chat-list/, "the stored switch key is gone");
    assert.doesNotMatch(sidebar, /agentchat=/, "no query flag brings the old list back");
    assert.doesNotMatch(sidebar, /class="session-list"/, "the old chats list is deleted");
    assert.doesNotMatch(sidebar, /<TabBand/, "the band belongs to the list, not the shell");
  });

  it("forwards every list intent to the shell (open, new, pin, archive, branch, rename, remove)", () => {
    for (const e of ["open", "new", "pin", "archive", "branch", "rename", "remove"]) {
      assert.match(sidebar, new RegExp(`@${e}="forward\\.${e}"`), `@${e} is forwarded`);
      assert.match(sidebar, new RegExp(`${e}: \\(`), `forward.${e} re-emits`);
    }
  });
});

describe("AgentChatList: the ruled panel order", () => {
  it("renders band [Chats + search + New] -> agent rows -> chat rows, top to bottom", () => {
    const band = indexOf(/<TabBand title="Chats">/);
    const bandClose = indexOf(/<\/TabBand>/);
    const search = indexOf(/<SearchInput/);
    const split = indexOf(/<SplitButton/);
    const listAt = indexOf(/<ul class="agentchat-list">/);
    const agent = indexOf(/class="agentchat-agent"/);
    const chat = indexOf(/class="agentchat-chat"/);
    assert.ok(band >= 0, "the band renders");
    assert.ok(search >= 0, "the search renders");
    assert.ok(split >= 0, "the New button renders");
    assert.ok(listAt >= 0, "the rows render");
    assert.ok(agent >= 0 && chat >= 0, "an agent row opens to its chat rows");
    assert.ok(band < search, "the band comes FIRST");
    assert.ok(search < split, "the New button stands right of the search on the band line");
    assert.ok(split < bandClose, "the New button seats INSIDE the band, not on a row of its own");
    assert.ok(bandClose < listAt, "the band closes above the list");
    assert.ok(listAt < agent, "the band comes BEFORE the rows");
    assert.ok(agent < chat, "the chats render under their agent's row");
  });

  it("the search seats IN the band's top right (the band-tool slot)", () => {
    const bandStart = list.indexOf('<TabBand title="Chats">');
    const bandEnd = list.indexOf("</TabBand>", bandStart);
    assert.ok(bandEnd > bandStart, "the band is not self-closing - it owns a slot");
    const bandChunk = list.slice(bandStart, bandEnd);
    assert.match(bandChunk, /class="band-search"/, "the shared seat wrapper");
    assert.match(bandChunk, /<SearchInput/, "the shared search input lives in the band");
    assert.match(bandChunk, /v-model="query"/, "the query ref binds in-band");
    assert.match(bandChunk, /placeholder="Search chats"/, "the chats search voice");
  });

  it("the New button stands at the right end of the band line as one split button whose list is the kit menu", () => {
    const bandStart = list.indexOf('<TabBand title="Chats">');
    const bandEnd = list.indexOf("</TabBand>", bandStart);
    assert.ok(bandStart >= 0 && bandEnd > bandStart, "the band owns a slot");
    const bandChunk = list.slice(bandStart, bandEnd);
    const searchAt = bandChunk.indexOf('class="band-search"');
    const splitAt = bandChunk.indexOf("<SplitButton");
    assert.ok(searchAt >= 0, "the search rides the band line");
    assert.ok(splitAt > searchAt, "the New button stands right of the search, at the right end");
    const chunk = bandChunk.slice(splitAt);
    assert.match(chunk, /<SplitButton/, "one split button from the kit");
    assert.match(chunk, /text="New"/, "the button reads New");
    assert.match(chunk, /@primary="newChat\(DefaultAgentName\)"/, "the left part starts the main agent's chat");
    assert.match(chunk, /@menu="openNewMenu"/, "the right part opens the list");
    assert.match(chunk, /:menu-open="newMenuOpen"/, "the arrow reports the kit menu's open state");
    assert.doesNotMatch(chunk, /agentchat-new-caret|agentchat-newmenu/, "no hand-rolled caret or list remains");
    assert.doesNotMatch(chunk, /band-search|<SearchInput|<BandButton/, "nothing stands right of the New button");
    assert.doesNotMatch(list, /class="agentchat-newbar"/, "the New button's own row is gone");
    assert.match(list, /openContextMenu\(x, y, newMenuItems\(\)\)/, "the list opens through the kit's menu");
    assert.match(list, /label: `New chat with \$\{a\.name\}`/, "one entry per other agent");
    assert.match(list, /label: "New ephemeral chat"/, "the ephemeral entry stands last");
  });

  it("the search reads the store's FTS door and narrows the rows", () => {
    assert.match(list, /searchSessions\(q\)/, "the search rides the store's own search");
    assert.match(list, /hitIds\.value = hits\.map\(\(h\) => h\.id\)/, "the hits narrow the rows");
    assert.match(list, /SESSION_SEARCH_DEBOUNCE_MS/, "the debounce is the shared constant");
    assert.match(list, /searchScheduler\.cancel\(\)/, "a cleared query drops the pending read");
  });

  it("ONE ALIGNED WIDTH - the band's 8px inset is the whole stack's inset", () => {
    const bandRule = tabband.match(/\.tab-band:not\(\.strip\)\s*\{[^}]*\}/)?.[0] ?? "";
    assert.match(bandRule, /padding:\s*0\s+8px/, "the band title insets 8px - the reference edge");
    const rows = list.match(/\.agentchat-list\s*\{[^}]*\}/)?.[0] ?? "";
    assert.match(rows, /padding:\s*4px\s+8px\s+12px/, "the row boxes share the same 8px edges");
  });

  it("the in-band input keeps the band's 22px row - compact padding, no height growth", () => {
    const seat = tabband.match(/\.band-search \.search-input input\)\s*\{[^}]*\}/)?.[0] ?? "";
    assert.match(seat, /padding:\s*2px/, "the band seat's input is compact (the shared 5px grows the band)");
    assert.doesNotMatch(list, /^\.band-search\s*\{/m, "no per-tab seat copy - the shared definition owns it");
  });

  it("the narrow adaptation stacks the band by MEASURE, not a breakpoint guess", () => {
    assert.match(list, /BAND_STACK_PX\s*=\s*\d+/, "the stack threshold is a named constant");
    assert.match(list, /new ResizeObserver/, "the width is measured on the list's own box");
    assert.match(list, /stacked\.value = w < BAND_STACK_PX/, "the class flips on the measured width");
    const wrap = list.match(/\.agentchat\.stacked :deep\(\.tab-band\)\s*\{[^}]*\}/)?.[0] ?? "";
    assert.match(wrap, /flex-wrap:\s*wrap/, "the stacked band wraps: title row, then input row");
  });

  it("the scrollport contract holds - band and agent rows stay OUT of .agentchat-list", () => {
    const bandAt = list.indexOf("<TabBand");
    const listAt = list.indexOf('<ul class="agentchat-list">');
    assert.ok(bandAt < listAt, "the band renders BEFORE the scrollport (tabband.test.ts law)");
    assert.doesNotMatch(list, /class="sessions-head"/, "no old floating head row returns");
  });

  it("the store-off notice takes the list's place (the first row of the scrollport)", () => {
    const listAt = list.indexOf('<ul class="agentchat-list">');
    const offAt = list.indexOf('class="sessions-off"');
    assert.ok(offAt > listAt, "the notice lives inside the list");
    assert.match(list.slice(offAt, offAt + 200), /Sessions are not saved - the store module is off\./);
  });

  it("the main agent's plus carries the new-conversation dim (never removed)", () => {
    assert.match(list, /'door-dimmed': plusDimmed\(group\.agent\.name\)/, "the door dims");
    assert.match(list, /:aria-disabled="plusDimmed\(group\.agent\.name\) \|\| undefined"/);
    assert.match(list, /:tabindex="plusDimmed\(group\.agent\.name\) \? -1 : undefined"/);
    assert.match(list, /function plusDimmed\(name: string\): boolean \{\s*return !!props\.draftFocused && name === DefaultAgentName;/, "only the main agent's new-conversation door dims");
  });
});

describe("the stacked sidebar's section order and header contract", () => {
  it("renders the host's section first, members after, in the container's own order", () => {
    assert.match(dockPane, /containerViews\(activeTab\.value\)/, "the section list is the container's views, host first");
    assert.match(dockPane, /v-for="\(view, i\) in stackViews"/, "one section per view, in that order");
    assert.match(dockPane, /:title="tabTitle\(view\)"/, "each header is named by its view's title");
  });

  it("each row is a real button: titled, aria-expanded, Enter/Space toggles", () => {
    const stackHeader = src("app/components/ui/StackHeader.vue");
    const head = stackHeader.match(/<BandButton[\s\S]*?class="stack-header-toggle"[\s\S]*?>/)?.[0] ?? "";
    assert.ok(head.length > 0, "the row renders");
    assert.match(head, /:label="label"/, "the view's title is the accessible name");
    assert.match(head, /:aria-expanded="expanded"/, "the row reports its state");
    assert.match(head, /:aria-controls="controls"/, "the row names the body it controls");
    assert.match(dockSection, /role="region"/, "the body is a named region");
    assert.match(dockSection, /:aria-labelledby="headId"/, "the body is named by its row");
    assert.match(head, /@click="\$emit\('toggle'\)"/, "click toggles");
  });

  it("the arrows walk the rows, and a collapsed body leaves the tab order", () => {
    assert.match(dockSection, /@keydown="onRowKeydown"/);
    assert.match(dockSection, /closest\("\.dock-stack"\)/, "the row group is the stack");
    assert.match(dockSection, /heads\[next\]\?\.focus\(\)/, "focus moves between rows");
    assert.match(
      dockSection,
      /class="dock-section-body"[\s\S]{0,160}?:inert="!expanded \|\| undefined"/,
      "collapsed: the body hides and goes inert (display:none leaves the tab order)",
    );
    assert.doesNotMatch(dockSection, /v-show="expanded"/, "no hidden-but-focusable body");
  });
});

// main.css still holds the shared stack geometry the old list leaned on
describe("the shared sheet keeps the list geometry", () => {
  it("the sessions pane still carries the shared column geometry", () => {
    const pane = mainCss.match(/\.sessions\s*\{[^}]*\}/)?.[0] ?? "";
    assert.match(pane, /width:\s*240px/, "the sidebar width");
    assert.match(pane, /flex-direction:\s*column/, "one column");
  });
});
