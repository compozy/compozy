import * as m from "@compozy/i18n/messages/agent_editors";
import { useLocale } from "@compozy/i18n/react";
import { useQuery, useQueryClient, useMutation } from "@tanstack/react-query";
import { toast } from "@compozy/ui";
import {
  releaseProposalKind,
  saveMonthlyLimits,
  type MonthlyLimits,
} from "../adapters/agent-check-in-controls";
import type { AgentInstanceRef } from "../adapters/agent-instance-api";
import { proposalKindsOptions } from "../lib/query-options";
import {
  applyAgentInstanceUpdate,
  invalidateAgentInstanceReads,
  invalidateAgentInstances,
} from "./use-agent-instances";

export function useCheckInControls(instance: AgentInstanceRef | null) {
  const locale = useLocale();
  const client = useQueryClient();
  const ref = instance ?? { id: "", profile_name: "" };
  const query = useQuery({ ...proposalKindsOptions(ref), enabled: Boolean(instance) });
  const release = useMutation({
    mutationFn: ({ owner, kind }: { owner: AgentInstanceRef; kind: string }) =>
      releaseProposalKind(owner, kind),
    onSuccess: (response, { owner }) => {
      client.setQueryData(proposalKindsOptions(owner).queryKey, response);
      void invalidateAgentInstanceReads(client, owner.id);
    },
    onError: error => {
      toast.error(error.message);
    },
  });
  const save = useMutation({
    mutationFn: ({ owner, limits }: { owner: AgentInstanceRef; limits: MonthlyLimits }) =>
      saveMonthlyLimits(owner, limits),
    onSuccess: updated => {
      applyAgentInstanceUpdate(client, updated);
      void invalidateAgentInstances(client);
      toast.success(m.agent_editors_routine_saved({}, { locale }));
    },
    onError: error => {
      toast.error(error.message);
    },
  });
  return {
    data: query.data,
    failed: query.isError,
    retry: () => void query.refetch(),
    releasing: release.isPending,
    release: (kind: string) => {
      if (instance) release.mutate({ owner: instance, kind });
    },
    saving: save.isPending,
    save: (limits: MonthlyLimits) => {
      if (instance) save.mutate({ owner: instance, limits });
    },
  };
}
