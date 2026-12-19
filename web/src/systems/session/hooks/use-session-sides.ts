import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useQuery } from "@tanstack/react-query";

import type { SessionSideItem } from "../adapters/session-side-api";
import { closedSideChats, openSideChats } from "../lib/session-side";
import { sideChatNeedsYou, sideChatRunning } from "../lib/session-side-signal";
import { sessionSidesOptions } from "../lib/session-side-query-options";

const NO_SIDES: SessionSideItem[] = [];

export type SessionSidesClosedStatus = "loading" | "error" | "ready";

/** A list read once stays on screen through a failed reread; a failed first read is an error. */
function closedStatus(query: { data?: unknown; isError: boolean }): SessionSidesClosedStatus {
  if (query.data !== undefined) return "ready";
  return query.isError ? "error" : "loading";
}

export interface SessionSidesModel {
  /** Open side chats, newest first (the switcher order). */
  sides: SessionSideItem[];
  /** Closed side chats, newest first; read only while `closed` is enabled. */
  closed: SessionSideItem[];
  /** The closed list's read: a failure is not an empty list, and Retry rereads it. */
  closedStatus: SessionSidesClosedStatus;
  refetchClosed: () => void;
  /** Any open side chat, or one of its subagents, waits on you (the head toggle's dot). */
  attention: boolean;
  /** Open side chats that answer or whose subagents work. */
  runningCount: number;
  isLoading: boolean;
  isError: boolean;
  /** A list has been read at least once: `sides` is authoritative, not a placeholder. */
  loaded: boolean;
  /** When the last successful read landed (0 before any): each one settles the panel's view. */
  listedAt: number;
  refetch: () => void;
}

/**
 * One session's side chats (`GET …/sides`). The catalog stream invalidates every side list of a
 * parent on `session_side_changed`, so every window showing that session rereads the same list.
 * The closed list (`archived=true`) reads only while the Closed popover needs it (`_uiux.md` S4).
 */
export function useSessionSides(
  workspaceId: string,
  sessionId: string,
  options: { enabled?: boolean; closed?: boolean } = {}
): SessionSidesModel {
  const computerId = useCurrentComputerId();
  const enabled = options.enabled ?? true;
  const query = useQuery(sessionSidesOptions(workspaceId, sessionId, { enabled, computerId }));
  const archived = useQuery(
    sessionSidesOptions(workspaceId, sessionId, {
      archived: true,
      enabled: enabled && options.closed === true,
      computerId,
    })
  );
  const sides = openSideChats(query.data ?? NO_SIDES);
  return {
    sides,
    closed: closedSideChats(archived.data ?? NO_SIDES),
    closedStatus: closedStatus(archived),
    refetchClosed: () => {
      void archived.refetch();
    },
    attention: sides.some(sideChatNeedsYou),
    runningCount: sides.filter(sideChatRunning).length,
    isLoading: query.isPending && query.fetchStatus !== "idle",
    isError: query.isError,
    loaded: query.data !== undefined,
    listedAt: query.isSuccess ? query.dataUpdatedAt : 0,
    refetch: () => {
      void query.refetch();
    },
  };
}

/** Whether a session has any side chat, closed ones included (the delete confirmation line). */
export function useSessionHasSideChats(
  workspaceId: string,
  sessionId: string,
  options: { enabled?: boolean } = {}
): boolean {
  const computerId = useCurrentComputerId();
  const query = useQuery(
    sessionSidesOptions(workspaceId, sessionId, { ...options, archived: true, computerId })
  );
  return (query.data?.length ?? 0) > 0;
}
