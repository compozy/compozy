import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import type {
  ComputerIconKind,
  ComputerPlatform,
} from "@/systems/computers/mocks/remote-computers-types";
import type { ProfileOwner, ProfileScopeParams } from "@/systems/profiles";
import {
  ownerDataScope,
  workspaceSelectorForScope,
  workspaceSelectorOrAll,
  type DataScope,
  type FocusedDataScope,
} from "@/systems/workspace/lib/destination";
import {
  workspaceBadgeIdentity,
  type WorkspaceBadgeIdentity,
} from "@/systems/workspace/lib/workspace-badge-identity";
import { workspaceWorkingLabel } from "@/systems/workspace/lib/workspace-working-label";

import type { fetchSessionFacets } from "../adapters/session-catalog-api";
import type { SessionListFilters } from "../types";
import { computerWorkspaceBadgeIdentity } from "./session-list-computer-filter";
import { sessionListSortParam, type SessionListSort } from "./session-list-preferences";
import { sessionListShelfNoun, type SessionListShelf } from "./session-list-shelf";

type SessionCatalogFacets = Awaited<ReturnType<typeof fetchSessionFacets>>;

/** Facet counts of one group, as the daemon served them (never page-derived). */
interface GroupFacets {
  all: number;
  working: number;
  needs_you: number;
  instances_needing_attention?: number;
}

/** One (computer, workspace, profile) tuple: the only place folders and manual order live (BR-11). */
export interface SessionListPair {
  computerId?: ComputerId;
  workspaceId: string;
  profile: string;
}

/**
 * One Group-by group: its identity, its server counts, and its own query, which
 * pages independently of every other group.
 */
export interface SessionListGroupSpec {
  key: string;
  kind: "project" | "profile";
  /** Project groups: the project badge (User for sessions without one). */
  badge?: WorkspaceBadgeIdentity;
  /** Profile groups: the profile owner. */
  owner?: ProfileOwner;
  total: number;
  working: number;
  needsYou: number;
  /** Always-on agents of this group waiting on the operator; main sessions stay out of `needsYou`. */
  instancesNeedingAttention: number;
  /** The group's own data scope. */
  scope: DataScope;
  /** The group's own profile lens. */
  lens: ProfileScopeParams;
  /** Set only when the group's own query is exactly one (workspace, profile) pair. */
  pair: SessionListPair | null;
  /** Owning daemon when the group represents a remote computer or a Together-layer group (`F5`, `F6`). */
  matchedWorkspaceIds?: readonly string[] | null;
  hasResident?: boolean;
  computerId?: ComputerId;
  /** Computer display name shown in Together-layer headers (`F6`). */
  computerName?: string;
  computerPlatform?: ComputerPlatform;
  computerIconKind?: ComputerIconKind;
  /** True when the owning computer is offline (dimmed, read-only). */
  offline?: boolean;
}

function counts(facets: GroupFacets) {
  return {
    total: facets.all,
    working: facets.working,
    needsYou: facets.needs_you,
    instancesNeedingAttention: facets.instances_needing_attention ?? 0,
  };
}

/** The pair a bounded scope and a single profile resolve to; `null` for any aggregate. */
export function sessionListPair(
  scope: DataScope | null,
  lens: ProfileScopeParams,
  computerId?: ComputerId
): SessionListPair | null {
  if (scope === null || scope.kind === "all" || !("profile" in lens) || !lens.profile) {
    return null;
  }
  return {
    ...(isRemoteComputerId(computerId) ? { computerId } : {}),
    workspaceId: workspaceSelectorForScope(scope),
    profile: lens.profile,
  };
}

/**
 * Project groups from `by_workspace`: User (`@user`) ALWAYS first (`US-001` AC-1.4),
 * followed by registered projects in switcher order, then unregistered ids.
 * Only groups with members exist; each reads its own scope under the list's lens.
 */
