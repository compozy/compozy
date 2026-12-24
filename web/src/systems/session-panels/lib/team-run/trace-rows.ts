/** The turns of one session in the shape of the trace charts. */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/swarm_team";
import type { TraceRow, TraceTurn, TraceTurnState } from "@compozy/ui";
import type { ReactNode } from "react";

import type { SessionTrace, SessionTraceTurn } from "../session-trace";
import { formatTeamClock } from "./format";
import { spansOf } from "./run-facts";
import { traceCalls } from "./trace-calls";
import { memberIntervals } from "./team-moment";
import type { TeamMember, TeamRun, TeamSpan } from "./types";
import { workStateWord } from "./work-state";

const STOPPED_REASONS: ReadonlySet<string> = new Set(["interrupted", "cancelled", "canceled"]);

function turnState(turn: SessionTraceTurn): TraceTurnState {
  if (!turn.ended_at) return "running";
  if (turn.end_reason === "error") return "failed";
  return turn.end_reason && STOPPED_REASONS.has(turn.end_reason) ? "stopped" : "done";
}

export interface TraceRowInput {
  member: Pick<TeamMember, "name" | "task">;
  trace: SessionTrace;
  /** The intervals of the member. They name the turns and add the waits between them. */
  spans: readonly TeamSpan[];
  /** CSS color of the group. */
  color: string;
  mark?: ReactNode;
  now: number;
}

function waitTurn(span: TeamSpan, now: number, locale: Locale): TraceTurn {
  const asks = span.kind === "needs_you";
  return {
    id: `wait:${span.id}`,
    kind: asks ? "ask" : "wait",
    label: span.label || workStateWord(asks ? "needs_you" : "waiting", locale),
    state: span.to === null || span.to > now ? "running" : "done",
    start: span.from,
    end: span.to,
    calls: [],
  };
}

/** One row with the loaded turns of the member and its waits, in time order. */
export function traceRow(
  { member, trace, spans, color, mark, now }: TraceRowInput,
  locale: Locale
): TraceRow {
  const turns = trace.turns.map((turn, index): TraceTurn => {
    const start = Date.parse(turn.started_at);
    const label = spans.find(span => span.kind === "work" && span.id === turn.turn_id)?.label;
    return {
      id: turn.turn_id,
      kind: "work",
      label: label || m.swarm_team_turn({ time: formatTeamClock(start, locale) }, { locale }),
      state: turnState(turn),
      start,
      end: turn.ended_at ? Date.parse(turn.ended_at) : null,
      calls: traceCalls(turn, locale),
      partial: index === 0 && trace.nextBefore !== undefined,
    };
  });
  const from = turns[0]?.start ?? now;
  // A wait before the loaded turns shows with the turns around it, when they load.
  const waits = spans.flatMap(span =>
    (span.kind === "wait" || span.kind === "needs_you") && span.from >= from
      ? [waitTurn(span, now, locale)]
      : []
  );
  const all = [...turns, ...waits].sort((left, right) => left.start - right.start);
  return {
    id: member.name,
    name: member.name,
    detail: member.task,
    mark,
    color,
    state: all.at(-1)?.state ?? "done",
    turns: all,
  };
}

/** The work intervals of Activity have the ID of their turn. The other tabs know the waits. */
export function memberSpans(run: TeamRun, member: TeamMember): readonly TeamSpan[] {
  const team = run.team?.run ?? run.overview?.run ?? run.activity?.timeline;
  return [
    ...spansOf(run.activity?.timeline, member.name).filter(span => span.kind === "work"),
    ...memberIntervals(run, team, member).filter(span => span.kind !== "work"),
  ];
}
