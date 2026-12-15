import { isRemoteComputerId, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import type { ProfileScopeParams } from "@/systems/profiles";
import { workspaceBadgeIdentity, type DataScope, type WorkspacePayload } from "@/systems/workspace";

import type { ComputerSessionsSource } from "../hooks/use-computer-sessions-sources";
import { qualifySessionGroupFoldKey } from "../hooks/use-session-group-folds";
import type { SessionLabelSourcesModel } from "../hooks/use-session-label-sources";
import type { useSessionSidebarState } from "../hooks/use-session-sidebar-state";
import type { SessionsBoardLane } from "../hooks/use-sessions-board";
import type { SessionsBoardComputerBand } from "../hooks/use-sessions-board-computers";
import { boardFilterSpecsForSource } from "../hooks/use-sessions-board-multi-pages";
import type { SessionBoardPayload } from "./session-board-contract";
import { sessionCatalogScopedFilters } from "./session-catalog-scope";
import {
  stripLabelQueryParams,
  translateLabelFiltersForTarget,
} from "./session-labels-query-model";
import type { SessionLabelViewState } from "./session-labels-types";
import { hasActiveLabelFilters } from "./session-labels-view-state";
import { computerWorkspaceBadgeIdentity } from "./session-list-computer-filter";
import {
  profileSessionGroups,
  projectSessionGroups,
  withInstanceProjectGroups,
  type SessionListGroupSpec,
} from "./session-list-groups";
import type { SessionListGroupBy } from "./session-list-preferences";
import { buildTogetherProfileGroups, buildTogetherProjectGroups } from "./session-list-together";
import { computerFoldKey, resolveComputerSectionFold } from "./session-sidebar-scope";
import type { SessionListFilters } from "../types";

function defaultBandFolded(source: ComputerSessionsSource): boolean {
  if (source.read === "offline" || source.read === "offline_empty") return true;
  if (source.read === "ok" && source.count === 0) return true;
  return false;
}

function workspaceNameResolverFor(
  workspaces: readonly WorkspacePayload[],
  allProjects: boolean,
  isRemote: boolean
): (session: SessionBoardPayload) => string | null {
  if (!allProjects) return () => null;
  const names = new Map(workspaces.map(workspace => [workspace.id, workspace.name]));
  return (session: SessionBoardPayload) =>
    isRemote
      ? computerWorkspaceBadgeIdentity(session.workspace_id, names, { isRemote: true }).name
      : workspaceBadgeIdentity(session.workspace_id, names).name;
}

function laneFiltersForGroup(
  group: SessionListGroupSpec,
  source: ComputerSessionsSource,
  scope: DataScope | null,
  shared: SessionListFilters,
  labelView?: SessionLabelViewState,
  labelSources?: SessionLabelSourcesModel
): SessionListFilters {
  const baseShared = stripLabelQueryParams(shared);
  const concreteProfile =
    group.pair?.profile ??
    ("profile" in group.lens && group.lens.profile
      ? group.lens.profile
      : labelSources?.sources.find(item => item.computerId === source.key)?.profileId);
  const translated = translateLabelFiltersForTarget({
    baseFilters: baseShared,
    computerId: source.key,
    profileId: concreteProfile,
    labelView,
    labelSources,
    mode: "board",
  });
  const effectiveLens: ProfileScopeParams =
    labelView && hasActiveLabelFilters(labelView) && concreteProfile
      ? { profile: concreteProfile }
      : group.lens;
  if (group.kind === "profile" && !source.isLocal && scope?.kind === "project") {
    const matched = source.matchedWorkspaceIds ?? [];
    return {
      ...translated.filters,
      all_workspaces: true,
      ...(matched.length > 0 ? { workspace_ids: [...matched] } : {}),
      ...effectiveLens,
    };
  }
  return sessionCatalogScopedFilters(group.scope, translated.filters, effectiveLens);
}

function buildLane(input: {
  group: SessionListGroupSpec;
  source: ComputerSessionsSource;
  scope: DataScope | null;
  shared: SessionListFilters;
  foldLens: string;
  sidebar: ReturnType<typeof useSessionSidebarState>;
  labelView?: SessionLabelViewState;
  labelSources?: SessionLabelSourcesModel;
}): SessionsBoardLane {
  const { group, source, scope, shared, foldLens, sidebar, labelView, labelSources } = input;
  const foldKey = qualifySessionGroupFoldKey(foldLens, group.key, source.key);
  const collapsed = sidebar.groupFlag(foldKey) ?? sidebar.groupFolds.has(foldKey);
  return {
    group,
    filters: laneFiltersForGroup(group, source, scope, shared, labelView, labelSources),
    collapsed,
    onToggle: () => sidebar.toggleGroup(foldKey),
  };
}

export function buildBandLanes(input: {
  source: ComputerSessionsSource;
  groupBy: SessionListGroupBy;
  scope: DataScope | null;
  localLens: ProfileScopeParams;
  shared: SessionListFilters;
  foldLens: string;
  sidebar: ReturnType<typeof useSessionSidebarState>;
  labelView?: SessionLabelViewState;
  labelSources?: SessionLabelSourcesModel;
}): SessionsBoardLane[] | null {
  const { source, groupBy, scope, localLens, shared, foldLens, sidebar, labelView, labelSources } =
    input;
  if (groupBy === "none") return null;
  if (source.read !== "ok" && source.read !== "offline") return null;
  if (groupBy === "project") {
    const lens: ProfileScopeParams = source.isLocal ? localLens : { all_profiles: true };
    const projectInput = {
      workspaces: source.workspaces,
      lens,
      computerId: source.key,
      offline: source.read === "offline",
    };
    return withInstanceProjectGroups(
      projectSessionGroups(source.facets, projectInput),
      source.residentWorkspaceIds ?? [],
      { ...projectInput, ready: source.facets !== undefined }
    ).map(group =>
      buildLane({ group, source, scope, shared, foldLens, sidebar, labelView, labelSources })
    );
  }
  const emptyRemoteProject =
    !source.isLocal && scope?.kind === "project" && (source.matchedWorkspaceIds?.length ?? 0) === 0;
  if (emptyRemoteProject) return [];
  const profileScope: DataScope =
    !source.isLocal && scope?.kind === "project" ? { kind: "all" } : (scope ?? { kind: "all" });
  return profileSessionGroups(source.facets, {
    profiles: source.profiles ?? [],
    scope: profileScope,
    computerId: source.key,
    offline: source.read === "offline",
  }).map(group =>
    buildLane({ group, source, scope, shared, foldLens, sidebar, labelView, labelSources })
  );
}

export function buildTogetherLanes(input: {
  enabled: boolean;
  groupBy: SessionListGroupBy;
  sources: readonly ComputerSessionsSource[];
  sourcesById: ReadonlyMap<ComputerId, ComputerSessionsSource>;
  scope: DataScope | null;
  localLens: ProfileScopeParams;
  shared: SessionListFilters;
  foldLens: string;
  sidebar: ReturnType<typeof useSessionSidebarState>;
  labelView?: SessionLabelViewState;
  labelSources?: SessionLabelSourcesModel;
}): SessionsBoardLane[] | null {
  const {
    enabled,
    groupBy,
    sources,
    sourcesById,
    scope,
    localLens,
    shared,
    foldLens,
    sidebar,
    labelView,
    labelSources,
  } = input;
  if (!enabled || groupBy === "none") return null;
  const specs =
    groupBy === "project"
      ? buildTogetherProjectGroups(sources, localLens)
      : buildTogetherProfileGroups(sources, scope ?? { kind: "all" });
  return specs.flatMap(group => {
    const source = sourcesById.get(group.computerId ?? LOCAL_COMPUTER_ID);
    return source
      ? [buildLane({ group, source, scope, shared, foldLens, sidebar, labelView, labelSources })]
      : [];
  });
}

export function buildComputerBands(input: {
  enabled: boolean;
  sources: readonly ComputerSessionsSource[];
  scope: DataScope | null;
  shared: SessionListFilters;
  localLens: ProfileScopeParams;
  groupBy: SessionListGroupBy;
  foldLens: string;
  sidebar: ReturnType<typeof useSessionSidebarState>;
  allProjects: boolean;
  labelView?: SessionLabelViewState;
  labelSources?: SessionLabelSourcesModel;
}): SessionsBoardComputerBand[] | null {
  const {
    enabled,
    sources,
    scope,
    shared,
    localLens,
    groupBy,
    foldLens,
    sidebar,
    allProjects,
    labelView,
    labelSources,
  } = input;
  if (!enabled) return null;
  return sources.map(source => {
    const foldKey = computerFoldKey(source.key);
    const defaultFolded = defaultBandFolded(source);
    const collapsed = resolveComputerSectionFold({
      flag: sidebar.groupFlag(foldKey),
      foldAll: sidebar.foldAll,
      defaultFolded,
    });
    const filterSpecs = boardFilterSpecsForSource(
      source,
      scope,
      shared,
      localLens,
      labelView,
      labelSources
    );
    const filterSpec = filterSpecs[0] ?? {
      filters: stripLabelQueryParams(shared),
      emptyRemoteMatch: true,
    };
    return {
      source,
      collapsed,
      onToggle: () => sidebar.toggleGroup(foldKey, defaultFolded),
      baseFilters: filterSpec.filters,
      emptyRemoteMatch: filterSpec.emptyRemoteMatch,
      lanes: buildBandLanes({
        source,
        groupBy,
        scope,
        localLens,
        shared,
        foldLens,
        sidebar,
        labelView,
        labelSources,
      }),
      boardCounts: source.facets?.facets.board,
      workspaceNameOf: workspaceNameResolverFor(source.workspaces, allProjects, !source.isLocal),
    };
  });
}

export function boardWorkspaceNameResolver(
  sources: readonly ComputerSessionsSource[],
  allProjects: boolean
) {
  const namesByComputer = new Map<ComputerId, ReadonlyMap<string, string>>(
    sources.map(source => [
      source.key,
      new Map(source.workspaces.map(workspace => [workspace.id, workspace.name])),
    ])
  );
  return (session: SessionBoardPayload): string | null => {
    if (!allProjects) return null;
    const computerId = session.computerId ?? LOCAL_COMPUTER_ID;
    const names = namesByComputer.get(computerId) ?? new Map<string, string>();
    return isRemoteComputerId(computerId)
      ? computerWorkspaceBadgeIdentity(session.workspace_id, names, { isRemote: true }).name
      : workspaceBadgeIdentity(session.workspace_id, names).name;
  };
}
