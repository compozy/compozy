import { isRecord } from "../internal/records";
import type { AgentEventPayload } from "../messages/event-payloads";

const RESTART_INTERRUPTED = "session.restart_interrupted";
const RESTART_RESUMED = "session.restart_resumed";
const RESTART_SKIPPED = "session.restart_skipped";

/** `session.restart_attempt` is a checkpoint of the daemon and has no line. */
const RESTART_LINES: ReadonlySet<string> = new Set([
  RESTART_INTERRUPTED,
  RESTART_RESUMED,
  RESTART_SKIPPED,
]);

/** True for an event that tells the reader what a restart did to a turn. */
export function isRestartEvent(event: AgentEventPayload): boolean {
  return RESTART_LINES.has(event.type);
}

/** What the events of one interrupted turn say together. */
export interface RestartRecord {
  turnId: string | null;
  /** When the turn stopped, or null when no event has a time. */
  interruptedAtMs: number | null;
  interrupted: boolean;
  outcome: "continued" | "skipped" | null;
}

function instant(value: unknown): number | null {
  const ms = typeof value === "string" ? Date.parse(value) : Number.NaN;
  return Number.isFinite(ms) && ms > 0 ? ms : null;
}

/**
 * Reads the events of one turn in their order. The last outcome wins, because a turn that the
 * daemon skipped can continue later.
 */
export function restartRecord(events: readonly AgentEventPayload[]): RestartRecord | null {
  const restarts = events.filter(isRestartEvent);
  const first = restarts[0];
  if (!first) return null;
  let outcome: RestartRecord["outcome"] = null;
  let interruptedAtMs: number | null = null;
  for (const { type, raw } of restarts) {
    if (type === RESTART_RESUMED) outcome = "continued";
    if (type === RESTART_SKIPPED) outcome = "skipped";
    interruptedAtMs ??= isRecord(raw) ? instant(raw.interrupted_at) : null;
  }
  return {
    turnId: first.turn_id ?? null,
    interruptedAtMs: interruptedAtMs ?? instant(first.timestamp),
    interrupted: restarts.some(event => event.type === RESTART_INTERRUPTED),
    outcome,
  };
}
