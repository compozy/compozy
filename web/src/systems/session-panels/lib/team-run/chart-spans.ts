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
  labelFrom?: number;
}

/** A member that asks does no work, so its open turn ends at the question. */
export function untilQuestion(spans: readonly TeamSpan[]): readonly TeamSpan[] {
  const asked = new Map<string, number>();
  for (const span of spans) {
    if (span.kind === "needs_you" && span.to === null) asked.set(span.member, span.from);
  }
  if (asked.size === 0) return spans;
  return spans.map(span => {
    const at = asked.get(span.member);
    if (span.kind !== "work" || span.to !== null || at === undefined) return span;
    return { ...span, to: Math.max(span.from, at) };
  });
}

export function chartSpans(spans: readonly TeamSpan[]): readonly TeamChartSpan[] {
  return untilQuestion(spans).map(span => ({
    id: span.id,
    lane: span.member,
    state: SPAN_STATE[span.kind],
    from: span.from,
    to: span.to,
    label: span.label,
    labelFrom: span.labelFrom,
  }));
}
