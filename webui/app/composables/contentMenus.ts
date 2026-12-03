// omega webui: the CONTENT surfaces' right-click grammar. The chrome registers its rows in
// its own surfaces; this module owns the rows browser-rendered content answers with - a
// message, a selection, a code block, a link, an image, the chat's empty area - plus the
// input menu every editable field keeps, and the fallback installer that gives each of them
// one door. The store and the placement laws stay in contextMenu.ts.

import { copyImageSource, copyText, readClipboardText } from "./clipboard.ts";
import {
  closeContextMenu,
  openContextMenu,
  type ContextMenuEntry,
} from "./contextMenu.ts";
import { isEditableTarget } from "./focus.ts";

export interface MessageMenuDeps {
  /** only a text message quotes; tool output never reaches this surface */
  canQuote: boolean;
  /** a durable row carries an id; a streaming bubble branches nothing */
  canBranch: boolean;
  /** "Continue" resumes an assistant response - the message's own controls own retry */
  canContinue: boolean;
  /** "Edit" rewrites a USER turn - absent when no predecessor can hold the new branch */
  canEdit: boolean;
  copy: () => void | Promise<void>;
  quote: () => void;
  branch: () => void;
  resume: () => void;
  edit: () => void;
}

/** the grilled message verbs: copy, quote reply, branch from here, continue, edit */
export function messageMenuItems(deps: MessageMenuDeps): ContextMenuEntry[] {
  const items: ContextMenuEntry[] = [
    { id: "message:copy", label: "Copy", run: deps.copy },
  ];
  if (deps.canQuote) items.push({ id: "message:quote", label: "Quote reply", run: deps.quote });
  if (deps.canBranch) {
    items.push({ kind: "separator" });
    items.push({ id: "message:branch", label: "Branch from here", run: deps.branch });
  }
  if (deps.canContinue) items.push({ id: "message:continue", label: "Continue", run: deps.resume });
  if (deps.canEdit) items.push({ id: "message:edit", label: "Edit", run: deps.edit });
  return items;
}

export interface SelectionMenuDeps {
  text: string;
  copy: () => void;
  /** a surface with a composer offers the quote; elsewhere the row is absent */
  ask?: () => void;
}

export function selectionMenuItems(deps: SelectionMenuDeps): ContextMenuEntry[] {
  const items: ContextMenuEntry[] = [
    { id: "selection:copy", label: "Copy", run: deps.copy },
  ];
  if (deps.ask) items.push({ id: "selection:ask", label: "Ask about this", run: deps.ask });
  return items;
}

export interface CodeMenuDeps {
  language: string;
  source: string;
}

/** a fenced block: copy its raw source, or save it as a file named for the language */
export function codeMenuItems(deps: CodeMenuDeps): ContextMenuEntry[] {
  return [
    { id: "code:copy", label: "Copy", run: () => void copyText(deps.source) },
    {
      id: "code:save",
      label: "Save as file",
      run: () => downloadText(`snippet.${codeExtension(deps.language)}`, deps.source),
    },
  ];
}

/** the code fenced language tag mapped to a file extension; unknown tags land as .txt */
export function codeExtension(language: string): string {
  const lang = language.trim().toLowerCase();
  if (lang === "" || lang === "code" || lang === "text" || lang === "plaintext") return "txt";
  const aliases: Record<string, string> = {
    js: "js",
    javascript: "js",
    ts: "ts",
    typescript: "ts",
    jsx: "jsx",
    tsx: "tsx",
    py: "py",
    python: "py",
    rb: "rb",
    ruby: "rb",
    rs: "rs",
    rust: "rs",
    go: "go",
    golang: "go",
    sh: "sh",
    bash: "sh",
    zsh: "sh",
    shell: "sh",
    json: "json",
    yaml: "yaml",
    yml: "yaml",
    toml: "toml",
    sql: "sql",
    html: "html",
    css: "css",
    scss: "scss",
    md: "md",
    markdown: "md",
    dockerfile: "Dockerfile",
  };
  return aliases[lang] ?? "txt";
}

export interface LinkMenuDeps {
  href: string;
  open: () => void;
}

export function linkMenuItems(deps: LinkMenuDeps): ContextMenuEntry[] {
  return [
    { id: "link:open", label: "Open in new tab", run: deps.open },
    { id: "link:copy", label: "Copy link", run: () => void copyText(deps.href) },
  ];
}

export interface ImageMenuDeps {
  src: string;
  open: () => void;
}

export function imageMenuItems(deps: ImageMenuDeps): ContextMenuEntry[] {
  return [
    { id: "image:copy", label: "Copy image", run: () => void copyImageSource(deps.src) },
    { id: "image:open", label: "Open", run: deps.open },
    {
      id: "image:save",
      label: "Save",
      run: () => downloadSource(`image.${imageExtension(deps.src)}`, deps.src),
    },
  ];
}

/** the data URL's own mime, so a saved capture keeps its format */
export function imageExtension(src: string): string {
  const m = /^data:image\/([a-z0-9.+-]+)[;,]/i.exec(src);
  const kind = (m?.[1] ?? "png").toLowerCase();
  if (kind === "svg+xml") return "svg";
  if (kind === "jpeg") return "jpg";
  return kind.replace(/[^a-z0-9]/g, "") || "png";
}

export interface InputMenuDeps {
  /** cut and copy can only act on a selection - the row is disabled, never a lie */
  hasSelection: boolean;
  cut: () => void;
  copy: () => void;
  paste: () => void;
  selectAll: () => void;
}

