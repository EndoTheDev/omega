// omega webui: - the provider instances editor explains itself.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

const root = fileURLToPath(new URL("..", import.meta.url));
const read = (rel: string) => readFileSync(`${root}/${rel}`, "utf8");

const field = read("app/components/settings/ProvidersField.vue");
const settings = read("../cmd/omega/settings.go");

// the editor states the flow before the first row

test("the editor opens with the visible row explainer", () => {
  assert.match(field, /class="provider-hint"/,
    "the explainer paragraph stands above the rows");
  assert.match(field,
    /every provider is a named instance[\s\S]*?api key[\s\S]*?model pickers[\s\S]*?under its name/,
    "the explainer names what a row IS (named endpoint - name, type, host, api key) and how the models reach the pickers");
  // the explainer renders BEFORE the v-for rows (visible without scrolling)
  const hintAt = field.indexOf('class="provider-hint"');
  const rowsAt = field.indexOf("v-for=");
  assert.ok(hintAt >= 0 && rowsAt > hintAt,
    "the explainer precedes the row list in template order");
});

// FULL ROW FREEDOM: any name, any count, zero allowed. No row is locked.

test("the hint states the pick and the loud no-provider state", () => {
  assert.match(field, /every row is free: any name, any count/,
    "the explainer says the stack is free");
  assert.match(field, /rename or remove any row at[\s\S]{0,20}?any time, the row that serves and the last row included/,
    "the serving row and the last row are removable/renamable");
  assert.match(field, /"serving provider" pick above names the row the agent serves/,
    "the explainer points at the pick that decides what serves");
  assert.match(field, /no row picked \(or the picked row removed\) there is no serving[\s\S]*?fails loudly/,
    "the explainer states the loud no-provider state, never a fallback");
  // the lock's words are gone for good
  assert.doesNotMatch(field, /may not\s+be renamed or removed/,
    "the 'may not be renamed or removed' clause is deleted");
  assert.doesNotMatch(field, /named "default" is the (primary|provider the agent serves)/,
    "the default row is not magic any more");
});

