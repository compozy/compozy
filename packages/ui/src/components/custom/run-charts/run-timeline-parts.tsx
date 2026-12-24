import * as m from "@compozy/i18n/messages/ui_run_charts";
import { useLocale } from "@compozy/i18n/react";
import type { CSSProperties } from "react";

import { cn } from "../../../lib/utils";
import {
  TIMELINE_BASE_Y,
  TIMELINE_ROW_H,
  laneFacts,
  type TimelineLayout,
} from "./run-timeline-model";
import { laneNote, needsYouText, type LaneNote } from "./run-timeline-text";
import { runChartColor } from "./shared/chart-color";
import { formatChartClock, formatChartTick } from "./shared/format";
import { clockTicks, timeTickStep, timeToX, type TimeScale } from "./shared/time-scale";

const NOTE_CLASS: Record<LaneNote["tone"], string> = {
  live: "text-[color-mix(in_srgb,var(--lane)_75%,var(--color-fg-strong))]",
  attention: "text-attn",
  quiet: "text-subtle",
};

/** Two labels closer than this overlap. */
const LABEL_GAP = 40;
const LABEL_HALF = 20;

export interface TimelineNamesProps {
  layout: TimelineLayout;
  moment: number;
  onOpenLane?: (id: string) => void;
}

/** The left column: mark and complete name of each lane, and what it does at the moment. */
export function TimelineNames({ layout, moment, onOpenLane }: TimelineNamesProps) {
  const locale = useLocale();
  const facts = laneFacts(layout, moment);
  return (
    <ul
      aria-label={m.ui_run_charts_timeline_lanes({}, { locale })}
      className="m-0 flex list-none flex-col p-0 pr-3"
    >
      {layout.lanes.map(({ lane, rows }, index) => {
        const fact = facts[index];
        const note: LaneNote = lane.note
          ? { text: lane.note, tone: "quiet" }
          : fact
            ? laneNote(fact, locale)
            : { text: "", tone: "quiet" };
        const nameClass =
          "line-clamp-2 min-w-0 text-left text-meta font-medium wrap-anywhere text-fg-strong";
        return (
          <li
            className="flex min-w-0 items-start"
            key={lane.id}
            style={
              {
                height: rows * TIMELINE_ROW_H,
                "--lane": runChartColor(lane.color),
              } as CSSProperties
            }
          >
            <div
              className="flex min-w-0 flex-1 items-center gap-2"
              style={{ height: TIMELINE_ROW_H }}
            >
              {lane.mark ? (
                <span aria-hidden="true" className="flex size-5.5 shrink-0 items-center">
                  {lane.mark}
                </span>
              ) : null}
              <span className="flex min-w-0 flex-1 flex-col">
                {onOpenLane && lane.canOpen !== false ? (
                  <button
                    className={cn(
                      nameClass,
                      "cursor-pointer rounded-xs outline-none hover:underline hover:underline-offset-3 focus-visible:shadow-focus-ring"
                    )}
                    onClick={() => onOpenLane(lane.id)}
                    title={lane.title}
                    type="button"
                  >
                    {lane.title}
                  </button>
                ) : (
                  <span className={nameClass} title={lane.title}>
                    {lane.title}
                  </span>
                )}
                {note.text ? (
                  <span
                    className={cn("truncate text-micro/4", NOTE_CLASS[note.tone])}
                    title={note.text}
                  >
                    {note.text}
                  </span>
                ) : null}
              </span>
            </div>
          </li>
        );
      })}
    </ul>
  );
}

/** "2 need you", for the moment on the clock. */
export function TimelineAttention({ layout, moment }: { layout: TimelineLayout; moment: number }) {
  const locale = useLocale();
  const count = laneFacts(layout, moment).reduce(
    (sum, fact) => sum + (fact.open?.span.state === "attention" ? 1 : 0),
    0
  );
  if (count === 0) return null;
  return (
    <span className="rounded-xs bg-attn-tint px-2 py-1 text-micro font-medium text-attn tabular-nums">
      {needsYouText(count, locale)}
    </span>
  );
}

/** Hour lines and the baseline of each row. */
export function TimelineGrid({ layout, scale }: { layout: TimelineLayout; scale: TimeScale }) {
  return (
    <svg
      aria-hidden="true"
      className="pointer-events-none absolute inset-0 overflow-visible"
      height={layout.height}
      width={scale.width}
    >
      {clockTicks(scale).map(at => (
        <line
          className="stroke-line-soft"
          key={at}
          x1={timeToX(scale, at)}
          x2={timeToX(scale, at)}
          y1={0}
          y2={layout.height + 4}
        />
      ))}
      {layout.lanes.flatMap(({ lane, row, rows }) =>
        Array.from({ length: rows }, (_, offset) => {
          const y = (row + offset) * TIMELINE_ROW_H + TIMELINE_BASE_Y;
          return (
            <line
              className="stroke-line"
              key={`${lane.id}-${y}`}
              x1={0}
              x2={scale.width}
              y1={y}
              y2={y}
            />
          );
        })
      )}
    </svg>
  );
}

export interface TimelineClockProps {
  scale: TimeScale;
  position: number;
}

/** The playhead. It moves with a transform, so a frame does not change the layout. */
export function TimelinePlayhead({ scale, position }: TimelineClockProps) {
  return (
    <span
      aria-hidden="true"
      className="pointer-events-none absolute top-0 -bottom-1.5 left-0 z-20 w-px bg-linear-to-b from-transparent to-brand to-10%"
      data-slot="run-timeline-playhead"
      style={{ transform: `translateX(${timeToX(scale, position)}px)` }}
    />
  );
}

/** Clock times under the lanes, with the time of the playhead in a pill. */
export function TimelineAxis({ scale, position }: { scale: TimeScale; position?: number }) {
  const locale = useLocale();
  const step = timeTickStep(scale);
  const head = position === undefined ? null : timeToX(scale, position);
  const headX = head === null ? 0 : Math.min(Math.max(head, LABEL_HALF), scale.width - LABEL_HALF);
  return (
    <div
      aria-hidden="true"
      className="relative col-start-2 h-6.5 text-micro text-subtle tabular-nums"
    >
      {clockTicks(scale).map(at => {
        const x = timeToX(scale, at);
        if (head !== null && Math.abs(x - headX) < LABEL_GAP) return null;
        return (
          <span
            className={cn(
              "absolute top-2 whitespace-nowrap",
              x < LABEL_HALF
                ? "translate-x-0"
                : x > scale.width - LABEL_HALF
                  ? "-translate-x-full"
                  : "-translate-x-1/2"
            )}
            key={at}
            style={{ left: x }}
          >
            {formatChartTick(at, step, locale)}
          </span>
        );
      })}
      {head === null || position === undefined ? null : (
        <span
          className="absolute top-1.5 left-0 rounded-xxs bg-brand-tint-strong px-1.5 py-0.5 font-medium whitespace-nowrap text-brand-strong"
          style={{ transform: `translateX(${headX}px) translateX(-50%)` }}
        >
          {formatChartClock(position, locale)}
        </span>
      )}
    </div>
  );
}
