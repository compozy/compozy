/** The turns of the tab with their tool calls, in the shape of the trace charts. */
import type { TraceCall, TraceRow, TraceTurn, TraceTurnKind, TraceTurnState } from "@compozy/ui";
import type { ReactNode } from "react";

import type { ActivityMoment } from "./activity-moment";
import type { ActivityPerson } from "./activity-people";
import type { TeamSpan, TeamSpanKind } from "./types";

/** The calls of one lane. The trace of its session gives them. */
export interface LaneTrace {
  /** `unavailable` tells no cause, because the reason can be a session of another workspace. */
  status: "loading" | "ready" | "unavailable" | "failed";
  /** By turn ID. */
  calls: ReadonlyMap<string, readonly TraceCall[]>;
  /** Turn with the oldest loaded call. Its earlier calls can be absent. */
  oldestTurn?: string;
  /** Older calls exist and are not loaded. */
  hasOlder: boolean;
  loadingOlder: boolean;
}

export type LaneTraces = Readonly<Record<string, LaneTrace>>;

export interface TurnTexts {
  /** Under a turn whose session the reader cannot open. */
  unavailable: string;
  /** Under a turn that is older than the loaded calls. */
  notLoaded: string;
  /** Under a turn after a failed read. */
  failed: string;
  /** Name of a turn that has no label. */
  turn: string;
}

const TURN_KIND: Record<TeamSpanKind, TraceTurnKind> = {
  work: "work",
  failed: "work",
  wait: "wait",
  needs_you: "ask",
};

/** A call as it was at `at`. A later result is not known yet. */
function callAt(call: TraceCall, at: number): TraceCall {
  if (call.end !== null && call.end <= at) return call;
  return { ...call, end: null, state: "running", error: undefined };
}

function callsAt(calls: readonly TraceCall[], { at, live }: ActivityMoment): readonly TraceCall[] {
  if (live) return calls;
  return calls.flatMap(call => (call.start <= at ? [callAt(call, at)] : []));
}

function turnState(span: TeamSpan): TraceTurnState {
  if (span.kind === "failed") return "failed";
  return span.to === null ? "running" : "done";
}

type TurnDetail = Pick<TraceTurn, "calls" | "details" | "detailsNote" | "partial">;

function detailOf(
  span: TeamSpan,
  trace: LaneTrace | undefined,
  moment: ActivityMoment,
  texts: TurnTexts
): TurnDetail {
  // Only a turn has calls. A stop is a moment without work.
  if (span.kind !== "work") return { calls: [] };
  const calls = trace?.calls.get(span.id);
  if (calls && trace?.status !== "unavailable") {
    return {
      calls: callsAt(calls, moment),
      partial: trace?.hasOlder === true && trace.oldestTurn === span.id,
    };
  }
  if (!trace || trace.status === "loading") return { calls: [], details: "loading" };
  if (trace.status === "unavailable") {
    return { calls: [], details: "unavailable", detailsNote: texts.unavailable };
  }
  if (trace.status === "failed") {
    return { calls: [], details: "unavailable", detailsNote: texts.failed };
  }
  if (trace.hasOlder) {
    return trace.loadingOlder
      ? { calls: [], details: "loading" }
      : { calls: [], details: "unavailable", detailsNote: texts.notLoaded };
  }
  return { calls: [] };
}

export function traceTurn(
  span: TeamSpan,
  trace: LaneTrace | undefined,
  moment: ActivityMoment,
  texts: TurnTexts
): TraceTurn {
  return {
    id: span.id,
    kind: TURN_KIND[span.kind],
    label: span.label || texts.turn,
    state: turnState(span),
    start: span.from,
    // A stopped member has no open work, so its bar ends at the shown moment.
    end: span.to ?? (span.kind === "failed" ? moment.at : null),
    ...detailOf(span, trace, moment, texts),
  };
}

export interface TraceRowsInput {
  people: readonly ActivityPerson[];
  moment: ActivityMoment;
  traces: LaneTraces;
  texts: TurnTexts;
  markOf: (person: ActivityPerson) => ReactNode;
}

/** One row for each participant that has a turn. */
export function traceRows({
  people,
  moment,
  traces,
  texts,
  markOf,
}: TraceRowsInput): readonly TraceRow[] {
  const byMember = new Map<string, TraceTurn[]>();
  for (const span of moment.spans) {
    const turn = traceTurn(span, traces[span.member], moment, texts);
    const turns = byMember.get(span.member);
    if (turns) turns.push(turn);
    else byMember.set(span.member, [turn]);
  }
  return people.flatMap(person => {
    const turns = byMember.get(person.id);
    if (!turns) return [];
    const last = turns.at(-1);
    return [
      {
        id: person.id,
        name: person.name,
        detail: person.task,
        mark: markOf(person),
        color: person.color,
        state: last?.state ?? "done",
        turns,
        startsClosed: true,
      },
    ];
  });
}
