import { type Locale } from "@compozy/i18n";
import { isRemoteComputerId, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import type { ProfileScopeParams } from "@/systems/profiles";
import { workspaceSelectorOrAll, type DataScope, type WorkspacePayload } from "@/systems/workspace";

import type { ComputerSessionsSource } from "../hooks/use-computer-sessions-sources";
import type { useSessionsBoardComputers } from "../hooks/use-sessions-board-computers";
import type { SessionGroupFolds } from "../hooks/use-session-group-folds";
import type {
  SessionsBoardColumnView,
  SessionsBoardPage,
  SessionsBoardView,
} from "../hooks/use-sessions-board";
import {
  evaluateSingleProfileBoardLabelGate,
  type BoardLabelStatusGate,
} from "./session-board-label-status";
import {
  boardBreadth,
  boardWorkspaceNames,
  resolveBoardColumns,
  resolveBoardLanes,
  resolveBoardLanesDenied,
  resolveBoardShelf,
} from "./session-board-read-helpers";
import type { SessionLabelViewState } from "./session-labels-types";
import { hasActiveLabelFilters } from "./session-labels-view-state";
import { computerReadFilters } from "./session-list-filter";
import type { SessionListGroupSpec } from "./session-list-groups";
import {
  availableSessionListGroupBys,
  effectiveSessionListGroupBy,
  sessionBoardSort,
  type SessionListGroupBy,
  type SessionListSort,
} from "./session-list-preferences";
import { sessionListShelfFilters } from "./session-list-shelf";
import type { SessionListFilters } from "../types";

export function buildBoardBaseAndMultiFilters(input: {
  scope: DataScope | null;
  computerScope: Parameters<typeof boardBreadth>[1];
  aggregate: boolean;
  groupBy: SessionListGroupBy;
  hideChildren: boolean;
  sort: SessionListSort;
  showAutomation: boolean;
  labelFilters?: Partial<SessionListFilters>;
  labelView?: SessionLabelViewState;
  /** The Filter and the search of the window, as query parameters. */
  filterParams?: SessionListFilters;
}) {
  const {
    scope,
    computerScope,
    aggregate,
    groupBy,
    hideChildren,
    sort,
    showAutomation,
    labelFilters,
    labelView,
    filterParams = {},
  } = input;
  const breadth = boardBreadth(scope, computerScope, aggregate);
  const conventionalGroupBy = effectiveSessionListGroupBy(groupBy, breadth);
  const labelColumnsActive = labelView?.columnGroup != null;
  const statusSort = sessionBoardSort(sort);
  const population = {
    // A Type filter alone decides which kinds of sessions the board shows.
    children: hideChildren && !filterParams.kind ? ("exclude" as const) : undefined,
    // Override the List filter and use the catalog default for Kanban.
    subagents: filterParams.subagents,
  };
  const statusBaseFilters: SessionListFilters = {
    ...sessionListShelfFilters("active", showAutomation),
    ...filterParams,
    ...population,
    sort: statusSort,
  };
  // Suspend Status `Hide children` in Label Columns while keeping it active for Status swimlanes.
  const labelReadBaseFilters: SessionListFilters = labelColumnsActive
    ? {
        ...sessionListShelfFilters("active", showAutomation),
        ...filterParams,
        children: undefined,
        subagents: filterParams.subagents,
        sort: statusSort,
      }
    : statusBaseFilters;
  const multiShared: SessionListFilters = {
    ...statusBaseFilters,
    ...labelFilters,
    sort: labelFilters?.label_sort_group ? "label" : statusSort,
  };
  return {
    breadth,
    conventionalGroupBy,
    labelColumnsActive,
    statusSort,
    population,
    statusBaseFilters,
    labelReadBaseFilters,
    multiShared,
  };
}

export function resolveBoardSingleProfileGate(input: {
  multi: ReturnType<typeof useSessionsBoardComputers>;
  aggregate: boolean;
  params: ProfileScopeParams;
  scopeLabel?: string | null;
  destination?: string | null;
  labelColumnsActive: boolean;
  conventionalGroupBy: SessionListGroupBy;
  statusBaseFilters: SessionListFilters;
  statusSort: ReturnType<typeof sessionBoardSort>;
  labelFilters?: Partial<SessionListFilters>;
  labelView?: SessionLabelViewState;
}) {
  const {
    multi,
    aggregate,
    params,
    scopeLabel,
    destination,
    labelColumnsActive,
    conventionalGroupBy,
    statusBaseFilters,
    statusSort,
    labelFilters,
    labelView,
  } = input;
  const labelCanvasOwned = labelColumnsActive || multi.labelGroupByActive;
  const effectiveGroupBy: SessionListGroupBy = labelCanvasOwned ? "none" : conventionalGroupBy;
  const grouped = effectiveGroupBy !== "none";
  const concreteLocalProfileId = !aggregate
    ? "profile" in params && params.profile
      ? params.profile
      : scopeLabel || destination || "default"
    : null;
  const isSingleConcreteLocal =
    !multi.scopedRemoteSource &&
    !multi.multiProfileLocalActive &&
    multi.computerBands === null &&
    multi.togetherColumns === null &&
    multi.togetherLanes === null &&
    concreteLocalProfileId !== null;
  const singleGate: BoardLabelStatusGate = isSingleConcreteLocal
    ? evaluateSingleProfileBoardLabelGate({
        computerId: LOCAL_COMPUTER_ID,
        profileId: concreteLocalProfileId,
        labelView,
        labelSources: multi.labelSources,
      })
    : { kind: "unconstrained" };
  const activeGate: BoardLabelStatusGate =
    multi.multiLabelGate.kind !== "unconstrained" ? multi.multiLabelGate : singleGate;
  const singleGateAllowsRead = singleGate.kind === "unconstrained" || singleGate.kind === "ready";
  const gateAllowsRead = activeGate.kind === "unconstrained" || activeGate.kind === "ready";

  const shared: SessionListFilters =
    singleGate.kind === "ready"
      ? {
          ...statusBaseFilters,
          ...singleGate.singleParams,
          sort: singleGate.singleParams?.label_sort_group ? "label" : statusSort,
        }
      : singleGate.kind === "unconstrained"
        ? {
            ...statusBaseFilters,
            ...(labelFilters ??
              (labelView !== undefined && multi.labelSources.hasAnySupportedSource
                ? { include_labels: true }
                : {})),
            sort: labelFilters?.label_sort_group ? "label" : statusSort,
          }
        : statusBaseFilters;

  return {
    labelCanvasOwned,
    effectiveGroupBy,
    grouped,
    singleGate,
    activeGate,
    singleGateAllowsRead,
    gateAllowsRead,
    shared,
  };
}

export function resolveBoardGroupingLabelConfig(input: {
  isRemoteScoped: boolean;
  aggregate: boolean;
  singleGate: BoardLabelStatusGate;
  labelView?: SessionLabelViewState;
  labelSources: ReturnType<typeof useSessionsBoardComputers>["labelSources"];
}) {
  const { isRemoteScoped, aggregate, singleGate, labelView, labelSources } = input;
  const isMultiProfileGrouping = isRemoteScoped || aggregate;
  const hasLabelFilters = labelView !== undefined && hasActiveLabelFilters(labelView);
  const singleFacetLabelParams =
    hasLabelFilters && !isMultiProfileGrouping && singleGate.kind === "ready"
      ? {
          ...singleGate.singleParams,
          label_sort_group: undefined,
          label_sort_order: undefined,
          sort: undefined,
        }
      : undefined;
  const multiProfileLabel =
    hasLabelFilters && isMultiProfileGrouping
      ? {
          enabled: true,
          labelView: { ...labelView!, groupBy: null, columnGroup: null, sortGroup: null },
          labelSources,
        }
      : undefined;
  return { singleFacetLabelParams, multiProfileLabel };
}

export function assembleSessionsBoardView(
  input: {
    scope: DataScope | null;
    params: ProfileScopeParams;
    orderComputers: unknown;
    breadth: ReturnType<typeof boardBreadth>;
    effectiveGroupBy: SessionListGroupBy;
    grouped: boolean;
    banded: boolean;
    togetherGrouped: boolean;
    labelCanvasOwned: boolean;
    singleGroupingActive: boolean;
    emptyRemoteMatch: boolean;
    targetComputerId: ComputerId;
    targetWorkspaces: readonly WorkspacePayload[];
    multi: ReturnType<typeof useSessionsBoardComputers>;
    columns: SessionsBoardColumnView[];
    singleGate: BoardLabelStatusGate;
    activeGate: BoardLabelStatusGate;
    arrangedGroups: readonly SessionListGroupSpec[];
    arrangedLoadError: { retry: () => void } | undefined;
    groupingLoading: boolean;
    groupingError: { retry?: () => void } | undefined;
    folds: SessionGroupFolds;
    archive: SessionsBoardPage;
    later: SessionsBoardPage;
    shared: SessionListFilters;
    labelReadBaseFilters: SessionListFilters;
    sort: SessionListSort;
    labelView?: SessionLabelViewState;
  },
  locale: Locale
): SessionsBoardView {
  const {
    scope,
    params,
    orderComputers,
    breadth,
    effectiveGroupBy,
    grouped,
    banded,
    togetherGrouped,
    labelCanvasOwned,
    singleGroupingActive,
    emptyRemoteMatch,
    targetComputerId,
    targetWorkspaces,
    multi,
    columns,
    singleGate,
    activeGate,
    arrangedGroups,
    arrangedLoadError,
    groupingLoading,
    groupingError,
    folds,
    archive,
    later,
    shared,
    labelReadBaseFilters,
    sort,
    labelView,
  } = input;

  return {
    ...boardHeaderScope(scope, multi.scopedRemoteSource),
    columns: resolveBoardColumns(
      {
        grouped,
        banded,
        labelCanvasOwned,
        multi,
        singleColumns: columns,
        singleGate,
      },
      locale
    ),
    lanes: resolveBoardLanes({
      banded,
      togetherGrouped,
      grouped,
      labelCanvasOwned,
      gate: activeGate,
      multi,
      arrangedGroups,
      targetComputerId,
      boardScope: scope,
      localLens: params,
      // A Project filter names projects of this computer only.
      shared: computerReadFilters(shared, !isRemoteComputerId(targetComputerId)),
      sort,
      labelView,
      folds,
    }),
    computerBands: multi.computerBands,
    lanesLoading:
      grouped && activeGate.kind === "loading"
        ? true
        : singleGroupingActive
          ? groupingLoading
          : grouped && multi.scopedRemoteSource?.workspacesLoading === true,
    lanesDenied: resolveBoardLanesDenied(grouped, activeGate, multi),
    lanesError:
      grouped && activeGate.kind === "blocked"
        ? { retry: activeGate.retry }
        : singleGroupingActive
          ? groupingError
          : undefined,
    layoutError: singleGroupingActive ? arrangedLoadError : undefined,
    groupBy: effectiveGroupBy,
    groupByOptions: availableSessionListGroupBys(breadth),
    archive: resolveBoardShelf(multi.multiArchive, archive, emptyRemoteMatch, singleGate),
    later: resolveBoardShelf(multi.multiLater, later, emptyRemoteMatch, singleGate),
    workspaceNameOf: boardWorkspaceNames(multi, targetWorkspaces, breadth.allProjects, locale),
    selectionKey: JSON.stringify([
      multi.effectiveScope,
      orderComputers,
      scope,
      params,
      effectiveGroupBy,
      labelView?.columnGroup?.id ?? null,
      multi.labelGroupByActive ? (labelView?.groupBy?.id ?? null) : null,
    ]),
    computerBySessionId: multi.computerBySessionId,
    failedComputers: multi.failedComputers,
    hasRemoteComputers: multi.hasRemoteComputers,
    together: multi.together,
    writableComputers: multi.writableComputers,
    labelSources: multi.labelSources,
    labelReadContext: {
      baseFilters: labelReadBaseFilters,
      matchedWorkspaceIdsByComputer: multi.matchedWorkspaceIdsByComputer,
      sort,
    },
  };
}

export function boardHeaderScope(scope: DataScope | null, remote: ComputerSessionsSource | null) {
  if (!remote || scope?.kind !== "project") {
    return {
      focusedWorkspaceId: scope ? workspaceSelectorOrAll(scope) : null,
      scopedComputerId: remote?.key,
    };
  }
  const workspaces = remote.matchedWorkspaceIds ?? [];
  return {
    focusedWorkspaceId: workspaces.length === 1 ? workspaces[0]! : null,
    scopedComputerId: remote.key,
  };
}
