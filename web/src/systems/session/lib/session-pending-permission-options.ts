import {
  derivePendingPermissions,
  isPermissionOfInteraction,
  transcriptPageRequest,
} from "@compozy/client-core";
import { queryOptions } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";

import { fetchSessionTranscript } from "../adapters/session-api";
import type { SessionPendingInteraction } from "../types";
import { sessionKeys } from "./query-keys";

const FIRST_RETRY_MS = 2_000;
const LAST_RETRY_MS = 30_000;

/**
 * The full request of a pending permission, from the transcript of the session that asked. The
 * agent waits for the answer, so the newest page has the request. A read before the request is on
 * that page gives null and starts again later.
 */
export function sessionPendingPermissionOptions(
  workspace: string,
  ask: SessionPendingInteraction,
  enabled: boolean,
  computerId?: ComputerId
) {
  return queryOptions({
    queryKey: sessionKeys
      .forComputer(computerId)
      .interactions(workspace, ask.session_id, `request:${ask.interaction_id}`),
    queryFn: async ({ signal }) => {
      const { entries } = await fetchSessionTranscript(
        workspace,
        ask.session_id,
        transcriptPageRequest(undefined),
        signal,
        computerId
      );
      const pending = derivePendingPermissions(
        entries.map(({ message }) => ({ content: message.parts }))
      );
      return pending.find(request => isPermissionOfInteraction(request, ask)) ?? null;
    },
    enabled,
    // A request never changes, so one successful read is enough.
    staleTime: query => (query.state.data ? Number.POSITIVE_INFINITY : 0),
    refetchInterval: ({ state }) => {
      if (state.data) return false;
      const reads = state.dataUpdateCount + state.errorUpdateCount;
      return Math.min(FIRST_RETRY_MS * 2 ** Math.max(reads - 1, 0), LAST_RETRY_MS);
    },
    retry: false,
  });
}
