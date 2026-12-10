"use client";

import { useState, type ReactNode } from "react";

import { X } from "../../icons";
import { cn } from "../../lib/utils";
import { Button } from "../button";
import { Slider } from "../slider";
import {
  buildLaneAxisTicks,
  computeLaneAxisBreaks,
  laneAxisCssAt,
  type LaneAxisTick,
} from "./lane-chart-axis";
import {
  LaneChartArcsOverlay,
  type LaneChartArc,
  type LaneChartMilestone,
} from "./lane-chart-arcs";
import {
  LaneChartLaneRow,
  type LaneChartInspection,
  type LaneChartLane,
  type LaneChartMark,
  type LaneChartSpan,
  type LaneChartSpanTone,
} from "./lane-chart-lane";

export type { LaneChartArc, LaneChartArcKind, LaneChartMilestone } from "./lane-chart-arcs";
export type {
  LaneChartLane,
  LaneChartMark,
  LaneChartMarkTone,
  LaneChartSpan,
  LaneChartSpanTone,
} from "./lane-chart-lane";

export interface LaneChartLegendItem {
  tone: LaneChartSpanTone;
  label: string;
}

export interface LaneChartProps {
  lanes: readonly LaneChartLane[];
  spans: readonly LaneChartSpan[];
  marks?: readonly LaneChartMark[];
  /** Optional cross-lane handoff and send-back connector arcs. */
  arcs?: readonly LaneChartArc[];
  /** Optional diamond milestone markers (for example squash commits). */
  milestones?: readonly LaneChartMilestone[];
  /** ISO 8601 bounds of the axis. */
  range: { from: string; to: string };
  /** Playhead position as a fraction of the range (0 to 1). Spans and marks after it are hidden. */
  cursor?: number;
  /** Renders the scrubber row. The scrubber reports the new fraction (0 to 1). */
  onCursorChange?: (nextCursor: number) => void;
  /** Accessible name of the scrubber. */
  scrubberLabel?: string;
  /** Controls before the scrubber, such as play and reset. */
  scrubberLeading?: ReactNode;
  /** Content after the scrubber, such as position presets or the cursor time. */
  scrubberTrailing?: ReactNode;
  /** Left cell of the axis row, such as a count. */
  axisCaption?: ReactNode;
  /** Optional initial inspected span ID (opens its detail strip on mount). */
  defaultInspectedSpanId?: string | null;
  /** Tone swatches under the lanes. */
  legend?: readonly LaneChartLegendItem[];
  className?: string;
}

const NO_MARKS: readonly LaneChartMark[] = [];
const NO_ARCS: readonly LaneChartArc[] = [];
const NO_MILESTONES: readonly LaneChartMilestone[] = [];

const LEGEND_SWATCH_CLASS: Record<LaneChartSpanTone, string> = {
  done: "border-line-strong bg-surface-2",
  running: "border-fg-2 bg-viz-bar",
  waiting:
    "border-dashed border-line-strong bg-[repeating-linear-gradient(135deg,var(--color-surface-2)_0_3px,transparent_3px_6px)]",
  attention: "border-fg-2 bg-surface-2",
  failed: "border-destructive bg-surface-2",
};

function AxisRow({
  caption,
  ticks,
  breakCount,
}: {
  caption: ReactNode;
  ticks: readonly LaneAxisTick[];
  breakCount: number;
}) {
  return (
    <div className="grid grid-cols-[40px_minmax(0,1fr)] items-center gap-2.5 @min-[22rem]/lane-chart:grid-cols-[118px_minmax(0,1fr)]">
      <span className="text-micro text-subtle tabular-nums">{caption}</span>
      <div aria-hidden="true" className="relative h-4" data-slot="lane-chart-axis">
        {ticks.map((tick, index) => (
          <span
            className={cn(
              "absolute top-0 text-micro whitespace-nowrap text-subtle tabular-nums",
              index === 0
                ? "translate-x-0"
                : index === ticks.length - 1
                  ? "-translate-x-full"
                  : "-translate-x-1/2"
            )}
            key={tick.id}
            style={{ left: laneAxisCssAt(tick.point, breakCount) }}
          >
            {tick.label}
          </span>
        ))}
      </div>
    </div>
  );
}

function InspectionDetail({ item, onClose }: { item: LaneChartInspection; onClose: () => void }) {
  return (
    <div
      className="flex items-start justify-between gap-2 border-t border-line-soft pt-2 text-micro text-fg"
      data-slot="lane-chart-detail"
      role="status"
    >
      <div className="flex min-w-0 flex-col gap-0.5">
        <span className="font-medium text-fg-strong">
          {item.laneTitle} · {item.label}
        </span>
        <span className="text-muted-foreground">{item.detail}</span>
      </div>
      <Button
        aria-label="Close detail"
        onClick={onClose}
        size="icon-xs"
        type="button"
        variant="quiet"
      >
        <X aria-hidden="true" className="size-3" />
      </Button>
    </div>
  );
}

