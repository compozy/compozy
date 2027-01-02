import { alwaysOnInstanceRef, isArchivedAlwaysOnSession } from "@compozy/client-core/always-on";
import * as m from "@compozy/i18n/messages/session_actions";
import { useLocale } from "@compozy/i18n/react";
import { useQueryClient } from "@tanstack/react-query";

import { toast } from "@compozy/ui";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { useAgentInstanceActions } from "@/systems/agent";

import { sessionAgentMovedAway } from "../lib/agent-move-place";
import { invalidateSessionMutationQueries } from "../lib/session-query-invalidation";
import type { SessionListRowProps } from "../components/session-list/session-list-row-view";

export function useArchivedAlwaysOnRestore(
  session: SessionListRowProps["session"],
  resolvedComputer: ComputerId,
  propHandler?: () => void
) {
  const locale = useLocale();

  const remote = isRemoteComputerId(resolvedComputer);
  const queryClient = useQueryClient();
  const instanceActions = useAgentInstanceActions(remote ? resolvedComputer : undefined);
  const instanceRef = isArchivedAlwaysOnSession(session) ? alwaysOnInstanceRef(session) : null;
  if (propHandler) return propHandler;
  if (!instanceRef || sessionAgentMovedAway(session)) return undefined;
  return () => {
    void instanceActions
      .unarchiveAsync(instanceRef)
      .then(async () => {
        toast.message(m.session_actions_restored_agent({}, { locale }));
        await invalidateSessionMutationQueries(
          queryClient,
          session.workspace_id ?? "",
          session.id,
          remote ? resolvedComputer : undefined
        );
      })
      .catch(() => undefined);
  };
}
