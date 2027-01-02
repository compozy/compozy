import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import { automationKeys } from "@/systems/automation";
import { useProfileReadScope } from "@/systems/profiles";

import { AgentImportError, applyAgentImport, planAgentImport } from "../adapters/agent-import-api";
import {
  agentImportIssue,
  agentImportSourcesOptions,
  importSelection,
  isImportItemChosen,
  nextImportDraft,
  type AgentImportDraft,
} from "../lib/agent-import";
import { agentKeys } from "../lib/query-keys";
import type { AgentImportItem } from "../types";

/** Found agents, then a preview, then the result. Only `apply` writes. */
export function useAgentImport() {
  const { destination: profile } = useProfileReadScope();
  const queryClient = useQueryClient();
  const sources = useQuery(agentImportSourcesOptions(profile));
  const [draft, setDraft] = useState<AgentImportDraft | null>(null);

  const applying = useMutation({
    mutationFn: ({ plan, selection }: { plan: AgentImportDraft["plan"]; selection: string[] }) =>
      applyAgentImport(profile, plan.id, { digest: plan.digest, selection }),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: agentKeys.all });
      void queryClient.invalidateQueries({ queryKey: automationKeys.all });
    },
    onError: error => {
      const next = error instanceof AgentImportError ? error.plan : null;
      if (next) setDraft(now => now && nextImportDraft(now.sourceId, next, now, true));
    },
  });
  // react-doctor-disable-next-line react-doctor/query-mutation-missing-invalidation -- Planning only returns a preview; `applying` writes and refreshes the caches.
  const planning = useMutation({
    mutationFn: (params: { sourceId: string; name?: string }) =>
      planAgentImport(profile, {
        source_id: params.sourceId,
        ...(params.name ? { name: params.name } : {}),
      }),
    onSuccess: (plan, { sourceId }) => {
      applying.reset();
      setDraft(now => nextImportDraft(sourceId, plan, now));
    },
  });

  const back = () => {
    planning.reset();
    applying.reset();
    setDraft(null);
  };
  const selection = draft ? importSelection(draft) : [];
  return {
    sources: {
      data: sources.data ?? null,
      loading: sources.isPending,
      failed: sources.isError,
      reading: sources.isFetching,
      retry: () => void sources.refetch(),
    },
    draft,
    selection,
    result: applying.data ?? null,
    /** The number of items in the last import. */
    sentCount: applying.variables?.selection.length ?? 0,
    /** The source that a preview is being made for. */
    planningId: planning.isPending ? planning.variables.sourceId : null,
    planIssue: agentImportIssue(planning.error),
    planSourceId: planning.variables?.sourceId ?? null,
    applying: applying.isPending,
    applyIssue: agentImportIssue(applying.error),
    isChosen: (item: AgentImportItem) => draft !== null && isImportItemChosen(draft, item),
    choose: (id: string, chosen: boolean) =>
      setDraft(now => now && { ...now, choices: { ...now.choices, [id]: chosen } }),
    preview: (sourceId: string, name?: string) => planning.mutate({ sourceId, name }),
    apply: () => {
      if (!draft || selection.length === 0 || applying.isPending) return;
      applying.mutate({ plan: draft.plan, selection });
    },
    back,
  };
}

export type AgentImportModel = ReturnType<typeof useAgentImport>;
