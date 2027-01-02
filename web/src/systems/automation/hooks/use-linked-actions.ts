import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";

import { isAutomationTrigger, type AutomationEntity } from "../lib/automation-entity";
import type { AutomationFormDraft } from "../lib/automation-form-draft";
import {
  canLinkAction,
  linkedActionOptions,
  unconfirmedActionOf,
  type LinkedActionBlock,
  type LinkedActionOption,
} from "../lib/automation-linked-action";
import { useAutomationTemplates } from "./use-automation-checks";
import { useAgentHeartbeat } from "@/systems/agent";

export interface LinkedActions {
  options: readonly LinkedActionOption[];
  /** The title of the linked action, or its ID until the title is known. Empty without an action. */
  title: string;
  /** Why the linked action does not run. */
  block: LinkedActionBlock | null;
  isLoading: boolean;
  isError: boolean;
  onRetry: () => void;
}

function useLinkedActions({
  actionId,
  agentName,
  workspaceId,
  profile,
  computerId,
  unconfirmedAction,
  enabled,
}: {
  actionId: string;
  agentName: string;
  workspaceId: string;
  profile?: string;
  computerId?: ComputerId;
  unconfirmedAction?: string;
  enabled: boolean;
}): LinkedActions {
  const { data, isError, isLoading, refetch } = useAgentHeartbeat(agentName, workspaceId || null, {
    enabled,
    profile,
    computerId: normalizeComputerId(computerId),
  });
  const options = data ? linkedActionOptions(data, unconfirmedAction) : [];
  const chosen = options.find(option => option.id === actionId);
  const missing = Boolean(data) && actionId !== "" && !chosen;
  return {
    options,
    title: chosen?.title ?? actionId,
    block: missing ? "missing" : (chosen?.block ?? null),
    isLoading,
    isError: isError && !data,
    onRetry: () => void refetch(),
  };
}

/** Then run in the editor, or `null` when the schedule cannot run an action. */
export function useThenRun(
  draft: AutomationFormDraft,
  { workspaceId, profile }: { workspaceId: string; profile?: string }
): LinkedActions | null {
  // An older CompozyOS knows neither the checks nor the linked actions.
  const { supported } = useAutomationTemplates({
    workspaceId,
    profile,
    computerId: draft.computerId,
  });
  const enabled = supported && canLinkAction(draft) && draft.agent_name !== "";
  const actions = useLinkedActions({
    actionId: draft.action_id ?? "",
    agentName: draft.agent_name,
    workspaceId,
    profile,
    computerId: draft.computerId,
    unconfirmedAction: draft.unconfirmedAction,
    enabled,
  });
  return enabled ? actions : null;
}

/** The linked action of a saved schedule, or `null` without one. */
export function useAutomationLinkedAction(
  entity: AutomationEntity | null | undefined,
  enabled: boolean
): LinkedActions | null {
  const job = entity && !isAutomationTrigger(entity) ? entity : null;
  const actionId = job?.action_id ?? "";
  const actions = useLinkedActions({
    actionId,
    agentName: job?.agent_name ?? "",
    workspaceId: job?.workspace_id ?? "",
    profile: job?.profile_name,
    unconfirmedAction: job ? unconfirmedActionOf(job) : undefined,
    enabled: enabled && actionId !== "",
  });
  return actionId === "" ? null : actions;
}
