"use client";

import { cn } from "../../lib/utils";
import {
  BRANCH_MAIN_X,
  BRANCH_NODE_Y,
  BRANCH_TOP_H,
  buildForkUpPath,
  buildMergeInPath,
  laneX,
  type ActiveLaneSegment,
  type BranchCommitStatus,
} from "./branch-graph-rail";

type RailStyle = "solid" | "dashed" | "none";

/** Pure stroke resolver: dims every branch except the focused one while a commit is highlighted. */
function branchStrokeClass(highlightedId: string | null, id: string, emphasize = false) {
  if (!highlightedId) return emphasize ? "stroke-fg-2" : "stroke-indicator";
  return highlightedId === id || emphasize ? "stroke-fg-strong" : "stroke-line-strong";
}

function MainRailSegment({ style, y1, y2 }: { style: RailStyle; y1: number; y2: number }) {
  return (
    <line
      className={style === "dashed" ? "stroke-indicator" : "stroke-fg-2"}
      strokeDasharray={style === "dashed" ? "3 2" : undefined}
      strokeWidth={2}
      x1={BRANCH_MAIN_X}
      x2={BRANCH_MAIN_X}
      y1={y1}
      y2={y2}
    />
  );
}

function MainRailEndCap() {
  return (
    <>
      <line
        className="stroke-line-strong"
        strokeLinecap="round"
        strokeWidth={1.75}
        x1={BRANCH_MAIN_X}
        x2={BRANCH_MAIN_X}
        y1={BRANCH_NODE_Y}
        y2={BRANCH_TOP_H - 6}
      />
      <circle
        className="fill-canvas stroke-line-strong"
        cx={BRANCH_MAIN_X}
        cy={BRANCH_TOP_H - 6}
        r={2.4}
        strokeWidth={1.25}
      />
    </>
  );
}

/** Main rail inside the fixed top band: the segment above the node and below it, or an end cap. */
export function MainRailTop({
  mainAbove,
  mainBelow,
  showEndCap,
}: {
  mainAbove: RailStyle;
  mainBelow: RailStyle;
  showEndCap: boolean;
}) {
  return (
    <>
      {mainAbove !== "none" ? (
        <MainRailSegment style={mainAbove} y1={0} y2={BRANCH_NODE_Y} />
      ) : null}
      {mainBelow !== "none" ? (
        <MainRailSegment style={mainBelow} y1={BRANCH_NODE_Y} y2={BRANCH_TOP_H} />
      ) : showEndCap ? (
        <MainRailEndCap />
      ) : null}
    </>
  );
}

/** Side lanes crossing the top band and fork curves leaving the main rail. */
export function SideLaneSegments({
  passThroughLanes,
  forksOut,
  highlightedId,
}: {
  passThroughLanes: readonly ActiveLaneSegment[];
  forksOut: readonly ActiveLaneSegment[];
  highlightedId: string | null;
}) {
  return (
    <>
      {passThroughLanes.map(seg => {
        const lx = laneX(seg.lane);
        return (
          <line
            className={branchStrokeClass(highlightedId, seg.commitId)}
            key={`pass-${seg.commitId}-${seg.lane}`}
            strokeDasharray={seg.status === "landed" ? undefined : "3 2"}
            strokeWidth={highlightedId === seg.commitId ? 2 : 1.5}
            x1={lx}
            x2={lx}
            y1={0}
            y2={BRANCH_TOP_H}
          />
        );
      })}
      {forksOut.map(seg => (
        <path
          className={cn("fill-none", branchStrokeClass(highlightedId, seg.commitId))}
          d={buildForkUpPath(seg.lane)}
          key={`fork-${seg.commitId}-${seg.lane}`}
          strokeDasharray={seg.status === "landed" ? undefined : "3 2"}
          strokeWidth={highlightedId === seg.commitId ? 2 : 1.5}
        />
      ))}
    </>
  );
}

/** Squash curve of a landed side-lane commit back into the main rail. */
export function LandedMergeIn({
  sideLane,
  fromBottom,
  commitId,
  highlightedId,
  emphasize,
  focused,
}: {
  sideLane: number;
  fromBottom: boolean;
  commitId: string;
  highlightedId: string | null;
  emphasize: boolean;
  focused: boolean;
}) {
  const strokeClass = branchStrokeClass(highlightedId, commitId, emphasize);
  return (
    <>
      <path
        className={cn("fill-none", strokeClass)}
        d={buildMergeInPath(sideLane, fromBottom)}
        strokeWidth={focused ? 2 : 1.5}
      />
      {fromBottom ? null : (
        <circle
          className="fill-surface-2 stroke-indicator"
          cx={laneX(sideLane)}
          cy={BRANCH_TOP_H - 6}
          r={2.5}
          strokeWidth={1.25}
        />
      )}
    </>
  );
}

/** Pending side-lane commit: dashed lane, dashed pointer into the main rail and its target ring. */
export function PendingSideBranch({
  sideLane,
  hasBase,
  status,
  commitId,
  highlightedId,
  focused,
}: {
  sideLane: number;
  hasBase: boolean;
  status: BranchCommitStatus;
  commitId: string;
  highlightedId: string | null;
  focused: boolean;
}) {
  const strokeClass = branchStrokeClass(highlightedId, commitId, true);
  const pointerClass = status === "conflict" ? "stroke-fg-2" : "stroke-indicator";
  return (
    <>
      {hasBase ? (
        <line
          className={strokeClass}
          strokeDasharray="3 2"
          strokeWidth={focused ? 2 : 1.6}
          x1={laneX(sideLane)}
          x2={laneX(sideLane)}
          y1={BRANCH_NODE_Y}
          y2={BRANCH_TOP_H}
        />
      ) : null}
      <line
        className={pointerClass}
        strokeDasharray="3 2"
        strokeWidth={1.5}
        x1={laneX(sideLane)}
        x2={BRANCH_MAIN_X + 4}
        y1={BRANCH_NODE_Y}
        y2={BRANCH_NODE_Y}
      />
      <path
        className={cn("fill-none", pointerClass)}
        d={`M ${BRANCH_MAIN_X + 8} ${BRANCH_NODE_Y - 3} L ${BRANCH_MAIN_X + 4.5} ${BRANCH_NODE_Y} L ${BRANCH_MAIN_X + 8} ${BRANCH_NODE_Y + 3}`}
        strokeLinecap="round"
        strokeLinejoin="round"
        strokeWidth={1.4}
      />
      <circle
        className="fill-canvas stroke-fg-2"
        cx={BRANCH_MAIN_X}
        cy={BRANCH_NODE_Y}
        r={3.2}
        strokeDasharray={status === "integrating" ? "2 1.5" : undefined}
        strokeWidth={1.4}
      />
    </>
  );
}
