/**
 * "Last hour" activity pulse ported from AffectUI `agent-recap-clean.tsx`.
 * One compact SVG peak line with interactive dots per event that cross-highlight
 * with the attention rows below.
 */
import { useState } from "react";

import { Eyebrow, cn } from "@compozy/ui";

import { formatUtcClock, SWARM_NOW_MS } from "./fixtures/time";
import type { SwarmPulseEvent } from "./model";
import { FeedClockTime } from "./swarm-time";

export interface ActivityPulseProps {
  events: readonly SwarmPulseEvent[];
  highlightedAttentionId: string | null;
  onHoverAttention: (attentionId: string | null) => void;
  onSelectEvent?: (event: SwarmPulseEvent) => void;
}

const VIEW_W = 400;
const VIEW_H = 44;
const SAMPLES = 80;
const PEAK_SIGMA = 0.032;
const HOUR_MS = 60 * 60 * 1000;

interface PlottedEvent {
  event: SwarmPulseEvent;
  t: number;
  yRatio: number;
}

function buildPulseGeometry(events: readonly SwarmPulseEvent[]): {
  path: string;
  plotted: PlottedEvent[];
} {
  const start = SWARM_NOW_MS - HOUR_MS;
  const normalized = events.map(event => {
    const t = Math.max(0.03, Math.min(0.97, (Date.parse(event.at) - start) / HOUR_MS));
    const weight = event.kind === "needs" || event.kind === "failed" ? 1.15 : 0.78;
    return { event, t, weight };
  });

  const sampleAt = (x: number) =>
    normalized.reduce(
      (sum, pt) => sum + pt.weight * Math.exp(-((x - pt.t) ** 2) / (2 * PEAK_SIGMA * PEAK_SIGMA)),
      0.06
    );

  const values = Array.from({ length: SAMPLES + 1 }, (_, i) => sampleAt(i / SAMPLES));
  const peak = Math.max(...values, 0.25);
  const yFor = (val: number) => VIEW_H - 6 - (val / peak) * (VIEW_H - 14);
  const points = values.map((v, i) => [(i / SAMPLES) * VIEW_W, yFor(v)] as const);

  let d = `M ${points[0]![0]} ${points[0]![1]}`;
  for (let i = 0; i < points.length - 1; i += 1) {
    const p0 = points[Math.max(0, i - 1)]!;
    const [x1, y1] = points[i]!;
    const [x2, y2] = points[i + 1]!;
    const p3 = points[Math.min(points.length - 1, i + 2)]!;
    const cx1 = x1 + (x2 - p0[0]) / 6;
    const cy1 = y1 + (y2 - p0[1]) / 6;
    const cx2 = x2 - (p3[0] - x1) / 6;
    const cy2 = y2 - (p3[1] - y1) / 6;
    d += ` C ${cx1.toFixed(1)} ${cy1.toFixed(1)}, ${cx2.toFixed(1)} ${cy2.toFixed(1)}, ${x2.toFixed(1)} ${y2.toFixed(1)}`;
  }

  const plotted = normalized.map(({ event, t }) => ({
    event,
    t,
    yRatio: yFor(sampleAt(t)) / VIEW_H,
  }));

  return { path: d, plotted };
}

function dotToneClass(kind: SwarmPulseEvent["kind"]): string {
  if (kind === "failed") return "bg-destructive";
  return "bg-fg-3";
}

export function ActivityPulse({
  events,
  highlightedAttentionId,
  onHoverAttention,
  onSelectEvent,
}: ActivityPulseProps) {
  const [hoveredEventId, setHoveredEventId] = useState<string | null>(null);
  const { path, plotted } = buildPulseGeometry(events);

  const activePoint =
    plotted.find(pt => pt.event.id === hoveredEventId) ??
    (highlightedAttentionId
      ? plotted.find(pt => pt.event.attentionId === highlightedAttentionId)
      : undefined);

  return (
    <section
      aria-label="Last hour activity"
      className="flex flex-col gap-1.5"
      data-slot="swarm-pulse"
    >
      <div className="flex min-h-4 items-center justify-between gap-2">
        <Eyebrow className="text-muted-foreground">Last hour</Eyebrow>
        <span className="flex min-w-0 items-center gap-1 truncate text-micro text-subtle tabular-nums">
          {activePoint ? (
            <>
              <FeedClockTime className="shrink-0" iso={activePoint.event.at} />
              <span aria-hidden="true">·</span>
              <span className="shrink-0 font-medium text-fg-2">{activePoint.event.memberName}</span>
              <span aria-hidden="true">·</span>
              <span className="truncate">{activePoint.event.title}</span>
            </>
          ) : (
            `${events.length} ${events.length === 1 ? "event" : "events"}`
          )}
        </span>
      </div>

      <div className="relative h-11 w-full">
        <svg
          aria-hidden="true"
          className="h-full w-full"
          preserveAspectRatio="none"
          viewBox={`0 0 ${VIEW_W} ${VIEW_H}`}
        >
          <line
            className="stroke-viz-grid"
            strokeWidth="1"
            vectorEffect="non-scaling-stroke"
            x1="0"
            x2={VIEW_W}
            y1={VIEW_H - 6}
            y2={VIEW_H - 6}
          />
          <path
            className="fill-none stroke-viz-line"
            d={path}
            strokeWidth="1.25"
            vectorEffect="non-scaling-stroke"
          />
        </svg>

        {plotted.map(({ event, t, yRatio }) => {
          const isHot =
            hoveredEventId === event.id ||
            (highlightedAttentionId !== null && event.attentionId === highlightedAttentionId);
          return (
            <button
              aria-label={`${formatUtcClock(event.at)}, ${event.memberName}: ${event.title}`}
              className={cn(
                "absolute size-2.5 -translate-x-1/2 -translate-y-1/2 rounded-pill border border-canvas outline-none",
                "transition-transform duration-fast ease-out motion-reduce:transition-none",
                "focus-visible:scale-150 focus-visible:shadow-focus-ring",
                dotToneClass(event.kind),
                isHot ? "z-10 scale-150 ring-2 ring-line-strong" : "hover:scale-125"
              )}
              data-pulse-event={event.id}
              key={event.id}
              onBlur={() => {
                setHoveredEventId(null);
                onHoverAttention(null);
              }}
              onClick={() => onSelectEvent?.(event)}
              onFocus={() => {
                setHoveredEventId(event.id);
                onHoverAttention(event.attentionId ?? null);
              }}
              onMouseEnter={() => {
                setHoveredEventId(event.id);
                onHoverAttention(event.attentionId ?? null);
              }}
              onMouseLeave={() => {
                setHoveredEventId(null);
                onHoverAttention(null);
              }}
              style={{ left: `${t * 100}%`, top: `${yRatio * 100}%` }}
              type="button"
            />
          );
        })}
      </div>
    </section>
  );
}
