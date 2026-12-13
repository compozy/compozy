"use client";

import { Check } from "../../icons";
import { cn } from "../../lib/utils";
import { StateGlyph } from "./state-glyph";
import {
  LandedMergeIn,
  MainRailTop,
  PendingSideBranch,
  SideLaneSegments,
} from "./branch-graph-gutter-lanes";
import {
  BRANCH_MAIN_X,
  BRANCH_NODE_Y,
  BRANCH_TOP_H,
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
  const { commit, sideLane, nodeLane, baseRow, mainBelow, lanesBelow } = item;
  const isLanded = commit.status === "landed";
  const isFocused = highlightedId === commit.id || highlightedId === commit.conflictsWithId;
  const hasSideLane = sideLane > 0;
  const hasBelowRails = mainBelow !== "none" || lanesBelow.length > 0;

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
          <MainRailTop
            mainAbove={item.mainAbove}
            mainBelow={mainBelow}
            showEndCap={item.isLast && isLanded}
          />

          <SideLaneSegments
            forksOut={item.forksOut}
            highlightedId={highlightedId}
            passThroughLanes={item.passThroughLanes}
          />

          {hasSideLane && isLanded ? (
            <LandedMergeIn
              commitId={commit.id}
              emphasize={item.isConflictPartner && Boolean(highlightedId)}
              focused={isFocused}
              fromBottom={baseRow !== null}
              highlightedId={highlightedId}
              sideLane={sideLane}
            />
          ) : null}

          {hasSideLane && !isLanded ? (
            <PendingSideBranch
              commitId={commit.id}
              focused={isFocused}
              hasBase={baseRow !== null}
              highlightedId={highlightedId}
              sideLane={sideLane}
              status={commit.status}
            />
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

      {hasBelowRails ? (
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
