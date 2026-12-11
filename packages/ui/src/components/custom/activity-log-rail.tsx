"use client";

import { cn } from "../../lib/utils";
import {
  ACTIVITY_DOT_Y,
  ACTIVITY_TOP_H,
  activityLaneX,
  type ActivityLogStatus,
  type PlacedActivityRow,
} from "./activity-log-layout";

const DOT_CLASS: Record<ActivityLogStatus, string> = {
  done: "bg-indicator",
  running: "bg-fg-strong animate-pulse motion-reduce:animate-none",
  attention: "bg-attn",
  failed: "bg-destructive",
};

/**
 * Continuous two-part row rail: fixed 28 px top band holds crisp pixel-exact fork/join
 * Bezier curves and the node dot at `y = 12`; flexible bottom continuation extends every
 * exiting vertical lane cleanly across wrapped lines, quotes, or expanded details.
 */
export function ActivityRowRail({
  row,
  gutterWidth,
}: {
  row: PlacedActivityRow;
  gutterWidth: number;
}) {
  const x = activityLaneX(row.lane);
  const xMain = activityLaneX(0);
  const y = ACTIVITY_DOT_Y;
  const h = ACTIVITY_TOP_H;
  const status: ActivityLogStatus = row.entry.status ?? "done";
  const forkSet = new Set(row.forksOut);
  const straightBelowTop = row.lanesBelow.filter(lane => !forkSet.has(lane));

  return (
    <div
      aria-hidden="true"
      className="flex shrink-0 flex-col self-stretch"
      style={{ width: gutterWidth }}
    >
      <div className="relative shrink-0" style={{ height: h }}>
        <svg
          className="pointer-events-none block h-full w-full overflow-visible"
          viewBox={`0 0 ${gutterWidth} ${h}`}
        >
          {row.mainAbove ? (
            <line
              className="stroke-line-strong"
              strokeWidth={1.5}
              x1={xMain}
              x2={xMain}
              y1={0}
              y2={y}
            />
          ) : null}
          {row.mainBelow ? (
            <line
              className="stroke-line-strong"
              strokeWidth={1.5}
              x1={xMain}
              x2={xMain}
              y1={y}
              y2={h}
            />
          ) : null}

          {row.lanesAbove.map(lane => {
            const lx = activityLaneX(lane);
            return (
              <line
                className="stroke-line-strong"
                key={`up-${lane}`}
                strokeWidth={1.5}
                x1={lx}
                x2={lx}
                y1={0}
                y2={y}
              />
            );
          })}

          {straightBelowTop.map(lane => {
            const lx = activityLaneX(lane);
            return (
              <line
                className="stroke-line-strong"
                key={`dn-${lane}`}
                strokeWidth={1.5}
                x1={lx}
                x2={lx}
                y1={y}
                y2={h}
              />
            );
          })}

          {row.forksOut.map(lane => {
            const lx = activityLaneX(lane);
            return (
              <path
                className="fill-none stroke-line-strong"
                d={`M ${xMain} ${y} C ${xMain} ${y + 9} ${lx} ${y + 7} ${lx} ${h}`}
                key={`fork-${lane}`}
                strokeWidth={1.5}
              />
            );
          })}

          {row.joinsIn.map(lane => {
            const lx = activityLaneX(lane);
            return (
              <path
                className="fill-none stroke-line-strong"
                d={`M ${lx} 0 C ${lx} ${y * 0.6} ${xMain} ${y * 0.4} ${xMain} ${y}`}
                key={`join-${lane}`}
                strokeWidth={1.5}
              />
            );
          })}
        </svg>

        <span
          className={cn(
            "absolute size-2.5 -translate-x-1/2 -translate-y-1/2 rounded-pill border-2 border-canvas",
            DOT_CLASS[status]
          )}
          style={{ left: x, top: y }}
        />
      </div>

      {row.mainBelow || row.lanesBelow.length > 0 ? (
        <div className="relative flex-1">
          <svg
            className="pointer-events-none absolute inset-0 block h-full w-full"
            preserveAspectRatio="none"
            viewBox={`0 0 ${gutterWidth} 100`}
          >
            {row.mainBelow ? (
              <line
                className="stroke-line-strong"
                strokeWidth={1.5}
                vectorEffect="non-scaling-stroke"
                x1={xMain}
                x2={xMain}
                y1={0}
                y2={100}
              />
            ) : null}
            {row.lanesBelow.map(lane => {
              const lx = activityLaneX(lane);
              return (
                <line
                  className="stroke-line-strong"
                  key={`ext-${lane}`}
                  strokeWidth={1.5}
                  vectorEffect="non-scaling-stroke"
                  x1={lx}
                  x2={lx}
                  y1={0}
                  y2={100}
                />
              );
            })}
          </svg>
        </div>
      ) : null}
    </div>
  );
}
