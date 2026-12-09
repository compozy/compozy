/**
 * `timeline` block renderer (`_dx.md` §Block catalog (v1)).
 * Ported from AffectUI `agent-lanes-clean.tsx` + `handoff-relay-clean.tsx` and Worqio
 * `modules/clock-lanes.tsx` + `span-waterfall-axis.ts`.
 * Features collapsed idle axis breaks, hatched waiting spans, edge-aligned marks,
 * Start/Mid/Live replay, and hover/focus/click span inspection.
 */
import { AlertCircle, Pause, Play, RotateCcw, X } from "@compozy/ui/icons";
import { useState } from "react";

import { Button, PillGroup, Skeleton, Slider, cn } from "@compozy/ui";

import type {
  CatalogTimelineLane,
  CatalogTimelineMark,
  CatalogTimelineSpan,
} from "./catalog-types";
import { useTimelineReplay, type TimelinePositionPreset } from "./hooks/use-timeline-replay";
import {
  axisCssAt,
  buildAxisTicks,
  computeAxisBreaks,
  formatAxisTime,
  placeOnAxis,
} from "./timeline-axis";
import { TimelineLaneRow, type TimelineInspection } from "./timeline-lane-row";

export interface TimelineBlockProps {
  lanes: readonly CatalogTimelineLane[];
  spans: readonly CatalogTimelineSpan[];
  marks: readonly CatalogTimelineMark[];
  range: { from: string; to: string };
  replay: boolean;
  initialPosition?: TimelinePositionPreset;
  loading?: boolean;
  error?: string;
}

const POSITION_ITEMS = [
  { value: "start" as const, label: "Start" },
  { value: "mid" as const, label: "Mid" },
  { value: "live" as const, label: "Live" },
];

