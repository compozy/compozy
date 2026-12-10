"use client";

import { useState, type ReactNode } from "react";

import { cn } from "../../lib/utils";
import {
  ACTIVITY_DOT_Y,
  ACTIVITY_TOP_H,
  activityLaneX,
  layoutActivityLog,
  type ActivityLogEntry,
  type ActivityLogStatus,
  type PlacedActivityRow,
} from "./activity-log-layout";

export type { ActivityLogEntry, ActivityLogStatus } from "./activity-log-layout";

export interface ActivityLogProps {
  /** Optional sentence-case heading above the log. */
  title?: string;
  /** Optional accessory beside the title (for example a `HelpTip`). */
  headerAccessory?: ReactNode;
  /** Optional quiet summary text on the top right. */
  summary?: string;
  /** Ordered entries read top-to-bottom like a story. */
  entries: readonly ActivityLogEntry[];
  emptyMessage?: string;
  className?: string;
}

/**
 * Continuous two-part row rail: fixed 28 px top band holds crisp pixel-exact fork/join
 * Bezier curves and the node dot at `y = 12`; flexible bottom continuation extends every
 * exiting vertical lane cleanly across wrapped lines, quotes, or expanded details.
 */
function ActivityRowRail({ row, gutterWidth }: { row: PlacedActivityRow; gutterWidth: number }) {
  const x = activityLaneX(row.lane);
  const xMain = activityLaneX(0);
  const y = ACTIVITY_DOT_Y;
  const h = ACTIVITY_TOP_H;
  const status: ActivityLogStatus = row.entry.status ?? "done";
  const forkSet = new Set(row.forksOut);
  const straightBelowTop = row.lanesBelow.filter(lane => !forkSet.has(lane));

  const dotClass =
    status === "failed"
      ? "bg-destructive"
      : status === "attention"
        ? "bg-attn"
        : status === "running"
          ? "bg-fg-strong animate-pulse motion-reduce:animate-none"
          : "bg-indicator";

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
            dotClass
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

/**
 * Plain-English fork-and-join activity feed ported from AffectUI `agent-activity-log-clean.tsx`.
 * Reads top to bottom like a calm story; parallel work forks cleanly onto side rails and
 * merges back when combined. Clicking an entry reveals optional technical details inline.
 */
export function ActivityLog({
  title,
  headerAccessory,
  summary,
  entries,
  emptyMessage = "No activity yet.",
  className,
}: ActivityLogProps) {
  const [expandedId, setExpandedId] = useState<string | null>(null);
  const layout = layoutActivityLog(entries);

  return (
    <section
      aria-label={title || "Activity log"}
      className={cn("flex min-w-0 flex-col gap-3", className)}
      data-slot="activity-log"
    >
      {title || headerAccessory || summary ? (
        <div className="flex items-center justify-between gap-2">
          <div className="flex min-w-0 items-center gap-1">
            {title ? (
              <h3 className="m-0 text-meta font-medium text-muted-foreground">{title}</h3>
            ) : null}
            {headerAccessory}
          </div>
          {summary ? (
            <span className="shrink-0 text-xs text-subtle tabular-nums">{summary}</span>
          ) : null}
        </div>
      ) : null}

      {layout.rows.length === 0 ? (
        <p className="m-0 text-small-body text-muted-foreground">{emptyMessage}</p>
      ) : (
        <ol className="m-0 flex list-none flex-col p-0" data-slot="activity-log-list">
          {layout.rows.map(row => {
            const { entry } = row;
            const hasDetail = Boolean(entry.detail);
            const isExpanded = hasDetail && expandedId === entry.id;

            return (
              <li className="flex min-w-0 items-stretch" key={entry.id}>
                <ActivityRowRail gutterWidth={layout.gutterWidth} row={row} />

                <div className="flex min-w-0 flex-1 flex-col pt-0.5 pb-4">
                  <button
                    aria-expanded={hasDetail ? isExpanded : undefined}
                    className={cn(
                      "flex min-w-0 items-baseline justify-between gap-3 rounded-sm text-left outline-none",
                      hasDetail &&
                        "cursor-pointer transition-colors duration-fast hover:text-fg-strong focus-visible:shadow-focus-ring",
                      !hasDetail && "cursor-default"
                    )}
                    disabled={!hasDetail}
                    onClick={() => {
                      if (hasDetail) setExpandedId(isExpanded ? null : entry.id);
                    }}
                    type="button"
                  >
                    <span className="min-w-0 flex-1 text-small-body leading-snug text-fg">
                      {entry.actor ? (
                        <span className="font-medium text-fg-strong">{entry.actor} </span>
                      ) : null}
                      <span className="text-muted-foreground">{entry.action}</span>
                      {entry.subject ? (
                        <span className="mx-1 inline-block rounded-xs bg-surface-2 px-1.5 py-0.5 align-baseline text-xs font-medium text-fg">
                          {entry.subject}
                        </span>
                      ) : null}
                      {entry.after ? (
                        <span className="text-muted-foreground">{entry.after}</span>
                      ) : null}
                    </span>

                    {entry.timeLabel ? (
                      <span className="shrink-0 text-xs text-subtle tabular-nums">
                        {entry.timeLabel}
                      </span>
                    ) : null}
                  </button>

                  {entry.quote ? (
                    <p className="mt-1.5 mb-0 border-l-2 border-line-strong pl-2.5 text-meta leading-relaxed text-muted-foreground">
                      {entry.quote}
                    </p>
                  ) : null}

                  {isExpanded && entry.detail ? (
                    <p className="mt-2 mb-0 rounded-md bg-canvas-soft px-3 py-2 text-xs leading-relaxed text-muted-foreground">
                      {entry.detail}
                    </p>
                  ) : null}
                </div>
              </li>
            );
          })}
        </ol>
      )}
    </section>
  );
}
