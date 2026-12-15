/**
 * Session move events on the session stream (`_dx.md` §Hooks and events). The daemon appends
 * `session.move.*` and `session.moved` to the session's durable events, so they reach every open
 * window as `data-compozy-event` parts. A window applies the move to its cached session payload at
 * once, so a sealed copy drops its write controls in the next render (UT-065, US-005.EC-4), then
 * rereads the session for the full record.
 */
import type { QueryClient } from "@tanstack/react-query";
import { z } from "zod";

import type { ComputerId } from "@/lib/computer-scope";

import type { ComputerMovePayload, ComputerMoveWritersPayload, SessionPayload } from "../types";
import { sessionKeys } from "./query-keys";
import { sessionMoveKeys } from "./session-move-query-options";

export const SESSION_MOVE_EVENT_TYPES: ReadonlySet<string> = new Set([
  "session.move.requested",
  "session.move.committed",
  "session.move.failed",
  "session.move.writers_changed",
  "session.moved",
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

/** One move transition read from the stream. */
export interface SessionMoveEvent {
  type: string;
  moveId: string;
  role: "source" | "target";
  phase: string | null;
  generation: number | null;
  worktreeDisposition: string | null;
  source: { computerId: string; name: string; sessionId: string } | null;
  target: { computerId: string; name: string; sessionId: string } | null;
  error: { code: string; message: string } | null;
  /** The pending writers review of `session.move.writers_changed`. */
  writers: ComputerMoveWritersPayload | null;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function locationOf(value: z.infer<typeof location> | null | undefined) {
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

/** The phase a transition leaves the hop in, by the side this session plays. */
function phaseAfter(event: SessionMoveEvent): string | null {
  switch (event.type) {
    case "session.moved":
      return event.role === "target" ? "active" : "moved";
    case "session.move.committed":
      return "committed";
    case "session.move.failed":
      return "aborted";
    case "session.move.writers_changed":
      return "pending";
    default:
      return event.phase;
  }
}

function party(
  value: SessionMoveEvent["source"],
  previous: ComputerMovePayload["source"] | undefined
): ComputerMovePayload["source"] {
  return {
    computer_id: value?.computerId || previous?.computer_id || "",
    computer_name: value?.name || previous?.computer_name || "",
    session_id: value?.sessionId || previous?.session_id || "",
  };
}

/**
 * The session payload after one move event. The patch carries only what the event states; the
 * reread that follows brings the rest (retention, worktree reason).
 */
export function applySessionMoveEvent(
  session: SessionPayload,
  event: SessionMoveEvent,
  at: string = new Date().toISOString()
): SessionPayload {
  const phase = phaseAfter(event);
  if (!phase || event.moveId === "") return session;
  const previous = session.computer_move?.move_id === event.moveId ? session.computer_move : null;
  const disposition = event.worktreeDisposition ?? previous?.worktree?.disposition ?? null;
  const move: ComputerMovePayload = {
    ...previous,
    move_id: event.moveId,
    role: event.role,
    phase,
    generation: event.generation ?? previous?.generation ?? 1,
    source: party(event.source, previous?.source),
    target: party(event.target, previous?.target),
    worktree: disposition ? { ...previous?.worktree, disposition } : (previous?.worktree ?? null),
    error: event.error ? { ...event.error } : (previous?.error ?? null),
    ...(event.writers ? { pending_reason: "writers_changed", writers: event.writers } : {}),
    updated_at: at,
  };
  const archived = event.role === "source" && phase === "moved";
  return {
    ...session,
    computer_move: move,
    ...(archived && session.archived_at === null ? { archived_at: at, state: "stopped" } : {}),
  };
}

/**
 * Writes the move events into every cached read of this session on this computer (the detail
 * read and each profile lens), then rereads the session, the catalogs that list it and every
 * resolved move chain.
 */
export function applySessionMoveEventsToCache(
  queryClient: QueryClient,
  workspaceId: string,
  sessionId: string,
  events: readonly SessionMoveEvent[],
  computerId?: ComputerId
): void {
  if (events.length === 0) return;
  const keys = sessionKeys.forComputer(computerId);
  const at = new Date().toISOString();
  const patch = (existing: SessionPayload | undefined) =>
    existing
      ? events.reduce((next, event) => applySessionMoveEvent(next, event, at), existing)
      : existing;
  const lensRoot = keys.byIdRoot(sessionId);
  queryClient.setQueryData<SessionPayload>(keys.detail(workspaceId, sessionId), patch);
  // Profile lenses hold the session payload; the descendants read under the same root does not.
  queryClient.setQueriesData<SessionPayload>(
    { queryKey: lensRoot, predicate: query => query.queryKey.length === lensRoot.length + 1 },
    patch
  );
  void queryClient.invalidateQueries(
    { queryKey: keys.byIdRoot(sessionId) },
    { cancelRefetch: false }
  );
  void queryClient.invalidateQueries(
    { queryKey: keys.detail(workspaceId, sessionId) },
    { cancelRefetch: false }
  );
  void queryClient.invalidateQueries(
    { queryKey: keys.workspaceLists(workspaceId) },
    { cancelRefetch: false }
  );
  void queryClient.invalidateQueries(
    { queryKey: keys.workspaceLists("") },
    { cancelRefetch: false }
  );
  // A hop anywhere can extend the chain an open moved copy resolved (C2): every banner rereads.
  void queryClient.invalidateQueries(
    { queryKey: sessionMoveKeys.chains() },
    { cancelRefetch: false }
  );
}
