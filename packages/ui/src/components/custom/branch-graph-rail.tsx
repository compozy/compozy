import type { ReactNode } from "react";

export type BranchCommitStatus = "landed" | "integrating" | "conflict" | "failed";

export interface BranchGraphCommit {
  id: string;
  /** Short integrated commit SHA (for example `"e12f94b"`), or omitted while integrating. */
  sha?: string;
  /** Source branch head SHA before squash (for example `"77a4d2c"`). */
  sourceSha?: string;
  /** Commit ID on the main line that this side branch forked from. */
  baseCommitId?: string;
  /** Optional commit ID that this branch conflicts with during squash. */
  conflictsWithId?: string;
  /** Short tag label (for example `"S4"` or `"v1.2"`). */
  tag?: string;
  /** Full commit trailer (for example `"Co-authored-by: Ada"`). */
  trailer?: string;
  /** Branch name that squashed into the main line (for example `"feat/api"`). */
  sourceBranch?: string;
  title: string;
  /** Plain author name, shown with the technical facts of the expanded commit. */
  author?: string;
  /** Optional 16 px avatar shown before `author`. */
  authorAvatar?: ReactNode;
  status: BranchCommitStatus;
  /** Formatted pinned relative time (for example `"8m ago"`). */
  timeLabel?: string;
  /** Changed file count, with optional added and removed line counts. */
  files?: number;
  added?: number;
  removed?: number;
  /** Count of files that overlap with other work during the squash, shown when expanded. */
  conflictCount?: number;
  /** Technical note about the overlap with `conflictsWithId`, shown when expanded. */
  conflictSummary?: string;
  /** Plain-language explanation shown first when expanded. */
  detail?: string;
}

export const BRANCH_TOP_H = 40;
export const BRANCH_NODE_Y = 16;
export const BRANCH_MAIN_X = 14;
export const BRANCH_LANE_STEP = 18;
const MAX_SIDE_LANES = 3;

export interface ActiveLaneSegment {
  lane: number;
  commitId: string;
  status: BranchCommitStatus;
}

export interface PlacedBranchCommit {
  commit: BranchGraphCommit;
  row: number;
  isHead: boolean;
  isLast: boolean;
  /** Side lane `1..MAX_SIDE_LANES` allocated for this commit's branch (`0` if none). */
  sideLane: number;
  /** Lane where the commit's primary marker sits (`0` for landed, `sideLane` for live/unmerged). */
  nodeLane: number;
  /** Row index of the base commit this branch forked from (`null` if forked from base main). */
  baseRow: number | null;
  /** Whether the main integration spine runs through the top half (`0..NODE_Y`) of this row. */
  mainAbove: "solid" | "dashed" | "none";
  /** Whether the main integration spine runs through the bottom half (`NODE_Y..bottom`) of this row. */
  mainBelow: "solid" | "dashed" | "none";
  /** Side branch lanes passing vertically through the entire row (top to bottom). */
  passThroughLanes: ActiveLaneSegment[];
  /** Side branch lanes continuing below the top node band (for wrapped titles & expanded detail). */
  lanesBelow: ActiveLaneSegment[];
  /** Younger branches that fork out of lane 0 at this row going upward. */
  forksOut: ActiveLaneSegment[];
  /** True when another active commit marks this commit as its conflict partner. */
  isConflictPartner: boolean;
  /** Tag of the conflicting partner commit, when applicable. */
  conflictPartnerTag?: string;
}

export interface BranchGraphLayout {
  rows: PlacedBranchCommit[];
  maxLane: number;
  gutterWidth: number;
}

export function laneX(lane: number): number {
  return BRANCH_MAIN_X + lane * BRANCH_LANE_STEP;
}

/**
 * Computes a multi-lane fork-and-squash branch graph layout for newest-first commits.
 * Lane 0 is the main line; each side branch receives its own 18 px column forking out of
 * `baseCommitId` and squashing back into lane 0. At most 3 side lanes are drawn.
 */
