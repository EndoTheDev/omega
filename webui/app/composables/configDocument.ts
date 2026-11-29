// The config-document surface: ONE spec table, ONE wire shape, ONE open door. The tab that
// edits a whole yaml file (mcp.yaml, crons.yaml) reads this file; nothing else may spell a
// document's path or its dock component id.

import { ref } from "vue";

export type ConfigDocument = "mcp" | "cron";

export interface ConfigDocumentSpec {
  /** the dock component hosting the tab (dockables.ts DOCK_COMPONENTS) */
  component: "mcpdoc" | "crondoc";
  /** the file the tab is named after */
  file: string;
  /** the raw-document endpoint - harness/<capsule>/rawdoc.go serves GET and PUT */
  path: string;
  /** the editor's save line while the document is writable */
  saveHint: string;
  /** the honest read-only line: where the live data actually comes from */
  readOnlyHint: string;
}

export const CONFIG_DOCUMENTS: Record<ConfigDocument, ConfigDocumentSpec> = {
  mcp: {
    component: "mcpdoc",
    file: "mcp.yaml",
    path: "/mcp/yaml",
    saveHint: "ctrl+enter saves; the bridge reloads on save",
    readOnlyHint: "read only: the live servers come from a source this tab cannot write",
  },
  cron: {
    component: "crondoc",
    file: "crons.yaml",
    path: "/cron/yaml",
    saveHint: "ctrl+enter saves; the scheduler reloads on save",
    readOnlyHint: "read only: the live schedule comes from a source this tab cannot write",
  },
};

export function isConfigDocument(raw: unknown): raw is ConfigDocument {
  return raw === "mcp" || raw === "cron";
}

/** the wire body of GET/PUT <path>: Text is the document, Writable false carries the reason */
export interface ConfigDocumentWire {
  path: string;
  source: string;
  writable: boolean;
  reason?: string;
  text: string;
}

/** what the tab renders, derived once so the SFC carries no wire arithmetic */
export interface ConfigDocumentView {
  text: string;
  writable: boolean;
  /** the source-and-path row, or the reason the door is shut */
  caption: string;
  /** "" while the document is writable - the editor's own hint row speaks then */
  readOnlyHint: string;
}

export function configDocumentView(
  spec: ConfigDocumentSpec,
  wire: ConfigDocumentWire,
): ConfigDocumentView {
  const writable = wire.writable === true;
  const caption = wire.reason
    ? wire.reason
    : wire.path
      ? `${wire.source} - ${wire.path}`
      : "";
  return {
    text: typeof wire.text === "string" ? wire.text : "",
    writable,
    caption,
    readOnlyHint: writable ? "" : spec.readOnlyHint,
  };
}

/** the tab's one-line fault: the host answers a sentence, never a bare status */
function faultLine(body: string, fallback: string): string {
  const first = body.trim().split("\n")[0] ?? "";
  return first !== "" ? first : fallback;
}

export async function fetchConfigDocument(doc: ConfigDocument): Promise<ConfigDocumentWire> {
  const spec = CONFIG_DOCUMENTS[doc];
  const res = await fetch(spec.path, { cache: "no-store" });
  if (!res.ok) throw new Error(faultLine(await res.text(), `GET ${spec.path}: ${res.status}`));
  return (await res.json()) as ConfigDocumentWire;
}

/** saveConfigDocument is the editor's only door out; the shared save path parse-checks
 *  the text before this runs, and a refusal comes back as one line. */
export async function saveConfigDocument(
  doc: ConfigDocument,
  text: string,
): Promise<ConfigDocumentWire> {
  const spec = CONFIG_DOCUMENTS[doc];
  const res = await fetch(spec.path, {
    method: "PUT",
    headers: { "Content-Type": "text/yaml" },
    body: text,
  });
  if (!res.ok) throw new Error(faultLine(await res.text(), `PUT ${spec.path}: ${res.status}`));
  return (await res.json()) as ConfigDocumentWire;
}

// The ONE open door. Module UI owns no dock API (it dispatches this window event, exactly
// like the viewer seam); the shell listens once in app.vue and mints or focuses the tab.
export const CONFIG_DOCUMENT_OPEN_EVENT = "omega:open-config-document";

// The optional draft is the SAME door's payload half: a caller that splices text into a
// document (the mcp panel's "+") parks it here and the tab consumes it once, so the splice
// mounts as an unsaved edit instead of being replaced by the file on disk.
const pendingDrafts = new Map<ConfigDocument, string>();

/** configDocumentDraftRev ticks on every parked draft - the tab watches it to pick one up
 *  when it is already mounted (the shell only focuses a live tab, it never remounts it). */
export const configDocumentDraftRev = ref(0);

/** takeConfigDocumentDraft hands the tab its parked draft exactly once; undefined when the
 *  door carried none. */
export function takeConfigDocumentDraft(doc: ConfigDocument): string | undefined {
  const text = pendingDrafts.get(doc);
  pendingDrafts.delete(doc);
  return text;
}

/** draft opens the document WITH unsaved text (the "+" splice); the bare call opens it on
 *  the file as it reads on disk and drops any draft nobody consumed. */
export function openConfigDocument(doc: ConfigDocument, draft?: string): void {
  if (typeof window === "undefined") return;
  if (draft === undefined) {
    pendingDrafts.delete(doc);
  } else {
    pendingDrafts.set(doc, draft);
    configDocumentDraftRev.value += 1;
  }
  window.dispatchEvent(new CustomEvent(CONFIG_DOCUMENT_OPEN_EVENT, { detail: doc }));
}
