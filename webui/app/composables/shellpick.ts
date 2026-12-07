// omega webui: the shell picker's client half - option labels and the unset-key fallback.
import type { SettingKnob } from "./omega";

export interface ShellOption {
  value: string;
  label: string;
}

/** shellKnobOptions renders the detected shells into the select's shape: the option
    VALUE is what config.yaml stores, the LABEL is what the picker shows. */
export function shellKnobOptions(knob: SettingKnob): ShellOption[] {
  return (knob.options ?? []).map((opt) => {
    if (typeof opt === "string") {
      return { value: opt, label: knob.labels?.[opt] ?? opt };
    }
    return { value: opt.value, label: knob.labels?.[opt.value] ?? opt.label };
  });
}

/** The stored pick, or the platform default the server resolved when the key is unset. */
export function shellKnobValue(knob: SettingKnob): string {
  const stored = typeof knob.value === "string" ? knob.value.trim() : "";
  if (stored !== "") return stored;
  return typeof knob.default === "string" ? knob.default : "";
}
