import * as m from "@compozy/i18n/messages/agent_moves";
import { useLocale } from "@compozy/i18n/react";
import { useMutation, useQueryClient } from "@tanstack/react-query";

import { toast } from "@compozy/ui";

import { agentInstanceOptions } from "@/systems/agent";

import type { SessionPayload } from "../types";
import { useSessionMoveComputers } from "./use-session-move-computers";
import { useSessionMoveRetarget } from "./use-session-move-retarget";

/** The computer that has the agent, by its account ID. */
export interface AgentMoveOwner {
  id: string;
  name: string;
}

/**
 * **Open there**: reads the agent on the computer that has it now and shows its main session in
 * this window. The ID of the agent is the same on both computers.
 */
export function useAgentMoveOpenThere(
  instanceId: string,
  agent: string,
  openInThisWindow?: (session: SessionPayload) => void
) {
  const locale = useLocale();
  const queryClient = useQueryClient();
  const computers = useSessionMoveComputers();
  const retarget = useSessionMoveRetarget(openInThisWindow);
  // react-doctor-disable-next-line react-doctor/query-mutation-missing-invalidation -- This reads the agent of another computer through the query cache. It changes nothing.
  const open = useMutation({
    mutationFn: async (owner: AgentMoveOwner) => {
      const computerId = computers.scope(owner.id);
      const there = await queryClient.fetchQuery({
        ...agentInstanceOptions(instanceId, computerId),
        staleTime: 0,
      });
      if (!there.main_session_id) throw new Error("agent has no main session");
      await retarget({ computerId, sessionId: there.main_session_id });
    },
    onError: (_error, owner) => {
      toast.error(m.agent_moves_open_failed({ agent, target: owner.name }, { locale }));
    },
  });
  return { open: open.mutate, pending: open.isPending };
}