export function TimelineBlock({
  lanes,
  spans,
  marks,
  range,
  replay,
  initialPosition = "live",
  loading = false,
  error,
}: TimelineBlockProps) {
  const scrubber = useTimelineReplay(initialPosition);
  const [inspected, setInspected] = useState<TimelineInspection | null>(null);

  if (loading) {
    return (
      <div aria-busy="true" className="flex flex-col gap-2.5" data-slot="catalog-timeline-block">
        <Skeleton className="h-8 w-full rounded-md" />
        <Skeleton className="h-11 w-full rounded-md" />
        <Skeleton className="h-11 w-full rounded-md" />
      </div>
    );
  }

  if (error) {
    return (
      <div
        className="flex items-center gap-2 border-b border-line py-2.5 text-meta text-destructive"
        data-slot="catalog-timeline-block"
        role="alert"
      >
        <AlertCircle aria-hidden="true" className="size-4 shrink-0" />
        <span>{error}</span>
      </div>
    );
  }

  const fromMs = Date.parse(range.from);
  const toMs = Date.parse(range.to);
  const cursorMs = Math.round(fromMs + (toMs - fromMs) * scrubber.ratio);
  const breaks = computeAxisBreaks(spans, fromMs, toMs, cursorMs);
  const ticks = buildAxisTicks(fromMs, toMs, breaks, 5);
  const playheadPoint = placeOnAxis(cursorMs, fromMs, toMs, breaks);
  const visibleMarksCount = marks.filter(m => Date.parse(m.at) <= cursorMs).length;

  return (
    <div
      className="@container/timeline flex min-w-0 flex-col gap-3"
      data-slot="catalog-timeline-block"
    >
      {replay ? (
        <div className="flex flex-wrap items-center gap-2 border-b border-line pb-2.5">
          <Button
            aria-label={scrubber.playing ? "Pause replay" : "Play replay"}
            onClick={scrubber.togglePlay}
            size="icon-xs"
            type="button"
            variant="secondary"
          >
            {scrubber.playing ? (
              <Pause aria-hidden="true" className="size-3" />
            ) : (
              <Play aria-hidden="true" className="size-3" />
            )}
          </Button>
          <Button
            aria-label="Reset replay to start"
            onClick={() => scrubber.selectPreset("start")}
            size="icon-xs"
            type="button"
            variant="quiet"
          >
            <RotateCcw aria-hidden="true" className="size-3" />
          </Button>
          <Button
            aria-label={`Playback speed ${scrubber.speed}x`}
            onClick={scrubber.toggleSpeed}
            size="xs"
            type="button"
            variant="quiet"
          >
            {scrubber.speed}×
          </Button>
          <div className="min-w-20 flex-1 px-1">
            <Slider
              aria-label="Timeline replay cursor"
              max={100}
              min={0}
              onValueChange={val => {
                const next = Array.isArray(val) ? (val[0] ?? 100) : val;
                scrubber.scrubTo(next / 100);
              }}
              value={Math.round(scrubber.ratio * 100)}
            />
          </div>
          <PillGroup
            aria-label="Timeline position"
            items={POSITION_ITEMS}
            onChange={scrubber.selectPreset}
            size="sm"
            value={scrubber.activePreset ?? "mid"}
          />
          {scrubber.activePreset !== "live" ? (
            <span className="shrink-0 text-micro text-subtle tabular-nums">
              {formatAxisTime(cursorMs)}
            </span>
          ) : null}
        </div>
      ) : null}

      <div className="grid grid-cols-[40px_minmax(0,1fr)] items-center gap-2.5 @min-[22rem]/timeline:grid-cols-[118px_minmax(0,1fr)]">
        <span className="text-micro text-subtle tabular-nums">
          {visibleMarksCount} {visibleMarksCount === 1 ? "mark" : "marks"}
        </span>
        <div aria-hidden="true" className="relative h-4">
          {ticks.map((tick, idx) => (
            <span
              className={cn(
                "absolute top-0 text-micro whitespace-nowrap text-subtle tabular-nums",
                idx === 0
                  ? "translate-x-0"
                  : idx === ticks.length - 1
                    ? "-translate-x-full"
                    : "-translate-x-1/2"
              )}
              key={tick.id}
              style={{ left: axisCssAt(tick.point, breaks.length) }}
            >
              {tick.label}
            </span>
          ))}
        </div>
      </div>

      <ul className="m-0 flex list-none flex-col gap-1.5 p-0">
        {lanes.map(lane => (
          <TimelineLaneRow
            breaks={breaks}
            cursorMs={cursorMs}
            fromMs={fromMs}
            inspectedId={inspected?.id ?? null}
            key={lane.id}
            lane={lane}
            marks={marks.filter(m => m.lane === lane.id)}
            onInspect={item => setInspected(prev => (prev?.id === item.id ? null : item))}
            playheadPoint={playheadPoint}
            spans={spans.filter(s => s.lane === lane.id)}
            toMs={toMs}
          />
        ))}
      </ul>

      {inspected ? (
        <div
          className="flex items-start justify-between gap-2 border-t border-line-soft pt-2 text-micro text-fg"
          role="status"
        >
          <div className="flex min-w-0 flex-col gap-0.5">
            <span className="font-medium text-fg-strong">
              {inspected.laneTitle} · {inspected.label}
            </span>
            <span className="text-muted-foreground">{inspected.detail}</span>
          </div>
          <Button
            aria-label="Close detail"
            onClick={() => setInspected(null)}
            size="icon-xs"
            type="button"
            variant="quiet"
          >
            <X aria-hidden="true" className="size-3" />
          </Button>
        </div>
      ) : null}

      <div className="flex flex-wrap items-center gap-x-4 gap-y-1 border-t border-line-soft pt-2 text-micro text-subtle">
        <span className="inline-flex items-center gap-1.5">
          <span
            aria-hidden="true"
            className="h-2.5 w-3.5 rounded-xxs border border-line-strong bg-viz-bar"
          />
          Running
        </span>
        <span className="inline-flex items-center gap-1.5">
          <span
            aria-hidden="true"
            className="h-2.5 w-3.5 rounded-xxs border border-dashed border-line-strong bg-[repeating-linear-gradient(135deg,var(--color-surface-2)_0_3px,transparent_3px_6px)]"
          />
          Waiting
        </span>
        <span className="inline-flex items-center gap-1.5">
          <span
            aria-hidden="true"
            className="h-2.5 w-3.5 rounded-xxs border border-attn bg-attn-tint"
          />
          Needs you
        </span>
        <span className="inline-flex items-center gap-1.5">
          <span
            aria-hidden="true"
            className="h-2.5 w-3.5 rounded-xxs border border-destructive bg-destructive-tint"
          />
          Failed
        </span>
      </div>
    </div>
  );
}
