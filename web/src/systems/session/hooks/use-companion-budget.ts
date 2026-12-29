import { useMutation, useQueryClient } from "@tanstack/react-query";

import {
  agentInstanceResumeBlocked,
  invalidateAgentInstances,
  useResumeAgentInstances,
} from "@/systems/agent";

import { resumeGlobalMonthlyBudget } from "../adapters/companion-budget-api";
import type { CompanionScope } from "../components/always-on/companion/always-on-companion-types";
import { monthlyHolds } from "../lib/companion-budget";

export function useCompanionBudget({ instance, computerId, readOnly, archived }: CompanionScope) {
  const queryClient = useQueryClient();
  const agent = useResumeAgentInstances({ computerId, inline: true });
  const all = useMutation({
    mutationFn: resumeGlobalMonthlyBudget,
    retry: false,
    onSettled: (_data, _error, scope) => invalidateAgentInstances(queryClient, scope.computerId),
  });
  const local = instance?.monthly_budget;
  const global = instance?.global_monthly_budget;
  const holds = monthlyHolds(local, global);
  if (!instance?.profile_name || readOnly || archived) {
    return {
      local,
      global,
      pending: false,
      failed: false,
      onResume: undefined,
      onResumeAll: undefined,
    };
  }
  const pending = agent.isPending || all.isPending;
  const canResume =
    holds.agent && instance.state === "active" && !agentInstanceResumeBlocked(instance);
  const canResumeAll = holds.all;
  const agentFailed = canResume && agent.variables?.[0]?.id === instance.id && agent.isError;
  const allFailed =
    canResumeAll &&
    all.isError &&
    sameBudgetScope(all.variables, { computerId, profile: instance.profile_name });
  return {
    local,
    global,
    pending,
    failed: Boolean(agentFailed || allFailed),
    onResume: canResume ? () => agent.mutate([instance]) : undefined,
    onResumeAll: canResumeAll
      ? () => all.mutate({ computerId, profile: instance.profile_name })
      : undefined,
  };
}

type BudgetScope = Parameters<typeof resumeGlobalMonthlyBudget>[0];
function sameBudgetScope(previous: BudgetScope | undefined, current: BudgetScope) {
  return previous?.profile === current.profile && previous.computerId === current.computerId;
}
