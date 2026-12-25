import { useQuery } from "@tanstack/react-query";

import { useSessionThreadReadOnly } from "@/components/assistant-ui/hooks/use-session-thread-read-only";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import type { ComputerId } from "@/lib/computer-scope";

import { sessionDetailOptions } from "../lib/query-options";
import type { SessionPayload } from "../types";
import { useSessionRuntimeRenderContext } from "./use-session-runtime-render-context";

/** The session a transcript component acts on: its routes, profile, and turn state. */
export interface SessionComponentScope {
  workspaceId: string;
  sessionId: string;
  /** The session's profile; `""` until the session detail read resolves. */
  profile: string;
  computerId: ComputerId;
  /** A turn is in flight, so a sent message queues behind it. */
  running: boolean;
  /** The scope names a session and its profile, so action routes can be called. */
  ready: boolean;
  /**
   * The transcript is read-only: an inherited conversation or a subagent's activity. Its cards
   * run no action that writes to the session.
   */
  readOnly: boolean;
  /** The session can take a message: it is ready, not archived, and the transcript is writable. */
  acceptsMessages: boolean;
}

interface SessionComponentDetail {
  profile: string;
  archived: boolean;
}

function selectComponentDetail(session: SessionPayload): SessionComponentDetail {
  return { profile: session.profile_name, archived: Boolean(session.archived_at) };
}

/**
 * The session scope of the transcript a component renders in. Outside a session transcript the
 * scope is not ready, and the component shows only its renderer-run actions. A read-only
 * transcript keeps the scope of its source session for reads, but takes no message.
 */
export function useSessionComponentScope(): SessionComponentScope {
  const render = useSessionRuntimeRenderContext();
  const computerId = useCurrentComputerId();
  const readOnly = useSessionThreadReadOnly();
  const workspaceId = render?.workspaceId ?? "";
  const sessionId = render?.sessionId ?? "";
  const resolved = render?.sessionResolved === true;
  // Prefer the session metadata already held by the enclosing runtime; fall back to a
  // single non-polling detail read only in standalone renders without a runtime owner.
  const detail = useQuery({
    ...sessionDetailOptions(workspaceId, sessionId, computerId),
    select: selectComponentDetail,
    enabled: !resolved && workspaceId !== "" && sessionId !== "",
    refetchInterval: false,
  });
  const ready = sessionId !== "" && (resolved || detail.isSuccess);
  const profile = resolved ? (render?.sessionProfileName ?? "") : (detail.data?.profile ?? "");
  const archived = resolved ? render?.sessionArchived === true : detail.data?.archived === true;
  return {
    workspaceId,
    sessionId,
    profile,
    computerId,
    running: render?.sessionRunning === true,
    ready,
    readOnly,
    acceptsMessages: ready && !readOnly && !archived,
  };
}