export function inputMenuItems(deps: InputMenuDeps): ContextMenuEntry[] {
  return [
    { id: "input:cut", label: "Cut", disabled: !deps.hasSelection, run: deps.cut },
    { id: "input:copy", label: "Copy", disabled: !deps.hasSelection, run: deps.copy },
    { id: "input:paste", label: "Paste", run: deps.paste },
    { kind: "separator" },
    { id: "input:select-all", label: "Select all", run: deps.selectAll },
  ];
}

export interface EmptyChatMenuDeps {
  newSession: () => void;
  paste: () => void;
}

/** the chat's empty area: start over, or drop the clipboard into the draft */
export function emptyChatMenuItems(deps: EmptyChatMenuDeps): ContextMenuEntry[] {
  return [
    { id: "chat:new-session", label: "New session", run: deps.newSession },
    { id: "chat:paste", label: "Paste", run: deps.paste },
  ];
}

/** a text-like field: the input menu's surface */
export function isTextInput(target: EventTarget | null): target is HTMLElement {
  if (!(target instanceof HTMLElement)) return false;
  if (target instanceof HTMLTextAreaElement) return true;
  if (target instanceof HTMLInputElement) {
    return ["", "text", "search", "url", "email", "tel", "password", "number"].includes(
      target.type,
    );
  }
  return target.isContentEditable;
}

/** the live selection's text, or "" when the window holds none */
export function selectedText(): string {
  if (typeof window === "undefined") return "";
  return window.getSelection()?.toString() ?? "";
}

/** whether the live selection's anchor sits inside `el` (the surface it was drawn on) */
export function selectionInside(el: Element | null): boolean {
  if (!el || typeof window === "undefined") return false;
  const sel = window.getSelection();
  if (!sel || sel.rangeCount === 0 || sel.isCollapsed) return false;
  const anchor = sel.anchorNode;
  return anchor !== null && el.contains(anchor);
}

/** the text a field currently has selected */
export function inputSelection(target: HTMLElement): string {
  if (target instanceof HTMLInputElement || target instanceof HTMLTextAreaElement) {
    const start = target.selectionStart ?? 0;
    const end = target.selectionEnd ?? 0;
    return target.value.slice(start, end);
  }
  return selectedText();
}

/**
 * THE KILL LAW: a right-click that lands while the left button is still down is part of a
 * selection gesture, not a menu request - it is swallowed with no menu at all.
 */
export function isSelectionDrag(e: { buttons: number }): boolean {
  return (e.buttons & 1) === 1;
}

export function copySelection(target: HTMLElement): void {
  const text = inputSelection(target);
  if (text) void copyText(text);
}

export function cutSelection(target: HTMLElement): void {
  const text = inputSelection(target);
  if (!text) return;
  target.focus();
  if (!document.execCommand("cut")) void copyText(text);
}

export async function pasteInto(target: HTMLElement): Promise<boolean> {
  const text = await readClipboardText();
  if (!text) return false;
  target.focus();
  if (target instanceof HTMLInputElement || target instanceof HTMLTextAreaElement) {
    const start = target.selectionStart ?? target.value.length;
    const end = target.selectionEnd ?? start;
    target.setRangeText(text, start, end, "end");
    target.dispatchEvent(new Event("input", { bubbles: true }));
    return true;
  }
  try {
    return document.execCommand("insertText", false, text);
  } catch {
    return false;
  }
}

export function selectAllIn(target: HTMLElement): void {
  target.focus();
  if (target instanceof HTMLInputElement || target instanceof HTMLTextAreaElement) {
    target.select();
    return;
  }
  const range = document.createRange();
  range.selectNodeContents(target);
  const sel = window.getSelection();
  sel?.removeAllRanges();
  sel?.addRange(range);
}

export function downloadText(name: string, text: string, type = "text/plain"): void {
  const url = URL.createObjectURL(new Blob([text], { type }));
  triggerDownload(name, url);
  URL.revokeObjectURL(url);
}

export function downloadSource(name: string, src: string): void {
  triggerDownload(name, src);
}

function triggerDownload(name: string, url: string): void {
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  a.rel = "noopener";
  document.body.appendChild(a);
  a.click();
  a.remove();
}

/**
 * THE FALLBACK: the window's last contextmenu listener. It runs only when no surface
 * registered rows (the event is still unprevented), so an editable field and a stray
 * selection always answer even where no component wired them. It never invents chrome
 * verbs for blank space.
 */
export function installContentMenuFallback(): () => void {
  if (typeof document === "undefined") return () => {};
  const onMenu = (e: MouseEvent) => {
    if (e.defaultPrevented) return;
    if (isSelectionDrag(e)) {
      e.preventDefault();
      closeContextMenu();
      return;
    }
    const target = e.target instanceof HTMLElement ? e.target : null;
    if (isTextInput(target) || isEditableTarget(target)) {
      if (!target) return;
      const hasSelection = inputSelection(target) !== "";
      e.preventDefault();
      openContextMenu(
        e.clientX,
        e.clientY,
        inputMenuItems({
          hasSelection,
          cut: () => cutSelection(target),
          copy: () => copySelection(target),
          paste: () => void pasteInto(target),
          selectAll: () => selectAllIn(target),
        }),
      );
      return;
    }
    const text = selectedText();
    if (text) {
      e.preventDefault();
      openContextMenu(
        e.clientX,
        e.clientY,
        selectionMenuItems({ text, copy: () => void copyText(text) }),
      );
    }
  };
  document.addEventListener("contextmenu", onMenu);
  return () => document.removeEventListener("contextmenu", onMenu);
}
