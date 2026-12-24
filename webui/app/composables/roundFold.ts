// omega webui: the round fold. A finished round with two or more steps - a prompt's turn
// from its user row to its answer - folds its steps into one grey line; a click opens
// the steps, one line each. A round with one step is not folded: the step stands as its
// own line. The fold pin is remembered per chat in localStorage, so it outlives a reload
// and a server restart. Pure derivation + the pin store + the step-line anatomy.

import {
  formatDurationMs,
  toolCallIntent,
  type MessageItem,
  type ThinkingItem,
  type ToolItem,
  type TranscriptItem,
  type VerdictItem,
} from "./omega.ts";
import { foldAddress, groupToolRuns, isToolRun, type ChatEntry } from "./toolGroup.ts";
import { isLive } from "./toolStatus.ts";

export interface RoundFoldEntry {
  roundfold: true;
  /** durable address of the round; absent = instance-local only */
  key?: string;
  /** the steps in ran order, consecutive tool rows already grouped */
  steps: ChatEntry[];
  /** the turn total the answer row's badge carries */
  timeMs: number;
  /** every thinking block and every call is one step */
  count: number;
}

/** a round of exactly one step: nothing to fold, the step stands as it ran */
export interface RoundStepEntry {
  roundstep: true;
  /** durable address of the round; absent = instance-local only */
  key?: string;
  /** the one step */
  step: ChatEntry;
}

export type RoundEntry = ChatEntry | RoundFoldEntry | RoundStepEntry;

export function isRoundFold(entry: RoundEntry): entry is RoundFoldEntry {
  return (entry as RoundFoldEntry).roundfold === true;
}

export function isRoundStep(entry: RoundEntry): entry is RoundStepEntry {
  return (entry as RoundStepEntry).roundstep === true;
}

export interface RoundFoldOptions {
  /** false hides thinking blocks, so they are no step and count for none */
  showThinking?: boolean;
  /** a row that anchors a branch keeps its switcher visible: its round stays open */
  hasVariant?: (item: TranscriptItem) => boolean;
  /** a row a waiting approval card is bound to is a question: its round stays open */
  hasGateCard?: (item: TranscriptItem) => boolean;
}

function isUserRow(item: TranscriptItem | undefined): item is MessageItem {
  return item?.kind === "message" && item.role === "user";
}

// turnSpans is the turn-total law's boundary: a turn opens at each user row. The fold,
// the count and the line's time all ride it, so the three never name different rounds.
function turnSpans(items: readonly TranscriptItem[]): [number, number][] {
  const spans: [number, number][] = [];
  let from = 0;
  for (let i = 0; i <= items.length; i++) {
    if (i !== items.length && !isUserRow(items[i])) continue;
    if (i > from) spans.push([from, i]);
    from = i;
  }
  return spans;
}

export function foldRounds(
  items: readonly TranscriptItem[],
  opts: RoundFoldOptions = {},
): RoundEntry[] {
  const hasVariant = opts.hasVariant ?? (() => false);
  const showThinking = opts.showThinking !== false;
  const out: RoundEntry[] = [];
  for (const [from, to] of turnSpans(items)) {
    const head = items[from];
    const span = items.slice(from, to);
    const folded = isUserRow(head) ? foldRound(span, opts, showThinking) : null;
    if (folded) out.push(...folded);
    else out.push(...groupToolRuns(span, hasVariant));
  }
  return out;
}

