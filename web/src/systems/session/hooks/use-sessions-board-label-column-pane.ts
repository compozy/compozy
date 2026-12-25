import { useLocale } from "@compozy/i18n/react";
import { useContext, useState } from "react";
import { QueryClientContext, useQueries } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";
import type { DataScope } from "@/systems/workspace";

import {
  buildGatedBoardHeads,
  useBoardLabelGatedHeadRecovery,
} from "./use-board-label-gated-recovery";
import { useLabeledCatalogGateStore } from "./use-labeled-catalog-gate";
import type { SessionLabelSourcesModel } from "./use-session-label-sources";
import type { SessionBoardLabelColumnIdentity } from "../lib/session-board-label-columns";
import {
  aggregateBoardColumnPaneSlots,
  appendBoardColumnCursor,
  buildBoardColumnRawSlots,
  buildBoardColumnSlotEntries,
  buildBoardColumnSourcePlans,
  retryBoardColumnFailedTargets,
} from "../lib/session-board-label-column-pane-helpers";
import {
  applyBoardLabelRetryResult,
  emptyBoardLabelPagingState,
  type BoardLabelPagingState,
  type HeadBucketStatus,
} from "../lib/session-board-label-query";
import {
  boardHeadGateQueryOptions,
  filterGatedBoardContinuationSlots,
} from "../lib/session-board-label-retry";
import { reconcileBoardPagingAndChains } from "../lib/session-board-frontier";
import { sessionCatalogPageQueryOptions } from "../lib/session-catalog-options";
import type { SessionLabelSourceCatalog, SessionLabelViewState } from "../lib/session-labels-types";
import type { SessionListSort } from "../lib/session-list-preferences";
import type { SessionListFilters } from "../types";

export interface UseBoardLabelColumnPaneInput {
  column: SessionBoardLabelColumnIdentity;
  collapsed: boolean;
  scope: DataScope | null;
  sourceCatalog: SessionLabelSourcesModel["sources"][number] | undefined;
  activeSources?: readonly SessionLabelSourceCatalog[];
  labelView: SessionLabelViewState;
  labelSources: SessionLabelSourcesModel;
  baseFilters: SessionListFilters;
  matchedWorkspaceIdsByComputer?: ReadonlyMap<ComputerId, readonly string[] | undefined>;
  headStatusBySource?: ReadonlyMap<string, HeadBucketStatus>;
  boardSort?: SessionListSort;
  together?: boolean;
}

/**
 * Per-column data model for Kanban label columns: enforces project boundaries,
 * `Sort by → Labels` common-order merge & limiting-source paging, projection validation,
 * offline eligibility, and head-confirmed empty-bucket suppression.
 */
export function useBoardLabelColumnPaneData(props: UseBoardLabelColumnPaneInput) {
  const locale = useLocale();

  const {
    column,
    collapsed,
    scope,
    sourceCatalog,
    activeSources,
    labelView,
    labelSources,
    baseFilters,
    matchedWorkspaceIdsByComputer,
    headStatusBySource,
    boardSort = "last_activity",
  } = props;
  const queryClient = useContext(QueryClientContext);
  const gateStore = useLabeledCatalogGateStore(queryClient);
  const { sortContext, sourcePlans, resetKey } = buildBoardColumnSourcePlans({
    column,
    collapsed,
    scope,
    sourceCatalog,
    activeSources,
    labelView,
    labelSources,
    baseFilters,
    matchedWorkspaceIdsByComputer,
    headStatusBySource,
    boardSort,
  });

  const [pagingState, setPagingState] = useState<BoardLabelPagingState>(() =>
    emptyBoardLabelPagingState(resetKey)
  );
  if (pagingState.resetKey !== resetKey) {
    setPagingState(emptyBoardLabelPagingState(resetKey));
  }
  const activePaging =
    pagingState.resetKey === resetKey ? pagingState : emptyBoardLabelPagingState(resetKey);
  const extraCursors = activePaging.cursors;
  const previousFailed = activePaging.failed;

  const rawSlots = buildBoardColumnRawSlots(sourcePlans, previousFailed, extraCursors);
  const slots = filterGatedBoardContinuationSlots(rawSlots, gateStore, slot => slot.src.computerId);

  const queries = useQueries({
    queries: slots.map(slot => ({
      ...sessionCatalogPageQueryOptions(slot.filters, slot.cursor, slot.src.computerId),
      ...boardHeadGateQueryOptions(gateStore, slot.filters, slot.cursor, slot.src.computerId),
      enabled: slot.enabled,
    })),
  });

  const slotEntries = buildBoardColumnSlotEntries(slots, scope);
  const paging = reconcileBoardPagingAndChains(
    {
      slotEntries,
      queries: queries.map(query => ({
        data: query.data,
        isError: query.isError,
        isFetching: query.isFetching,
        error: query.error,
      })),
      previousFailed,
      previousCursors: extraCursors,
      gateStore,
    },
    locale
  );
  if (paging.changed && pagingState.resetKey === resetKey) {
    setPagingState({
      resetKey,
      cursors: paging.cursors,
      failed: paging.localFailed,
    });
  }
  const { headEntries, effectiveFailed: activeFailed, restartingKeys, validCountByKey } = paging;

  useBoardLabelGatedHeadRecovery({
    queryClient,
    resetKey,
    gatedHeads: queryClient ? buildGatedBoardHeads(headEntries, activeFailed) : [],
    restartingHeads: queryClient ? buildGatedBoardHeads(headEntries, restartingKeys) : [],
    onNetworkSuccess: (entry, data) => {
      setPagingState(prev =>
        applyBoardLabelRetryResult(
          {
            prev,
            capturedResetKey: resetKey,
            key: entry.key,
            filters: entry.filters,
            result: { isError: false, data },
          },
          locale
        )
      );
    },
  });

  const aggregated = aggregateBoardColumnPaneSlots(
    {
      column,
      collapsed,
      scope,
      queryClient,
      sourcePlans,
      slots,
      queries,
      activeFailed,
      restartingKeys,
      validCountByKey,
      headStatusBySource,
      sortContext,
      labelView,
      labelSources,
      boardSort,
    },
    locale
  );

  const retryFailed = () =>
    retryBoardColumnFailedTargets(
      {
        retryTargets: aggregated.retryTargets,
        slots,
        queries,
        gateStore,
        capturedResetKey: resetKey,
        setPagingState,
      },
      locale
    );

  const fetchNextPage = () => {
    const { isFetchingNextPage, nextTarget } = aggregated;
    if (isFetchingNextPage || !nextTarget || nextTarget.specKey in activeFailed) return;
    const { specKey, cursor } = nextTarget;
    setPagingState(prev => appendBoardColumnCursor(prev, resetKey, specKey, cursor));
  };

  return {
    roots: aggregated.roots,
    childrenByRoot: aggregated.childrenByRoot,
    totalCount: aggregated.totalCount,
    isLoading: aggregated.isLoading,
    isError: aggregated.isError,
    canRetry: aggregated.canRetry,
    deniedSources: aggregated.deniedSources,
    failedFirstSources: aggregated.failedFirstSources,
    failedMoreSources: aggregated.failedMoreSources,
    isFetchingNextPage: aggregated.isFetchingNextPage,
    nextTarget: aggregated.nextTarget,
    retryFailed,
    fetchNextPage,
  };
}
