/**
 * Ported from the affectUI components "agent-timing" and "agent-monitor" (clean style).
 * Copyright of the original design: affectUI. Used with permission of the licence owner.
 */
"use client";

import * as m from "@compozy/i18n/messages/ui_run_charts";
import { useLocale } from "@compozy/i18n/react";
import { useReducedMotionConfig } from "motion/react";
import { useId, type ReactNode } from "react";

import { useMeasure } from "../../../hooks/use-measure";
import { cn } from "../../../lib/utils";
import { useRunTimeline } from "./hooks/use-run-timeline";
import {
  TIMELINE_ROW_H,
  buildTimelineLayout,
  settledMoment,
  type RunTimelineEdge,
  type RunTimelineLane,
  type RunTimelineSpan,
} from "./run-timeline-model";
import {
  TimelineAttention,
  TimelineAxis,
  TimelineGrid,
  TimelineNames,
  TimelinePlayhead,
} from "./run-timeline-parts";
import { TimelineGradients, TimelineOpen, TimelineSettled, TimelineTip } from "./run-timeline-plot";
import { clampToRange, type RunChartRange, type TimeScale } from "./shared/time-scale";

export type {
  RunSpanState,
  RunTimelineEdge,
  RunTimelineLane,
  RunTimelineSpan,
} from "./run-timeline-model";

export interface RunTimelineProps {
  /**
   * Keep the identity of `lanes`, `spans` and `edges` between two frames of the clock. The chart
   * places them again only when one of them changes.
   */
  lanes: readonly RunTimelineLane[];
  spans: readonly RunTimelineSpan[];
  edges?: readonly RunTimelineEdge[];
  /** First and last time of the axis, in epoch milliseconds. */
  range: RunChartRange;
  /**
   * Clock value in epoch milliseconds. Later items are hidden, and an open step ends here.
   * Without it, the chart shows the full range and no playhead.
   */
  position?: number;
  /** The clock follows the newest moment, so the dots of the open steps pulse. */
  live?: boolean;
  title: string;
  /** Short facts at the end of the title row. */
  summary?: ReactNode;
  emptyText?: string;
  selectedId?: string | null;
  onSelectSpan?: (id: string) => void;
  onSelectEdge?: (id: string) => void;
  onOpenLane?: (id: string) => void;
  className?: string;
}

const NO_EDGES: readonly RunTimelineEdge[] = [];
/** Used until the first measurement. */
const FALLBACK_W = 480;

/**
 * Lanes on one clock. Work steps up from the baseline of its lane, a wait is a low dashed step, and
 * a message is a dashed line to the lane of its reader. Periods that overlap get their own rows.
 * The arrow keys move between the items and Enter selects one.
 */
export function RunTimeline({
  lanes,
  spans,
  edges = NO_EDGES,
  range,
  position: positionInput,
  live = false,
  title,
  summary,
  emptyText,
  selectedId = null,
  onSelectSpan,
  onSelectEdge,
  onOpenLane,
  className,
}: RunTimelineProps) {
  const locale = useLocale();
  const id = useId();
  const still = useReducedMotionConfig() === true;
  const [measureRef, bounds] = useMeasure<HTMLDivElement>();
  const { from, to } = range;
  const layout = buildTimelineLayout(lanes, spans, edges, { from, to });
  const scale: TimeScale = { from, to, width: bounds.width || FALLBACK_W };
  const position =
    positionInput === undefined ? undefined : clampToRange(positionInput, { from, to });
  const moment = settledMoment(layout, position);
  const { shownId, tabStopId, plotProps } = useRunTimeline({
    layout,
    moment,
    onSelectSpan,
    onSelectEdge,
  });
  const layer = { layout, scale, moment, gradients: id, selectedId, shownId, tabStopId };
  const empty = layout.spans.length === 0 && layout.edges.length === 0;

  return (
    <section
      aria-label={title}
      className={cn(
        "@container/run-timeline min-w-0 rounded-lg bg-card p-4 pb-2.5 shadow-card",
        className
      )}
      data-slot="run-timeline"
    >
      <header className="mb-2 flex min-h-6 flex-wrap items-center gap-x-3 gap-y-1.5">
        <h3 className="m-0 min-w-0 flex-1 basis-40 text-small-body font-medium text-fg-strong">
          {title}
        </h3>
        <TimelineAttention layout={layout} moment={moment} />
        {summary ? (
          <span className="text-meta text-muted-foreground tabular-nums">{summary}</span>
        ) : null}
      </header>
      {empty ? (
        <p
          className="m-0 flex items-center text-small-body text-muted-foreground"
          data-slot="run-timeline-empty"
          style={{ minHeight: TIMELINE_ROW_H }}
        >
          {emptyText ?? m.ui_run_charts_timeline_empty({}, { locale })}
        </p>
      ) : (
        <div className="grid grid-cols-[9rem_minmax(0,1fr)] @min-[32rem]/run-timeline:grid-cols-[9.75rem_minmax(0,1fr)] @min-[48rem]/run-timeline:grid-cols-[13rem_minmax(0,1fr)]">
          <TimelineNames layout={layout} moment={moment} onOpenLane={onOpenLane} />
          <div
            {...plotProps}
            className="relative isolate select-none"
            data-slot="run-timeline-plot"
            ref={measureRef}
            style={{ height: layout.height }}
          >
            <TimelineGrid layout={layout} scale={scale} />
            <TimelineGradients id={id} layout={layout} />
            <ul
              aria-label={m.ui_run_charts_timeline_plot({ title }, { locale })}
              className="m-0 list-none p-0"
            >
              <TimelineSettled {...layer} />
              <TimelineOpen {...layer} live={live && !still} position={position} />
            </ul>
            {position === undefined ? null : <TimelinePlayhead position={position} scale={scale} />}
            <TimelineTip
              layout={layout}
              moment={moment}
              position={position}
              scale={scale}
              shownId={shownId}
            />
          </div>
          <TimelineAxis position={position} scale={scale} />
        </div>
      )}
    </section>
  );
}