function foldRound(
  span: readonly TranscriptItem[],
  opts: RoundFoldOptions,
  showThinking: boolean,
): RoundEntry[] | null {
  const head = span[0];
  if (!isUserRow(head)) return null;
  let answerAt = -1;
  for (let i = span.length - 1; i >= 1; i--) {
    const item = span[i];
    if (item?.kind === "message" && item.role === "assistant") {
      answerAt = i;
      break;
    }
  }
  if (answerAt < 0) return null;
  const answer = span[answerAt] as MessageItem;
  // the answer carries its turn total only once the round ended: the badge law's signal
  if (answer.turnMs === undefined) return null;
  for (let i = answerAt + 1; i < span.length; i++) {
    if (span[i]?.kind !== "files") return null;
  }
  const steps = span.slice(1, answerAt).filter((it) => showThinking || it.kind !== "thinking");
  if (steps.length === 0) return null;
  const hasGateCard = opts.hasGateCard ?? (() => false);
  const hasVariant = opts.hasVariant ?? (() => false);
  for (const step of steps) {
    if (isUnsettled(step) || hasGateCard(step) || hasVariant(step)) return null;
  }
  const key = roundKey(head, answer);
  const grouped = groupToolRuns(steps, hasVariant);
  // one step has nothing to fold: no line, the step stands where it ran
  if (steps.length === 1) {
    return [head, { roundstep: true, key, step: grouped[0]! }, answer, ...span.slice(answerAt + 1)];
  }
  return [
    head,
    {
      roundfold: true,
      key,
      steps: grouped,
      timeMs: answer.turnMs,
      count: steps.length,
    },
    answer,
    ...span.slice(answerAt + 1),
  ];
}

function isUnsettled(item: TranscriptItem): boolean {
  if (item.kind === "tool") return isLive(item.status);
  if (item.kind === "verdict") return item.status === "pending";
  if (item.kind === "message" || item.kind === "thinking") return item.streaming === true;
  return false;
}

export function roundKey(
  head: { id?: string; time?: string },
  answer: { id?: string },
): string | undefined {
  if (head.id) return `round:${head.id}`;
  if (answer.id) return `round:${answer.id}`;
  if (head.time) return `round:t:${head.time}`;
  return undefined;
}

export function roundFoldLine(entry: RoundFoldEntry): string {
  const steps = entry.count === 1 ? "step" : "steps";
  return `Worked for ${formatDurationMs(entry.timeMs)}, ${entry.count} ${steps}`;
}

// --- the persisted fold pin, per chat ------------------------------------------------

export const ROUND_FOLD_KEY = "omega.round-fold.";

export interface FoldStorage {
  getItem(key: string): string | null;
  setItem(key: string, value: string): void;
}

function browserStorage(): FoldStorage | null {
  if (typeof window === "undefined") return null;
  try {
    return window.localStorage ?? null;
  } catch {
    return null;
  }
}

export function roundFoldStorageKey(sessionId: string): string {
  return `${ROUND_FOLD_KEY}${sessionId}`;
}

export function readRoundFolds(
  sessionId: string,
  storage: FoldStorage | null = browserStorage(),
): Map<string, boolean> {
  const pins = new Map<string, boolean>();
  if (!sessionId || !storage) return pins;
  try {
    const raw = storage.getItem(roundFoldStorageKey(sessionId));
    if (!raw) return pins;
    const parsed: unknown = JSON.parse(raw);
    if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) return pins;
    for (const [key, open] of Object.entries(parsed as Record<string, unknown>)) {
      if (typeof open === "boolean") pins.set(key, open);
    }
  } catch {
    // a blocked or tampered store reads as nothing remembered: the round stays closed
  }
  return pins;
}

export function rememberRoundFold(
  sessionId: string,
  key: string,
  open: boolean,
  storage: FoldStorage | null = browserStorage(),
): void {
  if (!sessionId || !key || !storage) return;
  const pins = readRoundFolds(sessionId, storage);
  pins.set(key, open);
  try {
    storage.setItem(roundFoldStorageKey(sessionId), JSON.stringify(Object.fromEntries(pins)));
  } catch {
    // a full store keeps the DOM's state for this view; the pin is a nicety
  }
}

export function roundFoldRemembered(
  sessionId: string,
  key: string,
  storage: FoldStorage | null = browserStorage(),
): boolean {
  if (!sessionId || !key) return false;
  return readRoundFolds(sessionId, storage).get(key) === true;
}

// --- the opened steps: one line each -----------------------------------------------

export type RoundStepKind =
  | "thought"
  | "file"
  | "command"
  | "compact"
  | "prose"
  | "question"
  | "other";

