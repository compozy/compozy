"use client";

import { Check } from "../../icons";
import { cn } from "../../lib/utils";
import { StateGlyph } from "./state-glyph";
import {
  BRANCH_MAIN_X,
  BRANCH_NODE_Y,
  BRANCH_TOP_H,
  buildForkUpPath,
  buildMergeInPath,
  laneX,
  type ActiveLaneSegment,
  type BranchCommitStatus,
  type PlacedBranchCommit,
} from "./branch-graph-rail";

export function CommitNodeMark({
  status,
  isHead,
  conflictPartner,
}: {
  status: BranchCommitStatus;
  isHead: boolean;
  conflictPartner?: boolean;
}) {
  if (status === "integrating") {
    return (
      <span className="grid size-4 place-items-center rounded-pill border border-fg-2 bg-canvas">
        <StateGlyph size="sm" state="running" />
      </span>
    );
  }
  if (status === "conflict") {
    return (
      <span className="grid size-4 place-items-center rounded-pill border border-line-strong bg-canvas">
        <StateGlyph size="sm" state="attention" still />
      </span>
    );
  }
  if (status === "failed") {
    return (
      <span className="grid size-4 place-items-center rounded-pill border border-line-strong bg-canvas">
        <StateGlyph size="sm" state="failed" still />
      </span>
    );
  }
  return (
    <span
      className={cn(
        "grid size-3.5 place-items-center rounded-pill border",
        isHead ? "border-fg-strong bg-fg-strong text-canvas" : "border-fg-2 bg-surface-2 text-fg",
        conflictPartner && "outline outline-1 outline-offset-1 outline-fg-2"
      )}
    >
      <Check className="size-2 stroke-[2.6]" />
    </span>
  );
}

export function VerticalRailsSvg({
  gutterWidth,
  mainBelow,
  lanesBelow,
  highlightedId,
}: {
  gutterWidth: number;
  mainBelow: "solid" | "dashed" | "none";
  lanesBelow: readonly ActiveLaneSegment[];
  highlightedId: string | null;
}) {
  return (
    <svg
      aria-hidden="true"
      className="pointer-events-none absolute inset-0 block h-full w-full"
      preserveAspectRatio="none"
      viewBox={`0 0 ${gutterWidth} 100`}
    >
      {mainBelow !== "none" ? (
        <line
          className={mainBelow === "dashed" ? "stroke-indicator" : "stroke-fg-2"}
          strokeDasharray={mainBelow === "dashed" ? "3 2" : undefined}
          strokeWidth={2}
          vectorEffect="non-scaling-stroke"
          x1={BRANCH_MAIN_X}
          x2={BRANCH_MAIN_X}
          y1={0}
          y2={100}
        />
      ) : null}
      {lanesBelow.map(seg => {
        const lx = laneX(seg.lane);
        const focused = highlightedId === seg.commitId;
        return (
          <line
            className={focused ? "stroke-fg-strong" : "stroke-indicator"}
            key={`${seg.commitId}-${seg.lane}`}
            strokeDasharray={seg.status === "landed" ? undefined : "3 2"}
            strokeOpacity={highlightedId && !focused ? 0.35 : 0.9}
            strokeWidth={focused ? 2 : 1.5}
            vectorEffect="non-scaling-stroke"
            x1={lx}
            x2={lx}
            y1={0}
            y2={100}
          />
        );
      })}
    </svg>
  );
}

/**
 * Multi-lane SVG fork-and-squash gutter for one commit row: fixed-height un-distorted curve
 * band at `NODE_Y` plus a vertical continuation rail stretching smoothly alongside wrapped
 * two-line commit titles.
 */
