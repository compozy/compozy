"use client";

import * as m from "@compozy/i18n/messages/ui_content";
import { useLocale } from "@compozy/i18n/react";
import { cn } from "../../lib/utils";
import { Tooltip, TooltipContent, TooltipTrigger } from "../tooltip";
import { StateGlyph, type StateGlyphState } from "./state-glyph";
import { LANE_SPAN_SURFACE, type LaneChartAttributes } from "./lane-chart-model";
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
  /** The end is not known: the bar is a short stub with an open side and claims no length. */
  endUnknown?: boolean;
  /** Replaces the accessible name "{lane}: {label}". */
  ariaLabel?: string;
  /** Data attributes of the bar, for the keyboard handling of the caller. */
  attributes?: LaneChartAttributes;
}

export interface LaneChartInspection {
  id: string;
  laneTitle: string;
  label: string;
  detail: string;
}

const TONE_LABELS = {
  done: m.ui_content_tone_done,
  running: m.ui_content_tone_running,
  waiting: m.ui_content_tone_waiting,
  attention: m.ui_content_tone_attention,
  failed: m.ui_content_tone_failed,
} satisfies Record<LaneChartSpanTone, () => string>;

const LANE_SPAN_INK: Record<LaneChartSpanTone, string> = {
  done: "text-fg-2",
  running: "border-r-2 border-r-fg-strong text-fg-strong",
  waiting: "text-muted-foreground",
  attention: "text-fg-strong",
  failed: "text-fg-strong",
};

/** The narrowest open bar, so work that just started still shows its working glyph. */
const OPEN_SPAN_MIN_PX = 18;
/** A bar with an unknown end. A longer bar would claim a duration. */
const UNKNOWN_SPAN_PX = 44;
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
  /** The share of the lane height this bar takes, when bars overlap in time. */
  slot?: { index: number; count: number };
}

/** CSS box of a bar: a stub that stays inside the track when the end is unknown. */
function spanBox(
  span: LaneChartSpan,
  a: LaneAxisPoint,
  b: LaneAxisPoint,
  totalBreaks: number,
  slot: { index: number; count: number } | undefined
) {
  const box = span.endUnknown
    ? {
        left: `min(${laneAxisCssAt(a, totalBreaks)}, calc(100% - ${UNKNOWN_SPAN_PX}px))`,
        width: `${UNKNOWN_SPAN_PX}px`,
      }
    : barBox(span.open === true, a, b, totalBreaks);
  if (!slot || slot.count < 2) return box;
  // The 2rem track keeps its 4px top and 10px bottom margins, and grows with the text size.
  const height = 18 / slot.count;
  return {
    ...box,
    top: `${(4 + slot.index * height) / 16}rem`,
    bottom: "auto",
    height: `${Math.max(2, height - 1) / 16}rem`,
  };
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
  slot,
}: LaneChartSpanBarProps) {
  const locale = useLocale();
  const open = span.open === true;
  const title = span.label ?? TONE_LABELS[span.tone]({}, { locale });
  const endTime = open ? m.ui_content_now_2({}, { locale }) : formatLaneClock(toMs, locale);
  const timeRange = m.ui_content_time_range(
    { fullFrom: formatLaneClock(fromMs, locale), fullTo: endTime },
    { locale }
  );
  const detail = span.note || title;
  const box = spanBox(span, a, b, totalBreaks, slot);
  const glyph = SPAN_GLYPH[span.tone];
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <button
            {...span.attributes}
            aria-label={span.ariaLabel ?? `${laneTitle}: ${title}`}
            aria-pressed={inspected}
            className={cn(
              "absolute top-1 bottom-2.5 flex items-center overflow-hidden rounded-xs border px-1.5 text-micro font-medium outline-none focus-visible:shadow-focus-ring",
              LANE_SPAN_SURFACE[span.tone],
              LANE_SPAN_INK[span.tone],
              span.endUnknown && "rounded-r-none border-r-0 border-dotted bg-transparent",
              inspected && "border-fg-strong shadow-focus-ring"
            )}
            data-end-unknown={span.endUnknown ? "true" : undefined}
            data-open={open ? "true" : undefined}
            data-slot="lane-chart-span"
            data-tone={span.tone}
            onClick={() =>
              onInspect({
                id: span.id,
                laneTitle,
                label: title,
                detail: `${detail} · ${timeRange}`,
              })
            }
            style={box}
            type="button"
          />
        }
      >
        {glyph ? (
          <StateGlyph
            aria-hidden="true"
            className="me-1 shrink-0"
            size="sm"
            state={glyph}
            still={glyph !== "running"}
          />
        ) : null}
        {!span.endUnknown && !(slot && slot.count > 1) && labelFits(span, a, b) ? (
          <span className="min-w-0 truncate whitespace-nowrap">{span.label}</span>
        ) : null}
      </TooltipTrigger>
      <TooltipContent className="max-w-64 wrap-anywhere whitespace-normal">
        {span.note ? `${title}: ${span.note}` : `${title} (${timeRange})`}
      </TooltipContent>
    </Tooltip>
  );
}
