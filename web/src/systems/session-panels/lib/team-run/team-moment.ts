/** What each member did at one moment of the run. */
import type { TeamMember, TeamSpan, TeamSpanKind, TeamTimeline, WorkState } from "./types";
import { isOver } from "./work-state";

const KIND_STATE: Record<TeamSpanKind, WorkState> = {
  work: "working",
  wait: "waiting",
  needs_you: "needs_you",
  failed: "failed",
};

export interface TeamMoment {
  state: WorkState;
  /** The words of the interval, when the program has them. */
  line?: string;
  /** Start of the state. */
  since?: number;
}

/** The interval that holds the moment. A wait that covers a turn does not hide the turn. */
function spanAt(spans: readonly TeamSpan[], at: number): TeamSpan | undefined {
  const open = spans.filter(span => span.from <= at && (span.to === null || at < span.to));
  return open.find(span => span.kind === "work") ?? open.at(-1);
}

/** `spans` are the intervals of this member. */
export function memberMoment(
  member: TeamMember,
  spans: readonly TeamSpan[],
  at: number
): TeamMoment {
  const span = spanAt(spans, at);
  if (span) return { state: KIND_STATE[span.kind], line: span.label, since: span.from };
  const started = spans.some(item => item.from <= at);
  if (!started) return { state: "ready" };
  const later = spans.some(item => item.from > at);
  const ended = Math.max(...spans.map(item => (item.from <= at ? (item.to ?? at) : 0)));
  return { state: !later && isOver(member) ? member.state : "idle", since: ended };
}

/** Members at work at one moment. The lead is not a member. */
export function workingAt(run: TeamTimeline, at: number, lead?: string): readonly string[] {
  const names = new Set<string>();
  for (const span of run.spans) {
    if (span.kind !== "work" || span.member === lead) continue;
    if (span.from <= at && (span.to === null || at < span.to)) names.add(span.member);
  }
  return [...names];
}

/** The sum of the work intervals. */
export function workLength(spans: readonly TeamSpan[], now: number): number {
  return spans.reduce(
    (sum, span) => (span.kind === "work" ? sum + ((span.to ?? now) - span.from) : sum),
    0
  );
}
