import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_editors";
import { useLocale } from "@compozy/i18n/react";
import type { ComputerId } from "@/lib/computer-scope";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { toast } from "@compozy/ui";

import {
  AgentHeartbeatScriptApprovalError,
  approveAgentHeartbeatScript,
} from "../adapters/agent-heartbeat-api";
import type { ScriptApprovalItem } from "../lib/agent-script-approvals";
import { checkInSourceCatalogView } from "../lib/check-in-extension-labels";
import { agentKeys } from "../lib/query-keys";
import { agentHeartbeatSourcesOptions } from "../lib/query-options";

/** The catalog query itself, for callers that tell loading apart from a failed read. */
export function useHeartbeatSourceCatalogQuery(
  name: string,
  workspace: string | null,
  profile: string,
  enabled: boolean,
  computerId?: ComputerId
) {
  const locale = useLocale();
  return useQuery({
    ...agentHeartbeatSourcesOptions(name, workspace, profile, computerId),
    select: catalog => checkInSourceCatalogView(catalog, locale),
    enabled: enabled && name !== "",
  });
}

/**
 * The kinds and scripts an agent's check-ins can read, for titles and limits. Only read while
 * something needs it; `null` until it answers, so callers fall back to the declared names.
 */
export function useHeartbeatSourceCatalog(
  name: string,
  workspace: string | null,
  profile: string,
  enabled: boolean,
  computerId?: ComputerId
) {
  return useHeartbeatSourceCatalogQuery(name, workspace, profile, enabled, computerId).data ?? null;
}

function approvalProblem(error: unknown, locale: Locale = getLocale()) {
  if (error instanceof AgentHeartbeatScriptApprovalError) {
    if (error.code === "source_script_changed") {
      return m.agent_editors_this_script_changed_since_you_looked_check_the({}, { locale });
    }
    if (error.code === "source_approval_operator_only") {
      return m.agent_editors_only_you_can_approve_scripts_agents_cant_approve({}, { locale });
    }
    if (error.status === 403)
      return m.agent_editors_scripts_that_come_with_an_extension_cant_be({}, { locale });
  }
  return error instanceof Error
    ? error.message
    : m.agent_editors_couldnt_approve_this_script_try_again({}, { locale });
}

/**
 * Approves a script's exact bytes by the hash the page showed. Either way the catalog is read
 * again, so a changed file shows its new hash before anyone approves it.
 */
export function useApproveHeartbeatScript(name: string, workspace: string | null, profile: string) {
  const locale = useLocale();

  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ script, sha256 }: { script: string; sha256: string }) =>
      approveAgentHeartbeatScript(name, script, sha256, workspace, undefined, profile),
    onSuccess: approval => {
      toast.message(
        m.agent_editors_approved_script_it_runs_at_the_next_check(
          { script: approval.script },
          { locale }
        )
      );
      void queryClient.invalidateQueries({ queryKey: agentKeys.instances() });
    },
    onError: error => toast.error(approvalProblem(error, locale)),
    onSettled: () =>
      queryClient.invalidateQueries({
        queryKey: agentKeys.heartbeatSources(name, workspace, profile),
      }),
  });
}

/**
 * Approves a waiting script from outside its Heartbeat page (the shell's bell) with the same
 * hash-checked call. Afterwards every view of that agent's scripts reads again: the always-on
 * list that feeds the bell, and any open Heartbeat catalog for the agent.
 */
export function useApproveWaitingScript() {
  const locale = useLocale();

  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (item: ScriptApprovalItem) =>
      approveAgentHeartbeatScript(
        item.agentName,
        item.script,
        item.sha256,
        item.workspace,
        undefined,
        item.profile
      ),
    onSuccess: approval => {
      toast.message(
        m.agent_editors_approved_script_it_runs_at_the_next_check(
          { script: approval.script },
          { locale }
        )
      );
    },
    onError: error => toast.error(approvalProblem(error, locale)),
    onSettled: (_approval, _error, item) =>
      Promise.all([
        queryClient.invalidateQueries({ queryKey: agentKeys.instanceLists() }),
        queryClient.invalidateQueries({
          predicate: query =>
            query.queryKey.includes(item.agentName) && query.queryKey.at(-1) === "sources",
        }),
      ]),
  });
}
