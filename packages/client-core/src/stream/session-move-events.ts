/**
 * Session move events on the session stream (`_dx.md` §Hooks and events). The daemon appends
 * `session.move.*` and `session.moved` to the session's durable events, so they reach every open
 * view as `data-compozy-event` parts.
 */
import type { components } from "@compozy/client";
import { z } from "zod";

import { isRecord } from "../internal/records";

export type ComputerMoveWritersPayload = components["schemas"]["ComputerMoveWritersPayload"];

export const SESSION_MOVED_EVENT_TYPE = "session.moved";

export const SESSION_MOVE_EVENT_TYPES: ReadonlySet<string> = new Set([
  "session.move.requested",
  "session.move.committed",
  "session.move.failed",
  "session.move.writers_changed",
  SESSION_MOVED_EVENT_TYPE,
]);

const location = z.object({
  computer_id: z.string().catch(""),
  computer_name: z.string().nullish(),
  session_id: z.string().nullish(),
});

const writer = z.object({
  id: z.string(),
  kind: z.string(),
  name: z.string(),
  command: z.string().optional(),
});

// `internal/session/move_events.go`: `publishMoveTransition` sends the move fields. An agent's
// proposal (`session.move.requested` with `by: agent`) has no move yet: it carries `request_id`
// only, so it rereads the session without a patch. `session.move.writers_changed` carries the
// pending review: `writers_revision`, `current` and `confirmed`.
const moveEventSchema = z.object({
  move_id: z.string().catch(""),
  role: z.enum(["source", "target"]).catch("source"),
  phase: z.string().nullish(),
  generation: z.number().nullish(),
  worktree_disposition: z.string().nullish(),
  source: location.nullish(),
  target: location.nullish(),
  error: z.object({ code: z.string(), message: z.string() }).nullish(),
  writers_revision: z.number().nullish(),
  current: z.array(writer).nullish(),
  confirmed: z.array(writer).nullish(),
});

export interface SessionMoveLocation {
  computerId: string;
  name: string;
  sessionId: string;
}

/** One move transition read from the stream. */
export interface SessionMoveEvent {
  type: string;
  moveId: string;
  role: "source" | "target";
  phase: string | null;
  generation: number | null;
  worktreeDisposition: string | null;
  source: SessionMoveLocation | null;
  target: SessionMoveLocation | null;
  error: { code: string; message: string } | null;
  /** The pending writers review of `session.move.writers_changed`. */
  writers: ComputerMoveWritersPayload | null;
}

function locationOf(
  value: z.infer<typeof location> | null | undefined
): SessionMoveLocation | null {
  if (!value) return null;
  return {
    computerId: value.computer_id,
    name: value.computer_name?.trim() || value.computer_id,
    sessionId: value.session_id ?? "",
  };
}

/** Reads one `data-compozy-event` payload. Unreadable or unrelated events give null. */
export function parseSessionMoveEvent(data: unknown): SessionMoveEvent | null {
  if (
    !isRecord(data) ||
    typeof data.type !== "string" ||
    !SESSION_MOVE_EVENT_TYPES.has(data.type)
  ) {
    return null;
  }
  const parsed = moveEventSchema.safeParse(data.raw);
  if (!parsed.success) return null;
  const event = parsed.data;
  return {
    type: data.type,
    moveId: event.move_id,
    role: event.role,
    phase: event.phase ?? null,
    generation: event.generation ?? null,
    worktreeDisposition: event.worktree_disposition ?? null,
    source: locationOf(event.source),
    target: locationOf(event.target),
    error: event.error ?? null,
    writers:
      typeof event.writers_revision === "number"
        ? {
            revision: event.writers_revision,
            current: event.current ?? [],
            confirmed: event.confirmed ?? [],
          }
        : null,
  };
}

/** Every move event in a batch of applied transcript entries, in order. */
export function entriesSessionMoveEvents(
  entries: readonly unknown[] | undefined
): SessionMoveEvent[] {
  const events: SessionMoveEvent[] = [];
  for (const entry of entries ?? []) {
    if (!isRecord(entry) || !isRecord(entry.message) || !Array.isArray(entry.message.parts)) {
      continue;
    }
    for (const part of entry.message.parts) {
      if (!isRecord(part) || part.type !== "data-compozy-event") continue;
      const event = parseSessionMoveEvent(part.data);
      if (event) events.push(event);
    }
  }
  return events;
}
