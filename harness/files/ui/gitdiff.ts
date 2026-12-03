// The git pane's pure half: a porcelain XY code -> the status letter a row shows, and
// a unified diff -> the file/hunk/line records the renderer's chrome binds to. Node
// tests in webui/test/gitpane.test.ts.

export type StatusKind =
  | "modified"
  | "added"
  | "deleted"
  | "renamed"
  | "untracked"
  | "conflict";

export interface StatusMark {
  /** the one capital the row prints */
  letter: string;
  /** the row's colour class (kind-<kind>) */
  kind: StatusKind;
}

const CONFLICT_CODES = new Set(["DD", "AU", "UD", "UA", "DU", "AA", "UU"]);

// statusOf reads the porcelain XY code git reports. X is the index side, Y the working
// tree; the letter shown is the first side that carries a change, so a staged-then-
// edited file reads as modified rather than as two rows.
export function statusOf(code: string): StatusMark {
  const xy = (code ?? "").padEnd(2).slice(0, 2);
  if (xy === "??") return { letter: "U", kind: "untracked" };
  if (CONFLICT_CODES.has(xy)) return { letter: "C", kind: "conflict" };
  const side = xy[0] !== " " && xy[0] !== "" ? xy[0] : xy[1];
  switch (side) {
    case "A":
      return { letter: "A", kind: "added" };
    case "D":
      return { letter: "D", kind: "deleted" };
    case "R":
      return { letter: "R", kind: "renamed" };
    case "C":
      return { letter: "C", kind: "renamed" };
    case "U":
      return { letter: "U", kind: "conflict" };
    default:
      return { letter: "M", kind: "modified" };
  }
}

export interface DiffLine {
  kind: "add" | "del" | "ctx";
  text: string;
  /** the line's number on each side; null where that side has no line */
  oldNo: number | null;
  newNo: number | null;
}

export interface DiffHunk {
  header: string;
  /** the trailing "@@ section" text git annotates the hunk with, "" when absent */
  section: string;
  oldStart: number;
  oldCount: number;
  newStart: number;
  newCount: number;
  lines: DiffLine[];
}

export interface DiffFile {
  oldPath: string;
  newPath: string;
  hunks: DiffHunk[];
}

const HUNK_HEADER = /^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@ ?(.*)$/;

// stripDiffPrefix turns git's a/<path> and b/<path> file markers into the plain path.
function stripDiffPrefix(marker: string): string {
  const raw = marker.split("\t")[0].trim();
  if (raw === "/dev/null") return "";
  return raw.replace(/^[ab]\//, "");
}

// parseUnifiedDiff splits one `git diff` body into files -> hunks -> numbered lines.
// Text that is not a hunk line (the file markers, mode lines, a "\ No newline at end
// of file" marker) is dropped: the pane's chrome is the hunk, not git's preamble.
export function parseUnifiedDiff(raw: string): DiffFile[] {
  const files: DiffFile[] = [];
  let file: DiffFile | null = null;
  let hunk: DiffHunk | null = null;
  let oldNo = 0;
  let newNo = 0;

  const openFile = (): DiffFile => {
    const fresh: DiffFile = { oldPath: "", newPath: "", hunks: [] };
    files.push(fresh);
    hunk = null;
    return fresh;
  };

  for (const line of (raw ?? "").split("\n")) {
    if (line === "") continue;
    if (line.startsWith("diff --git ")) {
      file = openFile();
      const match = /^diff --git a\/(.+?) b\/(.+)$/.exec(line);
      if (match) {
        file.oldPath = match[1];
        file.newPath = match[2];
      }
      continue;
    }
    if (line.startsWith("--- ")) {
      if (!file) file = openFile();
      file.oldPath = stripDiffPrefix(line.slice(4));
      continue;
    }
    if (line.startsWith("+++ ")) {
      if (!file) file = openFile();
      file.newPath = stripDiffPrefix(line.slice(4));
      continue;
    }
    const head = HUNK_HEADER.exec(line);
    if (head) {
      if (!file) file = openFile();
      oldNo = Number(head[1]);
      newNo = Number(head[3]);
      hunk = {
        header: line.slice(0, line.length - (head[5]?.length ?? 0)).trimEnd(),
        section: head[5] ?? "",
        oldStart: oldNo,
        oldCount: Number(head[2] ?? 1),
        newStart: newNo,
        newCount: Number(head[4] ?? 1),
        lines: [],
      };
      file.hunks.push(hunk);
      continue;
    }
    if (!hunk) continue;
    if (line.startsWith("\\")) continue; // the no-trailing-newline marker
    const body = line.slice(1);
    if (line.startsWith("+")) {
      hunk.lines.push({ kind: "add", text: body, oldNo: null, newNo: newNo++ });
      continue;
    }
    if (line.startsWith("-")) {
      hunk.lines.push({ kind: "del", text: body, oldNo: oldNo++, newNo: null });
      continue;
    }
    hunk.lines.push({ kind: "ctx", text: body, oldNo: oldNo++, newNo: newNo++ });
  }
  return files;
}

/** hunksOf is the flat read the pane renders: every hunk of the (single-file) body */
export function hunksOf(files: readonly DiffFile[]): DiffHunk[] {
  return files.flatMap((f) => f.hunks);
}