export interface RoundStep {
  key: string;
  kind: RoundStepKind;
  icon: string;
  /** the fixed lead: "Thought for 12s", "Ran", "Read", "Edited" */
  label: string;
  /** one line of content: first sentence, file name, the call's line */
  text: string;
  /** a write's line delta, when the call carries it */
  added?: number;
  removed?: number;
  /** a grouped run: the count of the calls after the lead line */
  others?: number;
  elapsed?: string;
  failed?: boolean;
  /** the whole content behind the line: the thought, the call + output, the reason */
  detail: string;
  /** a grouped run: each call as its own line */
  children?: RoundStep[];
}

export function firstSentence(text: string, max = 180): string {
  const flat = text.replace(/\s+/g, " ").trim();
  if (!flat) return "";
  const end = flat.search(/[.!?](\s|$)/);
  const sentence = end >= 0 ? flat.slice(0, end + 1) : flat;
  return sentence.length > max ? `${sentence.slice(0, max - 1).trimEnd()}…` : sentence;
}

function oneLine(text: string, max = 120): string {
  const flat = text.replace(/\s+/g, " ").trim();
  return flat.length > max ? `${flat.slice(0, max - 1).trimEnd()}…` : flat;
}

function elapsedOf(item: { finalMs?: number }): string | undefined {
  return item.finalMs != null && item.finalMs > 0 ? formatDurationMs(item.finalMs) : undefined;
}

function lineCount(text: unknown): number {
  if (typeof text !== "string" || text === "") return 0;
  return text.replace(/\n$/, "").split("\n").length;
}

function baseName(path: string): string {
  const parts = path.split(/[\\/]/);
  return parts[parts.length - 1] || path;
}

function callArgs(item: ToolItem): Record<string, unknown> {
  if (!item.output) return {};
  try {
    const parsed: unknown = JSON.parse(item.output);
    return parsed && typeof parsed === "object" && !Array.isArray(parsed)
      ? (parsed as Record<string, unknown>)
      : {};
  } catch {
    return {};
  }
}

function firstArgument(args: Record<string, unknown>): string {
  if (typeof args.command === "string") return oneLine(args.command);
  for (const value of Object.values(args)) {
    if (typeof value === "string") return oneLine(value);
  }
  return "";
}

function stepKey(item: TranscriptItem, index: number): string {
  if (item.kind === "tool") return foldAddress(item) ?? `slot:${index}`;
  if (item.kind === "verdict") return item.callId ? `call:${item.callId}` : `step:${index}`;
  if (item.kind === "message" || item.kind === "thinking") {
    return item.id ? `row:${item.id}` : `step:${index}`;
  }
  return `step:${index}`;
}

export function roundStepOf(entry: ChatEntry, index = 0): RoundStep {
  if (isToolRun(entry)) {
    const children = entry.items.map((item, i) => toolStep(item, `child:${stepKey(item, i)}`));
    const first = children[0]!;
    return {
      key: `group:${first.key}`,
      kind: first.kind === "file" ? "file" : "command",
      icon: first.icon,
      label: first.label,
      text: first.text,
      elapsed: first.elapsed,
      added: first.added,
      removed: first.removed,
      failed: children.some((child) => child.failed === true),
      others: children.length - 1,
      detail: "",
      children,
    };
  }
  switch (entry.kind) {
    case "thinking":
      return thoughtStep(entry, stepKey(entry, index));
    case "tool":
      return toolStep(entry, stepKey(entry, index));
    case "message":
      return proseStep(entry, stepKey(entry, index));
    case "verdict":
      return verdictStep(entry, stepKey(entry, index));
    default:
      return {
        key: `step:${index}`,
        kind: "other",
        icon: "file-generic",
        label: entry.kind,
        text: "",
        detail: "",
      };
  }
}

function thoughtStep(item: ThinkingItem, key: string): RoundStep {
  const ms = item.finalMs;
  return {
    key,
    kind: "thought",
    icon: "brain",
    label: ms != null && ms > 0 ? `Thought for ${formatDurationMs(ms)}` : "Thought briefly",
    text: firstSentence(item.content),
    detail: item.content.trim(),
  };
}

