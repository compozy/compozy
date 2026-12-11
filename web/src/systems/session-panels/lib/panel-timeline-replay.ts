import type { LaneChartSpan } from "@compozy/ui";

const clock = new Intl.DateTimeFormat(undefined, {
  hour: "2-digit",
  minute: "2-digit",
  second: "2-digit",
  hourCycle: "h23",
});

export function replayClock(at: number): string {
  return clock.format(at);
}

/** Count concurrent spans, treating adjacent intervals as a handoff, never an overlap. */
export function replayConcurrency(spans: readonly LaneChartSpan[], from: number, cursor: number) {
  const changes = new Map<number, number>();
  for (const span of spans) {
    const start = Math.max(from, Date.parse(span.from));
    const end = Date.parse(span.to);
    if (start > cursor || (!span.open && end <= start)) continue;
    changes.set(start, (changes.get(start) ?? 0) + 1);
    if (!span.open && end <= cursor) changes.set(end, (changes.get(end) ?? 0) - 1);
  }
  let active = 0;
  let peak = 0;
  const points = [...changes]
    .sort(([a], [b]) => a - b)
    .map(([at, delta]) => {
      active += delta;
      peak = Math.max(peak, active);
      return { at, active };
    });
  return { points, active, peak };
}
