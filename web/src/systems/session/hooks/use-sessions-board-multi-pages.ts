import { useLocale } from "@compozy/i18n/react";
import { QueryClientContext, useQueries } from "@tanstack/react-query";
import { useContext, useState } from "react";

import type { ProfileScopeParams } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import {
  appendMultiBoardCursor as appendMultiCursor,
  resolveMultiBoardPageFailure as resolveMultiBoardFailure,
} from "../lib/session-board-label-merge";
import {
  applyBoardLabelRetryResult,
  emptyBoardLabelPagingState,
  pruneMultiBoardCursors,
  type BoardLabelPagingState,
  type BoardSpecFailureState,
} from "../lib/session-board-label-query";
import {
  boardHeadGateQueryOptions,
  filterGatedBoardContinuationSlots,
} from "../lib/session-board-label-retry";
import { reconcileBoardPagingAndChains } from "../lib/session-board-frontier";
import {
  assembleMultiBoardShelfResult,
  buildMultiBoardShelfSlotEntries,
} from "../lib/session-board-multi-pages-helpers";
import {
  boardFilterSpecsForSource,
  boardFiltersForSource,
  resolveBoardLabelSortContext,
  summarizeMultiQuerySlots,
  type BoardSourceFilterSpec,
  type MultiPageSlot,
  type MultiQuerySlotResult,
  type MultiSlotSummary,
} from "../lib/session-board-multi-summary";
import {
  SESSION_BOARD_PAGE_SIZE,
  SESSION_BOARD_REFETCH_MS,
  sessionCatalogPageQueryOptions,
} from "../lib/session-catalog-options";
import type { LabelSourcesLookup } from "../lib/session-labels-query-model";
import type { SessionLabelViewState } from "../lib/session-labels-types";
import { sessionListShelfFilters } from "../lib/session-list-shelf";
import type { SessionListFilters } from "../types";
import {
  buildGatedBoardHeads,
  useBoardLabelGatedHeadRecovery,
} from "./use-board-label-gated-recovery";
import { useLabeledCatalogGateStore } from "./use-labeled-catalog-gate";
import { useUnlabeledCatalogDenialStore } from "./use-unlabeled-catalog-denial";
import { type ComputerSessionsSource } from "./use-computer-sessions-sources";
import type { SessionsBoardShelf } from "./use-sessions-board";

export {
  appendMultiCursor,
  boardFilterSpecsForSource,
  boardFiltersForSource,
  pruneMultiBoardCursors,
  resolveMultiBoardFailure,
  summarizeMultiQuerySlots,
  type BoardSourceFilterSpec,
  type MultiPageSlot,
  type MultiQuerySlotResult,
  type MultiSlotSummary,
};

function buildShelfSlots(
  answered: readonly ComputerSessionsSource[],
  scope: DataScope | null,
  shared: SessionListFilters,
  shelfFilters: SessionListFilters,
  localLens: ProfileScopeParams,
  activeCursors: Readonly<Record<string, string[]>>,
  activeFailed: Readonly<Record<string, BoardSpecFailureState>>,
  labelView?: SessionLabelViewState,
  labelSources?: LabelSourcesLookup
) {
  const sortContext = resolveBoardLabelSortContext(answered, localLens, labelView, labelSources);
  const slots: MultiPageSlot[] = [];
  for (let index = 0; index < answered.length; index++) {
    const source = answered[index]!;
    const specs = boardFilterSpecsForSource(
      source,
      scope,
      shared,
      localLens,
      labelView,
      labelSources,
      sortContext.useCommonSortOrder,
      undefined,
      sortContext
    );
    for (const spec of specs) {
      const filters: SessionListFilters = {
        ...spec.filters,
        ...shelfFilters,
        limit: SESSION_BOARD_PAGE_SIZE,
      };
      const cursorKey = spec.specKey ?? source.key;
      const base = {
        specKey: cursorKey,
        profileId: spec.profileId,
        catalogRevision: spec.catalogRevision,
        source,
        sourceIndex: index,
        emptyRemoteMatch: spec.emptyRemoteMatch,
      };
      slots.push({ ...base, filters: { ...filters, skip_total: false }, cursor: undefined });
      if (!(cursorKey in activeFailed)) {
        for (const cursor of activeCursors[cursorKey] ?? []) {
          slots.push({ ...base, filters: { ...filters, skip_total: true }, cursor });
        }
      }
    }
  }
  return slots;
}

