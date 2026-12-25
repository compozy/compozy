import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/session_actions";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { toast } from "@compozy/ui";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";

import { markSessionSeen } from "../adapters/session-mark-seen-api";
import { invalidateSessionMutationQueries } from "../lib/session-query-invalidation";
import { sessionComputerOf } from "../lib/session-row-ref";
import type { SessionPayload } from "../types";
import { requireWorkspace } from "./session-action-workspace";
import { useAbortableMutationRequest } from "./use-abortable-mutation-request";
import type { SessionActionTarget } from "./use-session-actions";

/** Clears a session's Needs you until it happens again and refreshes the catalogs that list it. */
export function useMarkSessionSeen() {
  const locale = useLocale();

  const queryClient = useQueryClient();
  const request = useAbortableMutationRequest();
  return useMutation({
    mutationFn: ({ id, workspace_id, profile_name, computerId }: SessionActionTarget) =>
      request(signal =>
        isRemoteComputerId(computerId)
          ? markSessionSeen(
              requireWorkspace(workspace_id ?? "", locale),
              id,
              profile_name,
              signal,
              computerId
            )
          : markSessionSeen(requireWorkspace(workspace_id ?? "", locale), id, profile_name, signal)
      ),
    onSettled: (_data, _error, { id, workspace_id, computerId }) => {
      void invalidateSessionMutationQueries(
        queryClient,
        requireWorkspace(workspace_id ?? "", locale),
        id,
        computerId
      );
    },
  });
}

/** The Mark as seen verb a row menu or a session header offers; failures read as a toast. */
export function useMarkSessionSeenAction(
  computerOf?: (session: SessionPayload) => ComputerId | undefined
) {
  const locale = useLocale();

  const markSeen = useMarkSessionSeen();
  return {
    pending: markSeen.isPending,
    onMarkSeen: (session: SessionPayload) => {
      if (markSeen.isPending) return;
      const computerId = computerOf?.(session) ?? sessionComputerOf(session);
      markSeen.mutate(isRemoteComputerId(computerId) ? { ...session, computerId } : session, {
        onError: error =>
          toast.error(
            error instanceof Error && error.message
              ? error.message
              : m.session_actions_couldnt_mark_the_session_as_seen({}, { locale })
          ),
      });
    },
  };
}
