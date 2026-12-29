import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
import { useMutation, useQueryClient } from "@tanstack/react-query";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { notifyUser } from "@/lib/user-feedback";

import { ensureAgentInstanceMain, type AgentInstanceRef } from "../adapters/agent-instance-api";
import { invalidateAgentInstances } from "./use-agent-instances";

export interface EnsureAgentMainInput {
  instance: AgentInstanceRef;
  computerId: ComputerId;
}

/**
 * Gives the main session of an always-on agent, and starts it when the agent has none. One hook
 * serves the agents of every computer, for a view that shows them together.
 */
export function useEnsureAgentMain() {
  const locale = useLocale();
  const queryClient = useQueryClient();
  const owner = (computerId: ComputerId) =>
    isRemoteComputerId(computerId) ? computerId : undefined;
  return useMutation({
    mutationFn: ({ instance, computerId }: EnsureAgentMainInput) =>
      ensureAgentInstanceMain(instance, owner(computerId)),
    onError: error =>
      notifyUser({
        message:
          error instanceof Error
            ? error.message
            : m.agent_failed_to_open_this_agent_9({}, { locale }),
        tone: "error",
      }),
    onSettled: (_instance, _error, { computerId }) =>
      invalidateAgentInstances(queryClient, owner(computerId)),
  });
}
