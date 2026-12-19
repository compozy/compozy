import * as m from "@compozy/i18n/messages/agent_editors";
import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { useMutation, useQueryClient } from "@tanstack/react-query";

import {
  AgentInstanceApiError,
  pickAgentInstanceProposal,
  type AgentInstanceRef,
} from "../adapters/agent-instance-api";
import { invalidateAgentInstanceReads } from "./use-agent-instances";

export interface ProposalPickVariables {
  computerId: ComputerId;
  instance: AgentInstanceRef;
  reportId: string;
  proposal: number;
}

/** Why a pick failed, in words, with the daemon's code. */
const PICK_FAILURE: Record<string, string> = {
  get proposal_already_picked() {
    return m.agent_editors_this_was_already_picked();
  },
  get proposal_already_dismissed() {
    return m.agent_editors_this_was_already_dismissed();
  },
  get proposal_pick_operator_only() {
    return m.agent_editors_only_you_can_pick_proposals();
  },
  get report_not_action_proposal() {
    return m.agent_editors_this_item_isnt_an_action_proposal();
  },
  get instance_not_active() {
    return m.agent_editors_the_agent_is_paused_so_it_cant_take();
  },
  get instance_no_main_session() {
    return m.agent_editors_the_agent_has_no_main_chat_to_take();
  },
  get session_input_queue_full() {
    return m.agent_editors_the_agent_is_busy_pick_it_when_ready();
  },
  get report_not_found() {
    return m.agent_editors_this_report_is_no_longer_kept();
  },
};

export function proposalPickFailure(error: unknown) {
  const code = error instanceof AgentInstanceApiError ? error.code : "";
  const words = PICK_FAILURE[code] ?? m.agent_editors_couldnt_pick_this_try_again();
  return { code, words };
}

/** One operator pick through the daemon; the report rereads to show it. */
export function useProposalPick() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ computerId, instance, reportId, proposal }: ProposalPickVariables) =>
      isRemoteComputerId(computerId)
        ? pickAgentInstanceProposal(instance, reportId, proposal, computerId)
        : pickAgentInstanceProposal(instance, reportId, proposal),
    onSettled: (_data, _error, { computerId, instance }) =>
      invalidateAgentInstanceReads(queryClient, instance.id, computerId),
  });
}
