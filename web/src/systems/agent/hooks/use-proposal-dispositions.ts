import { useMutation, useQueryClient, type QueryClient } from "@tanstack/react-query";

import { computerQueryKey, isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";

import {
  dismissAgentInstanceProposal,
  snoozeAgentInstanceProposal,
  unsnoozeAgentInstanceProposal,
} from "../adapters/agent-instance-actions-api";
import { AgentInstanceApiError, type AgentInstanceRef } from "../adapters/agent-instance-api";
import { agentKeys } from "../lib/query-keys";
import { invalidateAgentInstanceReads, invalidateAgentInstances } from "./use-agent-instances";

export interface ProposalDispositionVariables {
  computerId: ComputerId;
  instance: AgentInstanceRef;
  reportId: string;
  proposal: number;
}

export interface ProposalSnoozeVariables extends ProposalDispositionVariables {
  until: string;
}

/** Why a proposal disposition failed, in plain words, with the daemon's stable code. */
const DISPOSITION_FAILURE: Record<string, string> = {
  proposal_already_picked: "This was already picked.",
  proposal_already_dismissed: "This was already dismissed.",
  proposal_untracked: "Older proposals can't be snoozed or dismissed.",
  report_not_disposition_tracked: "Older proposals can't be snoozed or dismissed.",
  report_not_action_proposal: "This item isn't an action proposal.",
  report_not_proposal: "This report doesn't have action proposals.",
  report_not_found: "This report is no longer kept.",
  invalid_snooze_until: "Choose a future time within the next 90 days.",
  invalid_snooze_time: "Choose a future time within the next 90 days.",
  proposal_disposition_operator_only: "Only you can dismiss or snooze proposals.",
  proposal_out_of_range: "That proposal wasn't found.",
};

export function proposalDispositionFailure(error: unknown) {
  const code = error instanceof AgentInstanceApiError ? error.code : "";
  const words = DISPOSITION_FAILURE[code] ?? "Couldn't update this proposal. Try again.";
  return { code, words };
}

function invalidateDispositionQueries(
  queryClient: QueryClient,
  instanceId: string,
  computerId: ComputerId
) {
  invalidateAgentInstanceReads(queryClient, instanceId, computerId);
  return Promise.all([
    invalidateAgentInstances(queryClient, computerId),
    queryClient.invalidateQueries({
      queryKey: agentKeys.forComputer(computerId).instanceAway(instanceId),
    }),
    queryClient.invalidateQueries({
      queryKey: computerQueryKey(computerId, "sessions", "list"),
    }),
    queryClient.invalidateQueries({
      queryKey: computerQueryKey(computerId, "sessions", "attention-summary"),
    }),
  ]);
}

/** Operator dismiss, snooze, and unsnooze mutations for pick-tracked action proposals. */
export function useProposalDispositions() {
  const queryClient = useQueryClient();

  const dismiss = useMutation({
    mutationFn: ({ computerId, instance, reportId, proposal }: ProposalDispositionVariables) =>
      isRemoteComputerId(computerId)
        ? dismissAgentInstanceProposal(instance, reportId, proposal, computerId)
        : dismissAgentInstanceProposal(instance, reportId, proposal),
    onSettled: (_data, _error, { computerId, instance }) =>
      invalidateDispositionQueries(queryClient, instance.id, computerId),
  });

  const snooze = useMutation({
    mutationFn: ({ computerId, instance, reportId, proposal, until }: ProposalSnoozeVariables) =>
      isRemoteComputerId(computerId)
        ? snoozeAgentInstanceProposal(instance, reportId, proposal, until, computerId)
        : snoozeAgentInstanceProposal(instance, reportId, proposal, until),
    onSettled: (_data, _error, { computerId, instance }) =>
      invalidateDispositionQueries(queryClient, instance.id, computerId),
  });

  const unsnooze = useMutation({
    mutationFn: ({ computerId, instance, reportId, proposal }: ProposalDispositionVariables) =>
      isRemoteComputerId(computerId)
        ? unsnoozeAgentInstanceProposal(instance, reportId, proposal, computerId)
        : unsnoozeAgentInstanceProposal(instance, reportId, proposal),
    onSettled: (_data, _error, { computerId, instance }) =>
      invalidateDispositionQueries(queryClient, instance.id, computerId),
  });

  return { dismiss, snooze, unsnooze };
}
