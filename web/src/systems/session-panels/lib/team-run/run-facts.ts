/** Counts and times that the views read from the work intervals. */
import type { TeamSpan, TeamTimeline } from "./types";

/** The most members that worked at the same time. The lead is not a member. */
export function mostAtOnce(run: TeamTimeline, lead?: string): number {
  const edges: { at: number; step: number }[] = [];
  for (const span of run.spans) {
    if (span.kind !== "work" || span.member === lead) continue;
    edges.push({ at: span.from, step: 1 }, { at: span.to ?? run.to, step: -1 });
  }
  // An interval that ends when another one starts does not count twice.
  edges.sort((a, b) => a.at - b.at || a.step - b.step);
  let now = 0;
  let most = 0;
  for (const edge of edges) {
    now += edge.step;
    most = Math.max(most, now);
  }
  return most;
}

export function spansOf(run: TeamTimeline | undefined, member: string): readonly TeamSpan[] {
  return run?.spans.filter(span => span.member === member) ?? [];
}

/** The length of the run until now. */
export function runLength(
  run: { startedAt?: number; endedAt?: number },
  now: number
): number | undefined {
  return run.startedAt === undefined ? undefined : (run.endedAt ?? now) - run.startedAt;
}
