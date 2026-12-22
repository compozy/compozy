import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import type { AgentInstancePayload } from "@/systems/agent";
import type { ProfileScopeParams } from "@/systems/profiles";
import { workspaceSelectorOrAll, type DataScope } from "@/systems/workspace";

import { instancesInScope } from "./always-on-scope";
import { sessionListGroupTarget, type SessionListGroupSpec } from "./session-list-groups";

/** What one drawer or strip covers: its fold key, the catalog read its open block makes, its agents. */
export interface AlwaysOnDrawerTarget {
  key: string;
  scope: DataScope;
  lens: ProfileScopeParams;
  computerId?: ComputerId;
  matchedWorkspaceIds?: readonly string[] | null;
  /** The instances this drawer stands for, from the computer's instance list. */
  select: (instances: readonly AgentInstancePayload[]) => readonly AgentInstancePayload[];
}

/** A project or profile group's target (US-003, US-005, US-006 AC-2). User is the `@user` scope. */
export function groupAlwaysOnDrawerTarget(group: SessionListGroupSpec): AlwaysOnDrawerTarget {
  const computerId = group.pair?.computerId ?? group.computerId;
  const target = sessionListGroupTarget(group);
  const ownerId = group.owner?.id;
  return {
    key: group.key,
    scope: group.scope,
    lens: group.lens,
    computerId,
    matchedWorkspaceIds: group.matchedWorkspaceIds,
    select: instances =>
      group.kind === "profile"
        ? instances.filter(instance => instance.profile_id === ownerId)
        : target.workspaceId === null
          ? []
          : instancesInScope(instances, target.workspaceId),
  };
}

/**
 * A headerless list's target (US-006 AC-1): the agents in view. Remote keys carry the computer so
 * sign-out and removal evict them like group folds.
 */
export function topAlwaysOnDrawerTarget(input: {
  scope?: DataScope | null;
  lens?: ProfileScopeParams;
  computerId?: ComputerId;
  matchedWorkspaceIds?: readonly string[] | null;
}): AlwaysOnDrawerTarget {
  const { computerId, matchedWorkspaceIds, scope } = input;
  const remote = isRemoteComputerId(computerId);
  const place = scope ? workspaceSelectorOrAll(scope) : null;
  const matched = matchedWorkspaceIds ? new Set(matchedWorkspaceIds) : null;
  return {
    key: remote ? `project:${computerId}:always-on` : "always-on",
    scope: scope ?? { kind: "all" },
    lens: input.lens ?? { all_profiles: true },
    computerId,
    matchedWorkspaceIds,
    select: instances =>
      matched
        ? instances.filter(instance => matched.has(instance.workspace_id))
        : place === null
          ? instances
          : instancesInScope(instances, place),
  };
}
