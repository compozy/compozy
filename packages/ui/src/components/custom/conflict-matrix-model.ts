import type { ReactNode } from "react";

export interface ConflictMatrixColumn {
  id: string;
  label: string;
  /** Longer plain name shown in the detail card (the column header keeps `label`). */
  subtitle?: string;
  avatar?: ReactNode;
  status?: "running" | "done";
}

export interface ConflictMatrixEdit {
  columnId: string;
  /** Inclusive line span `[from, to]`. Order does not matter. */
  lines: readonly [number, number];
  summary?: string;
}

export interface ConflictMatrixFile {
  path: string;
  edits: readonly ConflictMatrixEdit[];
  /** Column whose edit was kept when the overlap was settled. Ignored when it took no part. */
  resolvedBy?: string;
  /**
   * The producer recorded an open overlap on this file. The row stays open even when the known
   * edits do not intersect, for example when only one part of the overlap is known.
   */
  recorded?: boolean;
}

export interface DetectedOverlap {
  columnIds: string[];
  from: number;
  to: number;
}

export type ConflictRowState = "clean" | "open" | "settled";

export interface ConflictRow {
  file: ConflictMatrixFile;
  overlap: DetectedOverlap | null;
  /** Kept column when the overlap is settled. */
  keptColumnId?: string;
  state: ConflictRowState;
  /** An open overlap the producer recorded while the known edits show no intersection. */
  recordedOnly: boolean;
}

function normalizedSpan(edit: ConflictMatrixEdit): [number, number] {
  const [a, b] = edit.lines;
  return [Math.min(a, b), Math.max(a, b)];
}

/** Columns whose line spans intersect another column's span in the same file, with the union. */
export function detectOverlap(file: ConflictMatrixFile): DetectedOverlap | null {
  const ids = new Set<string>();
  let from = Infinity;
  let to = -Infinity;
  file.edits.forEach((a, idx) => {
    const [a0, a1] = normalizedSpan(a);
    for (const b of file.edits.slice(idx + 1)) {
      if (a.columnId === b.columnId) continue;
      const [b0, b1] = normalizedSpan(b);
      if (a0 > b1 || b0 > a1) continue;
      ids.add(a.columnId).add(b.columnId);
      from = Math.min(from, a0, b0);
      to = Math.max(to, a1, b1);
    }
  });
  return ids.size > 0 ? { columnIds: [...ids], from, to } : null;
}

export function buildConflictRows(files: readonly ConflictMatrixFile[]): ConflictRow[] {
  return files.map(file => {
    const overlap = detectOverlap(file);
    const recorded = file.recorded === true;
    if (!overlap) {
      return { file, overlap, state: recorded ? "open" : "clean", recordedOnly: recorded };
    }
    if (recorded) return { file, overlap, state: "open", recordedOnly: false };
    const kept =
      file.resolvedBy && overlap.columnIds.includes(file.resolvedBy) ? file.resolvedBy : undefined;
    return {
      file,
      overlap,
      keptColumnId: kept,
      state: kept ? "settled" : "open",
      recordedOnly: false,
    };
  });
}

export interface ConflictCounts {
  open: number;
  /** Files with an inferred or a recorded overlap. */
  overlapping: number;
}

export function countConflicts(rows: readonly ConflictRow[]): ConflictCounts {
  let open = 0;
  let overlapping = 0;
  for (const row of rows) {
    if (row.overlap || row.recordedOnly) overlapping += 1;
    if (row.state === "open") open += 1;
  }
  return { open, overlapping };
}

/**
 * The row the detail card shows: the selected overlapping file, else the first open overlap,
 * else the last settled one. `null` when no file overlaps.
 */
export function pickFocusedRow(
  rows: readonly ConflictRow[],
  selectedPath: string | null
): ConflictRow | null {
  let firstOpen: ConflictRow | null = null;
  let lastOverlap: ConflictRow | null = null;
  for (const row of rows) {
    if (!row.overlap) continue;
    if (row.file.path === selectedPath) return row;
    if (!firstOpen && row.state === "open") firstOpen = row;
    lastOverlap = row;
  }
  return firstOpen ?? lastOverlap;
}

export function conflictStatusText({ open, overlapping }: ConflictCounts): string {
  if (open > 0) return `${open} ${open === 1 ? "conflict" : "conflicts"} open`;
  if (overlapping > 0) return `${overlapping} resolved`;
  return "0 conflicts";
}

/** Row note for a recorded overlap whose other edit is unknown. */
export const RECORDED_CONFLICT_NOTE = "Recorded conflict · other edit unknown";

export function fileName(path: string): string {
  return path.slice(path.lastIndexOf("/") + 1);
}

export function editSpanText(columnLabel: string, edit: ConflictMatrixEdit | undefined): string {
  return edit
    ? `${columnLabel}: lines ${edit.lines[0]} to ${edit.lines[1]}`
    : `${columnLabel}: untouched`;
}