test("no readonly name and no disabled remove - every row is editable", () => {
  assert.doesNotMatch(field, /isPrimary/,
    "the primary predicate is deleted, not adapted");
  assert.doesNotMatch(field, /const PRIMARY =/,
    "the magic row name is gone");
  assert.doesNotMatch(field, /:readonly=/,
    "the name cell is live on every row");
  assert.doesNotMatch(field, /:disabled=/,
    "the remove button is live on every row");
  assert.match(field, /function setRow\(i: number, key: keyof ProviderInstanceRow, value: string\) \{\s*\n\s*emit\(/,
    "setRow writes every field, the name included");
  assert.match(field, /function removeRow\(i: number\) \{\s*\n\s*emit\(/,
    "removeRow filters the row with no predicate in front of it");
});

// a fresh row shows what to type

test("a blank row carries a name placeholder - and NO model column", () => {
  assert.match(field, /placeholder="my-ollama"/, "the name cell shows a sample id");
  assert.doesNotMatch(field, /placeholder="llama3"/,
    "the model column is GONE (t_1914a8c9): instances carry no model - the pickers offer the endpoint's catalog");
});

// --- the four-field row: host free text, key write-only -----------------
//
// The pane renders four fields per row: name, type, host, api key. The HOST
// is the operator's free text - no scheme forced, no validation wall, no
// pattern/url input type (options over guardrails). The KEY is
// write-only: the server sends only the mask, so a saved key renders as the
// mask and never as the secret; focus selects the mask so the first keystroke
// replaces it instead of appending; an empty cell submits "" and the server's
// keep path holds the stored secret.

test("the host cell is free text - no wall, no scheme forcing", () => {
  const at = field.indexOf("provider-cell provider-host");
  assert.ok(at > 0, "the host cell renders");
  const hostCell = field.slice(at, field.indexOf("</label>", at));
  assert.match(hostCell, /type="text"/,
    "the host is a plain text input");
  assert.doesNotMatch(hostCell, /\sdisabled\s/,
    "the host cell is LIVE on every row - the operator's endpoint is theirs to set");
  assert.doesNotMatch(hostCell, /:disabled=/,
    "no predicate gates the host either");
  assert.doesNotMatch(hostCell, /type="url"/,
    "no url input type: the browser's own shape check is a wall");
  assert.doesNotMatch(hostCell, /pattern=/,
    "no pattern wall");
  assert.doesNotMatch(hostCell, /\srequired\b/,
    "the host is never required - a row may ride the provider default");
  assert.match(hostCell, /@update:model-value="setRow\(i, 'host',/,
    "host edits write the row");
  assert.match(hostCell, /:model-value="inst\.host"/,
    "the stored host renders as written");
  assert.doesNotMatch(field, /provider-door/,
    "the config.yaml door marker is gone");
  assert.doesNotMatch(field, /config\.yaml-only/,
    "no cell claims config.yaml owns it any more");
});

test("the api key cell is write-only: masked on render, typed over", () => {
  const at = field.indexOf(">api key");
  assert.ok(at > 0, "the api key cell renders");
  const keyCell = field.slice(at, field.indexOf("</label>", at));
  assert.match(keyCell, /type="password"/,
    "the key renders as dots");
  assert.doesNotMatch(keyCell, /\sdisabled\s/,
    "the key cell is LIVE - a new value overwrites the stored secret");
  assert.match(keyCell, /:model-value="inst\.api_key"/,
    "the cell binds the wire value: a saved key renders ONLY the server's mask");
  assert.match(keyCell, /@update:model-value="setRow\(i, 'api_key',/,
    "a typed key writes the row");
  assert.match(keyCell, /@focus="selectMasked"/,
    "focus handles the mask instead of appending to it");
  assert.match(keyCell, /placeholder="type a key"/,
    "an unset row says what the cell wants");
  assert.match(field, /const MASKED_KEY = "\*\*\*\*"/,
    "the pane carries the wire's mask marker");
  assert.match(field,
    /if \(el\.value === MASKED_KEY\) el\.select\(\)/,
    "focus SELECTS the mask, so the first keystroke replaces the secret");
  // the host placeholder is a hint, never an example endpoint
  assert.doesNotMatch(field, /placeholder="http:\/\/localhost:11434"/,
    "an example host would push one scheme on the operator");
});

// --- the pick and the editor copy agree ----------------------------------

test("the serving selector is a knob over the stack's row names", () => {
  assert.match(settings,
    /Key: "provider\.serving", Label: "serving provider", Type: "select"/,
    "the providers section carries the serving picker");
  assert.match(settings,
    /Key: "provider\.serving"[\s\S]{0,400}?Options: providerServingOptions\(cfg\)/,
    "the picker offers the stack's row names, live from the config");
  assert.match(settings,
    /func providerServingOptions\(cfg \*Config\) \[\]string \{\s*\n\s*names := make\(\[\]string, 0, len\(cfg\.Provider\.Instances\)\)\s*\n\s*for _, inst := range cfg\.Provider\.Instances \{\s*\n\s*names = append\(names, inst\.Name\)/,
    "one option per row, in config order - the pick is a name reference into the stack");
  assert.match(settings,
    /the pick is a free reference[\s\S]*?the next run fails loudly, never a silent fallback/,
    "the picker help states the loud no-provider state");
});

test("the provider.instances knob help carries the same flow facts", () => {
  assert.match(settings,
    /Key: "provider\.instances"[\s\S]{0,600}Help: +?"every provider is a named instance: the name is the instance id/,
    "the server-side help keeps saying the name is the instance id");
  assert.match(settings,
    /Every row is free: any name, any count, rename or remove any row at any time - the last one included/,
    "the help names the free stack");
  assert.match(settings,
    /Every row is free[\s\S]{0,200}?apply live/,
    "the help says the list applies live");
  assert.doesNotMatch(settings,
    /the row named \\"default\\" is the provider the agent serves/,
    "the help drops the primary-by-name clause");
});

// ONE section: every instance renders, the serving row included -----

test("the providers section renders every instance, the serving row included", () => {
  // the old connection form and the instances list merged into ONE list.
  assert.match(field, /v-for="\(inst, i\) in rows"/,
    "one row per instance, the serving row included (there is no separate connection form)");
  assert.doesNotMatch(field, /provider\.(type|host|api_key)/,
    "the flat connection trio is gone from the editor");
});

test("the type ladder is the listbox's {value,label} shape", () => {
  // a bare string array renders an EMPTY popup.
  assert.match(field, /const types: \{ value: string; label: string \}\[\] = \[/,
    "the type ladder is object-shaped, or the popup renders blank rows");
  for (const type of ["ollama", "openai", "anthropic"]) {
    assert.match(field, new RegExp(`\\{ value: "${type}", label: "${type}" \\}`),
      `the ladder offers ${type}`);
  }
});
