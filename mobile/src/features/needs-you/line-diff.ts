import { alignLines, type AlignedDiffLine } from "@compozy/client-core";

export type DiffLineKind = "context" | "added" | "removed" | "gap";

export interface DiffLine {
  kind: DiffLineKind;
  text: string;
}

/** Unchanged lines to show on each side of a change. */
const CONTEXT_LINES = 2;

const KINDS: Record<AlignedDiffLine["kind"], DiffLineKind> = {
  context: "context",
  add: "added",
  del: "removed",
};

export const diffLines = (kind: DiffLineKind, values: readonly string[]): DiffLine[] =>
  values.map(text => ({ kind, text }));

/** A final newline ends the last line, so it adds no empty line. */
export function splitLines(value: string): string[] {
  return value === "" ? [] : value.replace(/\n$/, "").split("\n");
}

/** Keeps the lines near a change. A gap marks the lines that it leaves out between two changes. */
function nearChanges(lines: readonly DiffLine[]): DiffLine[] {
  const near = new Set<number>();
  lines.forEach((line, index) => {
    if (line.kind === "context") return;
    for (let offset = -CONTEXT_LINES; offset <= CONTEXT_LINES; offset += 1) {
      near.add(index + offset);
    }
  });
  const shown: DiffLine[] = [];
  let skipped = false;
  lines.forEach((line, index) => {
    if (!near.has(index)) {
      skipped = true;
      return;
    }
    if (skipped && shown.length > 0) shown.push({ kind: "gap", text: "" });
    skipped = false;
    shown.push(line);
  });
  return shown;
}

/** One replaced text as removed and added lines, with the unchanged lines around them. */
export function replacedLines(before: string, after: string): DiffLine[] {
  const old = splitLines(before);
  const next = splitLines(after);
  // The equal lines at both ends stay out of the comparison, because `alignLines` shows a pair of
  // long texts as one full replacement.
  const shortest = Math.min(old.length, next.length);
  let head = 0;
  while (head < shortest && old[head] === next[head]) head += 1;
  let tail = 0;
  while (tail < shortest - head && old[old.length - 1 - tail] === next[next.length - 1 - tail]) {
    tail += 1;
  }
  return nearChanges([
    ...diffLines("context", old.slice(0, head)),
    ...alignLines(old.slice(head, old.length - tail), next.slice(head, next.length - tail)).map(
      ({ kind, text }) => ({ kind: KINDS[kind], text })
    ),
    ...diffLines("context", old.slice(old.length - tail)),
  ]);
}
