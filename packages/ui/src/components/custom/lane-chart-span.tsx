"use client";

import { cn } from "../../lib/utils";
import { Tooltip, TooltipContent, TooltipTrigger } from "../tooltip";
import { StateGlyph, type StateGlyphState } from "./state-glyph";
import {
  formatLaneClock,
  laneAxisCssAt,
  laneAxisCssBetween,
  type LaneAxisPoint,
} from "./lane-chart-axis";

export type LaneChartSpanTone = "done" | "running" | "waiting" | "attention" | "failed";

export interface LaneChartSpan {
  id: string;
  lane: string;
  /** ISO 8601 start. */
  from: string;
  /** ISO 8601 end. An open span ignores it and runs to the playhead. */
  to: string;
  tone: LaneChartSpanTone;
  /** True while the work still goes on: the bar runs to the playhead (the live edge). */
  open?: boolean;
  /** Shown inside the bar when it fits, and in the tooltip and detail always. */
  label?: string;
  note?: string;
}

export interface LaneChartInspection {
  id: string;
  laneTitle: string;
  label: string;
  detail: string;
}

/**
 * Fill and border of each tone, shared by the bars and the legend swatches so a swatch always
 * reads like its bar. Active work is the strongest neutral fill, done work a clear mid fill, and
 * needs-you an outline with no fill; only the small glyph carries amber or red.
 */
export const LANE_SPAN_SURFACE: Record<LaneChartSpanTone, string> = {
  done: "border-line-strong bg-viz-other/50",
  running: "border-fg-2 bg-viz-bar",
  waiting:
    "border-dashed border-line-strong bg-[repeating-linear-gradient(135deg,var(--color-surface-2)_0_4px,transparent_4px_8px)]",
  attention: "border-fg-2 bg-transparent",
  failed: "border-destructive bg-surface-2",
};

const LANE_SPAN_INK: Record<LaneChartSpanTone, string> = {
  done: "text-fg-2",
  running: "border-r-2 border-r-fg-strong text-fg-strong",
  waiting: "text-muted-foreground",
  attention: "text-fg-strong",
  failed: "text-fg-strong",
};

/** The narrowest open bar, so work that just started still shows its working glyph. */
const OPEN_SPAN_MIN_PX = 18;
const LABEL_TRACK_PX = 225;
const LABEL_CHAR_PX = 7.2;
const LABEL_PAD_PX = 16;
/** Room the working glyph takes inside the bar, before the label. */
const LABEL_GLYPH_PX = 16;

/** Tones that carry a status glyph inside the bar; running spins. */
const SPAN_GLYPH: Partial<Record<LaneChartSpanTone, StateGlyphState>> = {
  running: "running",
  attention: "attention",
  failed: "failed",
};

/** A conservative fit test: the label shows in the bar only when it cannot clip. */
function labelFits(span: LaneChartSpan, a: LaneAxisPoint, b: LaneAxisPoint): boolean {
  if (!span.label) return false;
  const barPx = Math.max(0, b.frac - a.frac) * LABEL_TRACK_PX;
  const glyphPx = SPAN_GLYPH[span.tone] ? LABEL_GLYPH_PX : 0;
  return barPx >= span.label.length * LABEL_CHAR_PX + LABEL_PAD_PX + glyphPx;
}

/** CSS `left` and `width` of a bar; an open bar keeps a minimum width that ends at the playhead. */
function barBox(
  open: boolean,
  a: LaneAxisPoint,
  b: LaneAxisPoint,
  totalBreaks: number
): { left: string; width: string } {
  const left = laneAxisCssAt(a, totalBreaks);
  const width = laneAxisCssBetween(a, b, totalBreaks);
  if (!open) return { left, width };
  const edge = laneAxisCssAt(b, totalBreaks);
  return {
    left: `min(${left}, calc(${edge} - ${OPEN_SPAN_MIN_PX}px))`,
    width: `max(${width}, ${OPEN_SPAN_MIN_PX}px)`,
  };
}

export interface LaneChartSpanBarProps {
  span: LaneChartSpan;
  /** Full lane name, for the accessible name and the detail line. */
  laneTitle: string;
  fromMs: number;
  /** The bar end: the span end, cut at the playhead. */
  toMs: number;
  a: LaneAxisPoint;
  b: LaneAxisPoint;
  totalBreaks: number;
  inspected: boolean;
  onInspect: (item: LaneChartInspection) => void;
}

/** One span bar on a lane, with its tooltip and a click that opens the detail line. */
export function LaneChartSpanBar({
  span,
  laneTitle,
  fromMs,
  toMs,
  a,
  b,
  totalBreaks,
  inspected,
  onInspect,
}: LaneChartSpanBarProps) {
  const open = span.open === true;
  const title = span.label ?? span.tone;
  const timeRange = `${formatLaneClock(fromMs)} to ${open ? "now" : formatLaneClock(toMs)}`;
  const detail = span.note ?? `${title} (${timeRange})`;
  const box = barBox(open, a, b, totalBreaks);
  const glyph = SPAN_GLYPH[span.tone];
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <button
            aria-label={`${laneTitle}: ${title}`}
            aria-pressed={inspected}
            className={cn(
              "absolute top-1 bottom-2.5 flex items-center overflow-hidden rounded-xs border px-1.5 text-micro font-medium outline-none focus-visible:shadow-focus-ring",
              LANE_SPAN_SURFACE[span.tone],
              LANE_SPAN_INK[span.tone],
              inspected && "border-fg-strong shadow-focus-ring"
            )}
            data-open={open ? "true" : undefined}
            data-slot="lane-chart-span"
            data-tone={span.tone}
            onClick={() =>
              onInspect({ id: span.id, laneTitle, label: title, detail: `${detail} · ${timeRange}` })
            }
            style={box}
            type="button"
          />
        }
      >
        {glyph ? (
          <StateGlyph
            aria-hidden="true"
            className="mr-1 shrink-0"
            size="sm"
            state={glyph}
            still={glyph !== "running"}
          />
        ) : null}
        {labelFits(span, a, b) ? (
          <span className="min-w-0 truncate whitespace-nowrap">{span.label}</span>
        ) : null}
      </TooltipTrigger>
      <TooltipContent>
        {title}: {detail}
      </TooltipContent>
    </Tooltip>
  );
}
