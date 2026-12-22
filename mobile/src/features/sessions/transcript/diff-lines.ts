import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_transcript";

import type { CodeLine } from "@/components/ui";

export interface DiffLine {
  /** `gap` stands for unchanged lines that the diff leaves out. */
  kind: "add" | "del" | "context" | "gap";
  text: string;
}

/** `@@ -41,5 +41,12 @@ func Refund(…)`: the two ranges, and the code that the hunk is in. */
const HUNK = /^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@ ?(.*)$/;

const KIND_OF_SIGN: Readonly<Record<string, "add" | "del" | "context">> = {
  "+": "add",
  "-": "del",
  " ": "context",
};

/** A range without a number has one line. */
const lengthOf = (count: string | undefined) => (count === undefined ? 1 : Number(count));

/**
 * The lines of a unified patch of one file. A gap before a hunk names its place in the file. A
 * patch without hunks, such as a pure rename, has no lines.
 */
export function patchLines(patch: string, locale: Locale): DiffLine[] {
  const lines: DiffLine[] = [];
  // The ranges say where a hunk ends, so a removed line "-- x" never reads as a file header.
  let before = 0;
  let after = 0;
  for (const raw of patch.split("\n")) {
    if (before <= 0 && after <= 0) {
      const hunk = HUNK.exec(raw);
      if (!hunk) continue;
      const [, oldStart, oldCount, newStart, newCount, section] = hunk;
      before = lengthOf(oldCount);
      after = lengthOf(newCount);
      // An empty side starts at line 0, so the other side names the place.
      const start = Number(after > 0 ? newStart : oldStart);
      if (start > 1) {
        const text = section
          ? m.mobile_transcript_line_section({ line: start, section }, { locale })
          : m.mobile_transcript_line({ line: start }, { locale });
        lines.push({ kind: "gap", text });
      }
      continue;
    }
    // Some tools drop the space of an empty context line.
    const kind = raw === "" ? "context" : KIND_OF_SIGN[raw.charAt(0)];
    // "\ No newline at end of file" is a note about the line above it.
    if (!kind) continue;
    if (kind !== "add") before -= 1;
    if (kind !== "del") after -= 1;
    lines.push({ kind, text: raw.slice(1).replace(/\r$/, "") });
  }
  return lines;
}

type Highlight = (code: string) => readonly CodeLine[];

/**
 * The syntax colors of a diff, by the index of the line. Each hunk is colored once for each side,
 * so a comment or a string over several lines keeps its color. A gap has no entry.
 */
export function colorDiff(
  lines: readonly DiffLine[],
  highlight: Highlight
): readonly (CodeLine | undefined)[] {
  const colored: (CodeLine | undefined)[] = lines.map(() => undefined);
  let hunk: number[] = [];

  const colorSide = (changed: "add" | "del", keepsContext: boolean) => {
    const side = hunk.filter(index => {
      const kind = lines[index]?.kind;
      return kind === changed || kind === "context";
    });
    if (!side.some(index => keepsContext || lines[index]?.kind === changed)) return;
    const result = highlight(side.map(index => lines[index]?.text ?? "").join("\n"));
    side.forEach((index, position) => {
      if (keepsContext || lines[index]?.kind === changed) colored[index] = result[position];
    });
  };
  const closeHunk = () => {
    colorSide("del", false);
    colorSide("add", true);
    hunk = [];
  };

  lines.forEach((line, index) => {
    if (line.kind === "gap") closeHunk();
    else hunk.push(index);
  });
  closeHunk();
  return colored;
}
