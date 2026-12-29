import { useMutation, useQueryClient } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";
import {
  markAgentInstanceSeen,
  proposalKindsOptions,
  type AgentInstancePayload,
} from "@/systems/agent";

export function useRecordProposalImpression(computerId: ComputerId, reportId: string) {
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
  return seen.mutate;
}
