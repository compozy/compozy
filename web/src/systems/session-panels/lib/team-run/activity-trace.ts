/** The turns of the tab with their tool calls, in the shape of the trace charts. */
import type {
  TraceCall,
  TraceFilter,
  TraceRow,
  TraceTurn,
  TraceTurnKind,
  TraceTurnState,
} from "@compozy/ui";
import type { Locale } from "@compozy/i18n";
import type { ReactNode } from "react";

import type { SessionTrace } from "../session-trace";
import type { ActivityMoment } from "./activity-moment";
import type { ActivityPerson } from "./activity-people";
import { traceCalls } from "./trace-calls";
import type { TeamActivityView, TeamSpan, TeamSpanKind } from "./types";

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

const NO_CALLS: LaneTrace["calls"] = new Map();

/** What the panel knows about a session before it has its trace. */
export function laneWithoutTrace(status: Exclude<LaneTrace["status"], "ready">): LaneTrace {
  return { status, calls: NO_CALLS, hasOlder: false, loadingOlder: false };
}

export interface LaneTraceRead {
  trace: SessionTrace | undefined;
  unavailable: boolean;
  error: boolean;
  hasOlder: boolean;
  loadingOlder: boolean;
}

export function toLaneTrace(read: LaneTraceRead, locale: Locale): LaneTrace {
  if (read.unavailable) return laneWithoutTrace("unavailable");
  // Loaded calls stay when a later read fails.
  if (!read.trace) return laneWithoutTrace(read.error ? "failed" : "loading");
  const { turns } = read.trace;
  return {
    status: "ready",
    calls: new Map(turns.map(turn => [turn.turn_id, traceCalls(turn, locale)])),
    oldestTurn: turns[0]?.turn_id,
    hasOlder: read.hasOlder,
    loadingOlder: read.loadingOlder,
  };
}

/** Each time at which a loaded call starts or ends, in order. */
export function callMoments(traces: readonly (LaneTrace | undefined)[]): readonly number[] {
  const moments = new Set<number>();
  for (const trace of traces) {
    for (const calls of trace?.calls.values() ?? []) {
      for (const { start, end } of calls) {
        moments.add(start);
        if (end !== null) moments.add(end);
      }
    }
  }
  return [...moments].sort((a, b) => a - b);
}

export function callCount(trace: SessionTrace | undefined): number {
  return trace?.turns.reduce((sum, turn) => sum + turn.calls.length, 0) ?? 0;
}

/** A lane without a session has no calls to read. */
export function laneTraceOf(
  traces: LaneTraces,
  person: ActivityPerson | undefined
): LaneTrace | undefined {
  if (!person) return undefined;
  return traces[person.id] ?? (person.sessionId ? undefined : laneWithoutTrace("unavailable"));
}

export interface WantedLanesInput {
  people: readonly ActivityPerson[];
  spans: readonly TeamSpan[];
  view: TeamActivityView;
  filter: TraceFilter;
  shownLanes: readonly string[] | null;
  turn: string | null;
}

/** The lanes whose calls show: the ones on the screen, all of them for the errors, and the open turn. */
export function wantedLanes(input: WantedLanesInput): ReadonlySet<string> {
  const { people, spans, view, filter, shownLanes, turn } = input;
  const wanted = new Set<string>();
  const open = turn === null ? undefined : spans.find(span => span.id === turn);
  if (open && (view === "timeline" || view === "trace")) wanted.add(open.member);
  if (view !== "trace") return wanted;
  const all = shownLanes === null || filter === "errors";
  for (const id of all ? people.map(person => person.id) : shownLanes) wanted.add(id);
  return wanted;
}

export interface TurnTexts {
  /** Under a turn whose session the reader cannot open. */
  unavailable: string;
  /** Under a turn that is older than the loaded calls. */
  notLoaded: string;
  /** Under a turn after a failed read. */
  failed: string;
  /** Beside the name of the lead, which has no task. */
  lead: string;
  /** Name of an interval that has no label. */
  name: (span: TeamSpan) => string;
}

const TURN_KIND: Record<TeamSpanKind, TraceTurnKind> = {
  work: "work",
  failed: "work",
  wait: "wait",
  needs_you: "ask",
};

/** A call as it was at `at`. A later result is not known yet. */
function callAt(call: TraceCall, at: number, turnOver: boolean): TraceCall {
  // The end of its turn tells that a call without an end has no result to wait for.
  if (call.end === null ? turnOver : call.end <= at) return call;
  return { ...call, end: null, state: "running", error: undefined };
}

function callsAt(
  calls: readonly TraceCall[],
  { at, live }: ActivityMoment,
  turnOver: boolean
): readonly TraceCall[] {
  if (live) return calls;
  return calls.flatMap(call => (call.start <= at ? [callAt(call, at, turnOver)] : []));
}

function turnState(span: TeamSpan): TraceTurnState {
  if (span.kind === "failed" || span.failed) return "failed";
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
      calls: callsAt(calls, moment, span.to !== null),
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
    label: span.label || texts.name(span),
    state: turnState(span),
    start: span.from,
    end: span.to,
    // A stopped member has no open work, but its stop continues until the shown moment.
    holds: span.kind === "failed" && span.to === null,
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
  const lanes = new Map(people.map(person => [person.id, laneTraceOf(traces, person)]));
  for (const span of moment.spans) {
    const turn = traceTurn(span, lanes.get(span.member), moment, texts);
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
        detail: person.lead ? texts.lead : person.task,
        mark: markOf(person),
        color: person.color,
        state: last?.state ?? "done",
        turns,
        // The turns of the members say more than the ones of the lead.
        startsClosed: person.lead,
      },
    ];
  });
}
