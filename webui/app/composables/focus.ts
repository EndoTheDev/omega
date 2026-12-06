// composer auto-focus. The rules that keep it annoyance-free live here as pure predicates:
// never steal from a focused text field, never intercept modifier combos or non-printables,
// and only the ACTIVE tab's composer receives.

import { ref, type InjectionKey, type Ref } from "vue";

// the focus signal. seq ticks on every request, so a re-request of an ALREADY-focused tab (a
// second type-to-capture burst after a click blurred the textarea) still delivers - consumers
// watch [focusKey, seq] and check the key.

export interface ComposerFocusSignal {
  focusKey: Ref<string | null>;
  seq: Ref<number>;
  request(key: string): void;
}

export function createComposerFocusSignal(): ComposerFocusSignal {
  const focusKey = ref<string | null>(null);
  const seq = ref(0);
  return {
    focusKey,
    seq,
    request(key: string) {
      focusKey.value = key;
      seq.value++;
    },
  };
}

export const COMPOSER_FOCUS_KEY: InjectionKey<ComposerFocusSignal> =
  Symbol("composer-focus");

// Compare .value, never the ref object: a ref === string comparison is always false and the
// feature ships dead, which no gate catches because vue builds strip types.
export function focusDelivers(
  req: { focusKey: Ref<string | null> },
  stateKey: string,
): boolean {
  return stateKey !== "" && req.focusKey.value === stateKey;
}

// a printable, un-modified key: exactly one character in `key` (space included). The
// composer's own Enter-to-send fires on the focused textarea, which the target check skips.
export function isTypeToCaptureKey(e: {
  key: string;
  ctrlKey: boolean;
  altKey: boolean;
  metaKey: boolean;
}): boolean {
  if (e.ctrlKey || e.altKey || e.metaKey) return false;
  return e.key.length === 1;
}

export function isEditableTarget(
  t: { tagName?: string; isContentEditable?: boolean } | null,
): boolean {
  if (!t) return false;
  const tag = t.tagName ?? "";
  return (
    tag === "INPUT" ||
    tag === "TEXTAREA" ||
    tag === "SELECT" ||
    t.isContentEditable === true
  );
}

// type-to-capture must never eat a focused control's Space. Space types a character, which
// is exactly why the capture gate needs this on its own: without it, Space on any focused
// button jumps to the composer and the control never fires. Enter is not a character, so
// isTypeToCaptureKey refuses it before this gate - only Space reaches here.
export interface ControlTarget {
  tagName?: string;
  getAttribute?: (name: string) => string | null;
}

export function isControlActivationKey(
  e: { key: string },
  target: ControlTarget | null,
): boolean {
  if (e.key !== " " && e.key !== "Spacebar") return false;
  const tag = target?.tagName ?? "";
  if (tag === "BUTTON" || tag === "A" || tag === "SUMMARY") return true;
  const role = target?.getAttribute?.("role") ?? "";
  return (
    role === "button" ||
    role === "tab" ||
    role === "menuitem" ||
    role === "option" ||
    role === "checkbox" ||
    role === "switch" ||
    role === "radio"
  );
}

// the full capture gate: a modal is up (its keystrokes belong to the dialog), a non-chat view
// is showing, or text is already being typed somewhere -> no capture.
export function shouldCaptureTyping(
  e: KeyboardEvent,
  gate: { mainView: string; modalOpen: boolean },
): boolean {
  if (gate.modalOpen || gate.mainView !== "chat") return false;
  const target = e.target as (ControlTarget & { isContentEditable?: boolean }) | null;
  if (isEditableTarget(target)) return false;
  if (isControlActivationKey(e, target)) return false;
  return isTypeToCaptureKey(e);
}