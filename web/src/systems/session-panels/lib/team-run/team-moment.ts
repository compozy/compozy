/** What each member did at one moment of the run. */
import { spansOf } from "./run-facts";
import type { TeamMember, TeamRun, TeamSpan, TeamSpanKind, TeamTimeline, WorkState } from "./types";
import { isOver } from "./work-state";

const KIND_STATE: Record<TeamSpanKind, WorkState> = {
  work: "working",
  wait: "waiting",
  needs_you: "needs_you",
  failed: "failed",
};

/** The states that stop the work of a member until something changes. */
export const HELD_KIND: Partial<Record<WorkState, TeamSpanKind>> = {
  waiting: "wait",
  needs_you: "needs_you",
  failed: "failed",
};

/**
 * The intervals of one member. The summary of the run has only its work, so the state of the member
 * adds the wait or the stop that is open now.
 */
export function memberIntervals(
  run: TeamRun,
  timeline: TeamTimeline | undefined,
  member: TeamMember
): readonly TeamSpan[] {
  const spans = spansOf(timeline, member.name);
  const kind = HELD_KIND[member.state];
  if (!kind || member.since === undefined || run.state === "finished") return spans;
  if (spans.some(span => span.kind === kind && span.to === null)) return spans;
  const worked = spans.map(span => span.to ?? span.from);
  const from = Math.max(member.since, ...worked);
  return [...spans, { id: `${member.name}:${kind}`, member: member.name, from, to: null, kind }];
}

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
