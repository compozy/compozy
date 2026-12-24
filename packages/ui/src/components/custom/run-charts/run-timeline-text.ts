import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/ui_run_charts";

import type { LaneFacts, PlacedEdge, PlacedSpan, RunSpanState } from "./run-timeline-model";
import { formatChartClock, formatChartLength } from "./shared/format";

const STATE_WORD = {
  work: m.ui_run_charts_state_work,
  wait: m.ui_run_charts_state_wait,
  attention: m.ui_run_charts_state_attention,
  failed: m.ui_run_charts_state_failed,
} satisfies Record<RunSpanState, unknown>;

export function spanStateWord(state: RunSpanState, locale: Locale): string {
  return STATE_WORD[state]({}, { locale });
}

/**
 * The accessible name of a period: lane, state, label, start and length. An open period has no length
 * here, so its name stays the same while the clock moves. Its card tells the length until now.
 */
export function describeSpan(item: PlacedSpan, open: boolean, locale: Locale): string {
  const word = spanStateWord(item.span.state, locale);
  const input = {
    lane: item.lane.title,
    what: item.span.label ? `${word}, ${item.span.label}` : word,
    start: formatChartClock(item.from, locale),
  };
  if (open) return m.ui_run_charts_span_name_open(input, { locale });
  const length = formatChartLength((item.to ?? item.from) - item.from, locale);
  return m.ui_run_charts_span_name({ ...input, length }, { locale });
}

export function describeSpanTime(
  item: PlacedSpan,
  end: number,
  open: boolean,
  locale: Locale
): string {
  const start = formatChartClock(item.from, locale);
  const length = formatChartLength(end - item.from, locale);
  return open
    ? m.ui_run_charts_span_time_open({ start, length }, { locale })
    : m.ui_run_charts_span_time({ start, end: formatChartClock(end, locale), length }, { locale });
}

export function describeEdge({ edge, source, target }: PlacedEdge, locale: Locale): string {
  const input = {
    source: source.title,
    target: target.title,
    time: formatChartClock(edge.at, locale),
  };
  return edge.label
    ? m.ui_run_charts_edge_name_label({ ...input, label: edge.label }, { locale })
    : m.ui_run_charts_edge_name(input, { locale });
}

export interface LaneNote {
  text: string;
  tone: "live" | "attention" | "quiet";
}

/** What a lane does at the moment, or how long it worked. */
export function laneNote({ open, worked }: LaneFacts, locale: Locale): LaneNote {
  if (open) {
    const { state, label } = open.span;
    if (state === "attention") return { text: spanStateWord(state, locale), tone: "attention" };
    return {
      text: label ?? spanStateWord(state, locale),
      tone: state === "work" ? "live" : "quiet",
    };
  }
  if (worked <= 0) return { text: "", tone: "quiet" };
  const length = formatChartLength(worked, locale);
  return { text: m.ui_run_charts_worked({ length }, { locale }), tone: "quiet" };
}

export function needsYouText(count: number, locale: Locale): string {
  return count === 1
    ? m.ui_run_charts_needs_you_one({}, { locale })
    : m.ui_run_charts_needs_you_many({ count }, { locale });
}