export function layoutBranchCommits(
  commits: readonly BranchGraphCommit[],
  headId?: string
): BranchGraphLayout {
  if (commits.length === 0) {
    return { rows: [], maxLane: 0, gutterWidth: 36 };
  }

  const rowById = new Map<string, number>();
  commits.forEach((c, idx) => rowById.set(c.id, idx));

  const effectiveHead = headId ?? commits.find(c => c.status === "landed")?.id ?? commits[0]?.id;
  const firstLandedRow = commits.findIndex(c => c.status === "landed");

  const laneOccupiedUntil: number[] = [];
  const sideLaneOf: number[] = [];
  const baseRowOf: (number | null)[] = [];

  commits.forEach((commit, row) => {
    const rawBase = commit.baseCommitId ? rowById.get(commit.baseCommitId) : undefined;
    const baseRow = rawBase !== undefined && rawBase > row ? rawBase : null;
    baseRowOf.push(baseRow);

    const hasBranch = Boolean(commit.sourceBranch || commit.sourceSha || baseRow !== null);
    if (!hasBranch) {
      sideLaneOf.push(0);
      return;
    }

    const spanEnd = baseRow ?? row;
    let chosen = -1;
    for (let k = 0; k < MAX_SIDE_LANES; k += 1) {
      if ((laneOccupiedUntil[k] ?? -1) <= row) {
        chosen = k;
        break;
      }
    }
    if (chosen === -1) {
      chosen = 0;
      for (let k = 1; k < MAX_SIDE_LANES; k += 1) {
        if ((laneOccupiedUntil[k] ?? Infinity) < (laneOccupiedUntil[chosen] ?? Infinity)) {
          chosen = k;
        }
      }
    }
    laneOccupiedUntil[chosen] = spanEnd;
    sideLaneOf.push(chosen + 1);
  });

  const commitById = new Map<string, BranchGraphCommit>();
  for (const commit of commits) {
    if (!commitById.has(commit.id)) commitById.set(commit.id, commit);
  }
  const partnerTagById = new Map<string, string>();
  for (const commit of commits) {
    if (commit.conflictsWithId) {
      const target = commitById.get(commit.conflictsWithId);
      if (target) {
        partnerTagById.set(target.id, commit.tag ?? commit.id);
        partnerTagById.set(commit.id, target.tag ?? target.id);
      }
    }
  }

  let maxLane = 0;
  for (const lane of sideLaneOf) {
    if (lane > maxLane) maxLane = lane;
  }

  const rows: PlacedBranchCommit[] = commits.map((commit, row) => {
    const sideLane = sideLaneOf[row] ?? 0;
    const baseRow = baseRowOf[row] ?? null;
    const isLanded = commit.status === "landed";
    const isLast = row === commits.length - 1;
    const nodeLane = isLanded || sideLane === 0 ? 0 : sideLane;

    const mainAbove: "solid" | "dashed" | "none" =
      row === 0 ? "none" : firstLandedRow !== -1 && row <= firstLandedRow ? "dashed" : "solid";

    const mainBelow: "solid" | "dashed" | "none" = isLast
      ? "none"
      : firstLandedRow !== -1 && row < firstLandedRow
        ? "dashed"
        : "solid";

    const passThroughLanes: ActiveLaneSegment[] = [];
    const lanesBelow: ActiveLaneSegment[] = [];
    const forksOut: ActiveLaneSegment[] = [];

    commits.forEach((other, otherRow) => {
      const otherLane = sideLaneOf[otherRow] ?? 0;
      const otherBase = baseRowOf[otherRow] ?? null;
      if (otherLane === 0 || otherBase === null) return;

      const seg: ActiveLaneSegment = {
        lane: otherLane,
        commitId: other.id,
        status: other.status,
      };
      if (otherRow < row && row < otherBase) {
        passThroughLanes.push(seg);
      }
      if (otherRow <= row && row < otherBase) {
        lanesBelow.push(seg);
      }
      if (otherBase === row) {
        forksOut.push(seg);
      }
    });

    return {
      commit,
      row,
      isHead: commit.id === effectiveHead,
      isLast,
      sideLane,
      nodeLane,
      baseRow,
      mainAbove,
      mainBelow,
      passThroughLanes,
      lanesBelow,
      forksOut,
      isConflictPartner: partnerTagById.has(commit.id),
      conflictPartnerTag: partnerTagById.get(commit.id),
    };
  });

  return {
    rows,
    maxLane,
    gutterWidth: Math.max(44, BRANCH_MAIN_X + maxLane * BRANCH_LANE_STEP + 16),
  };
}

/** Smooth S-curve fork leaving `(lane 0, NODE_Y)` right-and-upward to `(sideLane, 0)`. */
export function buildForkUpPath(sideLane: number): string {
  const x0 = laneX(0);
  const x1 = laneX(sideLane);
  const midX = (x0 + x1) / 2;
  return `M ${x0} ${BRANCH_NODE_Y} C ${midX} ${BRANCH_NODE_Y} ${x1} ${BRANCH_NODE_Y - 5} ${x1} 0`;
}

/** Smooth S-curve squash merge rising from `(sideLane, bottom)` back into `(lane 0, NODE_Y)`. */
export function buildMergeInPath(sideLane: number, fromBottom: boolean): string {
  const x0 = laneX(0);
  const x1 = laneX(sideLane);
  const midX = (x0 + x1) / 2;
  const startY = fromBottom ? BRANCH_TOP_H : BRANCH_TOP_H - 6;
  return `M ${x1} ${startY} C ${x1} ${BRANCH_NODE_Y + 6} ${midX} ${BRANCH_NODE_Y} ${x0} ${BRANCH_NODE_Y}`;
}
