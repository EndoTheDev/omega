// omega webui: the shell picker. The knob is a plain select (the house BandSelect); the
// server sends the detected ids, their labels, and the effective default. This test pins
// the client decisions: the picker lists what the machine detected, and an unset key
// shows the platform default - cmd on windows, sh on unix.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";

import { shellKnobOptions, shellKnobValue } from "../app/composables/shellpick.ts";
import type { SettingKnob } from "../app/composables/omega.ts";

const here = dirname(fileURLToPath(import.meta.url));
const read = (...parts: string[]): string => readFileSync(join(here, ...parts), "utf8");

const windowsKnob: SettingKnob = {
  key: "shell",
  label: "shell",
  type: "select",
  value: "cmd",
  default: "cmd",
  options: ["cmd", "powershell", "git-bash"],
  labels: { cmd: "cmd", powershell: "PowerShell", "git-bash": "git bash" },
};

const unixKnob: SettingKnob = {
  key: "shell",
  label: "shell",
  type: "select",
  value: "sh",
  default: "sh",
  options: ["zsh", "sh", "bash"],
  labels: { zsh: "zsh - your login shell ($SHELL)", sh: "sh", bash: "bash" },
};

test("the picker lists exactly the detected shells, with their labels", () => {
  assert.deepEqual(shellKnobOptions(windowsKnob), [
    { value: "cmd", label: "cmd" },
    { value: "powershell", label: "PowerShell" },
    { value: "git-bash", label: "git bash" },
  ]);
  assert.deepEqual(
    shellKnobOptions(unixKnob).map((o) => o.value),
    ["zsh", "sh", "bash"],
    "the login shell leads the unix list",
  );
  assert.equal(
    shellKnobOptions(unixKnob)[0]?.label,
    "zsh - your login shell ($SHELL)",
    "the login shell row says where it came from",
  );
});

test("an unset key reads the platform default", () => {
  assert.equal(
    shellKnobValue({ ...windowsKnob, value: "" }),
    "cmd",
    "windows reads cmd when config.yaml names no shell",
  );
  assert.equal(
    shellKnobValue({ ...unixKnob, value: "" }),
    "sh",
    "unix reads sh when config.yaml names no shell",
  );
});

test("a stored pick wins over the default", () => {
  assert.equal(shellKnobValue({ ...windowsKnob, value: "git-bash" }), "git-bash");
  assert.equal(shellKnobValue({ ...unixKnob, value: "bash" }), "bash");
});

test("the settings pane renders the shell knob through these helpers", () => {
  const tab = read("..", "app", "components", "settings", "SettingsTab.vue");
  assert.match(tab, /shellKnobOptions\(knob\)/, "the select's options come from the helper");
  assert.match(tab, /shellKnobValue\(knob\)/, "the chip's word comes from the helper");
  const nav = read("..", "app", "components", "settings", "settingsNav.ts");
  assert.match(nav, /"shell":\s*"terminal"/, "the knob renders under its own terminal subgroup");
  assert.match(nav, /shell:\s*SURFACE_BACKEND/, "the shell section is a backend surface");
});
