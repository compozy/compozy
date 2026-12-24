/** Words of the trace charts. Each entry is a message function, so the text follows the language. */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/ui_trace_charts";

import { formatDuration } from "../../../lib/format-time";
import { localeFormatter } from "../../../lib/locale-formatter";
import type { PillTone } from "../pill-types";
import { hasLength, spanEnd, type TraceNode } from "./trace-model";
import type { TraceCallState, TraceTurnKind } from "./trace-types";

type Message = (inputs: Record<string, never>, options: { locale: Locale }) => string;

export const TRACE_STATE_TEXT = {
  running: m.ui_trace_charts_state_running,
  done: m.ui_trace_charts_state_done,
  failed: m.ui_trace_charts_state_failed,
  stopped: m.ui_trace_charts_state_stopped,
  background: m.ui_trace_charts_state_background,
  unknown: m.ui_trace_charts_state_unknown,
} satisfies Record<TraceCallState, Message>;

export const TRACE_STATE_TONE: Record<TraceCallState, PillTone> = {
  running: "brand",
  done: "success",
  failed: "destructive",
  stopped: "neutral",
  background: "info",
  unknown: "neutral",
};

const TURN_KIND_TEXT = {
  work: m.ui_trace_charts_kind_turn,
  wait: m.ui_trace_charts_kind_wait,
  ask: m.ui_trace_charts_kind_ask,
} satisfies Record<TraceTurnKind, Message>;

const clock = localeFormatter(Intl.DateTimeFormat, {
  hour: "2-digit",
  minute: "2-digit",
  hourCycle: "h23",
});
const clockWithSeconds = localeFormatter(Intl.DateTimeFormat, {
  hour: "2-digit",
  minute: "2-digit",
  second: "2-digit",
  hourCycle: "h23",
});

export function clockText(at: number, locale: Locale, seconds = false): string {
  return (seconds ? clockWithSeconds : clock)(locale).format(at);
}

/** Length in words. A span under one second still took time, so it does not read "0s". */
export function lengthText(ms: number, locale: Locale): string {
  if (ms < 1_000) return m.ui_trace_charts_under_a_second({}, { locale });
  return formatDuration(ms, { locale });
}

export function nodeName(node: TraceNode, locale: Locale): string {
  if (node.label !== null) return node.label;
  if (node.kind === "model") return m.ui_trace_charts_model({}, { locale });
  return node.details === "loading"
    ? m.ui_trace_charts_details_loading({}, { locale })
    : m.ui_trace_charts_details_unavailable({}, { locale });
}

export function nodeKindText(node: TraceNode, locale: Locale): string {
  if (node.turnKind) return TURN_KIND_TEXT[node.turnKind]({}, { locale });
  if (node.kind === "call") return m.ui_trace_charts_kind_call({}, { locale });
  if (node.kind === "model") return m.ui_trace_charts_kind_model({}, { locale });
  return m.ui_trace_charts_kind_all_turns({}, { locale });
}

/** The words beside a bar: its length, or the reason that it has none. A note has no words here. */
export function nodeLengthText(node: TraceNode, now: number, locale: Locale): string | null {
  if (node.kind === "note") return null;
  if (hasLength(node)) return lengthText(spanEnd(node, now) - node.start, locale);
  if (node.state === "background") return m.ui_trace_charts_state_background({}, { locale });
  return m.ui_trace_charts_no_result({}, { locale });
}
