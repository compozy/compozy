/** Subagents of subagents: the levels inside one group of attempts (US-006 EC-2). */
import type { Case } from "../types";
import { markOf, SEVERITY, type GroupRow, type OutcomeCount } from "./selectors";

export const nestGroup = (attemptId: string) => `nest-${attemptId}`;

/** The attempt that ran this one as a subagent. */
export const parentOf = (data: Case, attemptId: string) =>
  data.links.find(link => link.kind === "delegated" && link.to === attemptId)?.from;

export interface NestedRow {
  row: GroupRow;
  /** Every loaded level below the row. */
  below: GroupRow[];
}

/** The rows of one level, each with what nests under it. A row whose parent is not here stays. */
export function nestedRows(data: Case, rows: readonly GroupRow[]): NestedRow[] {
  const ids = new Set(rows.map(row => row.attempt.id));
  const rootOf = (id: string) => {
    const seen = new Set([id]);
    let current = id;
    let parent = parentOf(data, current);
    while (parent && ids.has(parent) && !seen.has(parent)) {
      seen.add(parent);
      current = parent;
      parent = parentOf(data, current);
    }
    return current;
  };
  const roots = new Map<string, GroupRow[]>();
  for (const row of rows) {
    if (rootOf(row.attempt.id) === row.attempt.id) roots.set(row.attempt.id, []);
  }
  for (const row of rows) {
    const root = rootOf(row.attempt.id);
    if (root !== row.attempt.id) roots.get(root)?.push(row);
  }
  return rows.flatMap(row => {
    const below = roots.get(row.attempt.id);
    return below ? [{ row, below }] : [];
  });
}

/** Every outcome of the loaded rows with its count, worst first. */
export function countRows(rows: readonly GroupRow[]): OutcomeCount[] {
  const marks = rows.map(row => markOf(row.attempt));
  return (["needs_you", ...SEVERITY] as const).flatMap(status => {
    const count = marks.filter(mark => mark === status).length;
    return count > 0 ? [{ status, count }] : [];
  });
}
