"use client";

import { cn } from "../../lib/utils";
import { Tooltip, TooltipContent, TooltipTrigger } from "../tooltip";
import {
  formatLaneClock,
  laneAxisCssAt,
  placeOnLaneAxis,
  type LaneAxisBreak,
} from "./lane-chart-axis";
import type { LaneChartInspection, LaneChartLane } from "./lane-chart-lane";

export type LaneChartArcKind = "handoff" | "return";

export interface LaneChartArc {
  id: string;
  fromLane: string;
  toLane: string;
  /** ISO 8601 timestamp when the handoff or return occurred. */
  at: string;
  /** Short name of the connector. Defaults to a plain word for its `kind`. */
  label?: string;
  /** `handoff` (default) passes work forward. `return` sends work back. */
  kind?: LaneChartArcKind;
  detail?: string;
}

const ARC_KIND_LABEL: Record<LaneChartArcKind, string> = {
  handoff: "Handoff",
  return: "Sent back",
};

function arcLabel(arc: LaneChartArc): string {
  return arc.label ?? ARC_KIND_LABEL[arc.kind ?? "handoff"];
}

export interface LaneChartMilestone {
  id: string;
  lane: string;
  /** ISO 8601 timestamp of the milestone (for example a squash commit). */
  at: string;
  label: string;
  /** Short monospace code shown in tooltip and detail (for example `"e12f94b"`). */
  code?: string;
}

const LANE_STRIDE_PX = 46;
const LANE_MID_Y_PX = 23;
const ARC_VIEW_W = 1000;

export interface LaneChartArcsOverlayProps {
  lanes: readonly LaneChartLane[];
  arcs: readonly LaneChartArc[];
  breaks: readonly LaneAxisBreak[];
  fromMs: number;
  toMs: number;
  cursorMs: number;
  inspectedId: string | null;
  onInspect: (item: LaneChartInspection) => void;
}

/**
 * Cross-lane handoff and send-back connector overlay for `LaneChart`, ported from AffectUI
 * `agent-lanes-clean.tsx` and `handoff-swimlanes-clean.tsx`. All arcs stay neutral so
 * return paths stay legible without adding red/amber noise.
 */
export function LaneChartArcsOverlay({
  lanes,
  arcs,
  breaks,
  fromMs,
  toMs,
  cursorMs,
  inspectedId,
  onInspect,
}: LaneChartArcsOverlayProps) {
  const laneIndex = new Map(lanes.map((lane, idx) => [lane.id, idx]));
  const laneTitle = new Map(lanes.map(lane => [lane.id, lane.title]));
  const totalHeight = Math.max(LANE_STRIDE_PX, lanes.length * LANE_STRIDE_PX);

  const visible = arcs
    .map(arc => {
      const atMs = Date.parse(arc.at);
      const fromIdx = laneIndex.get(arc.fromLane);
      const toIdx = laneIndex.get(arc.toLane);
      if (!Number.isFinite(atMs) || atMs > cursorMs) return null;
      if (fromIdx === undefined || toIdx === undefined || fromIdx === toIdx) return null;
      const pt = placeOnLaneAxis(atMs, fromMs, toMs, breaks);
      return { arc, atMs, fromIdx, toIdx, pt };
    })
    .filter((entry): entry is NonNullable<typeof entry> => entry !== null);

  if (visible.length === 0) return null;

  return (
    <div
      className="pointer-events-none absolute inset-y-0 right-0 left-[50px] z-30 @min-[22rem]/lane-chart:left-[128px]"
      data-slot="lane-chart-arcs"
    >
      <svg
        aria-hidden="true"
        className="h-full w-full overflow-visible"
        preserveAspectRatio="none"
        viewBox={`0 0 ${ARC_VIEW_W} ${totalHeight}`}
      >
        {visible.map(({ arc, fromIdx, toIdx, pt }) => {
          const x = pt.frac * ARC_VIEW_W;
          const y1 = fromIdx * LANE_STRIDE_PX + LANE_MID_Y_PX;
          const y2 = toIdx * LANE_STRIDE_PX + LANE_MID_Y_PX;
          const isReturn = arc.kind === "return";
          const bend = isReturn ? -28 : 24;
          const cx = Math.max(8, Math.min(ARC_VIEW_W - 8, x + bend));
          const path = `M ${x} ${y1} Q ${cx} ${(y1 + y2) / 2} ${x} ${y2}`;
          const selected = inspectedId === arc.id;
          return (
            <path
              className={cn(
                "fill-none transition-colors duration-fast",
                selected ? "stroke-fg-strong" : isReturn ? "stroke-fg-2" : "stroke-line-strong"
              )}
              d={path}
              key={arc.id}
              strokeDasharray={isReturn ? "4 3" : undefined}
              strokeWidth={selected ? 2 : 1.35}
              vectorEffect="non-scaling-stroke"
            />
          );
        })}
      </svg>

      {visible.map(({ arc, atMs, fromIdx, toIdx, pt }) => {
        const midY = ((fromIdx + toIdx) / 2) * LANE_STRIDE_PX + LANE_MID_Y_PX;
        const selected = inspectedId === arc.id;
        const fromName = laneTitle.get(arc.fromLane) ?? arc.fromLane;
        const toName = laneTitle.get(arc.toLane) ?? arc.toLane;
        const isReturn = arc.kind === "return";
        const label = arcLabel(arc);
        return (
          <Tooltip key={`dot-${arc.id}`}>
            <TooltipTrigger
              render={
                <button
                  aria-label={`${label}: ${fromName} to ${toName} at ${formatLaneClock(atMs)}`}
                  aria-pressed={selected}
                  className={cn(
                    "pointer-events-auto absolute -translate-x-1/2 -translate-y-1/2 rounded-pill border px-1.5 py-0.5 text-micro leading-none outline-none",
                    "transition-colors duration-fast focus-visible:shadow-focus-ring",
                    selected
                      ? "border-line-focus bg-selected font-medium text-fg-strong"
                      : isReturn
                        ? "border-line-strong bg-canvas font-medium text-fg hover:bg-surface-2"
                        : "border-line bg-canvas text-muted-foreground hover:bg-surface-2 hover:text-fg"
                  )}
                  data-arc-kind={arc.kind ?? "handoff"}
                  data-slot="lane-chart-arc-handle"
                  onClick={() =>
                    onInspect({
                      id: arc.id,
                      laneTitle: `${fromName} to ${toName}`,
                      label,
                      detail: `${arc.detail ?? label} · ${formatLaneClock(atMs)}`,
                    })
                  }
                  style={{ left: laneAxisCssAt(pt, breaks.length), top: midY }}
                  type="button"
                />
              }
            >
              {isReturn ? "↩" : "→"}
            </TooltipTrigger>
            <TooltipContent className="max-w-64 whitespace-normal">
              <div className="flex flex-col gap-0.5">
                <span className="font-medium text-fg-strong">{label}</span>
                <span className="text-micro text-muted-foreground">
                  {fromName} to {toName} · {formatLaneClock(atMs)}
                </span>
              </div>
            </TooltipContent>
          </Tooltip>
        );
      })}
    </div>
  );
}
