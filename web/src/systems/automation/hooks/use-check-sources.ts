import { useQuery } from "@tanstack/react-query";

import { isRemoteComputerId, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import { agentToolsOptions } from "@/systems/agent";
import { useVaultSecrets } from "@/systems/vault";

export interface CheckSecrets {
  items: readonly { ref: string }[];
  isError: boolean;
}

export interface CheckTool {
  tool_id: string;
  title: string;
  server?: string;
}

const NO_SECRETS: CheckSecrets["items"] = [];

/** The secrets that a check can send. The Vault of another computer is not readable here. */
export function useCheckSecrets(computerId?: ComputerId): CheckSecrets {
  const local = !isRemoteComputerId(normalizeComputerId(computerId));
  const { data, isError } = useVaultSecrets({ namespace: "automation" }, { enabled: local });
  // The cache can hold the Vault of this computer, which another computer does not have.
  return local ? { items: data ?? NO_SECRETS, isError } : { items: NO_SECRETS, isError: false };
}

/** The MCP tools of the agent that a check can read. Empty for a Loop and for another computer. */
export function useCheckTools({
  agentName,
  workspaceId,
  profile,
  computerId,
}: {
  agentName: string | null;
  workspaceId: string;
  profile: string;
  computerId?: ComputerId;
}): readonly CheckTool[] {
  const local = !isRemoteComputerId(normalizeComputerId(computerId));
  const { data } = useQuery({
    ...agentToolsOptions(agentName ?? "", workspaceId || null, profile),
    enabled: local && Boolean(agentName),
  });
  return (local ? (data ?? []) : []).filter(item => item.tool_id.startsWith("mcp__"));
}
