import { type Locale } from "@compozy/i18n";
import { isRemoteComputerId, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import type { ProfileScopeParams } from "@/systems/profiles";
import { workspaceBadgeIdentity, type DataScope, type WorkspacePayload } from "@/systems/workspace";

import { scopedCatalogFilters } from "./session-catalog-helpers";
import type { useSessionGroupFolds } from "../hooks/use-session-group-folds";
import type { SessionLabelSourcesModel } from "../hooks/use-session-label-sources";
import type {
  SessionsBoardColumnView,
  SessionsBoardLane,
  SessionsBoardPage,
  SessionsBoardShelf,
  SessionsBoardView,
} from "../hooks/use-sessions-board";
import type { MultiComputerBoardModel } from "../hooks/use-sessions-board-computers";
import { sessionBoardColumns } from "./session-board-contract";
import {
  buildBoardLabelLaneRead,
  emptyBoardShelf,
  gatedBoardColumns,
  gatedBoardShelf,
  hasStatusBoardLabelConstraints,
  loadingBoardShelf,
  type BoardLabelStatusGate,
} from "./session-board-label-status";
import { sourceCatalogKey } from "./session-labels-model";
import { compileLabelReadForSource, stripLabelQueryParams } from "./session-labels-query-model";
import type { SessionLabelViewState } from "./session-labels-types";
import type { SessionListGroupSpec } from "./session-list-groups";
import { computerReadFilters } from "./session-list-filter";
import { sessionBoardSort, type SessionListSort } from "./session-list-preferences";
import type { SessionListFilters } from "../types";

/**
 * Compiles label-constrained filters for one conventional Status swimlane (`Project` or `Profile`).
 * Returns `null` when the lane's profile catalog is blocked or impossible, or when an aggregate
 * multi-profile lane cannot safely issue a single `all_profiles` request with label predicates.
 */
export function compileBoardLaneFilters(options: {
  group: SessionListGroupSpec;
  targetComputerId: ComputerId;
  shared: SessionListFilters;
  sort: SessionListSort;
  labelView?: SessionLabelViewState;
  labelSources?: SessionLabelSourcesModel;
}): SessionListFilters | null {
  const { group, targetComputerId, shared, sort, labelView, labelSources } = options;
  const computerId = group.computerId ?? targetComputerId;
  if (!hasStatusBoardLabelConstraints(labelView)) {
    return scopedCatalogFilters(
      group.scope,
      shared,
      group.lens,
      group.computerId,
      group.matchedWorkspaceIds
    ).scoped;
  }
  if (!labelSources) return null;

  const strippedShared = stripLabelQueryParams(shared);
  let profileId: string | null =
    group.pair?.profile ??
    ("profile" in group.lens && group.lens.profile ? group.lens.profile : null);

  if (!profileId) {
    const computerCatalogs = labelSources.sources.filter(
      catalog => catalog.computerId === computerId && catalog.profileId !== ""
    );
    if (computerCatalogs.length !== 1) return null;
    profileId = computerCatalogs[0]!.profileId;
  }

  const source = labelSources.bySourceKey.get(sourceCatalogKey(computerId, profileId));
  if (!source) return null;

  const compiled = compileLabelReadForSource({
    view: { ...labelView!, columnGroup: null, groupBy: null },
    facets: labelSources.facets,
    source,
    mode: "board",
    useCommonSortOrder: false,
  });
  if (compiled.impossible || compiled.blockedByCatalog) return null;

  const merged: SessionListFilters = {
    ...strippedShared,
    ...compiled.params,
    label_view: "rows",
    sort: compiled.params.label_sort_group ? "label" : sessionBoardSort(sort),
  };
  const effectiveLens: ProfileScopeParams = { profile: profileId };
  if (group.kind === "profile" && isRemoteComputerId(computerId) && group.matchedWorkspaceIds) {
    return {
      ...merged,
      all_workspaces: true,
      ...(group.matchedWorkspaceIds.length > 0
        ? { workspace_ids: [...group.matchedWorkspaceIds] }
        : {}),
      ...effectiveLens,
    };
  }
  const scoped = scopedCatalogFilters(
    group.scope,
    merged,
    effectiveLens,
    group.computerId,
    group.matchedWorkspaceIds
  );
  return scoped.emptyRemoteMatch ? null : scoped.scoped;
}

export function resolveBoardColumns(
  input: {
    grouped: boolean;
    banded: boolean;
    labelCanvasOwned: boolean;
    multi: MultiComputerBoardModel;
    singleColumns: SessionsBoardColumnView[];
    singleGate: BoardLabelStatusGate;
  },
  locale: Locale
): SessionsBoardColumnView[] {
  if (input.grouped || input.banded || input.labelCanvasOwned) return [];
  if (input.multi.scopedRemoteSource?.workspacesLoading) {
    return sessionBoardColumns(locale).map(({ id, label }) => ({
      ...loadingBoardShelf(),
      id,
      label,
    }));
  }
  return (
    input.multi.togetherColumns ?? gatedBoardColumns(input.singleGate, input.singleColumns, locale)
  );
}

export function resolveBoardLanes(input: {
  banded: boolean;
  togetherGrouped: boolean;
  grouped: boolean;
  labelCanvasOwned: boolean;
  gate: BoardLabelStatusGate;
  multi: MultiComputerBoardModel;
  arrangedGroups: readonly SessionListGroupSpec[];
  targetComputerId: ComputerId;
  boardScope: DataScope | null;
  localLens: ProfileScopeParams;
  shared: SessionListFilters;
  sort: SessionListSort;
  labelView?: SessionLabelViewState;
  folds: ReturnType<typeof useSessionGroupFolds>;
}): SessionsBoardLane[] | null {
  if (input.banded || input.labelCanvasOwned) return null;
  if (input.togetherGrouped) return input.multi.togetherLanes;
  if (!input.grouped) return null;
  if (
    input.multi.scopedRemoteSource?.read === "denied" ||
    (input.gate.kind !== "unconstrained" && input.gate.kind !== "ready")
  ) {
    return [];
  }
  if (input.multi.scopedOfflineLanes) return input.multi.scopedOfflineLanes;
  const laneOwnerSource = input.multi.scopedRemoteSource ?? input.multi.localBoardSource;
  const labelConstrained = hasStatusBoardLabelConstraints(input.labelView);
  const lanes: SessionsBoardLane[] = [];
  for (const group of input.arrangedGroups) {
    if (labelConstrained) {
      const labelRead = buildBoardLabelLaneRead({
        group,
        source: laneOwnerSource,
        boardScope: input.boardScope,
        localLens: input.localLens,
        shared: input.shared,
        sort: input.sort,
        labelView: input.labelView,
        labelSources: input.multi.labelSources,
      });
      if (!labelRead) continue;
      lanes.push({
        group,
        filters: scopedCatalogFilters(
          group.scope,
          stripLabelQueryParams(input.shared),
          group.lens,
          group.computerId,
          group.matchedWorkspaceIds
        ).scoped,
        labelRead,
        collapsed: input.folds.isCollapsed(group.key),
        onToggle: () => input.folds.toggle(group.key),
      });
      continue;
    }
    const filters = compileBoardLaneFilters({
      group,
      targetComputerId: input.targetComputerId,
      shared: input.shared,
      sort: input.sort,
      labelView: input.labelView,
      labelSources: input.multi.labelSources,
    });
    if (!filters) continue;
    lanes.push({
      group,
      filters,
      collapsed: input.folds.isCollapsed(group.key),
      onToggle: () => input.folds.toggle(group.key),
    });
  }
  return lanes;
}

export function resolveBoardRead(input: {
  multi: MultiComputerBoardModel;
  params: ProfileScopeParams;
  registeredWorkspaces: readonly WorkspacePayload[];
  scope: DataScope | null;
  shared: SessionListFilters;
  active: boolean;
  grouped: boolean;
  labelCanvasOwned: boolean;
  gateAllowsRead: boolean;
}) {
  const {
    multi,
    params,
    registeredWorkspaces,
    scope,
    shared,
    active,
    grouped,
    labelCanvasOwned,
    gateAllowsRead,
  } = input;
  const targetComputerId: ComputerId = multi.scopedRemoteSource?.key ?? LOCAL_COMPUTER_ID;
  const isRemoteScoped = isRemoteComputerId(targetComputerId);
  const targetLens: ProfileScopeParams = isRemoteScoped ? { all_profiles: true } : params;
  const targetWorkspaces = multi.scopedRemoteSource?.workspaces ?? registeredWorkspaces;
  const matchedWorkspaceIds = multi.scopedRemoteSource?.matchedWorkspaceIds ?? null;
  const { scoped: base, emptyRemoteMatch } = scopedCatalogFilters(
    scope,
    computerReadFilters(shared, !isRemoteScoped),
    targetLens,
    targetComputerId,
    matchedWorkspaceIds
  );

  const banded = multi.computerBands !== null;
  const togetherGrouped = multi.togetherLanes !== null;
  const togetherFlat = multi.togetherColumns !== null;
  const source = multi.scopedRemoteSource;
  const canRead =
    active && !emptyRemoteMatch && (source === null || source.read === "ok") && gateAllowsRead;
  const singleColumnsActive = canRead && !grouped && !banded && !togetherFlat && !labelCanvasOwned;
  const singleGroupingActive =
    canRead && grouped && !banded && !togetherGrouped && !labelCanvasOwned;
  const offlineColumns =
    active &&
    !emptyRemoteMatch &&
    !grouped &&
    !labelCanvasOwned &&
    !togetherFlat &&
    source?.read === "offline";
  return {
    targetComputerId,
    isRemoteScoped,
    targetLens,
    targetWorkspaces,
    matchedWorkspaceIds,
    base,
    emptyRemoteMatch,
    banded,
    togetherGrouped,
    singleColumnsActive,
    singleGroupingActive,
    offlineColumns,
  };
}

export function resolveBoardShelf(
  multi: SessionsBoardShelf | undefined,
  single: SessionsBoardPage,
  emptyRemoteMatch: boolean,
  singleGate: BoardLabelStatusGate
): SessionsBoardShelf {
  if (multi) return multi;
  if (emptyRemoteMatch) return emptyBoardShelf();
  return gatedBoardShelf(singleGate, { ...single, count: single.total });
}

export function boardBreadth(
  scope: DataScope | null,
  computerScope: ComputerId,
  aggregate: boolean
) {
  return {
    allProjects: scope?.kind === "all",
    allProfiles: aggregate || (computerScope !== "all" && isRemoteComputerId(computerScope)),
  };
}

export function resolveBoardLanesDenied(
  grouped: boolean,
  gate: BoardLabelStatusGate,
  multi: MultiComputerBoardModel
): { computerName: string } | undefined {
  if (!grouped || (gate.kind !== "denied" && multi.scopedRemoteSource?.read !== "denied")) {
    return undefined;
  }
  return {
    computerName:
      multi.scopedRemoteSource?.name ??
      multi.labelSources.sources.find(catalog => catalog.status === "forbidden")?.computerName ??
      multi.localBoardSource.name,
  };
}

export function boardWorkspaceNames(
  multi: MultiComputerBoardModel,
  workspaces: readonly WorkspacePayload[],
  allProjects: boolean,
  locale: Locale
): SessionsBoardView["workspaceNameOf"] {
  if (multi.hasRemoteComputers) return multi.workspaceNameOf;
  if (!allProjects) return () => null;
  const names = new Map(workspaces.map(workspace => [workspace.id, workspace.name]));
  return session => workspaceBadgeIdentity(session.workspace_id, names, locale).name;
}
