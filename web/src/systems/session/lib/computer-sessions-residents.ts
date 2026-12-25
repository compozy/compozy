import { agentInstancesOptions, type AgentInstancePayload } from "@/systems/agent";
import type { ComputerFixture } from "@/systems/computers/mocks/remote-computers-types";
import type { ProfilePayload, useProfilePerProfileScope } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import type { ComputerSessionsSource } from "../hooks/use-computer-sessions-sources";
import { alwaysOnResidentProfileIds } from "./always-on-drawer-target";
import { readableProfileNames } from "./always-on-shelf";

/**
 * Each computer's always-on agents, read so a project or profile whose only residents are agents
 * keeps its group in the list (US-003 EC-3).
 */
export function residentWorkspaceIds(
  source: ComputerSessionsSource,
  instances: readonly { workspace_id: string }[] | undefined
) {
  if (!instances) return undefined;
  const matched = source.matchedWorkspaceIds && new Set(source.matchedWorkspaceIds);
  return instances.flatMap(instance =>
    !matched || matched.has(instance.workspace_id) ? [instance.workspace_id] : []
  );
}

export function residentProfileIds(
  source: ComputerSessionsSource,
  scope: DataScope | null,
  instances: readonly AgentInstancePayload[] | undefined
) {
  if (!instances || scope === null) return undefined;
  return alwaysOnResidentProfileIds(instances, scope, source.matchedWorkspaceIds);
}

export function residentQueryOptions(input: {
  enabled: boolean;
  remoteViews: readonly ComputerFixture[];
  profiles: readonly (readonly ProfilePayload[] | undefined)[];
  localProfiles: ReturnType<typeof useProfilePerProfileScope>;
}) {
  if (!input.enabled) return [];
  const { key, names } = input.localProfiles;
  return [
    agentInstancesOptions(key, names),
    ...input.remoteViews.map((computer, index) => {
      const names = readableProfileNames(input.profiles[index + 1]) ?? [];
      return {
        ...agentInstancesOptions("remote-all", names, computer.id),
        enabled:
          names.length > 0 &&
          computer.status === "connected" &&
          computer.scopes.includes("settings:write"),
      };
    }),
  ];
}
