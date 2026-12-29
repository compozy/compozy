import type { Locale } from "@compozy/i18n";
import { isRemoteComputerId, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import type { ProfileScopeParams } from "@/systems/profiles";
import { workspaceBadgeIdentity, type DataScope, type WorkspacePayload } from "@/systems/workspace";

import type { ComputerSessionsSource } from "../hooks/use-computer-sessions-sources";
import { qualifySessionGroupFoldKey } from "./session-group-fold-keys";
import type { SessionLabelSourcesModel } from "../hooks/use-session-label-sources";
import type { useSessionSidebarState } from "../hooks/use-session-sidebar-state";
import type { SessionsBoardLane } from "../hooks/use-sessions-board";
import type { SessionsBoardComputerBand } from "../hooks/use-sessions-board-computers";
import { boardFiltersForSource } from "./session-board-multi-specs";
import type { SessionBoardPayload } from "./session-board-contract";
import {
  buildBoardLabelBandRead,
  buildBoardLabelLaneRead,
  hasStatusBoardLabelConstraints,
} from "./session-board-label-status";
import { boardFilterSpecsForSource } from "./session-board-multi-specs";
import { sessionCatalogScopedFilters } from "./session-catalog-scope";
import { stripLabelQueryParams } from "./session-labels-query-model";
import type { SessionLabelViewState } from "./session-labels-types";
import { hasActiveLabelFilters } from "./session-labels-view-state";
import { resolveTogetherWorkspaceMatchState } from "./session-together-frontier";
import { computerWorkspaceBadgeIdentity } from "./session-list-computer-filter";
import {
  profileSessionGroups,
  projectSessionGroups,
  withInstanceProjectGroups,
  type SessionListGroupSpec,
} from "./session-list-groups";
import { computerReadFilters } from "./session-list-filter";
import type { SessionListGroupBy, SessionListSort } from "./session-list-preferences";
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
  isRemote: boolean,
  locale: Locale
): (session: SessionBoardPayload) => string | null {
  if (!allProjects) return () => null;
  const names = new Map(workspaces.map(workspace => [workspace.id, workspace.name]));
  return (session: SessionBoardPayload) =>
    isRemote
      ? computerWorkspaceBadgeIdentity(session.workspace_id, names, locale, { isRemote: true }).name
      : workspaceBadgeIdentity(session.workspace_id, names, locale).name;
}

function laneFiltersForGroup(
  group: SessionListGroupSpec,
  source: ComputerSessionsSource,
  scope: DataScope | null,
  shared: SessionListFilters,
  labelSources?: SessionLabelSourcesModel
): SessionListFilters {
  const baseShared = computerReadFilters(stripLabelQueryParams(shared), source.isLocal);
  const filters: SessionListFilters =
    labelSources?.hasAnySupportedSource || shared.include_labels
      ? { ...baseShared, include_labels: true }
      : baseShared;
  if (group.kind === "profile" && !source.isLocal && scope?.kind === "project") {
    const matched = source.matchedWorkspaceIds ?? [];
    return {
      ...filters,
      all_workspaces: true,
      ...(matched.length > 0 ? { workspace_ids: [...matched] } : {}),
      ...group.lens,
    };
  }
  return sessionCatalogScopedFilters(group.scope, filters, group.lens);
}

function buildLane(input: {
  group: SessionListGroupSpec;
  source: ComputerSessionsSource;
  scope: DataScope | null;
  localLens: ProfileScopeParams;
  shared: SessionListFilters;
  sort: SessionListSort;
  foldLens: string;
  sidebar: ReturnType<typeof useSessionSidebarState>;
  labelView?: SessionLabelViewState;
  labelSources?: SessionLabelSourcesModel;
}): SessionsBoardLane {
  const {
    group,
    source,
    scope,
    localLens,
    shared,
    sort,
    foldLens,
    sidebar,
    labelView,
    labelSources,
  } = input;
  const foldKey = qualifySessionGroupFoldKey(foldLens, group.key, source.key);
  const collapsed = sidebar.groupFlag(foldKey) ?? sidebar.groupFolds.has(foldKey);
  const labelRead = buildBoardLabelLaneRead({
    group,
    source,
    boardScope: scope,
    localLens,
    shared,
    sort,
    labelView,
    labelSources,
  });
  return {
    group,
    filters: laneFiltersForGroup(group, source, scope, shared, labelSources),
    ...(labelRead ? { labelRead } : {}),
    collapsed,
    onToggle: () => sidebar.toggleGroup(foldKey),
  };
}

export function buildBandLanes(input: {
  locale: Locale;
  source: ComputerSessionsSource;
  groupBy: SessionListGroupBy;
  scope: DataScope | null;
  localLens: ProfileScopeParams;
  shared: SessionListFilters;
  sort: SessionListSort;
  foldLens: string;
  sidebar: ReturnType<typeof useSessionSidebarState>;
  labelView?: SessionLabelViewState;
  labelSources?: SessionLabelSourcesModel;
}): SessionsBoardLane[] | null {
  const {
    source,
    groupBy,
    scope,
    localLens,
    shared,
    sort,
    foldLens,
    sidebar,
    labelView,
    labelSources,
  } = input;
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
      projectSessionGroups(source.facets, projectInput, input.locale),
      source.residentWorkspaceIds ?? [],
      { ...projectInput, ready: source.facets !== undefined },
      input.locale
    ).map(group =>
      buildLane({
        group,
        source,
        scope,
        localLens,
        shared,
        sort,
        foldLens,
        sidebar,
        labelView,
        labelSources,
      })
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
    buildLane({
      group,
      source,
      scope,
      localLens,
      shared,
      sort,
      foldLens,
      sidebar,
      labelView,
      labelSources,
    })
  );
}

