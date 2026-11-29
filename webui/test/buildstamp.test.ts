// omega webui: the statusbar's BUNDLE stamp - the SPA's own build identity beside the
// server's version, and the comparison that makes a stale cached page read stale.
import { test } from "node:test";
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { existsSync, readFileSync } from "node:fs";
import { fileURLToPath, URL } from "node:url";

import {
  bundleIdentity,
  bundleText,
  bundleTitle,
  isBuildStamp,
} from "../app/composables/buildstamp.ts";

const root = fileURLToPath(new URL("..", import.meta.url));
const src = (p: string): string => readFileSync(`${root}${p}`, "utf8");

// the stamp shape: a commit, or nothing worth comparing

test("a short commit is a stamp; a dev or unknown build is not", () => {
  assert.equal(isBuildStamp("aa524346"), true);
  assert.equal(isBuildStamp("abcdef0123456789"), true);
  assert.equal(isBuildStamp("dev"), false);
  assert.equal(isBuildStamp("unknown"), false);
  assert.equal(isBuildStamp(""), false);
  assert.equal(isBuildStamp("not-a-sha"), false);
  // a stamp that arrives padded still reads (the wire is not the source of truth)
  assert.equal(isBuildStamp("  aa524346 "), true);
});

// the comparison: the ONLY thing that may claim staleness

test("two different commits are stale", () => {
  const id = bundleIdentity("aa524346", "bb614257");
  assert.equal(id.stale, true);
  assert.equal(bundleText(id), "stale aa524346");
  assert.match(bundleTitle(id), /aa524346/);
  assert.match(bundleTitle(id), /bb614257/);
  assert.match(bundleTitle(id), /reload/);
});

test("the same commit on both sides is fresh", () => {
  const id = bundleIdentity("aa524346", "aa524346");
  assert.equal(id.stale, false);
  assert.equal(bundleText(id), "aa524346");
  assert.doesNotMatch(bundleText(id), /stale/);
  assert.match(bundleTitle(id), /same one the server serves/);
});

test("a server that names no bundle never makes the page stale", () => {
  // an older server's body carries no stamp: absence is not a mismatch
  const id = bundleIdentity("aa524346", "");
  assert.equal(id.stale, false);
  assert.equal(bundleText(id), "aa524346");
  assert.match(bundleTitle(id), /reports none/);
});

test("a dev page is never called stale, whatever the server serves", () => {
  // the dev server compiles from source, not from api/static - it must not accuse itself
  const id = bundleIdentity("dev", "aa524346");
  assert.equal(id.stale, false);
  assert.equal(bundleText(id), "dev");
  assert.match(bundleTitle(id), /no build commit/);
  assert.equal(bundleIdentity("unknown", "aa524346").stale, false);
});

test("no stamp at all renders nothing (the segment stays off the bar)", () => {
  const id = bundleIdentity("", "aa524346");
  assert.equal(bundleText(id), "");
  assert.equal(bundleTitle(id), "");
});

// the build: ONE value stamped twice, both generated, both gitignored

test("the nuxt config stamps the bundle with the commit it builds from", () => {
  const config = src("nuxt.config.ts");
  assert.match(config, /function bundleStamp\(\)/, "the config owns the stamp");
  assert.match(config, /git\", \[\"rev-parse\", \"--short=8\", \"HEAD\"\]/, "the stamp is the build commit");
  assert.match(config, /buildstamp\.generated\.ts/, "written as the compiled-in constant");
  assert.match(config, /public\", \"build\.json/, "and as build.json for the served bundle");
  // a dev server and a no-git build make no staleness claim
  assert.match(config, /NODE_ENV === \"development\"\) return \"dev\"/);
  assert.match(config, /return \"unknown\"/);
});

test("both stamp files are generated, never source", () => {
  const ignore = src("../.gitignore");
  assert.match(ignore, /^webui\/app\/composables\/buildstamp\.generated\.ts$/m);
  assert.match(ignore, /^webui\/public\/build\.json$/m);
});

// the bar: the bundle beside the server's version, in the version stat

const bar = src("app/components/shell/StatusBar.vue");

test("the bar renders the bundle stamp beside the server version", () => {
  assert.ok(bar.includes("bundleText(bundle)"), "the bundle's own word renders");
  assert.match(bar, /class="seg hide-sm build-seg"/, "its own segment, same narrow rule as the version");
  assert.match(bar, /:class="\{ stale: bundle\.stale \}"/, "the mismatch state is bound");
  assert.match(bar, /:title="bundleTitle\(bundle\)"/, "the tooltip carries the full story");
  assert.match(bar, /Bundle build:/, "the accessible name says what the figure is");
  // the pair rides ONE stat: hiding the version hides both, so the bar never shows a
  // bundle with no server version to read it against
  const versionBlock = bar.slice(bar.indexOf("shows('version')"));
  assert.ok(versionBlock.indexOf("build-seg") < versionBlock.indexOf("</template>"));
  assert.ok(bar.includes("{{ shortVersion(version) }}"), "the server version is still rendered");
});

test("the bar takes the served stamp from the health body, never guesses it", () => {
  assert.match(bar, /servedBundle\?: string/, "the served stamp is a prop");
  assert.match(bar, /bundleIdentity\(BUNDLE_BUILD, props\.servedBundle \?\? ""\)/);
  assert.match(bar, /import \{ BUNDLE_BUILD \} from "\.\.\/\.\.\/composables\/buildstamp\.generated\.ts"/);
});

test("the stale segment is tinted and says the word, never colour alone", () => {
  const css = src("app/assets/css/main.css");
  const rule = css.match(/\.statusbar \.build-seg\.stale \{[^}]*\}/)?.[0] ?? "";
  assert.ok(rule, "the stale segment owns a rule");
  assert.match(rule, /color: var\(--err\)/);
});

// the render path: one health reader fills the served stamp on every path

test("app.vue carries /health.bundle into the bar, on every read path", () => {
  const app = src("app/app.vue");
  assert.match(app, /const healthBundle = ref\(""\)/);
  assert.match(app, /if \(typeof h\.bundle === "string"\) healthBundle\.value = h\.bundle;/);
  assert.match(app, /:served-bundle="healthBundle"/);
  // the three readers (boot fetch, reconnect catch-up, pushed frame) all funnel through
  // noteHealthFacts, so the fact cannot be set on one path and lost on another
  assert.equal((app.match(/noteHealthFacts\(/g) ?? []).length, 4, "one definition + three calls");
  assert.match(src("app/composables/socket.ts"), /bundle\?: string/);
  assert.match(src("app/composables/omega.ts"), /bundle\?: string/);
});

// the stamp itself, when a build has run in this checkout

test("the generated stamp is a commit, or an explicit no-claim word", () => {
  const generated = `${root}/app/composables/buildstamp.generated.ts`;
  if (!existsSync(generated)) return; // a checkout that never ran nuxt prepare
  const value = /export const BUNDLE_BUILD = "([^"]*)"/.exec(readFileSync(generated, "utf8"))?.[1];
  assert.ok(value, "the generated file declares the constant");
  assert.match(value!, /^([0-9a-f]{7,40}|dev|unknown)$/, `stamp ${value} names a build`);
});