function Legend({ items }: { items: readonly LaneChartLegendItem[] }) {
  return (
    <div className="flex flex-wrap items-center gap-x-4 gap-y-1 border-t border-line-soft pt-2 text-micro text-subtle">
      {items.map(item => (
        <span className="inline-flex items-center gap-1.5" key={item.tone}>
          <span
            aria-hidden="true"
            className={cn("h-2.5 w-3.5 rounded-xxs border", LEGEND_SWATCH_CLASS[item.tone])}
          />
          {item.label}
        </span>
      ))}
    </div>
  );
}

/**
 * Horizontal lanes over one time axis: spans with a tone, point marks and a playhead. Long idle
 * stretches collapse into fixed gaps. Spans and marks open a detail line on click. With
 * `onCursorChange`, a scrubber moves the playhead; spans and marks past it are hidden.
 */
export function LaneChart({
  lanes,
  spans,
  marks = NO_MARKS,
  arcs = NO_ARCS,
  milestones = NO_MILESTONES,
  range,
  cursor = 1,
  onCursorChange,
  scrubberLabel = "Timeline cursor",
  scrubberLeading,
  scrubberTrailing,
  axisCaption,
  defaultInspectedSpanId = null,
  legend,
  className,
}: LaneChartProps) {
  const [inspected, setInspected] = useState<LaneChartInspection | null>(() => {
    if (!defaultInspectedSpanId) return null;
    const span = spans.find(item => item.id === defaultInspectedSpanId);
    if (!span) return null;
    const lane = lanes.find(item => item.id === span.lane);
    const label = span.label ?? span.tone;
    return {
      id: span.id,
      laneTitle: lane?.title ?? span.lane,
      label,
      detail: span.note ?? label,
    };
  });
  const fromMs = Date.parse(range.from);
  const toMs = Date.parse(range.to);
  const ratio = Math.max(0, Math.min(1, cursor));
  const cursorMs = Math.round(fromMs + (toMs - fromMs) * ratio);
  const breaks = computeLaneAxisBreaks(
    spans.map(span => ({ from: Date.parse(span.from), to: Date.parse(span.to) })),
    fromMs,
    toMs,
    cursorMs
  );
  const ticks = buildLaneAxisTicks(fromMs, toMs, breaks, 5);
  const mergedMarks: LaneChartMark[] = [
    ...marks,
    ...milestones.map(m => ({
      id: m.id,
      lane: m.lane,
      at: m.at,
      label: m.code ? `${m.label} (${m.code})` : m.label,
      tone: "neutral" as const,
    })),
  ];

  return (
    <div
      className={cn("@container/lane-chart flex min-w-0 flex-col gap-3", className)}
      data-slot="lane-chart"
    >
      {onCursorChange ? (
        <div
          className="flex flex-wrap items-center gap-2 border-b border-line pb-2.5"
          data-slot="lane-chart-scrubber"
        >
          {scrubberLeading}
          <div className="min-w-20 flex-1 px-1">
            <Slider
              aria-label={scrubberLabel}
              max={100}
              min={0}
              onValueChange={next => {
                const numeric = Array.isArray(next) ? (next[0] ?? 100) : next;
                onCursorChange(numeric / 100);
              }}
              value={Math.round(ratio * 100)}
            />
          </div>
          {scrubberTrailing}
        </div>
      ) : null}

      <AxisRow breakCount={breaks.length} caption={axisCaption} ticks={ticks} />

      <div className="relative">
        <ul className="m-0 flex list-none flex-col divide-y divide-line-soft border-y border-line-soft p-0">
          {lanes.map(lane => (
            <LaneChartLaneRow
              breaks={breaks}
              cursorMs={cursorMs}
              fromMs={fromMs}
              inspectedId={inspected?.id ?? null}
              key={lane.id}
              lane={lane}
              marks={mergedMarks.filter(mark => mark.lane === lane.id)}
              onInspect={item => setInspected(prev => (prev?.id === item.id ? null : item))}
              spans={spans.filter(span => span.lane === lane.id)}
              toMs={toMs}
            />
          ))}
        </ul>
        {arcs.length > 0 ? (
          <LaneChartArcsOverlay
            arcs={arcs}
            breaks={breaks}
            cursorMs={cursorMs}
            fromMs={fromMs}
            inspectedId={inspected?.id ?? null}
            lanes={lanes}
            onInspect={item => setInspected(prev => (prev?.id === item.id ? null : item))}
            toMs={toMs}
          />
        ) : null}
      </div>

      {inspected ? <InspectionDetail item={inspected} onClose={() => setInspected(null)} /> : null}
      {legend && legend.length > 0 ? <Legend items={legend} /> : null}
    </div>
  );
}