export function BranchRowGutter({
  item,
  gutterWidth,
  highlightedId,
}: {
  item: PlacedBranchCommit;
  gutterWidth: number;
  highlightedId: string | null;
}) {
  const {
    commit,
    sideLane,
    nodeLane,
    baseRow,
    isLast,
    mainAbove,
    mainBelow,
    passThroughLanes,
    lanesBelow,
    forksOut,
  } = item;
  const isLanded = commit.status === "landed";
  const isFocused = highlightedId === commit.id || highlightedId === commit.conflictsWithId;

  const branchStroke = (id: string, emphasize = false) => {
    if (!highlightedId) return emphasize ? "stroke-fg-2" : "stroke-indicator";
    return highlightedId === id || emphasize ? "stroke-fg-strong" : "stroke-line-strong";
  };

  return (
    <div
      aria-hidden="true"
      className="flex shrink-0 flex-col self-stretch"
      style={{ width: gutterWidth }}
    >
      <div className="relative shrink-0" style={{ height: BRANCH_TOP_H }}>
        <svg
          aria-hidden="true"
          className="pointer-events-none block h-full w-full overflow-visible"
          viewBox={`0 0 ${gutterWidth} ${BRANCH_TOP_H}`}
        >
          {mainAbove !== "none" ? (
            <line
              className={mainAbove === "dashed" ? "stroke-indicator" : "stroke-fg-2"}
              strokeDasharray={mainAbove === "dashed" ? "3 2" : undefined}
              strokeWidth={2}
              x1={BRANCH_MAIN_X}
              x2={BRANCH_MAIN_X}
              y1={0}
              y2={BRANCH_NODE_Y}
            />
          ) : null}

          {mainBelow !== "none" ? (
            <line
              className={mainBelow === "dashed" ? "stroke-indicator" : "stroke-fg-2"}
              strokeDasharray={mainBelow === "dashed" ? "3 2" : undefined}
              strokeWidth={2}
              x1={BRANCH_MAIN_X}
              x2={BRANCH_MAIN_X}
              y1={BRANCH_NODE_Y}
              y2={BRANCH_TOP_H}
            />
          ) : isLast && isLanded ? (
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
          ) : null}

          {passThroughLanes.map(seg => {
            const lx = laneX(seg.lane);
            const active = highlightedId === seg.commitId;
            return (
              <line
                className={branchStroke(seg.commitId)}
                key={`pass-${seg.commitId}-${seg.lane}`}
                strokeDasharray={seg.status === "landed" ? undefined : "3 2"}
                strokeWidth={active ? 2 : 1.5}
                x1={lx}
                x2={lx}
                y1={0}
                y2={BRANCH_TOP_H}
              />
            );
          })}

          {forksOut.map(seg => {
            const active = highlightedId === seg.commitId;
            return (
              <path
                className={cn("fill-none", branchStroke(seg.commitId))}
                d={buildForkUpPath(seg.lane)}
                key={`fork-${seg.commitId}-${seg.lane}`}
                strokeDasharray={seg.status === "landed" ? undefined : "3 2"}
                strokeWidth={active ? 2 : 1.5}
              />
            );
          })}

          {sideLane > 0 && isLanded ? (
            <>
              <path
                className={cn(
                  "fill-none",
                  branchStroke(commit.id, item.isConflictPartner && Boolean(highlightedId))
                )}
                d={buildMergeInPath(sideLane, baseRow !== null)}
                strokeWidth={isFocused ? 2 : 1.5}
              />
              {baseRow === null ? (
                <circle
                  className="fill-surface-2 stroke-indicator"
                  cx={laneX(sideLane)}
                  cy={BRANCH_TOP_H - 6}
                  r={2.5}
                  strokeWidth={1.25}
                />
              ) : null}
            </>
          ) : null}

          {sideLane > 0 && !isLanded ? (
            <>
              {baseRow !== null ? (
                <line
                  className={branchStroke(commit.id, true)}
                  strokeDasharray="3 2"
                  strokeWidth={isFocused ? 2 : 1.6}
                  x1={laneX(sideLane)}
                  x2={laneX(sideLane)}
                  y1={BRANCH_NODE_Y}
                  y2={BRANCH_TOP_H}
                />
              ) : null}
              <line
                className={commit.status === "conflict" ? "stroke-fg-2" : "stroke-indicator"}
                strokeDasharray="3 2"
                strokeWidth={1.5}
                x1={laneX(sideLane)}
                x2={BRANCH_MAIN_X + 4}
                y1={BRANCH_NODE_Y}
                y2={BRANCH_NODE_Y}
              />
              <path
                className={cn(
                  "fill-none",
                  commit.status === "conflict" ? "stroke-fg-2" : "stroke-indicator"
                )}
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
                strokeDasharray={commit.status === "integrating" ? "2 1.5" : undefined}
                strokeWidth={1.4}
              />
            </>
          ) : null}
        </svg>

        <span
          className="pointer-events-none absolute z-10 -translate-x-1/2 -translate-y-1/2"
          style={{ left: laneX(nodeLane), top: BRANCH_NODE_Y }}
        >
          <CommitNodeMark
            conflictPartner={item.isConflictPartner}
            isHead={item.isHead}
            status={commit.status}
          />
        </span>
      </div>

      {mainBelow !== "none" || lanesBelow.length > 0 ? (
        <div className="relative flex-1">
          <VerticalRailsSvg
            gutterWidth={gutterWidth}
            highlightedId={highlightedId}
            lanesBelow={lanesBelow}
            mainBelow={mainBelow}
          />
        </div>
      ) : null}
    </div>
  );
}
