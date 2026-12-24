/**
 * The intervals of each lane, from the entries of the program. The program sends the turns and the
 * waits. A stop and an open question come from the turns and from the state of the member.
 */
import type { TeamMark, TeamMember, TeamRun, TeamSpan, TeamSpanKind, WorkState } from "./types";

/** A shorter hole between two turns is not a wait or a stop that a reader can use. */
const SHORTEST_MS = 1_000;

/** The states that hold a member until something changes. */
const HELD_KIND: Partial<Record<WorkState, TeamSpanKind>> = {
  waiting: "wait",
  needs_you: "needs_you",
  failed: "failed",
};

function byLane<T extends { member: string }>(items: readonly T[]): ReadonlyMap<string, T[]> {
  const lanes = new Map<string, T[]>();
  for (const item of items) {
    const lane = lanes.get(item.member);
    if (lane) lane.push(item);
    else lanes.set(item.member, [item]);
  }
  return lanes;
}

function endOf(span: TeamSpan): number {
  return span.to ?? Number.POSITIVE_INFINITY;
}

/** The program has no name for a turn. The last message that the member sent in it tells its result. */
function namedTurn(turn: TeamSpan, sent: readonly TeamMark[]): TeamSpan {
  if (turn.label) return turn;
  const last = sent.findLast(mark => mark.at >= turn.from && mark.at <= endOf(turn));
  return last?.headline ? { ...turn, label: last.headline } : turn;
}

/** A member can work while a wait is open, so the wait shows only between its turns. */
function withoutWork(wait: TeamSpan, turns: readonly TeamSpan[]): readonly TeamSpan[] {
  const parts: TeamSpan[] = [];
  const end = endOf(wait);
  let from = wait.from;
  const add = (to: number | null) => {
    if (to !== null && to - from < SHORTEST_MS) return;
    const id = parts.length === 0 ? wait.id : `${wait.id}/${parts.length + 1}`;
    parts.push({ ...wait, id, from, to });
  };
  for (const turn of turns) {
    if (endOf(turn) <= from) continue;
    if (turn.from >= end) break;
    if (turn.from > from) add(turn.from);
    from = Math.max(from, endOf(turn));
  }
  if (from < end) add(wait.to);
  return parts;
}

/** A turn that failed leaves the member stopped until its next turn. */
function stopsBetween(turns: readonly TeamSpan[]): readonly TeamSpan[] {
  return turns.flatMap((turn, index): readonly TeamSpan[] => {
    const next = turns[index + 1];
    if (!turn.failed || turn.to === null || !next || next.from - turn.to < SHORTEST_MS) return [];
    return [
      { id: `${turn.id}/stop`, member: turn.member, from: turn.to, to: next.from, kind: "failed" },
    ];
  });
}

/** What holds the member now, when the entries do not have it. */
function openState(
  run: TeamRun,
  member: TeamMember,
  spans: readonly TeamSpan[]
): readonly TeamSpan[] {
  const kind = HELD_KIND[member.state];
  if (!kind || spans.some(span => span.kind === kind && span.to === null)) return [];
  const asked =
    kind === "needs_you"
      ? run.attention.find(item => item.code === "question" && item.member === member.name)?.since
      : undefined;
  const since = asked ?? member.since;
  // An open turn of a member that asks has no end. The question starts inside it.
  const worked = spans.map(span => span.to ?? span.from);
  const from = Math.max(since ?? 0, ...worked);
  if (from === 0) return [];
  return [{ id: `${member.name}/${kind}`, member: member.name, from, to: null, kind }];
}

/** In time order. A question that starts with its turn comes after it. */
export function laneIntervals(
  run: TeamRun,
  spans: readonly TeamSpan[],
  marks: readonly TeamMark[]
): readonly TeamSpan[] {
  const sent = byLane(marks);
  const intervals: TeamSpan[] = [];
  for (const [name, lane] of byLane(spans)) {
    const turns = lane.filter(span => span.kind === "work");
    const named = turns.map(turn => namedTurn(turn, sent.get(name) ?? []));
    const held = lane.flatMap(span => {
      if (span.kind === "work") return [];
      return span.kind === "wait" ? withoutWork(span, turns) : [span];
    });
    intervals.push(...named, ...held, ...stopsBetween(turns));
  }
  if (run.state === "open") {
    const known = byLane(intervals);
    for (const member of run.members) {
      intervals.push(...openState(run, member, known.get(member.name) ?? []));
    }
  }
  return intervals.sort((a, b) => a.from - b.from);
}
