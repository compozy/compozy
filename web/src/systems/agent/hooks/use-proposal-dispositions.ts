import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_editors";
import { useMutation, useQueryClient, type QueryClient } from "@tanstack/react-query";

import { computerQueryKey, isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";

import {
  dismissAgentInstanceProposal,
  snoozeAgentInstanceProposal,
  unsnoozeAgentInstanceProposal,
} from "../adapters/agent-instance-actions-api";
import type { AgentInstanceRef } from "../adapters/agent-instance-api";
import { AgentInstanceApiError } from "../adapters/agent-instance-error";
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
const DISPOSITION_FAILURE = (locale: Locale): Record<string, string> => ({
  get proposal_already_picked() {
    return m.agent_editors_this_was_already_picked({}, { locale });
  },
  get proposal_already_dismissed() {
    return m.agent_editors_this_was_already_dismissed({}, { locale });
  },
  get proposal_untracked() {
    return m.agent_editors_older_proposals_cant_be_snoozed_or_dismissed({}, { locale });
  },
  get report_not_disposition_tracked() {
    return m.agent_editors_older_proposals_cant_be_snoozed_or_dismissed({}, { locale });
  },
  get report_not_action_proposal() {
    return m.agent_editors_this_item_isnt_an_action_proposal({}, { locale });
  },
  get report_not_proposal() {
    return m.agent_editors_this_report_doesnt_have_action_proposals({}, { locale });
  },
  get report_not_found() {
    return m.agent_editors_this_report_is_no_longer_kept({}, { locale });
  },
  get invalid_snooze_until() {
    return m.agent_editors_choose_a_future_time_within_the_next_90({}, { locale });
  },
  get invalid_snooze_time() {
    return m.agent_editors_choose_a_future_time_within_the_next_90({}, { locale });
  },
  get proposal_disposition_operator_only() {
    return m.agent_editors_only_you_can_dismiss_or_snooze_proposals({}, { locale });
  },
  get proposal_out_of_range() {
    return m.agent_editors_that_proposal_wasnt_found({}, { locale });
  },
});

export function proposalDispositionFailure(error: unknown, locale: Locale = getLocale()) {
  const code = error instanceof AgentInstanceApiError ? error.code : "";
  const words =
    DISPOSITION_FAILURE(locale)[code] ??
    m.agent_editors_couldnt_update_this_proposal_try_again({}, { locale });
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
