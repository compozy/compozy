"use client";

import type { ReactNode } from "react";

import { cn } from "../../lib/utils";
import { Tooltip, TooltipContent, TooltipTrigger } from "../tooltip";
import { StateGlyph } from "./state-glyph";
import {
  LANE_AXIS_BREAK_PX,
  formatLaneClock,
  formatLaneIdle,
  laneAxisCssAt,
  laneAxisCssBetween,
  placeOnLaneAxis,
  type LaneAxisBreak,
  type LaneAxisPoint,
} from "./lane-chart-axis";

export type LaneChartSpanTone = "done" | "running" | "waiting" | "attention" | "failed";
export type LaneChartMarkTone = "neutral" | "attention" | "failed";

export interface LaneChartLane {
  id: string;
  title: string;
  subtitle?: string;
  /** Compact identity, such as an avatar. It is the only label below 22rem of chart width. */
  leading?: ReactNode;
}

export interface LaneChartSpan {
  id: string;
  lane: string;
  /** ISO 8601 start. */
  from: string;
  /** ISO 8601 end. */
  to: string;
  tone: LaneChartSpanTone;
  /** Shown inside the bar when it fits, and in the tooltip and detail always. */
  label?: string;
  note?: string;
}

export interface LaneChartMark {
  id: string;
  lane: string;
  /** ISO 8601 time. */
  at: string;
  label: string;
  tone?: LaneChartMarkTone;
}

export interface LaneChartInspection {
  id: string;
  laneTitle: string;
  label: string;
  detail: string;
}

const LANE_SPAN_CLASS: Record<LaneChartSpanTone, string> = {
  done: "bg-surface-2 border border-line-strong text-fg-2",
  running: "bg-viz-bar border border-fg-2 border-r-2 border-r-fg-strong text-fg-strong",
  waiting:
    "border border-dashed border-line-strong text-muted-foreground bg-[repeating-linear-gradient(135deg,var(--color-surface-2)_0_4px,transparent_4px_8px)]",
  attention: "bg-surface-2 border border-fg-2 text-fg-strong",
  failed: "bg-surface-2 border border-destructive text-fg-strong",
};

const MARK_DOT_CLASS: Record<LaneChartMarkTone, string> = {
  neutral: "bg-subtle",
  attention: "bg-attn",
  failed: "bg-destructive",
};

const LABEL_TRACK_PX = 225;
const LABEL_CHAR_PX = 7.2;
const LABEL_PAD_PX = 16;

/** A conservative fit test: the label shows in the bar only when it cannot clip. */
function labelFits(label: string | undefined, a: LaneAxisPoint, b: LaneAxisPoint): boolean {
  if (!label) return false;
  const barPx = Math.max(0, b.frac - a.frac) * LABEL_TRACK_PX;
  return barPx >= label.length * LABEL_CHAR_PX + LABEL_PAD_PX;
}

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
}

function LaneLabel({ lane }: { lane: LaneChartLane }) {
  return (
    <div className="flex min-w-0 items-center gap-2">
      {lane.leading ? (
        <Tooltip>
          <TooltipTrigger render={<button className="shrink-0 cursor-default" type="button" />}>
            {lane.leading}
          </TooltipTrigger>
          <TooltipContent>
            {lane.subtitle ? `${lane.title} · ${lane.subtitle}` : lane.title}
          </TooltipContent>
        </Tooltip>
      ) : null}
      <div
        className={cn(
          "min-w-0 flex-1 flex-col",
          lane.leading ? "hidden @min-[22rem]/lane-chart:flex" : "flex"
        )}
      >
        <span className="truncate text-meta font-medium text-fg" title={lane.title}>
          {lane.title}
        </span>
        {lane.subtitle ? (
          <span className="truncate text-micro text-subtle">{lane.subtitle}</span>
        ) : null}
      </div>
    </div>
  );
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
}: LaneChartLaneRowProps) {
  const place = (t: number) => placeOnLaneAxis(t, fromMs, toMs, breaks);
  const at = (t: number) => laneAxisCssAt(place(t), breaks.length);

  return (
    <li
      className="grid h-[46px] grid-cols-[40px_minmax(0,1fr)] items-center gap-2.5 @min-[22rem]/lane-chart:grid-cols-[118px_minmax(0,1fr)]"
      data-lane-id={lane.id}
      data-slot="lane-chart-lane"
    >
      <LaneLabel lane={lane} />

      <div className="relative h-8">
        <span className="sr-only">
          {lane.title}: {spans.length} spans, {marks.length} marks
        </span>

        {breaks.map(gap => (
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
            <TooltipContent>Collapsed gap: {formatLaneIdle(gap.end - gap.start)}</TooltipContent>
          </Tooltip>
        ))}

        {spans.map(span => {
          const fromSpan = Date.parse(span.from);
          const toSpan = Math.min(Date.parse(span.to), cursorMs);
          if (fromSpan > cursorMs || toSpan <= fromSpan) return null;
          const a = place(fromSpan);
          const b = place(toSpan);
          const title = span.label ?? span.tone;
          const timeRange = `${formatLaneClock(fromSpan)} to ${formatLaneClock(toSpan)}`;
          const detail = span.note ?? `${title} (${timeRange})`;
          return (
            <Tooltip key={span.id}>
              <TooltipTrigger
                render={
                  <button
                    aria-label={`${lane.title}: ${title}`}
                    aria-pressed={inspectedId === span.id}
                    className={cn(
                      "absolute top-1 bottom-2.5 flex items-center overflow-hidden rounded-xs px-1.5 text-micro font-medium outline-none focus-visible:shadow-focus-ring",
                      LANE_SPAN_CLASS[span.tone],
                      inspectedId === span.id && "border-fg-strong shadow-focus-ring"
                    )}
                    data-slot="lane-chart-span"
                    data-tone={span.tone}
                    onClick={() =>
                      onInspect({
                        id: span.id,
                        laneTitle: lane.title,
                        label: title,
                        detail: `${detail} · ${timeRange}`,
                      })
                    }
                    style={{
                      left: laneAxisCssAt(a, breaks.length),
                      width: laneAxisCssBetween(a, b, breaks.length),
                    }}
                    type="button"
                  />
                }
              >
                {span.tone === "running" || span.tone === "attention" || span.tone === "failed" ? (
                  <StateGlyph
                    aria-hidden="true"
                    className="mr-1 shrink-0"
                    size="sm"
                    state={span.tone}
                    still={span.tone !== "running"}
                  />
                ) : null}
                {labelFits(span.label, a, b) ? (
                  <span className="truncate whitespace-nowrap">{span.label}</span>
                ) : null}
              </TooltipTrigger>
              <TooltipContent>
                {title}: {detail}
              </TooltipContent>
            </Tooltip>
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
                      onInspect({
                        id: mark.id,
                        laneTitle: lane.title,
                        label: mark.label,
                        detail: `Logged at ${formatLaneClock(atMs)}`,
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
                {mark.label} · {formatLaneClock(atMs)}
              </TooltipContent>
            </Tooltip>
          );
        })}

        <span
          aria-hidden="true"
          className="pointer-events-none absolute -inset-y-0.5 z-20 w-px bg-fg-strong"
          data-slot="lane-chart-playhead"
          style={{ left: at(cursorMs) }}
        />
      </div>
    </li>
  );
}
