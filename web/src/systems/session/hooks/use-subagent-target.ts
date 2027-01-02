import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { useComputers } from "@/systems/computers";

import type { SubagentView } from "../components/subagents/types";
import type { SubagentNavigationTarget } from "../contexts/session-subagents-context-value";
import { subagentNavigationTarget } from "../lib/subagent-navigation";

export type SubagentTargetOf = (
  subagent: SubagentView,
  workspaceId: string
) => SubagentNavigationTarget | null;

/**
 * Finds the session that a subagent row opens. `parentComputerId` is the computer of the parent; the
 * default is the computer of the surface. Only a remote parent needs the computer registry.
 */
export function useSubagentTarget(parentComputerId?: ComputerId): SubagentTargetOf {
  const computerId = useCurrentComputerId(parentComputerId);
  const { computers, local } = useComputers({
    enabled: isRemoteComputerId(computerId),
    passive: true,
  });
  return (subagent, workspaceId) =>
    subagentNavigationTarget(subagent, workspaceId, computerId, { computers, local });
}
