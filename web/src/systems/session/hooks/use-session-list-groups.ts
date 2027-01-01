import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import { useQuery } from "@tanstack/react-query";

import { isRemoteComputerId, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import { useAgentInstances, type AgentInstancePayload } from "@/systems/agent";
import { useProfiles, type ProfileOwner, type ProfileScopeParams } from "@/systems/profiles";
import { breadthQuery, sessionCatalogBreadthParams, type DataScope } from "@/systems/workspace";

import { alwaysOnResidentProfileIds } from "../lib/always-on-drawer-target";
import { sessionFacetsOptions } from "../lib/session-catalog-options";
import { computerReadFilters } from "../lib/session-list-filter";
import type { SessionListFilters } from "../types";
import {
  sessionListSearchPopulation,
  sessionListShelfFilters,
  sessionListShelfPredicate,
  sessionListWorktree,
  type SessionListShelf,
} from "../lib/session-list-shelf";
import {
  profileSessionGroups,
  projectSessionGroups,
  withInstanceProjectGroups,
  type SessionListGroupSpec,
} from "../lib/session-list-groups";
import {
  sessionListSubagentsParam,
  type SessionListGroupBy,
} from "../lib/session-list-preferences";
import {
  useMultiProfileLabelFacets,
  type MultiProfileLabelOption,
} from "./use-session-list-multi-profile-labels";

export interface SessionListGroupsInput {
  /** The grouping that renders; `none` reads nothing here. */
  groupBy: SessionListGroupBy;
  scope: DataScope | null;
  lens: ProfileScopeParams;
  workspaces: ReadonlyArray<{ id: string; name: string }>;
  /** Active, the archive, or Later: groups list only that population. */
  shelf: SessionListShelf;
  /** The window's "Show automation runs" (#1355). */
  showAutomation?: boolean;
  /** The Filter's value facets as query parameters: groups and counts cover only matches. */
  filterParams?: SessionListFilters;
  search?: string;
  /** The list's worktree restriction: groups and counts cover only its sessions. */
  worktreeId?: string;
  enabled: boolean;
  /**
   * The population filters of a surface that reads its own rows differently from
   * the list (the board: every subagent, children per "Hide child sessions"), so
   * group membership and totals count exactly the rows that surface shows.
   */
  population?: Pick<SessionListFilters, "children" | "subagents">;
  /**
   * The session list's `exclude`: pinned sessions show in its Pinned section, so its groups and
   * their counts leave them out and a group whose only session is pinned is not listed.
   */
  pinned?: SessionListFilters["pinned"];
  /** A surface with no stream of its own for a group re-reads the counts on this interval. */
  refetchInterval?: number;
  /** Target daemon when reading a remote computer's groups (`F5`). */
  computerId?: ComputerId;
  /** Matched workspace ids on a remote computer when the topbar focuses one project (`Q5`). */
  matchedWorkspaceIds?: readonly string[] | null;
  /** Per-profile facets fan-out when label constraints are active on a multi-profile computer. */
  multiProfileLabel?: MultiProfileLabelOption;
}

export interface SessionListGroupsModel {
  groups: SessionListGroupSpec[];
  loading: boolean;
  /** The `instance_threads` mode the facets read applied; absent from an older daemon. */
  instanceThreads?: "include" | "exclude" | "only";
  /** The facets read failed: no group can be listed until a retry. */
  error?: { retry: () => void };
}

function isEmptyRemoteProjectMatch(
  computerId: ComputerId,
  scope: DataScope | null,
  matchedWorkspaceIds: readonly string[] | null | undefined
): boolean {
  return (
    isRemoteComputerId(computerId) &&
    scope?.kind === "project" &&
    matchedWorkspaceIds != null &&
    matchedWorkspaceIds.length === 0
  );
}

function buildGroupFacetFilters(
  input: SessionListGroupsInput,
  computerId: ComputerId
): SessionListFilters {
  return {
    ...sessionListFacetFilters({
      scope: input.scope,
      lens: input.lens,
      shelf: input.shelf,
      showAutomation: input.showAutomation,
      filterParams: input.filterParams,
      search: input.search,
      worktreeId: input.worktreeId,
      population: input.population,
      computerId,
      matchedWorkspaceIds: input.matchedWorkspaceIds,
    }),
    ...(input.pinned ? { pinned: input.pinned } : {}),
  };
}

/**
 * Group-by groups for one session list (ADR-004). Membership and counts come
 * from one facets read (`by_workspace`, `by_profile`) — complete, never derived
 * from a loaded page — so an off-page group and its needs-you dot still show.
 * Each group then reads its own catalog page, independently.
 */
export function useSessionListGroups(input: SessionListGroupsInput): SessionListGroupsModel {
  const locale = useLocale();
  const {
    groupBy,
    scope,
    lens,
    workspaces,
    shelf,
    search,
    enabled,
    computerId = LOCAL_COMPUTER_ID,
    matchedWorkspaceIds,
  } = input;
  const remote = isRemoteComputerId(computerId);
  const grouped = shouldReadSessionListGroups(
    { enabled, groupBy, scope, matchedWorkspaceIds },
    remote
  );
  const facetFilters = buildGroupFacetFilters(input, computerId);
  const facets = useGroupFacets(grouped, facetFilters, input, computerId);
  const byProfile = grouped && groupBy === "profile";
  const profiles = useProfiles(byProfile, remote ? computerId : undefined);
  const instances = useAgentInstances(remote ? computerId : undefined);
  const groups = resolveGroups(grouped, {
    locale,
    groupBy,
    scope,
    lens,
    workspaces,
    computerId,
    facets: grouped ? facets.data : undefined,
    matchedWorkspaceIds,
    // A project or profile whose only resident is an agent still gets its group.
    residents: shelf === "active" && !search && !input.filterParams?.q ? instances : [],
    profiles: profiles.data,
  });
  return groupsModel(groups, grouped, facets, byProfile ? profiles : null);
}

/**
 * The facets read behind a list's groups: one read, or one per profile while label constraints
 * are active on a multi-profile computer. Both hooks always run; only the chosen one reads.
 */
function useGroupFacets(
  grouped: boolean,
  facetFilters: SessionListFilters,
  { refetchInterval, multiProfileLabel }: SessionListGroupsInput,
  computerId: ComputerId
) {
  const useMultiProfile = grouped && multiProfileLabel?.enabled === true;
  const singleFacets = useQuery({
    ...sessionFacetsOptions(facetFilters, computerId),
    enabled: grouped && !useMultiProfile,
    ...(refetchInterval ? { refetchInterval } : {}),
  });
  const multiFacets = useMultiProfileLabelFacets({
    baseFilters: facetFilters,
    computerId,
    labelView: multiProfileLabel?.labelView,
    labelSources: multiProfileLabel?.labelSources,
    enabled: useMultiProfile,
  });
  return useMultiProfile ? multiFacets : singleFacets;
}

/** The groups model: its groups, the applied `instance_threads`, loading and failure. */
function groupsModel(
  groups: SessionListGroupSpec[],
  grouped: boolean,
  facets: ReturnType<typeof useGroupFacets>,
  profiles: { isLoading: boolean; isError: boolean; refetch: () => unknown } | null
): SessionListGroupsModel {
  const instanceThreads = grouped ? facets.data?.instance_threads : undefined;
  return {
    groups,
    ...(instanceThreads ? { instanceThreads } : {}),
    loading: grouped && (facets.isLoading || (profiles !== null && profiles.isLoading)),
    error: groupsFailure(grouped, facets, profiles),
  };
}

function shouldReadSessionListGroups(
  {
    enabled,
    groupBy,
    scope,
    matchedWorkspaceIds,
  }: Pick<SessionListGroupsInput, "enabled" | "groupBy" | "scope" | "matchedWorkspaceIds">,
  remote: boolean
): boolean {
  if (!enabled || groupBy === "none" || scope === null) return false;
  return !(remote && scope.kind === "project" && matchedWorkspaceIds?.length === 0);
}

function resolveGroups(
  grouped: boolean,
  input: Pick<
    SessionListGroupsInput,
    "groupBy" | "scope" | "lens" | "workspaces" | "computerId" | "matchedWorkspaceIds"
  > & {
    locale: Locale;
    facets: Parameters<typeof projectSessionGroups>[0] & Parameters<typeof profileSessionGroups>[0];
    residents: readonly AgentInstancePayload[];
    profiles: ReturnType<typeof useProfiles>["data"];
  }
): SessionListGroupSpec[] {
  const { groupBy, scope, lens, workspaces, computerId, facets, residents, profiles } = input;
  if (!grouped || scope === null) return [];
  if (groupBy === "project") {
    return withInstanceProjectGroups(
      projectSessionGroups(facets, { workspaces, lens, computerId }, input.locale),
      residents.map(instance => instance.workspace_id),
      { workspaces, lens, computerId, ready: facets !== undefined },
      input.locale
    );
  }
  return profileSessionGroups(profiles ? facets : undefined, {
    profiles: profileOwners(profiles),
    scope,
    matchedWorkspaceIds: input.matchedWorkspaceIds,
    computerId,
    residentProfileIds: alwaysOnResidentProfileIds(residents, scope, input.matchedWorkspaceIds),
  });
}

/**
 * The one facets query a list's counts read — group membership and the totals
 * footer alike: the list's breadth and lens over its population.
 */
export function sessionListFacetFilters({
  scope,
  lens,
  shelf,
  showAutomation,
  filterParams,
  search,
  worktreeId,
  population,
  computerId,
  matchedWorkspaceIds,
}: Pick<
  SessionListGroupsInput,
  | "scope"
  | "lens"
  | "shelf"
  | "showAutomation"
  | "filterParams"
  | "search"
  | "worktreeId"
  | "population"
  | "computerId"
  | "matchedWorkspaceIds"
>): SessionListFilters {
  // A search reaches automation runs, so their groups must survive the counts.
  const { exclude_automation: hideAutomation, ...shelfFilters } = sessionListShelfFilters(
    shelf,
    showAutomation
  );
  const breadth =
    isRemoteComputerId(computerId) &&
    scope?.kind === "project" &&
    matchedWorkspaceIds &&
    matchedWorkspaceIds.length > 0
      ? { all_workspaces: true, workspace_ids: [...matchedWorkspaceIds] }
      : sessionCatalogBreadthParams(breadthQuery(scope ?? { kind: "all" }));
  const worktree = sessionListWorktree(worktreeId, search);
  return sessionListShelfPredicate(shelf, {
    ...breadth,
    ...(population ?? { subagents: sessionListSubagentsParam(search, shelf) }),
    ...(worktree ? { worktree } : {}),
    ...shelfFilters,
    ...sessionListSearchPopulation(shelf, search),
    ...(hideAutomation && !search?.trim() ? { exclude_automation: true } : {}),
    // A local Project names local workspaces: a remote read keeps its own breadth.
    ...(filterParams ? computerReadFilters(filterParams, !isRemoteComputerId(computerId)) : {}),
    ...lens,
  });
}

function profileOwners(rows: ReturnType<typeof useProfiles>["data"]): ProfileOwner[] {
  return (rows ?? []).map(row => ({
    id: row.id,
    name: row.name,
    color: row.color,
    icon: row.icon,
    emoji: row.emoji,
    archived: row.archived_at != null,
  }));
}

/** The facets read, and under profile grouping the profile list, retry together. */
function groupsFailure(
  grouped: boolean,
  facets: { isError: boolean; refetch: () => unknown },
  profiles: { isError: boolean; refetch: () => unknown } | null
): SessionListGroupsModel["error"] {
  if (!grouped || !(facets.isError || profiles?.isError)) return undefined;
  return {
    retry: () => {
      void facets.refetch();
      if (profiles) void profiles.refetch();
    },
  };
}

/** Session totals by derived state for the sidebar footer (issue #1044). */
export interface SessionListTotals {
  needsYou: number;
  working: number;
  idle: number;
}

function resolveSessionListTotalsValue(input: {
  emptyRemoteMatch: boolean;
  listEnabled: boolean;
  shelf: SessionListShelf;
  enabled: boolean;
  facets: { needs_you: number; working: number; idle: number } | undefined;
}): SessionListTotals | undefined {
  if (input.emptyRemoteMatch && input.listEnabled && input.shelf === "active") {
    return { needsYou: 0, working: 0, idle: 0 };
  }
  if (!input.enabled || !input.facets) return undefined;
  return {
    needsYou: input.facets.needs_you,
    working: input.facets.working,
    idle: input.facets.idle,
  };
}

/**
 * The footer's totals over the list's whole scope — exact facet counts, never a
 * loaded page. Grouped lists share their groups' facets query only under Inline:
 * under Strip/Drawer the groups read with `instance_threads=exclude` while the
 * footer keeps counting the agents' threads, so this is a second facets request.
 */
export function useSessionListTotals({
  scope,
  lens,
  search,
  worktreeId,
  shelf,
  showAutomation,
  filterParams,
  enabled: listEnabled,
  computerId = LOCAL_COMPUTER_ID,
  matchedWorkspaceIds,
  multiProfileLabel,
}: {
  scope: DataScope | null;
  lens: ProfileScopeParams;
  search: string;
  worktreeId?: string;
  /** The archive and Later count nothing live, so they show no totals. */
  shelf: SessionListShelf;
  /** The window's "Show automation runs" (#1355): the totals count what the list shows. */
  showAutomation?: boolean;
  /** The Filter's value facets: the totals count what the list shows. */
  filterParams?: SessionListFilters;
  enabled: boolean;
  computerId?: ComputerId;
  matchedWorkspaceIds?: readonly string[] | null;
  multiProfileLabel?: MultiProfileLabelOption;
}): SessionListTotals | undefined {
  const emptyRemoteMatch = isEmptyRemoteProjectMatch(computerId, scope, matchedWorkspaceIds);
  const enabled = listEnabled && scope !== null && shelf === "active" && !emptyRemoteMatch;
  const useMultiProfile = enabled && multiProfileLabel?.enabled === true;
  const totalFilters = sessionListFacetFilters({
    scope,
    lens,
    shelf: "active",
    showAutomation,
    filterParams,
    search,
    worktreeId,
    computerId,
    matchedWorkspaceIds,
  });
  const singleFacets = useQuery({
    ...sessionFacetsOptions(totalFilters, computerId),
    enabled: enabled && !useMultiProfile,
  }).data?.facets;
  const multiFacets = useMultiProfileLabelFacets({
    baseFilters: totalFilters,
    computerId,
    labelView: multiProfileLabel?.labelView,
    labelSources: multiProfileLabel?.labelSources,
    enabled: useMultiProfile,
  }).data?.facets;
  return resolveSessionListTotalsValue({
    emptyRemoteMatch,
    listEnabled,
    shelf,
    enabled,
    facets: useMultiProfile ? multiFacets : singleFacets,
  });
}

/**
 * How many sessions the list's scope holds in Later — the toolbar toggle's
 * count. The daemon reports it on the active facets read the footer totals
 * already make, so the toggle adds no request per catalog wake; `undefined`
 * until it loads.
 */
export function useSessionListLaterCount({
  scope,
  lens,
  worktreeId,
  enabled,
  computerId = LOCAL_COMPUTER_ID,
  matchedWorkspaceIds,
}: {
  scope: DataScope | null;
  lens: ProfileScopeParams;
  worktreeId?: string;
  enabled: boolean;
  computerId?: ComputerId;
  matchedWorkspaceIds?: readonly string[] | null;
}): number | undefined {
  const emptyRemoteMatch = isEmptyRemoteProjectMatch(computerId, scope, matchedWorkspaceIds);
  const data = useQuery({
    ...sessionFacetsOptions(
      sessionListFacetFilters({
        scope,
        lens,
        shelf: "active",
        worktreeId,
        computerId,
        matchedWorkspaceIds,
      }),
      computerId
    ),
    enabled: enabled && scope !== null && !emptyRemoteMatch,
  }).data;
  if (emptyRemoteMatch && enabled) return 0;
  // The daemon omits the total when nothing is parked.
  return enabled && scope !== null && data ? (data.later ?? 0) : undefined;
}

/**
 * How many sessions the list's scope holds in the archive — the "Clean up history" footer's
 * count (#1717). Read only while the archive shelf shows; `undefined` until it loads.
 */
export function useSessionListArchivedCount({
  scope,
  lens,
  enabled,
  computerId = LOCAL_COMPUTER_ID,
  matchedWorkspaceIds,
}: {
  scope: DataScope | null;
  lens: ProfileScopeParams;
  enabled: boolean;
  computerId?: ComputerId;
  matchedWorkspaceIds?: readonly string[] | null;
}): number | undefined {
  const emptyRemoteMatch = isEmptyRemoteProjectMatch(computerId, scope, matchedWorkspaceIds);
  const count = useQuery({
    ...sessionFacetsOptions(
      sessionListFacetFilters({
        scope,
        lens,
        shelf: "archive",
        computerId,
        matchedWorkspaceIds,
      }),
      computerId
    ),
    enabled: enabled && scope !== null && !emptyRemoteMatch,
  }).data?.facets.all;
  if (!enabled || scope === null) return undefined;
  return emptyRemoteMatch ? 0 : count;
}
