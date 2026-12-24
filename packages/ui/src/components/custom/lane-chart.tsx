"use client";

import * as m from "@compozy/i18n/messages/ui_content";
import { useLocale } from "@compozy/i18n/react";
import { useState, type ReactNode } from "react";

import { X } from "../../icons";
import { cn } from "../../lib/utils";
import { Button } from "../button";
import { Slider } from "../slider";
import {
  buildLaneAxisTicks,
  spacedLaneAxisTicks,
  computeLaneAxisBreaks,
  laneAxisCssAt,
  placeLaneFolds,
  type LaneAxisTick,
  type LaneChartFold,
} from "./lane-chart-axis";
import {
  LaneChartArcsOverlay,
  type LaneChartArc,
  type LaneChartMilestone,
} from "./lane-chart-arcs";
import { LaneChartFoldLabels } from "./lane-chart-folds";
import {
  LaneChartLaneRow,
  type LaneChartInspection,
  type LaneChartLane,
  type LaneChartMark,
} from "./lane-chart-lane";
import { LANE_SPAN_SURFACE, laneChartRows } from "./lane-chart-model";
import type { LaneChartSpan, LaneChartSpanTone } from "./lane-chart-span";

export type {
  LaneChartArc,
  LaneChartArcKind,
  LaneChartArcLine,
  LaneChartMilestone,
} from "./lane-chart-arcs";
export type { LaneChartFold } from "./lane-chart-axis";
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
  /** Accessible name of the list of lanes. */
  label?: string;
  /** Lanes with children that are open. */
  openLanes?: ReadonlySet<string>;
  onToggleLane?: (laneId: string) => void;
  /**
   * The stretches to fold, with their words. Given, also as an empty list, the chart folds nothing
   * of its own.
   */
  folds?: readonly LaneChartFold[];
  /** The caller owns the selection: no detail line opens. */
  selectedSpanId?: string | null;
  onSelectSpan?: (spanId: string | null) => void;
  /** Draw the arcs as lines only, with no controls. */
  decorativeArcs?: boolean;
  /** Below 30rem of chart width each label sits above its track, and the arcs hide. */
  stackNarrow?: boolean;
  /** A wider label column, for lanes with a summary. */
  wideLabels?: boolean;
  /** Draws the line at the cursor. Defaults to true. */
  playhead?: boolean;
  /** The words of an axis time. Defaults to the 24-hour clock. */
  formatTick?: (ms: number) => string;
}

const NO_MARKS: readonly LaneChartMark[] = [];
const NO_ARCS: readonly LaneChartArc[] = [];
const NO_MILESTONES: readonly LaneChartMilestone[] = [];
const NO_LANES: ReadonlySet<string> = new Set();

/** A tick with a date is long, so it needs this share of the axis, and more in a chart under 44rem. */
const LONG_TICK_CHARS = 8;
const LONG_TICK_GAP = 0.18;
const LONG_TICK_NARROW_GAP = 0.35;

