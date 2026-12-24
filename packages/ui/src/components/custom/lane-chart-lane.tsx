"use client";

import * as m from "@compozy/i18n/messages/ui_content";
import { useLocale } from "@compozy/i18n/react";
import { cn } from "../../lib/utils";
import { Tooltip, TooltipContent, TooltipTrigger } from "../tooltip";
import {
  LANE_AXIS_BREAK_PX,
  formatLaneClock,
  formatLaneIdle,
  laneAxisCssAt,
  placeOnLaneAxis,
  type LaneAxisBreak,
  type PlacedLaneFold,
} from "./lane-chart-axis";
import { LaneChartFoldBands } from "./lane-chart-folds";
import { LaneChartLabel, type LaneChartLane } from "./lane-chart-label";
import { laneChartSlots } from "./lane-chart-model";
import { LaneChartSpanBar, type LaneChartInspection, type LaneChartSpan } from "./lane-chart-span";

export type { LaneChartLane } from "./lane-chart-label";
export type { LaneChartInspection, LaneChartSpan, LaneChartSpanTone } from "./lane-chart-span";

export type LaneChartMarkTone = "neutral" | "attention" | "failed";

export interface LaneChartMark {
  id: string;
  lane: string;
  /** ISO 8601 time. */
  at: string;
  label: string;
  tone?: LaneChartMarkTone;
}

const MARK_DOT_CLASS: Record<LaneChartMarkTone, string> = {
  neutral: "bg-subtle",
  attention: "bg-attn",
  failed: "bg-destructive",
};

export interface LaneChartLaneRowProps {
  lane: LaneChartLane;
  spans: readonly LaneChartSpan[];
  marks: readonly LaneChartMark[];
  breaks: readonly LaneAxisBreak[];
  fromMs: number;
  toMs: number;
  cursorMs: number;
  inspectedId: string | null;
  onInspect: (item: LaneChartInspection) => void;
  /** Takes over the click of a bar, when the caller owns the selection. */
  onSelectSpan?: (item: LaneChartInspection) => void;
  /** Set when the lane has children. */
  open?: boolean;
  onToggle?: () => void;
  /** Below 30rem of chart width the label sits above the track. */
  stacks: boolean;
  /** The stretches that the caller folds and names above the lanes. Absent: the chart's own. */
  folds: readonly PlacedLaneFold[] | null;
  /** Bars that overlap in time share the height of the lane. */
  splitOverlaps: boolean;
  playhead: boolean;
}

/** The gaps that the chart found itself. Each names its length in a tooltip. */
function CollapsedGaps({
  breaks,
  at,
}: {
  breaks: readonly LaneAxisBreak[];
  at: (t: number) => string;
}) {
  const locale = useLocale();
  return breaks.map(gap => (
    <Tooltip key={`gap-${gap.start}`}>
      <TooltipTrigger
        render={
          <button
            className="absolute inset-y-0 z-10 flex cursor-default items-center justify-center border-x border-dashed border-line-strong bg-sunken text-micro text-faint"
            data-slot="lane-chart-break"
            style={{ left: at(gap.start), width: LANE_AXIS_BREAK_PX }}
            type="button"
          />
        }
      >
        //
      </TooltipTrigger>
      <TooltipContent>
        {m.ui_content_collapsed_gap({}, { locale })} {formatLaneIdle(gap.end - gap.start, locale)}
      </TooltipContent>
    </Tooltip>
  ));
}

