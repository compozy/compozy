import { hashKey, useQuery } from "@tanstack/react-query";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { isRemoteComputerId } from "@/lib/computer-scope";
import { useProfileReadScopeParams } from "@/systems/profiles";
// Deep imports avoid a session barrel cycle through the window.
import {
  useSessionDeletedByOperator,
  useSessionDeletionPending,
} from "@/systems/session/hooks/use-session-actions";
import { sessionScopedDetailOptions } from "@/systems/session/lib/query-options";

import type { PanelScope } from "../adapters/session-panels-api";
import { panelBoundSession, type PanelBoundSession } from "../lib/panel-bound-session";
import { useVerifiedPanelSession } from "./use-panel-bound-session";

/**
 * Read the member on the panel's computer. A local read matches the owner against the active
 * profile. A remote computer has its own profiles, so its read needs the owner profile.
 */
function useMemberReadScope(sessionId: string, scope: PanelScope) {
  const computerId = useCurrentComputerId(scope.computerId);
  const params = useProfileReadScopeParams();
  const remote = isRemoteComputerId(computerId);
  const activeProfile = !remote && "profile" in params ? params.profile : undefined;
  const profile = remote ? scope.profile : scope.profile || activeProfile;
  const pending = useSessionDeletionPending(sessionId, computerId);
  const deleted = useSessionDeletedByOperator(sessionId, computerId);
  const enabled = Boolean(
    profile && (!activeProfile || activeProfile === profile) && !pending && !deleted
  );
  return { computerId, profile, enabled, deleted };
}

/** Revalidate on entry. A list's cached data alone cannot authorize a transcript read. */
export function useInspectedMember(sessionId: string, scope: PanelScope): PanelBoundSession {
  const { computerId, profile, enabled, deleted } = useMemberReadScope(sessionId, scope);
  const options = sessionScopedDetailOptions(
    sessionId,
    { profile: profile ?? "" },
    { computerId, enabled }
  );
  const verified = useVerifiedPanelSession(
    enabled ? hashKey(options.queryKey) : undefined,
    scope.workspaceId,
    sessionId,
    profile,
    computerId
  );
  const read = useQuery({ ...options, refetchOnMount: "always" });
  if (deleted) return { kind: "deleted" };
  if (!enabled || read.fetchStatus === "paused") return { kind: "unavailable" };
  if (!read.isFetchedAfterMount) return { kind: "loading" };
  const bound = panelBoundSession(read, scope.workspaceId, sessionId, verified);
  if (bound.kind !== "live") return bound;
  if (verified !== bound.session) return { kind: read.isFetching ? "loading" : "unavailable" };
  return bound;
}
