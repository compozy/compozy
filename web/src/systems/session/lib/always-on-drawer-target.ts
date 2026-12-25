import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import type { AgentInstancePayload } from "@/systems/agent";
import type { ProfileScopeParams } from "@/systems/profiles";
import { workspaceSelectorOrAll, type DataScope } from "@/systems/workspace";

import { alwaysOnCounted, instancesInScope } from "./always-on-scope";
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
    select:
      group.kind === "profile"
        ? instances =>
            inListScope(instances, group.scope, group.matchedWorkspaceIds).filter(
              instance => instance.profile_id === ownerId
            )
        : instances =>
            target.workspaceId === null ? [] : instancesInScope(instances, target.workspaceId),
  };
}

/**
 * Whether a drawer's or strip's agents may sit in a profile the instance read could not reach: a
 * one-profile target only in its own profile, an All profiles target in any (#2471). Their agents
 * are unknown, not absent, while the list still leaves their threads out.
 */
export function alwaysOnTargetUnread(
  target: Pick<AlwaysOnDrawerTarget, "lens">,
  unreadProfiles: readonly string[]
): boolean {
  if (unreadProfiles.length === 0) return false;
  return "profile" in target.lens ? unreadProfiles.includes(target.lens.profile) : true;
}

/**
 * Whether a grouped list reports its instance read state at list level (#2471). A read that failed
 * for every profile always does, beside any shown group's own notice: with no agent read, a group
 * that holds only agents is hidden, and only the list can say so (operator decision O-1). An
 * unread profile does when no shown group (online and expanded, so its drawer or strip mounts its
 * read notice) covers it.
 */
export function alwaysOnReadUnreported(
  groups: readonly SessionListGroupSpec[],
  collapsedGroupKeys: Pick<ReadonlySet<string>, "has">,
  read: { failed: boolean; unreadProfiles: readonly string[] }
): boolean {
  if (read.failed) return true;
  const reporting = groups.filter(group => !group.offline && !collapsedGroupKeys.has(group.key));
  return read.unreadProfiles.some(
    profile =>
      !reporting.some(group => alwaysOnTargetUnread(groupAlwaysOnDrawerTarget(group), [profile]))
  );
}

/**
 * The instances inside a list's workspace scope: on a remote computer the workspaces matched to
 * it, else the focused project or User scope, or every scope under All projects (BR-3).
 */
function inListScope(
  instances: readonly AgentInstancePayload[],
  scope: DataScope | null | undefined,
  matchedWorkspaceIds: readonly string[] | null | undefined
): readonly AgentInstancePayload[] {
  if (matchedWorkspaceIds) {
    const matched = new Set(matchedWorkspaceIds);
    return instances.filter(instance => matched.has(instance.workspace_id));
  }
  const place = scope ? workspaceSelectorOrAll(scope) : null;
  return place === null ? instances : instancesInScope(instances, place);
}

/**
 * The profiles holding a non-archived agent in a list's scope: under Group by Profile each keeps
 * its group, and so its drawer or strip, with no session rows (US-003 EC-3, US-006 AC-2).
 */
export function alwaysOnResidentProfileIds(
  instances: readonly AgentInstancePayload[],
  scope: DataScope,
  matchedWorkspaceIds: readonly string[] | null | undefined
): string[] {
  return alwaysOnCounted(inListScope(instances, scope, matchedWorkspaceIds)).map(
    instance => instance.profile_id
  );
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
  return {
    key: remote ? `project:${computerId}:always-on` : "always-on",
    scope: scope ?? { kind: "all" },
    lens: input.lens ?? { all_profiles: true },
    computerId,
    matchedWorkspaceIds,
    select: instances => inListScope(instances, scope, matchedWorkspaceIds),
  };
}