function proseStep(item: MessageItem, key: string): RoundStep {
  return {
    key,
    kind: "prose",
    icon: "chat",
    label: "Said",
    text: firstSentence(item.content),
    elapsed: elapsedOf(item),
    detail: item.content.trim(),
  };
}

function verdictStep(item: VerdictItem, key: string): RoundStep {
  const answer = [item.answerText, item.picked].filter((v): v is string => !!v).join(" - ");
  return {
    key,
    kind: "question",
    icon: "inbox",
    label: "Asked",
    text: firstSentence(item.title),
    detail: [item.body?.trim(), answer].filter(Boolean).join("\n\n"),
  };
}

const FILE_TOOLS = new Set(["files.read", "files.write", "files.edit", "files.batch"]);

interface FileFacts {
  label: string;
  text: string;
  added?: number;
  removed?: number;
}

function fileFacts(name: string, args: Record<string, unknown>): FileFacts {
  if (name === "files.batch") {
    const ops = Array.isArray(args.operations) ? (args.operations as Record<string, unknown>[]) : [];
    let added = 0;
    let removed = 0;
    let edits = false;
    const paths: string[] = [];
    for (const op of ops) {
      if (!op || typeof op !== "object") continue;
      if (typeof op.path === "string" && op.path) paths.push(op.path);
      if (op.action === "edit") {
        edits = true;
        removed += lineCount(op.old_string);
        added += lineCount(op.new_string);
      } else {
        added += lineCount(op.content);
      }
    }
    const first = paths[0] ? baseName(paths[0]) : "files";
    const text = paths.length > 1 ? `${first} + ${paths.length - 1} files` : first;
    return { label: edits ? "Edited" : "Wrote", text, added, removed: edits ? removed : undefined };
  }
  const path = typeof args.path === "string" ? args.path : "";
  const text = path ? baseName(path) : "file";
  if (name === "files.read") return { label: "Read", text };
  if (name === "files.write") return { label: "Wrote", text, added: lineCount(args.content) };
  return { label: "Edited", text, added: lineCount(args.new_string), removed: lineCount(args.old_string) };
}

function fileStep(item: ToolItem, key: string): RoundStep {
  const args = callArgs(item);
  const facts = fileFacts(item.name, args);
  const path = typeof args.path === "string" ? args.path : "";
  const result = (item.result ?? "").trim();
  return {
    key,
    kind: "file",
    icon: item.name === "files.read" ? "file-text" : "file-plus",
    label: facts.label,
    text: facts.text,
    added: facts.added,
    removed: facts.removed,
    elapsed: elapsedOf(item),
    failed: item.status === "error",
    detail: [path, result].filter(Boolean).join("\n\n"),
  };
}

function compactStep(item: ToolItem, key: string): RoundStep {
  const text = item.text || (item.folded ? `Done: ${item.folded} messages folded` : "Done");
  return {
    key,
    kind: "compact",
    icon: "unfoldless",
    label: "Compacted",
    text,
    elapsed: elapsedOf(item),
    failed: item.status === "error",
    detail: [item.result?.trim(), item.file].filter(Boolean).join("\n\n"),
  };
}

function commandStep(item: ToolItem, key: string): RoundStep {
  const args = callArgs(item);
  const intent = toolCallIntent(item);
  const first = firstArgument(args);
  const named = [item.name, first].filter(Boolean).join(" ");
  const command = typeof args.command === "string" ? args.command.trim() : (item.output ?? "").trim();
  const result = (item.result ?? "").trim();
  return {
    key,
    kind: "command",
    icon: "tools",
    label: item.name === "shell.run" ? "Ran" : "Called",
    text: intent || named,
    elapsed: elapsedOf(item),
    failed: item.status === "error",
    detail: [command, result].filter(Boolean).join("\n\n"),
  };
}

function toolStep(item: ToolItem, key: string): RoundStep {
  if (item.name === "compress") return compactStep(item, key);
  if (FILE_TOOLS.has(item.name)) return fileStep(item, key);
  return commandStep(item, key);
}