export function buildTogetherLanes(input: {
  locale: Locale;
  enabled: boolean;
  groupBy: SessionListGroupBy;
  sources: readonly ComputerSessionsSource[];
  sourcesById: ReadonlyMap<ComputerId, ComputerSessionsSource>;
  scope: DataScope | null;
  localLens: ProfileScopeParams;
  shared: SessionListFilters;
  sort: SessionListSort;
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
    sort,
    foldLens,
    sidebar,
    labelView,
    labelSources,
  } = input;
  if (!enabled || groupBy === "none") return null;
  const specs =
    groupBy === "project"
      ? buildTogetherProjectGroups(sources, localLens, input.locale)
      : buildTogetherProfileGroups(sources, scope ?? { kind: "all" });
  return specs.flatMap(group => {
    const source = sourcesById.get(group.computerId ?? LOCAL_COMPUTER_ID);
    return source
      ? [
          buildLane({
            group,
            source,
            scope,
            localLens,
            shared,
            sort,
            foldLens,
            sidebar,
            labelView,
            labelSources,
          }),
        ]
      : [];
  });
}

function buildBandLabelProbeFilters(input: {
  source: ComputerSessionsSource;
  scope: DataScope | null;
  shared: SessionListFilters;
  localLens: ProfileScopeParams;
  labelView?: SessionLabelViewState;
  labelSources?: SessionLabelSourcesModel;
}): SessionListFilters[] | undefined {
  const { source, scope, shared, localLens, labelView, labelSources } = input;
  if (!labelView || !hasActiveLabelFilters(labelView)) return undefined;
  if (source.isLocal || scope === null || !labelSources) return [];
  if (source.profilesStatus !== undefined && source.profilesStatus !== "ok") return [];
  const matchState = resolveTogetherWorkspaceMatchState(source, scope.kind === "project");
  if (matchState !== "matched") return [];
  const okCatalogs = labelSources.sources.filter(
    catalog => catalog.computerId === source.key && catalog.status === "ok"
  );
  if (okCatalogs.length === 0) return [];
  const okSources: SessionLabelSourcesModel = {
    ...labelSources,
    sources: okCatalogs,
  };
  const filterOnlyLabelView: SessionLabelViewState = {
    ...labelView,
    groupBy: null,
    columnGroup: null,
    sortGroup: null,
  };
  return boardFilterSpecsForSource(
    source,
    scope,
    shared,
    localLens,
    filterOnlyLabelView,
    okSources
  ).flatMap(spec => (spec.emptyRemoteMatch ? [] : [{ ...spec.filters, limit: 1 }]));
}

export function buildComputerBands(input: {
  locale: Locale;
  enabled: boolean;
  sources: readonly ComputerSessionsSource[];
  scope: DataScope | null;
  shared: SessionListFilters;
  sort: SessionListSort;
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
    sort,
    localLens,
    groupBy,
    foldLens,
    sidebar,
    allProjects,
    labelView,
    labelSources,
  } = input;
  if (!enabled) return null;
  const labelConstrained = hasStatusBoardLabelConstraints(labelView);
  const strippedShared = stripLabelQueryParams(shared);
  const baseWithInclude: SessionListFilters =
    labelSources?.hasAnySupportedSource || shared.include_labels
      ? { ...strippedShared, include_labels: true }
      : strippedShared;
  return sources.map(source => {
    const foldKey = computerFoldKey(source.key);
    const defaultFolded = defaultBandFolded(source);
    const collapsed = resolveComputerSectionFold({
      flag: sidebar.groupFlag(foldKey),
      foldAll: sidebar.foldAll,
      defaultFolded,
    });
    const baseSpec = boardFiltersForSource(source, scope, baseWithInclude, localLens);
    const matchState = resolveTogetherWorkspaceMatchState(source, scope?.kind === "project");
    const labelProbeFilters = buildBandLabelProbeFilters({
      source,
      scope,
      shared,
      localLens,
      labelView,
      labelSources,
    });
    const labelRead =
      groupBy === "none" && labelConstrained
        ? buildBoardLabelBandRead({
            source,
            scope,
            localLens,
            shared,
            sort,
            labelView,
            labelSources,
          })
        : undefined;
    return {
      source,
      collapsed,
      onToggle: () => sidebar.toggleGroup(foldKey, defaultFolded),
      baseFilters: baseSpec.filters,
      emptyRemoteMatch: baseSpec.emptyRemoteMatch,
      probeAllowed: !source.isLocal && matchState === "matched",
      ...(labelProbeFilters !== undefined ? { labelProbeFilters } : {}),
      ...(labelRead ? { labelRead } : {}),
      lanes: buildBandLanes({
        locale: input.locale,
        source,
        groupBy,
        scope,
        localLens,
        shared,
        sort,
        foldLens,
        sidebar,
        labelView,
        labelSources,
      }),
      // The daemon counts without the search.
      boardCounts: shared.q ? undefined : source.facets?.facets.board,
      workspaceNameOf: workspaceNameResolverFor(
        source.workspaces,
        allProjects,
        !source.isLocal,
        input.locale
      ),
    };
  });
}

export function boardWorkspaceNameResolver(
  sources: readonly ComputerSessionsSource[],
  allProjects: boolean,
  locale: Locale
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
      ? computerWorkspaceBadgeIdentity(session.workspace_id, names, locale, { isRemote: true }).name
      : workspaceBadgeIdentity(session.workspace_id, names, locale).name;
  };
}
