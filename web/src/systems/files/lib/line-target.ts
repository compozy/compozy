/** A 1-based place in the source, as typed in Go to line. */
export interface LineTarget {
  line: number;
  column?: number;
}

const LINE_TARGET = /^(\d+)(?::(\d+))?$/;

/** Reads `line` or `line:column`; `null` for anything else, zero included. */
export function parseLineTarget(input: string): LineTarget | null {
  const match = LINE_TARGET.exec(input.trim());
  if (!match) return null;
  const line = Number(match[1]);
  const column = match[2] === undefined ? undefined : Number(match[2]);
  if (!Number.isSafeInteger(line) || line < 1) return null;
  if (column === undefined) return { line };
  return Number.isSafeInteger(column) && column >= 1 ? { line, column } : null;
}
