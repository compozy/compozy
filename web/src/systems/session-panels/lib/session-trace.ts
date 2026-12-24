import type { SessionTracePage } from "../adapters/session-trace-api";

export type SessionTraceTurn = SessionTracePage["turns"][number];
export type SessionTraceCall = SessionTraceTurn["calls"][number];
export type SessionTraceStatus = SessionTraceCall["status"];

/** All loaded pages of one session trace. Turns and calls are in sequence order. */
export interface SessionTrace {
  turns: readonly SessionTraceTurn[];
  /** Cursor of the next older page. It is absent when no older call exists. */
  nextBefore?: string;
  /** Cursor of the next changes. */
  nextAfter?: string;
}

/** Starts a trace from the newest page. */
export function sessionTraceFromPage(page: SessionTracePage): SessionTrace {
  return { turns: page.turns, nextBefore: page.next_before, nextAfter: page.next_after };
}

/** Adds an older page. An answer to a cursor that the trace no longer has is ignored. */
export function mergeOlderTracePage(
  trace: SessionTrace,
  page: SessionTracePage,
  requestedBefore: string
): SessionTrace {
  if (page.reset) return sessionTraceFromPage(page);
  if (trace.nextBefore !== requestedBefore) return trace;
  return { ...trace, turns: mergeTurns(trace.turns, page.turns), nextBefore: page.next_before };
}

/** Adds changes. An answer to a cursor that the trace no longer has is ignored. */
export function mergeTraceChanges(
  trace: SessionTrace,
  page: SessionTracePage,
  requestedAfter: string
): SessionTrace {
  if (page.reset) return sessionTraceFromPage(page);
  if (trace.nextAfter !== requestedAfter) return trace;
  return { ...trace, turns: mergeTurns(trace.turns, page.turns), nextAfter: page.next_after };
}

function mergeTurns(
  current: readonly SessionTraceTurn[],
  incoming: readonly SessionTraceTurn[]
): readonly SessionTraceTurn[] {
  if (incoming.length === 0) return current;
  const turns = new Map(current.map(turn => [turn.turn_id, turn]));
  for (const turn of incoming) {
    const known = turns.get(turn.turn_id);
    turns.set(
      turn.turn_id,
      known ? { ...newest(known, turn), calls: mergeCalls(known.calls, turn.calls) } : turn
    );
  }
  return [...turns.values()].sort(bySequence);
}

function mergeCalls(current: SessionTraceCall[], incoming: SessionTraceCall[]): SessionTraceCall[] {
  if (incoming.length === 0) return current;
  const calls = new Map(current.map(call => [call.id, call]));
  for (const call of incoming) {
    const known = calls.get(call.id);
    calls.set(call.id, known ? newest(known, call) : call);
  }
  return [...calls.values()].sort(bySequence);
}

/** A late page can have an old state, so the higher changed sequence always wins. */
function newest<T extends { changed_sequence: number }>(known: T, incoming: T): T {
  return incoming.changed_sequence > known.changed_sequence ? incoming : known;
}

function bySequence(left: { sequence: number }, right: { sequence: number }): number {
  return left.sequence - right.sequence;
}
