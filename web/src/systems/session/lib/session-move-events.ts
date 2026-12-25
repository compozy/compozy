/**
 * Applies session move events (`@compozy/client-core` parses them from the session stream) to the
 * cached session payload at once, so a sealed copy drops its write controls in the next render
 * (UT-065, US-005.EC-4), then rereads the session for the full record.
 */
import type { SessionMoveEvent } from "@compozy/client-core";
import type { QueryClient } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";
import { rereadWithoutAbort } from "@/lib/reread-without-abort";

import type { ComputerMovePayload, SessionPayload } from "../types";
import { sessionKeys } from "./query-keys";
import { sessionMoveKeys } from "./session-move-query-options";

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
  // Each event arrives here once. A session read that started before it can answer with the state
  // before the move, so one more read follows that read.
  void rereadWithoutAbort(queryClient, { queryKey: keys.byIdRoot(sessionId) });
  void rereadWithoutAbort(queryClient, { queryKey: keys.detail(workspaceId, sessionId) });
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