function AxisRow({
  caption,
  ticks,
  breakCount,
  stacks,
}: {
  caption: ReactNode;
  ticks: readonly LaneAxisTick[];
  breakCount: number;
  stacks: boolean;
}) {
  const long = ticks.some(tick => tick.label.length > LONG_TICK_CHARS);
  const wide = long ? spacedLaneAxisTicks(ticks, LONG_TICK_GAP) : null;
  const narrow = long ? spacedLaneAxisTicks(ticks, LONG_TICK_NARROW_GAP) : null;
  return (
    <div
      className={cn(
        "grid grid-cols-[var(--lane-label)_minmax(0,1fr)] items-center gap-2.5",
        stacks && "@max-[30rem]/lane-chart:grid-cols-1"
      )}
    >
      <span
        className={cn(
          "text-micro text-subtle tabular-nums",
          stacks && "@max-[30rem]/lane-chart:hidden"
        )}
      >
        {caption}
      </span>
      <div aria-hidden="true" className="relative h-4" data-slot="lane-chart-axis">
        {ticks.map((tick, index) => (
          <span
            className={cn(
              "absolute top-0 text-micro whitespace-nowrap text-subtle tabular-nums",
              index === 0
                ? "translate-x-0"
                : index === ticks.length - 1
                  ? "-translate-x-full"
                  : "-translate-x-1/2",
              wide && !wide.has(tick.id) && "hidden",
              narrow && !narrow.has(tick.id) && "@max-[44rem]/lane-chart:hidden"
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
  const locale = useLocale();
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
        aria-label={m.ui_content_close_detail({}, { locale })}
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
            className={cn("h-2.5 w-3.5 rounded-xxs border", LANE_SPAN_SURFACE[item.tone])}
            data-slot="lane-chart-legend-swatch"
            data-tone={item.tone}
          />
          {item.label}
        </span>
      ))}
    </div>
  );
}

function Scrubber({
  label,
  leading,
  trailing,
  ratio,
  onCursorChange,
}: {
  label: string | undefined;
  leading: ReactNode;
  trailing: ReactNode;
  ratio: number;
  onCursorChange: (nextCursor: number) => void;
}) {
  const locale = useLocale();
  return (
    <div
      className="flex flex-wrap items-center gap-2 border-b border-line pb-2.5"
      data-slot="lane-chart-scrubber"
    >
      {leading}
      <div className="min-w-20 flex-1 px-1">
        <Slider
          aria-label={label ?? m.ui_content_timeline_cursor({}, { locale })}
          max={100}
          min={0}
          onValueChange={next => {
            const numeric = Array.isArray(next) ? (next[0] ?? 100) : next;
            onCursorChange(numeric / 100);
          }}
          value={Math.round(ratio * 100)}
        />
      </div>
      {trailing}
    </div>
  );
}

function inspectionOf(
  spanId: string | null,
  spans: readonly LaneChartSpan[],
  lanes: readonly LaneChartLane[]
): LaneChartInspection | null {
  const span = spanId ? spans.find(item => item.id === spanId) : undefined;
  if (!span) return null;
  const lane = lanes.find(item => item.id === span.lane);
  const label = span.label ?? span.tone;
  return { id: span.id, laneTitle: lane?.title ?? span.lane, label, detail: span.note ?? label };
}

/** An open span covers time up to the range end, so no gap collapses inside live work. */
const ownBreaks = (
  spans: readonly LaneChartSpan[],
  fromMs: number,
  toMs: number,
  cursorMs: number
) =>
  computeLaneAxisBreaks(
    spans.map(span => ({
      from: Date.parse(span.from),
      to: span.open ? toMs : Date.parse(span.to),
    })),
    fromMs,
    toMs,
    cursorMs
  );

function axisTicks(
  fromMs: number,
  toMs: number,
  breaks: Parameters<typeof buildLaneAxisTicks>[2],
  locale: ReturnType<typeof useLocale>,
  formatTick: LaneChartProps["formatTick"]
): LaneAxisTick[] {
  const ticks = buildLaneAxisTicks(fromMs, toMs, breaks, 5, locale);
  return formatTick ? ticks.map(tick => ({ ...tick, label: formatTick(tick.at) })) : ticks;
}

/**
 * Horizontal lanes over one time axis: spans with a tone, point marks and a playhead. Open spans
 * run to the playhead with a working glyph. Long idle stretches collapse into fixed gaps. Spans
 * and marks open a detail line on click. With `onCursorChange`, a scrubber moves the playhead;
 * spans and marks past it are hidden.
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
  scrubberLabel,
  scrubberLeading,
  scrubberTrailing,
  axisCaption,
  defaultInspectedSpanId = null,
  legend,
  className,
  label,
  openLanes = NO_LANES,
  onToggleLane,
  folds,
  selectedSpanId,
  onSelectSpan,
  decorativeArcs = false,
  stackNarrow = false,
  wideLabels = false,
  playhead = true,
  formatTick,
}: LaneChartProps) {
  const locale = useLocale();
  const [inspected, setInspected] = useState(() =>
    inspectionOf(defaultInspectedSpanId, spans, lanes)
  );
  const fromMs = Date.parse(range.from);
  const toMs = Date.parse(range.to);
  const ratio = Math.max(0, Math.min(1, cursor));
  const cursorMs = Math.round(fromMs + (toMs - fromMs) * ratio);
  const placedFolds = folds ? placeLaneFolds(folds, fromMs, toMs) : null;
  const breaks = placedFolds ?? ownBreaks(spans, fromMs, toMs, cursorMs);
  const ticks = axisTicks(fromMs, toMs, breaks, locale, formatTick);
  const rows = laneChartRows(lanes, openLanes);
  const hosted = <T extends { lane: string }>(items: readonly T[]) =>
    items.map(item => ({ ...item, lane: rows.hostOf(item.lane) }));
  const drawnSpans = hosted(spans);
  const drawnArcs = arcs.map(arc => ({
    ...arc,
    fromLane: arc.fromLane === undefined ? undefined : rows.hostOf(arc.fromLane),
    toLane: rows.hostOf(arc.toLane),
  }));
  const selectSpan = onSelectSpan
    ? (item: LaneChartInspection) => onSelectSpan(item.id === selectedSpanId ? null : item.id)
    : undefined;
  const mergedMarks: LaneChartMark[] = hosted([
    ...marks,
    ...milestones.map(m => ({
      id: m.id,
      lane: m.lane,
      at: m.at,
      label: m.code ? `${m.label} (${m.code})` : m.label,
      tone: "neutral" as const,
    })),
  ]);

  return (
    <div
      className={cn("@container/lane-chart flex min-w-0 flex-col gap-3", className)}
      data-slot="lane-chart"
    >
      {onCursorChange ? (
        <Scrubber
          label={scrubberLabel}
          leading={scrubberLeading}
          onCursorChange={onCursorChange}
          ratio={ratio}
          trailing={scrubberTrailing}
        />
      ) : null}

      {/* The label column is one variable, so the axis, the lanes and the overlays stay aligned. */}
      <div
        className={cn(
          "flex min-w-0 flex-col gap-3",
          // Stacked, the tracks start at the left edge: the column and its gap cancel out.
          stackNarrow
            ? "[--lane-label:-0.625rem] @min-[30rem]/lane-chart:[--lane-label:118px]"
            : "[--lane-label:40px] @min-[22rem]/lane-chart:[--lane-label:118px]",
          wideLabels && "@min-[30rem]/lane-chart:[--lane-label:16rem]"
        )}
      >
        {placedFolds && placedFolds.length > 0 ? (
          <LaneChartFoldLabels folds={placedFolds} fromMs={fromMs} toMs={toMs} />
        ) : null}
        <AxisRow
          breakCount={breaks.length}
          caption={axisCaption}
          stacks={stackNarrow}
          ticks={ticks}
        />

        <div className="relative">
          <ul
            aria-label={label}
            className="m-0 flex list-none flex-col divide-y divide-line-soft border-y border-line-soft p-0"
          >
            {rows.lanes.map(lane => {
              const parent = rows.parents.has(lane.id);
              return (
                <LaneChartLaneRow
                  breaks={breaks}
                  cursorMs={cursorMs}
                  fromMs={fromMs}
                  inspectedId={(onSelectSpan ? selectedSpanId : inspected?.id) ?? null}
                  key={lane.id}
                  lane={lane}
                  marks={mergedMarks.filter(mark => mark.lane === lane.id)}
                  folds={placedFolds}
                  onInspect={item => setInspected(prev => (prev?.id === item.id ? null : item))}
                  onSelectSpan={selectSpan}
                  onToggle={parent ? () => onToggleLane?.(lane.id) : undefined}
                  open={parent ? openLanes.has(lane.id) : undefined}
                  playhead={playhead}
                  spans={drawnSpans.filter(span => span.lane === lane.id)}
                  splitOverlaps={parent}
                  stacks={stackNarrow}
                  toMs={toMs}
                />
              );
            })}
          </ul>
          {drawnArcs.length > 0 ? (
            <LaneChartArcsOverlay
              arcs={drawnArcs}
              breaks={breaks}
              cursorMs={cursorMs}
              decorative={decorativeArcs}
              fromMs={fromMs}
              inspectedId={inspected?.id ?? null}
              lanes={rows.lanes}
              onInspect={item => setInspected(prev => (prev?.id === item.id ? null : item))}
              stacks={stackNarrow}
              toMs={toMs}
            />
          ) : null}
        </div>
      </div>

      {inspected ? <InspectionDetail item={inspected} onClose={() => setInspected(null)} /> : null}
      {legend && legend.length > 0 ? <Legend items={legend} /> : null}
    </div>
  );
}
