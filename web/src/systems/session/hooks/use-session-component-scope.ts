import { useQuery } from "@tanstack/react-query";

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
}

function selectProfileName(session: SessionPayload): string {
  return session.profile_name;
}

/**
 * The session scope of the transcript a component renders in. Outside a session transcript the
 * scope is not ready, and the component shows only its renderer-run actions.
 */
export function useSessionComponentScope(): SessionComponentScope {
  const render = useSessionRuntimeRenderContext();
  const computerId = useCurrentComputerId();
  const workspaceId = render?.workspaceId ?? "";
  const sessionId = render?.sessionId ?? "";
  // The detail read is already live for an open session; `select` keeps rerenders to the profile.
  const profile = useQuery({
    ...sessionDetailOptions(workspaceId, sessionId, computerId),
    select: selectProfileName,
  });
  return {
    workspaceId,
    sessionId,
    profile: profile.data ?? "",
    computerId,
    running: render?.sessionRunning === true,
    ready: sessionId !== "" && profile.isSuccess,
  };
}
