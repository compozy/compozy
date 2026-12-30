import { useMutation, useQueryClient } from "@tanstack/react-query";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import {
  markAgentInstanceSeen,
  proposalKindsOptions,
  useProposalDispositions,
  useProposalPick,
  type AgentInstancePayload,
} from "@/systems/agent";

export function useProposalReportActions(reportId: string) {
  const computerId = useCurrentComputerId();
  const pick = useProposalPick();
  const dispositions = useProposalDispositions();
  const client = useQueryClient();
  const seen = useMutation({
    mutationFn: ({ owner, index }: { owner: AgentInstancePayload; index: number }) =>
      markAgentInstanceSeen(owner, computerId, [{ report_id: reportId, proposal_index: index }]),
    retry: false,
    onSuccess: (_, { owner }) =>
      void client.invalidateQueries({
        queryKey: proposalKindsOptions(owner, computerId).queryKey,
      }),
  });
  return { computerId, pick, dispositions, recordImpression: seen.mutate };
}
