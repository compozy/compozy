import { useQueryClient } from "@tanstack/react-query";

import { toast } from "@compozy/ui";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { useAgentInstanceActions } from "@/systems/agent";

import { alwaysOnInstanceRef, isArchivedAlwaysOnSession } from "../lib/always-on-session-view";
import { invalidateSessionMutationQueries } from "../lib/session-query-invalidation";
import type { SessionListRowProps } from "../components/session-list/session-list-row-view";

export function useArchivedAlwaysOnRestore(
  session: SessionListRowProps["session"],
  resolvedComputer: ComputerId,
  propHandler?: () => void
) {
  const remote = isRemoteComputerId(resolvedComputer);
  const queryClient = useQueryClient();
  const instanceActions = useAgentInstanceActions(remote ? resolvedComputer : undefined);
  const instanceRef = isArchivedAlwaysOnSession(session) ? alwaysOnInstanceRef(session) : null;
  if (propHandler) return propHandler;
  if (!instanceRef) return undefined;
  return () => {
    void instanceActions
      .unarchiveAsync(instanceRef)
      .then(async () => {
        toast.message("Restored agent");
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
