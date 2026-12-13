import type { BranchGraphCommit, ConflictMatrixFile } from "@compozy/ui";

import { selectSpecCounts } from "../spec-cycle-shared/fixtures/snapshots";
import type { SpecCycleSnapshot } from "../spec-cycle-shared/model";

export interface OverlappingFileInfo {
  file: ConflictMatrixFile;
  columnIds: string[];
  fromLine: number;
  toLine: number;
}

export function findOverlappingFile(
  files?: readonly ConflictMatrixFile[]
): OverlappingFileInfo | null {
  if (!files) return null;
  for (const file of files) {
    const ids = new Set<string>();
    let fromLine = Infinity;
    let toLine = -Infinity;
    file.edits.forEach((a, idx) => {
      file.edits.slice(idx + 1).forEach(b => {
        if (a.columnId === b.columnId) return;
        const [a0, a1] = [Math.min(a.lines[0], a.lines[1]), Math.max(a.lines[0], a.lines[1])];
        const [b0, b1] = [Math.min(b.lines[0], b.lines[1]), Math.max(b.lines[0], b.lines[1])];
        if (a0 > b1 || b0 > a1) return;
        ids.add(a.columnId).add(b.columnId);
        fromLine = Math.min(fromLine, a0, b0);
        toLine = Math.max(toLine, a1, b1);
      });
    });
    if (ids.size > 0) {
      return { file, columnIds: [...ids], fromLine, toLine };
    }
  }
  return null;
}

export function integrationStorySentence(
  snapshot: SpecCycleSnapshot,
  commits: readonly BranchGraphCommit[],
  overlap: OverlappingFileInfo | null,
  allResolved: boolean
): string {
  const counts = selectSpecCounts(snapshot);
  if (commits.length === 0) {
    return "No parts have landed yet. Finished work will appear here in the order it combines.";
  }
  if (overlap && !allResolved) {
    return "The conductor is combining two parts that edited the same file. No input is needed.";
  }
  if (overlap && allResolved) {
    return "The conductor resolved the file overlap, and finished parts are combining cleanly again.";
  }
  if (commits.some(c => c.status === "failed")) {
    return "The newest part stopped before landing because a test failed. Previously landed work is untouched.";
  }
  const landed = commits.filter(c => c.status === "landed").length;
  if (counts.slicesTotal > 0 && landed >= counts.slicesTotal) {
    return `All ${landed} parts have landed cleanly onto the shared branch and are ready for review.`;
  }
  const active = commits.some(c => c.status === "integrating");
  return active
    ? `${landed} of ${counts.slicesTotal} parts have landed cleanly, and one more is combining right now.`
    : `${landed} of ${counts.slicesTotal} parts have landed cleanly onto the shared branch.`;
}
