import { skipToken, useQuery } from "@tanstack/react-query";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { isRemoteComputerId, normalizeComputerId } from "@/lib/computer-scope";
import { useProfileReadScopeParams } from "@/systems/profiles";
// Import leaves to avoid the session window's dependency on the panel host.
import { SessionApiError } from "@/systems/session/adapters/session-api-errors";
import { fetchSessionTranscript } from "@/systems/session/adapters/session-transcript-api";
import { sessionKeys } from "@/systems/session/lib/query-keys";
import {
  isLiveSessionState,
  SESSION_LIVE_REFETCH_INTERVAL_MS,
} from "@/systems/session/lib/session-stream-liveness";
import type { SessionPayload } from "@/systems/session/types";
import { memberActivity, MEMBER_ACTIVITY_LIMIT } from "../lib/member-activity";
import { usePanelBlockHost } from "./use-panel-block-host";

function unavailable(error: unknown) {
  return error instanceof SessionApiError && [401, 403, 404, 410].includes(error.status);
}

/** Mounted only for a roster member admitted by the inspector. Never fall back to
 * the by-id all-profiles route when the workspace is missing or has changed. */
export function useMemberActivity(session: SessionPayload) {
  const host = usePanelBlockHost();
  const computer = useCurrentComputerId();
  const profile = useProfileReadScopeParams();
  const workspace = session.workspace_id?.trim() ?? "";
  const admitted =
    Boolean(workspace && workspace === host.workspaceId && session.id.trim()) &&
    normalizeComputerId(session.computerId) === computer &&
    (isRemoteComputerId(computer) ||
      profile.all_profiles ||
      profile.profile === session.profile_name);
  const live = isLiveSessionState(session.state);
  const queryKey = [
    ...sessionKeys.forComputer(computer).detail(workspace, session.id),
    "member-activity",
    profile,
    session.profile_id,
    session.profile_name,
    MEMBER_ACTIVITY_LIMIT,
    live,
    admitted,
  ] as const;
  const query = useQuery({
    queryKey,
    queryFn: admitted
      ? async ({ signal }) => {
          const response = await fetchSessionTranscript(
            workspace,
            session.id,
            { limit: MEMBER_ACTIVITY_LIMIT },
            signal,
            computer
          );
          return memberActivity(response, live);
        }
      : skipToken,
    gcTime: 0,
    retry: false,
    placeholderData: undefined,
    refetchIntervalInBackground: false,
    refetchInterval: current =>
      live && !current.state.error ? SESSION_LIVE_REFETCH_INTERVAL_MS : false,
    refetchOnWindowFocus: current => live && !current.state.error,
  });
  return {
    key: JSON.stringify([queryKey, query.data?.epoch, query.data?.generation]),
    unavailable: !admitted || unavailable(query.error),
    error: query.isError,
    fetching: query.isFetching,
    data: admitted && !query.isError ? query.data : undefined,
    refresh: () => void query.refetch(),
  };
}
