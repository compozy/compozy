import type { PanelBlock } from "../../types";

interface AssignmentCounts {
  open: number;
  finished: number;
  failed: number;
  total: number;
}

export interface AssignmentTotals extends AssignmentCounts {
  groups: (AssignmentCounts & { id: string; title: string })[];
}

/** The assignmentGroup contract in panel_overview.go. The unfilled part has no live state. */
export function assignmentCounts(progress: PanelBlock): AssignmentCounts | null {
  const { total, segments } = progress;
  if (progress.type !== "progress" || !total || segments?.length !== 2) return null;
  const finished = segments.find(segment => segment.tone === "neutral")?.value;
  const failed = segments.find(segment => segment.tone === "destructive")?.value;
  if (
    finished === undefined ||
    failed === undefined ||
    ![total, finished, failed].every(value => Number.isSafeInteger(value) && value >= 0) ||
    finished + failed > total
  )
    return null;
  return { finished, failed, total, open: total - finished - failed };
}

/** Never show a partial rollup as the total, even if a later group changes shape. */
export function assignmentTotals(block: PanelBlock): AssignmentTotals | null {
  const sum: AssignmentTotals = { finished: 0, failed: 0, total: 0, open: 0, groups: [] };
  for (const group of block.blocks ?? []) {
    if (group.type !== "section" || !group.id?.startsWith("group-")) return null;
    if (!group.blocks?.length) continue;
    const [progress] = group.blocks;
    const counts = progress && assignmentCounts(progress);
    if (!counts) return null;
    sum.finished += counts.finished;
    sum.failed += counts.failed;
    sum.total += counts.total;
    sum.open += counts.open;
    if (group.title) sum.groups.push({ id: group.id, title: group.title, ...counts });
  }
  return sum.total > 0 ? sum : null;
}
