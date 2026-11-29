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
  assert.match(field, /row\s+named "default" is the provider the agent serves/,
    "the explainer names the primary row (no more flat provider above the list)");
  // the explainer renders BEFORE the v-for rows (visible without scrolling)
  const hintAt = field.indexOf('class="provider-hint"');
  const rowsAt = field.indexOf("v-for=");
  assert.ok(hintAt >= 0 && rowsAt > hintAt,
    "the explainer precedes the row list in template order");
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
  assert.match(hostCell, /@input="setRow\(i, 'host',/,
    "host edits write the row");
  assert.match(hostCell, /:value="inst\.host"/,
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
  assert.match(keyCell, /:value="inst\.api_key"/,
    "the cell binds the wire value: a saved key renders ONLY the server's mask");
  assert.match(keyCell, /@input="setRow\(i, 'api_key',/,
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

// --- the knob help and the editor copy agree ---

test("the provider.instances knob help carries the same flow facts", () => {
  assert.match(settings,
    /Key: "provider\.instances"[\s\S]{0,600}Help: +?"every provider is a named instance: the name is the instance id/,
    "the server-side help keeps saying the name is the instance id");
  assert.match(settings,
    /the row named .{0,18}default.{0,18} is the provider the agent serves[\s\S]{0,400}apply live/,
    "the help names the primary row and that the list applies live");
});

// ONE section: every instance renders, the primary included -----

test("the providers section renders every instance, the primary included", () => {
  // the old connection form and the instances list merged into ONE list.
  assert.match(field, /v-for="\(inst, i\) in rows"/,
    "one row per instance, the primary included (there is no separate connection form)");
  assert.doesNotMatch(field, /provider\.(type|host|api_key)/,
    "the flat connection trio is gone from the editor");
  // the primary row is found by NAME - no flag, no index special case
  assert.match(field, /const PRIMARY = "default"/,
    "the primary is the row named default, resolved by name");
  assert.match(field, /:readonly="isPrimary\(inst\)"/,
    "the primary row's name is the contract: not renamable from the pane");
  assert.match(field, /:disabled="isPrimary\(inst\)"/,
    "the primary row cannot be removed: the agent would have no provider");
});

test("editing the primary row writes the default row", () => {
  // the type/api_key cells of the primary row emit their row like any other.
  assert.match(field,
    /if \(key === "name" && isPrimary\(rows\.value\[i\]!\)\) return;/,
    "the primary's name edit is refused, every other field writes through");
  assert.match(field,
    /rows\.value\.map\(\(row, j\) => \(j === i \? \{ \.\.\.row, \[key\]: value \} : row\)\)/,
    "an edit replaces exactly the edited row - the primary edits its own row");
  assert.match(field, /function removeRow\(i: number\) \{\s*\n\s*if \(isPrimary\(rows\.value\[i\]!\)\) return;/,
    "remove refuses the primary row before it filters anything");
});

test("the type ladder is the listbox's {value,label} shape", () => {
  // a bare string array renders an EMPTY popup.
  assert.match(field, /const types: \{ value: string; label: string \}\[\] = \[/,
    "the type ladder is object-shaped, or the popup renders blank rows");
  for (const type of ["ollama", "openai", "anthropic"]) {
    assert.match(field, new RegExp(`\{ value: "${type}", label: "${type}" \}`),
      `the ladder offers ${type}`);
  }
});
