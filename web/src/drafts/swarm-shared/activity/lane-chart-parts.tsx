/**
 * Visual subparts for `ActivityLaneChart`: dashed SVG mention curves overlay (clipped strictly at the
 * playhead so nothing draws into the future), Worqio-style legend, and milestone ticks.
 */
import { useId } from "react";

import { Tooltip, TooltipContent, TooltipTrigger, cn } from "@compozy/ui";

import type { SwarmLaneMark } from "../model";
import type { AxisScale } from "./activity-axis";
import { LANE_LEGEND_ITEMS, type MentionCurveModel } from "./activity-model";

export function MentionCurvesOverlay({
  curves,
  scale,
  trackWidth,
  rowCount,
  rowHeight,
  playheadMs,
  clipAtPlayhead,
  highlightedLaneId,
}: {
  curves: readonly MentionCurveModel[];
  scale: AxisScale;
  trackWidth: number;
  rowCount: number;
  rowHeight: number;
  playheadMs: number;
  clipAtPlayhead: boolean;
  highlightedLaneId: string | null;
}) {
  const clipId = useId();
  if (curves.length === 0 || rowCount === 0) return null;

  const svgHeight = Math.max(1, Math.round(rowCount * rowHeight));
  const safeWidth = Math.max(120, trackWidth);
  const playheadX = Math.max(0, Math.min(safeWidth, scale.xPx(playheadMs, safeWidth)));
  const rightBound = clipAtPlayhead ? Math.max(4, playheadX - 2) : safeWidth - 4;

  return (
    <svg
      aria-hidden="true"
      className="pointer-events-none absolute inset-0 z-10 overflow-hidden"
      height={svgHeight}
      viewBox={`0 0 ${safeWidth} ${svgHeight}`}
      width={safeWidth}
    >
      {clipAtPlayhead ? (
        <defs>
          <clipPath id={clipId}>
            <rect height={svgHeight} width={playheadX} x={0} y={0} />
          </clipPath>
        </defs>
      ) : null}
      <g clipPath={clipAtPlayhead ? `url(#${clipId})` : undefined}>
        {curves.map(curve => {
          if (clipAtPlayhead && curve.atMs > playheadMs) return null;
          const x = Math.max(4, Math.min(rightBound, scale.xPx(curve.atMs, safeWidth)));
          const y1 = curve.fromIndex * rowHeight + rowHeight / 2;
          const y2 = curve.toIndex * rowHeight + rowHeight / 2;
          const laneDelta = Math.abs(curve.toIndex - curve.fromIndex);
          const bow = Math.min(26, 12 + laneDelta * 4);
          // Bow left when bowing right would cross the playhead or right edge.
          const cx = x + bow <= rightBound ? x + bow : Math.max(4, x - bow);
          const path = `M ${x.toFixed(1)} ${y1.toFixed(1)} C ${cx.toFixed(1)} ${y1.toFixed(1)}, ${cx.toFixed(1)} ${y2.toFixed(1)}, ${x.toFixed(1)} ${y2.toFixed(1)}`;
          const related =
            highlightedLaneId === null ||
            highlightedLaneId === curve.fromLaneId ||
            highlightedLaneId === curve.toLaneId;

          return (
            <g
              className="transition-opacity duration-fast ease-out"
              key={curve.id}
              opacity={related ? 1 : 0.2}
            >
              <path
                d={path}
                fill="none"
                stroke={
                  highlightedLaneId !== null && related
                    ? "var(--color-fg-2)"
                    : "var(--color-indicator)"
                }
                strokeDasharray="3 3"
                strokeLinecap="round"
                strokeWidth={1.25}
              />
              <circle
                cx={x}
                cy={y1}
                fill="var(--color-canvas)"
                r={2.5}
                stroke="var(--color-indicator)"
                strokeWidth={1.25}
              />
              <circle cx={x} cy={y2} fill="var(--color-fg-2)" r={2.25} />
            </g>
          );
        })}
      </g>
    </svg>
  );
}

export function LaneLegend({ className }: { className?: string }) {
  return (
    <figcaption className={cn("border-t border-line-soft bg-canvas px-3 py-2", className)}>
      <ul className="m-0 flex list-none flex-wrap items-center gap-x-3.5 gap-y-1 p-0 text-micro text-subtle">
        {LANE_LEGEND_ITEMS.map(item => (
          <li className="inline-flex items-center gap-1.5" key={item.id}>
            {item.tone === "working" ? (
              <span
                aria-hidden="true"
                className="h-2.5 w-3.5 rounded-xxs border border-line-strong bg-selected"
              />
            ) : item.tone === "standing_by" ? (
              <span
                aria-hidden="true"
                className="h-2.5 w-3.5 rounded-xxs border border-line-soft bg-transparent"
                style={{
                  backgroundImage:
                    "repeating-linear-gradient(135deg, color-mix(in srgb, var(--color-fg) 10%, transparent) 0 1px, transparent 1px 5px)",
                }}
              />
            ) : item.tone === "waiting" ? (
              <span
                aria-hidden="true"
                className="h-2.5 w-3.5 rounded-xxs border border-line-strong bg-canvas-soft"
              />
            ) : item.tone === "needs_you" ? (
              <span
                aria-hidden="true"
                className="h-2.5 w-3.5 rounded-xxs border border-attn/50 bg-attn-tint"
              />
            ) : item.tone === "failed" ? (
              <span
                aria-hidden="true"
                className="h-2.5 w-3.5 rounded-xxs border border-destructive/50 bg-destructive-tint"
              />
            ) : (
              <span
                aria-hidden="true"
                className="h-0 w-3.5 border-t border-dashed border-indicator"
              />
            )}
            <span>{item.label}</span>
          </li>
        ))}
      </ul>
    </figcaption>
  );
}

export function LaneMilestoneTicks({
  marks,
  scale,
}: {
  marks: readonly SwarmLaneMark[];
  scale: AxisScale;
}) {
  const milestones = marks.filter(mark => mark.kind === "done" || mark.kind === "failed");
  if (milestones.length === 0) return null;

  return (
    <>
      {milestones.map(mark => (
        <Tooltip key={mark.id}>
          <TooltipTrigger
            render={
              <span
                aria-hidden="true"
                className={cn(
                  "pointer-events-auto absolute top-1/2 z-15 size-2 -translate-x-1/2 -translate-y-1/2 rounded-pill border border-canvas",
                  mark.kind === "failed" ? "bg-destructive" : "bg-fg-2"
                )}
                style={{ left: scale.left(Date.parse(mark.at)) }}
              />
            }
          />
          <TooltipContent side="top">{mark.label}</TooltipContent>
        </Tooltip>
      ))}
    </>
  );
}
