import { useQuery } from "@tanstack/react-query";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { LOCAL_COMPUTER_ID, normalizeComputerId } from "@/lib/computer-scope";
import { useProfileReadScopeParams } from "@/systems/profiles";
// Deep imports avoid a session barrel cycle through the window.
import {
  useSessionDeletedByOperator,
  useSessionDeletionPending,
} from "@/systems/session/hooks/use-session-actions";
import { sessionScopedDetailOptions } from "@/systems/session/lib/query-options";

import type { PanelScope } from "../adapters/session-panels-api";
import { panelBoundSession, type PanelBoundSession } from "../lib/panel-bound-session";

/** Match the owner against the active profile before starting a local detail read. */
function useMemberReadScope(sessionId: string, ownerProfile?: string) {
  const computerId = useCurrentComputerId();
  const params = useProfileReadScopeParams();
  const activeProfile = "profile" in params ? params.profile : undefined;
  const profile = ownerProfile || activeProfile;
  const pending = useSessionDeletionPending(sessionId, computerId);
  const deleted = useSessionDeletedByOperator(sessionId, computerId);
  const enabled = Boolean(
    profile &&
    (!activeProfile || activeProfile === profile) &&
    computerId === LOCAL_COMPUTER_ID &&
    !pending &&
    !deleted
  );
  return { computerId, profile, enabled, deleted };
}

/** Revalidate on entry. A list's cached data alone cannot authorize a transcript read. */
export function useInspectedMember(sessionId: string, scope: PanelScope): PanelBoundSession {
  const { computerId, profile, enabled, deleted } = useMemberReadScope(sessionId, scope.profile);
  const read = useQuery({
    ...sessionScopedDetailOptions(sessionId, { profile: profile ?? "" }, { computerId, enabled }),
    refetchOnMount: "always",
  });
  if (deleted) return { kind: "deleted" };
  if (!enabled || read.fetchStatus === "paused") return { kind: "unavailable" };
  if (!read.isFetchedAfterMount) return { kind: "loading" };
  const bound = panelBoundSession(read, scope.workspaceId, sessionId);
  if (bound.kind !== "live") return bound;
  const session = bound.session;
  return session.profile_name === profile && normalizeComputerId(session.computerId) === computerId
    ? bound
    : { kind: "unavailable" };
}
