import { isRecord } from "../internal/records";
import type { AgentEventPayload } from "../messages/event-payloads";
import { isAgentEventPayload } from "../messages/message-parts";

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

/** True for the event that opens the record of an interrupted turn. */
export function isRestartInterruption(event: AgentEventPayload): boolean {
  return event.type === RESTART_INTERRUPTED;
}

/** How an interrupted turn ended. */
type RestartOutcome = "continued" | "skipped";

/** What the events of one interrupted turn say together. */
export interface RestartRecord {
  turnId: string | null;
  /** When the turn stopped, or null when no event has a time. */
  interruptedAtMs: number | null;
  interrupted: boolean;
  outcome: RestartOutcome | null;
}

function instant(value: unknown): number | null {
  const ms = typeof value === "string" ? Date.parse(value) : Number.NaN;
  return Number.isFinite(ms) && ms > 0 ? ms : null;
}

function outcomeOf({ type }: AgentEventPayload): RestartOutcome | null {
  if (type === RESTART_RESUMED) return "continued";
  return type === RESTART_SKIPPED ? "skipped" : null;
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
  for (const event of restarts) {
    outcome = outcomeOf(event) ?? outcome;
    interruptedAtMs ??= isRecord(event.raw) ? instant(event.raw.interrupted_at) : null;
  }
  return {
    turnId: first.turn_id ?? null,
    interruptedAtMs: interruptedAtMs ?? instant(first.timestamp),
    interrupted: restarts.some(isRestartInterruption),
    outcome,
  };
}

export type RestartOutcomes = ReadonlyMap<string, RestartOutcome>;

const NO_OUTCOMES: RestartOutcomes = new Map();
const outcomesByContent = new WeakMap<
  readonly unknown[],
  readonly (readonly [turnId: string, outcome: RestartOutcome])[]
>();

function contentOutcomes(content: readonly unknown[]) {
  const cached = outcomesByContent.get(content);
  if (cached) return cached;
  const outcomes = content.flatMap(part => {
    if (!isRecord(part)) return [];
    const isEvent =
      part.type === "data-compozy-event" || (part.type === "data" && part.name === "compozy-event");
    if (!isEvent || !isAgentEventPayload(part.data) || !part.data.turn_id) return [];
    const outcome = outcomeOf(part.data);
    return outcome ? [[part.data.turn_id, outcome] as const] : [];
  });
  outcomesByContent.set(content, outcomes);
  return outcomes;
}

/**
 * How each interrupted turn of the loaded thread ended. The daemon records the outcome after the
 * next turn starts, so the projected message with the outcome is not the one with the interruption.
 */
export function restartOutcomes(
  messages: readonly { role?: string; content?: unknown }[]
): RestartOutcomes {
  const outcomes = new Map<string, RestartOutcome>();
  for (const { role, content } of messages) {
    if (role !== "assistant" || !Array.isArray(content)) continue;
    for (const [turnId, outcome] of contentOutcomes(content)) outcomes.set(turnId, outcome);
  }
  return outcomes.size === 0 ? NO_OUTCOMES : outcomes;
}