export function projectSessionGroups(
  facets: Pick<SessionCatalogFacets, "by_workspace"> | undefined,
  input: {
    workspaces: ReadonlyArray<{ id: string; name: string }>;
    lens: ProfileScopeParams;
    computerId?: ComputerId;
    computerName?: string;
    computerPlatform?: ComputerPlatform;
    computerIconKind?: ComputerIconKind;
    offline?: boolean;
    qualifyKey?: boolean;
  }
): SessionListGroupSpec[] {
  if (!facets) return [];
  const order = new Map(input.workspaces.map((workspace, index) => [workspace.id, index]));
  const rows = facets.by_workspace.flatMap(row =>
    row.facets.all > 0 || (row.facets.instances_needing_attention ?? 0) > 0
      ? [{ row, scope: ownerDataScope(row.workspace_id) }]
      : []
  );
  const rank = (scope: FocusedDataScope) =>
    scope.kind === "user" ? -1 : (order.get(scope.workspaceId) ?? order.size);
  rows.sort((left, right) => rank(left.scope) - rank(right.scope));
  return rows.map(({ row }) => projectSessionGroup(row.workspace_id, row.facets, input));
}

/** One project group: a workspace id (`""` for User) with its served counts. */
export function projectSessionGroup(
  workspaceId: string,
  facets: GroupFacets,
  input: {
    workspaces: ReadonlyArray<{ id: string; name: string }>;
    lens: ProfileScopeParams;
    computerId?: ComputerId;
    computerName?: string;
    computerPlatform?: ComputerPlatform;
    computerIconKind?: ComputerIconKind;
    offline?: boolean;
    qualifyKey?: boolean;
  }
): SessionListGroupSpec {
  const names = new Map(input.workspaces.map(workspace => [workspace.id, workspace.name]));
  const scope = ownerDataScope(workspaceId);
  const remote = isRemoteComputerId(input.computerId);
  const baseKey = scope.kind === "user" ? "user" : `project:${scope.workspaceId}`;
  const key =
    input.qualifyKey && input.computerId
      ? `project:${input.computerId}:${scope.kind === "user" ? "@user" : scope.workspaceId}`
      : baseKey;
  return {
    key,
    kind: "project",
    badge: remote
      ? computerWorkspaceBadgeIdentity(workspaceId, names, { isRemote: true })
      : workspaceBadgeIdentity(workspaceId, names),
    ...counts(facets),
    scope,
    lens: input.lens,
    pair: sessionListPair(scope, input.lens, input.computerId),
    ...(remote ? { computerId: input.computerId } : {}),
    ...(input.computerName !== undefined ? { computerName: input.computerName } : {}),
    ...(input.computerPlatform !== undefined ? { computerPlatform: input.computerPlatform } : {}),
    ...(input.computerIconKind !== undefined ? { computerIconKind: input.computerIconKind } : {}),
    ...(input.offline ? { offline: true } : {}),
  };
}

const EMPTY_GROUP_FACETS: GroupFacets = { all: 0, working: 0, needs_you: 0 };

/** Adds a project group for each scope that holds an always-on agent and no listed session yet. */
export function withInstanceProjectGroups(
  groups: SessionListGroupSpec[],
  workspaceIds: readonly string[],
  input: Parameters<typeof projectSessionGroup>[2] & { ready: boolean }
): SessionListGroupSpec[] {
  if (!input.ready) return groups;
  const listed = new Set(groups.map(group => group.key));
  const merged = [...groups];
  for (const id of new Set(workspaceIds)) {
    const group = { ...projectSessionGroup(id, EMPTY_GROUP_FACETS, input), hasResident: true };
    if (!listed.has(group.key)) {
      if (group.scope.kind === "user") merged.unshift(group);
      else merged.push(group);
    }
  }
  return merged.length === groups.length ? groups : merged;
}

/**
 * Profile groups from `by_profile`, in profile-list order; each reads the
 * list's scope through that one profile.
 */
