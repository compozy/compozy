import { useQuery } from "@tanstack/react-query";

import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";

import {
  projectCheckScriptOptions,
  projectCheckScriptsOptions,
} from "../lib/check-script-query-options";
import { useHeartbeatSourceCatalogQuery } from "@/systems/agent";

export interface CheckScripts {
  /** `agent`: the folder of the agent. `project`: the folder of the project, for a Loop. */
  place: "agent" | "project";
  names: readonly string[];
  /** The digest of the chosen script as it is now, or `null` until it is known. */
  digest: string | null;
  isLoading: boolean;
  isError: boolean;
  onRetry: () => void;
}

/** The scripts that a check can run: those of its agent, or those of the project for a Loop. */
export function useCheckScripts({
  agentName,
  workspaceId,
  profile,
  computerId,
  script,
}: {
  /** `null` for a Loop, which has no agent. */
  agentName: string | null;
  workspaceId: string;
  profile: string;
  computerId?: ComputerId;
  script: string;
}): CheckScripts {
  const computer = normalizeComputerId(computerId);
  const ofProject = agentName === null;
  const catalog = useHeartbeatSourceCatalogQuery(
    agentName ?? "",
    workspaceId || null,
    profile,
    !ofProject,
    computerId
  );
  const list = useQuery(projectCheckScriptsOptions(workspaceId, computer, ofProject));
  const file = useQuery(projectCheckScriptOptions(workspaceId, script, computer, ofProject));

  if (!ofProject) {
    const scripts = catalog.data?.scripts ?? [];
    return {
      place: "agent",
      names: scripts.map(item => item.name),
      digest: scripts.find(item => item.name === script)?.sha256 ?? null,
      isLoading: catalog.isLoading,
      isError: catalog.isError,
      onRetry: () => void catalog.refetch(),
    };
  }
  return {
    place: "project",
    names: list.data ?? [],
    digest: file.data ?? null,
    isLoading: list.isLoading || file.isLoading,
    isError: list.isError || file.isError,
    onRetry: () => {
      void list.refetch();
      if (script !== "") void file.refetch();
    },
  };
}
