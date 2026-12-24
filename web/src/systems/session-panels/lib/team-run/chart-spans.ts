/** The work intervals in the shape of the run charts. */
import type { RunSpanState } from "@compozy/ui";

import type { TeamSpan, TeamSpanKind } from "./types";

const SPAN_STATE: Record<TeamSpanKind, RunSpanState> = {
  work: "work",
  wait: "wait",
  needs_you: "attention",
  failed: "failed",
};

export interface TeamChartSpan {
  id: string;
  lane: string;
  state: RunSpanState;
  from: number;
  to: number | null;
  label?: string;
}

export function chartSpans(spans: readonly TeamSpan[]): readonly TeamChartSpan[] {
  return spans.map(span => ({
    id: span.id,
    lane: span.member,
    state: SPAN_STATE[span.kind],
    from: span.from,
    to: span.to,
    label: span.label,
  }));
}