export function profileSessionGroups(
  facets: Pick<SessionCatalogFacets, "by_profile"> | undefined,
  input: {
    profiles: readonly ProfileOwner[];
    scope: DataScope;
    matchedWorkspaceIds?: readonly string[] | null;
    computerId?: ComputerId;
    computerName?: string;
    computerPlatform?: ComputerPlatform;
    computerIconKind?: ComputerIconKind;
    offline?: boolean;
    qualifyKey?: boolean;
  }
): SessionListGroupSpec[] {
  if (!facets) return [];
  const remote = isRemoteComputerId(input.computerId);
  const matched = input.matchedWorkspaceIds;
  if (remote && input.scope.kind === "project" && matched?.length === 0) return [];
  const scope: DataScope =
    remote && input.scope.kind === "project" && matched?.length === 1
      ? { kind: "project", workspaceId: matched[0]! }
      : input.scope;
  const byId = new Map(facets.by_profile.map(row => [row.profile_id, row.facets]));
  return input.profiles.flatMap(owner => {
    const row = byId.get(owner.id);
    if (!row || row.all === 0) return [];
    const lens: ProfileScopeParams = { profile: owner.name };
    const key =
      input.qualifyKey && input.computerId
        ? `profile:${input.computerId}:${owner.id}`
        : `profile:${owner.id}`;
    return [
      {
        key,
        kind: "profile" as const,
        owner,
        ...counts(row),
        scope,
        lens,
        matchedWorkspaceIds: matched,
        pair:
          remote && matched && matched.length !== 1
            ? null
            : sessionListPair(scope, lens, input.computerId),
        ...(remote ? { computerId: input.computerId } : {}),
        ...(input.computerName !== undefined ? { computerName: input.computerName } : {}),
        ...(input.computerPlatform !== undefined
          ? { computerPlatform: input.computerPlatform }
          : {}),
        ...(input.computerIconKind !== undefined
          ? { computerIconKind: input.computerIconKind }
          : {}),
        ...(input.offline ? { offline: true } : {}),
      },
    ];
  });
}

/** A group's own page query: the list's shared filters in the order its pair allows. */
export function sessionListGroupFilters(
  view: { groupFilters: SessionListFilters; sort: SessionListSort; shelf: SessionListShelf },
  group: Pick<SessionListGroupSpec, "pair">,
  foldersLoaded = false
): SessionListFilters {
  return {
    ...view.groupFilters,
    ...(foldersLoaded ? { skip_total: false } : {}),
    sort: view.groupFilters.label_sort_group
      ? "label"
      : sessionListSortParam(view.sort, {
          singlePair: group.pair !== null,
          shelved: !foldersLoaded && view.shelf !== "active",
        }),
  };
}

/**
 * The project (a workspace id or `@user`) and profile a group settles; an axis
 * the group spans — All projects or All profiles — stays `null`.
 */
export function sessionListGroupTarget(
  group: Pick<
    SessionListGroupSpec,
    "pair" | "scope" | "lens" | "computerId" | "matchedWorkspaceIds"
  >
) {
  const computerId = group.pair?.computerId ?? group.computerId;
  return {
    ...(isRemoteComputerId(computerId) ? { computerId } : {}),
    workspaceId:
      group.pair?.workspaceId ??
      (isRemoteComputerId(computerId) && (group.matchedWorkspaceIds?.length ?? 0) > 1
        ? null
        : workspaceSelectorOrAll(group.scope)),
    profile: group.pair?.profile ?? ("profile" in group.lens ? group.lens.profile : null) ?? null,
  };
}

/** What a group's header names: its project (User included) or its profile. */
export function sessionListGroupName(group: Pick<SessionListGroupSpec, "badge" | "owner">): string {
  return group.badge?.name ?? group.owner?.name ?? "group";
}

/** What the collapsed signal says, for a name that replaces the header's content. */
export function sessionListGroupSignalLabel(
  group: Pick<SessionListGroupSpec, "needsYou" | "working">
): string | null {
  if (group.needsYou > 0) return needsYouLabel(group.needsYou);
  return group.working > 0 ? workspaceWorkingLabel(group.working) : null;
}

/**
 * The sidebar's collapsed-header leading glyph name: it draws needs-you over working
 * (#1926), so its name reports both, e.g. "1 needs you, 4 sessions working".
 */
export function sessionListLeadingSignalLabel(
  group: Pick<SessionListGroupSpec, "needsYou" | "working">
): string | null {
  const parts = [
    group.needsYou > 0 ? needsYouLabel(group.needsYou) : null,
    group.working > 0 ? workspaceWorkingLabel(group.working) : null,
  ].filter(part => part !== null);
  return parts.length > 0 ? parts.join(", ") : null;
}

function needsYouLabel(count: number): string {
  return `${count} need${count === 1 ? "s" : ""} you`;
}

/**
 * An empty group names itself, never the list's profile: inside the project
 * group "compozy" the empty state is "No sessions in compozy yet." (#1085).
 */
export function sessionListGroupEmptyMessage(
  group: Pick<SessionListGroupSpec, "badge" | "owner">,
  shelf: SessionListShelf
): string {
  return `No ${sessionListShelfNoun(shelf)} in ${sessionListGroupName(group)} yet.`;
}
