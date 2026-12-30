import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/session_actions";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { toast } from "@compozy/ui";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";

import { useMarkSessionsSeen } from "./use-mark-sessions-seen";
import { markSessionSeen } from "../adapters/session-mark-seen-api";
import { invalidateSessionAttention } from "../lib/session-seen-invalidation";
import { settleSessionsSeen } from "../lib/session-seen-settle";
import { sessionComputerOf } from "../lib/session-row-ref";
import type { SessionPayload } from "../types";
import { requireWorkspace } from "./session-action-workspace";
import type { SessionActionTarget } from "./use-session-actions";

/** Clears a session's Needs you until it happens again and refreshes the catalogs that list it. */
export function useMarkSessionSeen() {
  const locale = useLocale();

  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ id, workspace_id, profile_name, computerId }: SessionActionTarget) =>
      isRemoteComputerId(computerId)
        ? markSessionSeen(
            requireWorkspace(workspace_id ?? "", locale),
            id,
            profile_name,
            undefined,
            computerId
          )
        : markSessionSeen(requireWorkspace(workspace_id ?? "", locale), id, profile_name),
    onSuccess: (confirmed, { id, workspace_id, computerId }) =>
      settleSessionsSeen(queryClient, {
        computerId,
        workspaceId: requireWorkspace(workspace_id ?? "", locale),
        sessionIds: [id],
        parentId:
          confirmed.lineage?.parent_session_id ?? confirmed.tree_parent_session_id ?? undefined,
        confirmed: [confirmed],
      }),
    onError: (_error, { id, workspace_id, computerId }) => {
      void invalidateSessionAttention(queryClient, {
        computerId,
        workspaceId: requireWorkspace(workspace_id ?? "", locale),
        sessionId: id,
      });
    },
  });
}

/** The Mark seen verb a row menu or a session header offers; failures read as a toast. */
export function useMarkSessionSeenAction(
  computerOf?: (session: SessionPayload) => ComputerId | undefined
) {
  const locale = useLocale();

  const markSeen = useMarkSessionSeen();
  const family = useMarkSessionsSeen();
  return {
    pending: markSeen.isPending || family.isPending,
    onMarkFamilySeen: (session: SessionPayload) => {
      if (!family.isPending)
        family.mutate({
          scope: { root_session_id: session.id },
          profile: session.profile_name,
          computerId: computerOf?.(session) ?? sessionComputerOf(session),
        });
    },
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