/** One lane: label column, collapsed gaps, spans and marks up to the cursor, and the playhead. */
export function LaneChartLaneRow({
  lane,
  spans,
  marks,
  breaks,
  fromMs,
  toMs,
  cursorMs,
  inspectedId,
  onInspect,
  onSelectSpan,
  open: laneOpen,
  onToggle,
  stacks,
  folds,
  splitOverlaps,
  playhead,
}: LaneChartLaneRowProps) {
  const locale = useLocale();
  const place = (t: number) => placeOnLaneAxis(t, fromMs, toMs, breaks);
  const at = (t: number) => laneAxisCssAt(place(t), breaks.length);
  const slots = splitOverlaps
    ? laneChartSlots(
        spans.map(span => {
          const from = Date.parse(span.from);
          const to = span.open ? toMs : Date.parse(span.to);
          return { from, to: span.endUnknown ? from + 1 : to };
        })
      )
    : null;

  return (
    <li
      className={cn(
        "grid h-[2.875rem] grid-cols-[var(--lane-label)_minmax(0,1fr)] items-center gap-2.5",
        stacks &&
          "@max-[30rem]/lane-chart:h-auto @max-[30rem]/lane-chart:grid-cols-1 @max-[30rem]/lane-chart:gap-1 @max-[30rem]/lane-chart:py-1.5"
      )}
      data-lane-id={lane.id}
      data-slot="lane-chart-lane"
    >
      <LaneChartLabel lane={lane} onToggle={onToggle} open={laneOpen} stacks={stacks} />

      <div className="relative h-8">
        <span className="sr-only">
          {lane.title}:{" "}
          {spans.length === 1
            ? m.ui_content_1_span({}, { locale })
            : m.ui_content_spans({ count: spans.length.toLocaleString(locale) }, { locale })}
          ,{" "}
          {marks.length === 1
            ? m.ui_content_1_mark({}, { locale })
            : m.ui_content_marks({ count: marks.length.toLocaleString(locale) }, { locale })}
        </span>

        {folds ? (
          <LaneChartFoldBands folds={folds} fromMs={fromMs} toMs={toMs} />
        ) : (
          <CollapsedGaps at={at} breaks={breaks} />
        )}

        {spans.map((span, index) => {
          const fromSpan = Date.parse(span.from);
          if (fromSpan > cursorMs) return null;
          const open = span.open === true;
          const unknown = span.endUnknown === true;
          const toSpan = open
            ? cursorMs
            : unknown
              ? fromSpan
              : Math.min(Date.parse(span.to), cursorMs);
          if (!open && !unknown && toSpan <= fromSpan) return null;
          return (
            <LaneChartSpanBar
              a={place(fromSpan)}
              b={place(Math.max(fromSpan, toSpan))}
              fromMs={fromSpan}
              inspected={inspectedId === span.id}
              key={span.id}
              laneTitle={lane.title}
              onInspect={onSelectSpan ?? onInspect}
              slot={slots?.[index]}
              span={span}
              toMs={toSpan}
              totalBreaks={breaks.length}
            />
          );
        })}

        {marks.map(mark => {
          const atMs = Date.parse(mark.at);
          if (atMs > cursorMs) return null;
          const selected = inspectedId === mark.id;
          return (
            <Tooltip key={mark.id}>
              <TooltipTrigger
                render={
                  <button
                    aria-label={mark.label}
                    aria-pressed={selected}
                    className="absolute bottom-0 z-20 -translate-x-1/2 translate-y-1/2 rounded-pill p-1 outline-none focus-visible:shadow-focus-ring"
                    data-slot="lane-chart-mark"
                    onClick={() =>
                      (onSelectSpan ?? onInspect)({
                        id: mark.id,
                        laneTitle: lane.title,
                        label: mark.label,
                        detail: m.ui_content_logged_at(
                          { laneClock: formatLaneClock(atMs, locale) },
                          { locale }
                        ),
                      })
                    }
                    style={{ left: at(atMs) }}
                    type="button"
                  />
                }
              >
                <span
                  className={cn(
                    "block size-2 rounded-pill ring-2 ring-canvas",
                    MARK_DOT_CLASS[mark.tone ?? "neutral"],
                    selected && "scale-125"
                  )}
                />
              </TooltipTrigger>
              <TooltipContent>
                {mark.label} · {formatLaneClock(atMs, locale)}
              </TooltipContent>
            </Tooltip>
          );
        })}

        {playhead ? (
          <span
            aria-hidden="true"
            className="pointer-events-none absolute -inset-y-0.5 z-20 w-px bg-fg-strong"
            data-slot="lane-chart-playhead"
            style={{ left: at(cursorMs) }}
          />
        ) : null}
      </div>
    </li>
  );
}