/**
 * Multi-computer (or multi-profile) Archive or Later shelf with cursor pagination across answered
 * sources and 15s polling on local daemons (`Opus 7`, `Opus 12`, `Astra 13`, `Astra 14`).
 */
export function useMultiComputerBoardShelf(
  sources: readonly ComputerSessionsSource[],
  scope: DataScope | null,
  shared: SessionListFilters,
  localLens: ProfileScopeParams,
  shelf: "archive" | "later",
  enabled: boolean,
  labelView?: SessionLabelViewState,
  labelSources?: LabelSourcesLookup
): SessionsBoardShelf | undefined {
  const locale = useLocale();

  const queryClient = useContext(QueryClientContext);
  const gateStore = useLabeledCatalogGateStore(queryClient);
  const unlabeledDenialStore = useUnlabeledCatalogDenialStore(queryClient, enabled);
  const shelfFilters = sessionListShelfFilters(shelf);
  const answered =
    enabled && scope !== null
      ? sources.filter(source => source.read === "ok" || source.read === "offline")
      : [];
  const resetKey = JSON.stringify([
    scope,
    shared,
    localLens,
    shelf,
    labelView,
    answered.map(s => [s.key, s.read, s.matchedWorkspaceIds]),
    labelSources?.sources.map(s => `${s.computerId}:${s.profileId}:${s.revision}:${s.status}`),
  ]);
  const [pagingState, setPagingState] = useState<BoardLabelPagingState>(() =>
    emptyBoardLabelPagingState(resetKey)
  );
  if (pagingState.resetKey !== resetKey) {
    setPagingState(emptyBoardLabelPagingState(resetKey));
  }
  const activePaging =
    pagingState.resetKey === resetKey ? pagingState : emptyBoardLabelPagingState(resetKey);
  const activeCursors = activePaging.cursors;

  const slots = filterGatedBoardContinuationSlots(
    buildShelfSlots(
      answered,
      scope,
      shared,
      shelfFilters,
      localLens,
      activeCursors,
      activePaging.failed,
      labelView,
      labelSources
    ),
    gateStore,
    slot => slot.source.key
  );
  const queries = useQueries({
    queries: slots.map(slot => ({
      ...sessionCatalogPageQueryOptions(slot.filters, slot.cursor, slot.source.key),
      ...(slot.source.isLocal ? { refetchInterval: SESSION_BOARD_REFETCH_MS } : {}),
      ...boardHeadGateQueryOptions(gateStore, slot.filters, slot.cursor, slot.source.key),
      enabled: enabled && slot.source.read === "ok" && !slot.emptyRemoteMatch && scope !== null,
    })),
  });
  const paging = reconcileBoardPagingAndChains(
    {
      slotEntries: buildMultiBoardShelfSlotEntries(slots, enabled, scope),
      queries: queries.map(q => ({
        data: q.data,
        isError: q.isError,
        isFetching: q.isFetching,
        error: q.error,
      })),
      previousFailed: activePaging.failed,
      previousCursors: activeCursors,
      gateStore,
      unlabeledDenialStore,
    },
    locale
  );
  if (paging.changed && pagingState.resetKey === resetKey) {
    setPagingState({ resetKey, cursors: paging.cursors, failed: paging.localFailed });
  }
  const { headEntries, effectiveFailed, restartingKeys } = paging;
  const recoveryActive = Boolean(queryClient && enabled && scope !== null);

  useBoardLabelGatedHeadRecovery({
    queryClient,
    resetKey,
    gatedHeads: recoveryActive ? buildGatedBoardHeads(headEntries, effectiveFailed) : [],
    restartingHeads: recoveryActive ? buildGatedBoardHeads(headEntries, restartingKeys) : [],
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

  if (!enabled) return undefined;

  return assembleMultiBoardShelfResult(
    {
      sources,
      answered,
      scope,
      shared,
      localLens,
      shelf,
      slots,
      queries,
      effectiveFailed,
      restartingKeys,
      queryClient,
      gateStore,
      resetKey,
      setPagingState,
      labelView,
      labelSources,
    },
    locale
  );
}
