import { useLocale } from "@compozy/i18n/react";
import { useContext } from "react";
import { QueryClientContext, useQuery } from "@tanstack/react-query";

import { isRemoteComputerId, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import type { ScopedComputerFailureItem } from "@/systems/computers";
import { useProfileReadScope } from "@/systems/profiles";
import { useActiveWorkspace, type DataScope } from "@/systems/workspace";

import {
  sessionBoardColumns,
  type SessionBoardColumnId,
  type SessionBoardPayload,
} from "../lib/session-board-contract";
import { SESSION_BOARD_REFETCH_MS, sessionFacetsOptions } from "../lib/session-catalog-options";
import type { SessionRowComputerInfo } from "../lib/session-list-computer";
import type { SessionListGroupSpec } from "../lib/session-list-groups";
import type { SessionListGroupBy, SessionListSort } from "../lib/session-list-preferences";
import { sessionListShelfFilters } from "../lib/session-list-shelf";
import type { SessionsBoardLabelLaneRead } from "../lib/session-board-label-status";
import { resolveBoardRead } from "../lib/session-board-read-helpers";
import {
  assembleSessionsBoardView,
  buildBoardBaseAndMultiFilters,
  resolveBoardGroupingLabelConfig,
  resolveBoardSingleProfileGate,
} from "../lib/session-board-view-helpers";
import { isLabeledCatalogQuery } from "../lib/session-labeled-catalog-gate";
import type { SessionsBoardLabelReadContext } from "../lib/session-board-label-query";
import type { SessionLabelViewState } from "../lib/session-labels-types";
import type { SessionListFilters } from "../types";
import type { SessionLabelSourcesModel } from "./use-session-label-sources";
import { readCachedOfflineRowsForComputer } from "../lib/session-offline-catalog";
import { useSessionGroupFolds } from "./use-session-group-folds";
import { useSessionListGroups } from "./use-session-list-groups";
import {
  useSessionsBoardComputers,
  type SessionsBoardComputerBand,
} from "./use-sessions-board-computers";
import { useSessionsBoardPage } from "./use-sessions-board-page";
import { useSessionWindowOrder } from "./use-session-window-order";
import { useUnlabeledCatalogDenialStore } from "./use-unlabeled-catalog-denial";
import { useProjectFolderGroups } from "./use-workspace-layout";

export type { SessionsBoardComputerBand } from "./use-sessions-board-computers";

export type SessionsBoardFailure = "initial" | "more" | "refresh";

export interface SessionsBoardPage {
  sessions: SessionBoardPayload[];
  loading: boolean;
  failure: SessionsBoardFailure | null;
  /** True when access to this column/shelf was denied (403); suppresses Retry and stale counts. */
  denied?: boolean;
  /** False when a blocked failure has no retryable source (e.g. unsupported or offline without revision). */
  canRetry?: boolean;
  /** A retry of the failed read is in flight. */
  retrying: boolean;
  /** Any read of the page is in flight, a background re-read included. */
  fetching: boolean;
  hasMore: boolean;
  loadingMore: boolean;
  loadMore: () => void;
  retry: () => void;
  /** The page's population total, when the read asked for one. */
  total: number | undefined;
}

export type SessionsBoardShelf = SessionsBoardPage & {
  count: number | undefined;
  deniedSpecs?: ReadonlySet<string>;
};

export interface SessionsBoardColumnView extends SessionsBoardPage {
  id: SessionBoardColumnId;
  label: string;
  /** From `facets.board`; `undefined` until the counts load and during a search. */
  count: number | undefined;
}

/** One Group-by swimlane: its group and the catalog filters every column of it reads. */
export interface SessionsBoardLane {
  group: SessionListGroupSpec;
  filters: SessionListFilters;
  /** Per-profile multi-source reader when label filters or label sort are active on this lane. */
  labelRead?: SessionsBoardLabelLaneRead;
  /** The same fold as this group in the window's List. */
  collapsed: boolean;
  onToggle: () => void;
}

export interface SessionsBoardView {
  /** The ungrouped board's columns; empty and unread while the board is grouped or banded. */
  columns: SessionsBoardColumnView[];
  /** Group-by swimlanes from server facets; `null` while ungrouped or banded. */
  lanes: SessionsBoardLane[] | null;
  /** Computer bands under All computers + Separate (`F13`, `K2`, `K3`); `null` elsewhere. */
  computerBands?: SessionsBoardComputerBand[] | null;
  lanesLoading: boolean;
  lanesDenied?: { computerName: string };
  lanesError?: { retry?: () => void };
  /** The saved project order failed to load: lanes stay, in the served order, until a retry. */
  layoutError?: { retry: () => void };
  /** The grouping that renders: an inapplicable stored value renders ungrouped. */
  groupBy: SessionListGroupBy;
  /** Groupings available in the current breadth and profile lens. */
  groupByOptions: readonly SessionListGroupBy[];
  /** The archived sessions, outside the columns. */
  archive: SessionsBoardShelf;
  /** The sessions parked in Later, read and counted the same way as the archive. */
  later: SessionsBoardShelf;
  /** All projects: each card's workspace name; `null` while one scope is listed. */
  workspaceNameOf: (session: SessionBoardPayload) => string | null;
  /** The board's one concrete scope for its top row; `null` under All projects. */
  focusedWorkspaceId: string | null;
  scopedComputerId?: ComputerId;
  /** The board's identity for its selection: scope, layer, breadth, profile lens and grouping. */
  selectionKey: string;
  /** Remote-computer provenance for multi-computer cards (`_uiux.md` U5, `K7`). */
  computerBySessionId?: ReadonlyMap<string, SessionRowComputerInfo>;
  /** Remote computers whose board read failed (Together mode strip only, `K6`). */
  failedComputers?: readonly ScopedComputerFailureItem[];
  hasRemoteComputers?: boolean;
  /** True only under All computers + Together layout (false in This computer, Separate, or peer-scoped). */
  together?: boolean;
  writableComputers?: ReadonlySet<ComputerId>;
  labelSources?: SessionLabelSourcesModel;
  labelReadContext?: SessionsBoardLabelReadContext;
}

/**
 * The five derived columns for one catalog query on one daemon: each column is its own
 * read filtered by `board_column` before pagination, and counts come from `facets.board`.
 */
export function useSessionsBoardColumns(
  base: SessionListFilters,
  active: boolean,
  computerId: ComputerId = LOCAL_COMPUTER_ID,
  offline = false
): SessionsBoardColumnView[] {
  const locale = useLocale();

  const queryClient = useContext(QueryClientContext);
  const computerDenialStore = useUnlabeledCatalogDenialStore(
    queryClient,
    active && isRemoteComputerId(computerId)
  );
  const computerDenied = computerDenialStore?.isDenied(computerId) ?? false;
  const labeled = isLabeledCatalogQuery(base);
  const facets = useQuery({
    ...sessionFacetsOptions(base, computerId),
    ...(isRemoteComputerId(computerId) ? {} : { refetchInterval: SESSION_BOARD_REFETCH_MS }),
    enabled: active,
  });
  const column = (id: SessionBoardColumnId): SessionListFilters => ({
    ...base,
    board_column: [id],
    skip_total: true,
  });
  const onRetryFromPageOne = () => {
    void facets.refetch();
  };
  const needsYou = useSessionsBoardPage(column("needs_you"), active, computerId, {
    onRetryFromPageOne,
  });
  const working = useSessionsBoardPage(column("working"), active, computerId, {
    onRetryFromPageOne,
  });
  const waiting = useSessionsBoardPage(column("waiting"), active, computerId, {
    onRetryFromPageOne,
  });
  const inReview = useSessionsBoardPage(column("in_review"), active, computerId, {
    onRetryFromPageOne,
  });
  const done = useSessionsBoardPage(column("done"), active, computerId, {
    onRetryFromPageOne,
  });
  const counts = active && !facets.isError ? facets.data?.facets.board : undefined;
  const pages = { needs_you: needsYou, working, waiting, in_review: inReview, done };
  return sessionBoardColumns(locale).map(({ id, label }) => {
    const colPage = pages[id];
    // The daemon counts without the search, so a search has no count of its columns.
    const hidesCount =
      Boolean(base.q) ||
      (labeled && colPage.failure !== null) ||
      colPage.denied === true ||
      computerDenied;
    return {
      ...colPage,
      ...(offline
        ? {
            sessions: computerDenied
              ? []
              : readCachedOfflineRowsForComputer(queryClient, computerId, column(id)),
          }
        : {}),
      id,
      label,
      count: hidesCount ? undefined : counts?.[id],
    };
  });
}

/**
 * The Sessions board read model for a data scope (`_uiux.md` S4, `F13`).
 */
export function useSessionsBoard({
  scope,
  hideChildren,
  sort,
  groupBy,
  showEmptyProjects = false,
  showAutomation = false,
  labelFilters,
  labelView,
  filterParams,
  enabled = true,
}: {
  scope: DataScope | null;
  hideChildren: boolean;
  /** "Show automation runs" (#1355), shared with the window's List. */
  showAutomation?: boolean;
  sort: SessionListSort;
  groupBy: SessionListGroupBy;
  /** Lanes for projects with no sessions too, as the window's List shows them. */
  showEmptyProjects?: boolean;
  /** Optional compiled label query params (include_labels + active label predicates). */
  labelFilters?: Partial<SessionListFilters>;
  /** Active per-window label view for multi-computer per-source translation. */
  labelView?: SessionLabelViewState;
  /** The Filter and the search of the window, as query parameters. */
  filterParams?: SessionListFilters;
  enabled?: boolean;
}): SessionsBoardView {
  const locale = useLocale();

  const profileScope = useProfileReadScope();
  const { params, aggregate } = profileScope;
  const { registeredWorkspaces } = useActiveWorkspace();
  const order = useSessionWindowOrder();
  const active = enabled && scope !== null;
  const {
    breadth,
    conventionalGroupBy,
    labelColumnsActive,
    statusSort,
    population,
    statusBaseFilters,
    labelReadBaseFilters,
    multiShared,
  } = buildBoardBaseAndMultiFilters({
    scope,
    computerScope: order.computerScope,
    aggregate,
    groupBy,
    hideChildren,
    sort,
    showAutomation,
    labelFilters,
    labelView,
    filterParams,
  });

  const multi = useSessionsBoardComputers({
    scope,
    shared: multiShared,
    localLens: params,
    groupBy: conventionalGroupBy,
    sort,
    showAutomation,
    population,
    filterParams,
    labelView,
    workspaces: registeredWorkspaces,
    enabled: active,
  });

  const {
    labelCanvasOwned,
    effectiveGroupBy,
    grouped,
    singleGate,
    activeGate,
    singleGateAllowsRead,
    gateAllowsRead,
    shared,
  } = resolveBoardSingleProfileGate({
    multi,
    aggregate,
    params,
    scopeLabel: profileScope.scopeLabel,
    destination: profileScope.destination,
    labelColumnsActive,
    conventionalGroupBy,
    statusBaseFilters,
    statusSort,
    labelFilters,
    labelView,
  });

  const {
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
  } = resolveBoardRead({
    multi,
    params,
    registeredWorkspaces,
    scope,
    shared,
    active,
    grouped,
    labelCanvasOwned,
    gateAllowsRead,
  });
  const columns = useSessionsBoardColumns(
    base,
    singleColumnsActive,
    targetComputerId,
    offlineColumns
  );

  const { singleFacetLabelParams, multiProfileLabel } = resolveBoardGroupingLabelConfig({
    isRemoteScoped,
    aggregate,
    singleGate,
    labelView,
    labelSources: multi.labelSources,
  });
  const grouping = useSessionListGroups({
    groupBy: effectiveGroupBy,
    scope,
    lens: targetLens,
    workspaces: targetWorkspaces,
    shelf: "active",
    showAutomation,
    filterParams: { ...filterParams, ...singleFacetLabelParams },
    enabled: singleGroupingActive,
    population,
    refetchInterval: isRemoteScoped ? undefined : SESSION_BOARD_REFETCH_MS,
    computerId: targetComputerId,
    matchedWorkspaceIds,
    multiProfileLabel,
  });
  const arranged = useProjectFolderGroups({
    groups: grouping.groups,
    groupBy: effectiveGroupBy,
    breadth: {
      allProjects: breadth.allProjects,
      allProfiles: isRemoteScoped ? true : breadth.allProfiles,
    },
    lens: targetLens,
    workspaces: targetWorkspaces,
    showEmptyProjects,
    enabled: singleGroupingActive,
    computerId: targetComputerId,
  });
  const folds = useSessionGroupFolds(
    scope,
    effectiveGroupBy,
    isRemoteScoped ? targetComputerId : undefined
  );
  const localShelfActive =
    active && !multi.multiArchive && !emptyRemoteMatch && singleGateAllowsRead;
  const archive = useSessionsBoardPage(
    { ...base, ...sessionListShelfFilters("archive") },
    localShelfActive,
    targetComputerId
  );
  const later = useSessionsBoardPage(
    { ...base, ...sessionListShelfFilters("later") },
    localShelfActive,
    targetComputerId
  );

  return assembleSessionsBoardView(
    {
      scope,
      params,
      orderComputers: order.computers,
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
      arrangedGroups: arranged.groups,
      arrangedLoadError: arranged.loadError,
      groupingLoading: grouping.loading,
      groupingError: grouping.error,
      folds,
      archive,
      later,
      shared,
      labelReadBaseFilters,
      sort,
      labelView,
    },
    locale
  );
}
