import { QueryClient, QueryClientContext, useQueries } from "@tanstack/react-query";
import { useContext, useState } from "react";

import type { ProfileScopeParams } from "@/systems/profiles";
import type { DataScope, WorkspaceBadgeIdentity } from "@/systems/workspace";

import { sessionCatalogPageQueryOptions } from "../lib/session-catalog-options";
import type { LabelSourcesLookup } from "../lib/session-labels-query-model";
import type { SessionLabelViewState } from "../lib/session-labels-types";
import { hasActiveLabelFilters } from "../lib/session-labels-view-state";
import type { SessionRowComputerInfo } from "../lib/session-list-computer";
import { sessionListPinnedFilters } from "../lib/session-list-pinned";
import { sessionListSortParam, type SessionListSort } from "../lib/session-list-preferences";
import {
  aggregatePinnedEntries,
  answeredPinnedSources,
  buildPinnedPageSlots,
  buildPinnedSourceSpecs,
  filterValidPinnedCursors,
  isPinnedSpecDenied,
  pinnedBadgeResolver,
  pinnedReorderAvailable,
  pinnedReorderPair,
  type PinnedSpecCursorEntry,
} from "../lib/session-multi-computer-pinned";
import type { SessionListFilters, SessionPayload } from "../types";
import { type ComputerSessionsSource } from "./use-computer-sessions-sources";
import { useLabeledCatalogGateStore } from "./use-labeled-catalog-gate";
import type { SessionListPinnedRead } from "./use-session-list-pinned-read";
import { useSessionPinnedOrder } from "./use-session-pinned-order";
import { useUnlabeledCatalogDenialStore } from "./use-unlabeled-catalog-denial";

const NOOP_QUERY_CLIENT = new QueryClient({
  defaultOptions: { queries: { enabled: false, retry: false } },
});

export interface MultiComputerPinnedRead extends SessionListPinnedRead {
  /** Remote-computer provenance for every remote pin (`Q8`, `R10`). */
  computerBySessionId?: ReadonlyMap<string, SessionRowComputerInfo>;
  /** Per-computer project badge resolver (`P1`). */
  badgeOf?: (session: SessionPayload) => WorkspaceBadgeIdentity;
}

/**
 * One combined Pinned section on top across all computers in view (`Q8`, `R10`, `O6`).
 * Remote pins carry their computer label; pages advance per `(computer, profile)` spec via cursor
 * queries with 15s polling; multi-computer Pinned sorts by the window sort; single-computer remote
 * scope allows reordering pins when a single `(computer, workspace, profile)` pair applies.
 */
export function useMultiComputerPinned(options: {
  enabled: boolean;
  sources: readonly ComputerSessionsSource[];
  scope: DataScope | null;
  localLens: ProfileScopeParams;
  groupFilters: SessionListFilters;
  allProjects: boolean;
  sort?: SessionListSort;
  labelView?: SessionLabelViewState;
  labelSources?: LabelSourcesLookup;
}): MultiComputerPinnedRead | undefined {
  const contextClient = useContext(QueryClientContext);
  const queryClient = contextClient ?? NOOP_QUERY_CLIENT;
  const {
    enabled,
    sources,
    scope,
    localLens,
    groupFilters,
    allProjects,
    sort = "last_activity",
    labelView,
    labelSources,
  } = options;
  const active = enabled && contextClient !== undefined && scope !== null;
  const hasLabelFilters = labelView !== undefined && hasActiveLabelFilters(labelView);
  const denialStore = useUnlabeledCatalogDenialStore(contextClient);
  const labeledGateStore = useLabeledCatalogGateStore(contextClient, hasLabelFilters);
  const pinnedBase = sessionListPinnedFilters(groupFilters);
  if (sources.length > 1) pinnedBase.sort = sessionListSortParam(sort, { singlePair: false });
  const answered = answeredPinnedSources(sources, active);

  const filterKey = JSON.stringify([scope, localLens, pinnedBase, labelView]);
  const [cursorState, setCursorState] = useState<{
    key: string;
    bySpec: Record<string, PinnedSpecCursorEntry>;
  }>({ key: filterKey, bySpec: {} });
  if (cursorState.key !== filterKey) {
    setCursorState({ key: filterKey, bySpec: {} });
  }
  const storedBySpec = cursorState.key === filterKey ? cursorState.bySpec : {};

  const specs = buildPinnedSourceSpecs(
    answered,
    scope,
    pinnedBase,
    localLens,
    labelView,
    labelSources
  );
  const deniedBySpec = specs.map(spec =>
    isPinnedSpecDenied(spec, denialStore, labeledGateStore, hasLabelFilters)
  );
  const preFiltered = filterValidPinnedCursors(specs, deniedBySpec, storedBySpec);
  const slots = buildPinnedPageSlots(specs, preFiltered.cursorsBySpec);
  const queries = useQueries(
    {
      queries: slots.map(slot => ({
        ...sessionCatalogPageQueryOptions(slot.filters, slot.cursor, slot.source.key),
        enabled: active && slot.source.read === "ok" && !slot.skip,
      })),
    },
    queryClient
  );

  const aggregated = active
    ? aggregatePinnedEntries({
        specs,
        slots,
        queries,
        queryClient,
        sort,
        deniedBySpec,
        hasLabelFilters,
      })
    : undefined;

  // Permanently clear cursors for any denied spec, changed revision, exhausted head (#566),
  // or shifted predecessor next_cursor chain (#605).
  if (cursorState.key === filterKey) {
    const postFiltered = aggregated
      ? filterValidPinnedCursors(
          specs,
          aggregated.deniedBySpec,
          storedBySpec,
          aggregated.exhaustedHeadSpecs,
          aggregated.rebuiltCursors
        )
      : preFiltered;
    if (postFiltered.changed) {
      setCursorState({ key: filterKey, bySpec: postFiltered.validEntries });
    }
  }

  // O6: single-computer scope may reorder pins when one (computer, workspace, profile) pair applies.
  const reorder = useSessionPinnedOrder(
    pinnedReorderPair(sources, scope, localLens),
    aggregated?.sessions
  );

  if (!aggregated) return undefined;

  const specByKey = new Map(specs.map(spec => [spec.specKey, spec]));
  const retryAll = () => {
    slots.forEach((slot, index) => {
      if (!aggregated.deniedBySpec[slot.sourceIndex] && !slot.skip && slot.source.read === "ok") {
        void queries[index]?.refetch();
      }
    });
  };
  const loadMore = () => {
    const target = aggregated.nextToLoad;
    if (!target?.nextCursor || aggregated.paging) return;
    const spec = specByKey.get(target.sourceKey);
    if (!spec) return;
    const revision = spec.filters.label_catalog_revision ?? null;
    setCursorState(previous => {
      const base = previous.key === filterKey ? previous.bySpec : {};
      const entry = base[target.sourceKey];
      const existing = entry && entry.revision === revision ? entry.cursors : [];
      if (existing.includes(target.nextCursor!)) return previous;
      return {
        key: filterKey,
        bySpec: {
          ...base,
          [target.sourceKey]: {
            revision,
            cursors: [...existing, target.nextCursor!],
          },
        },
      };
    });
  };

  const badgeOf = allProjects ? pinnedBadgeResolver(aggregated.namesByComputer) : undefined;

  return {
    sessions: aggregated.sessions,
    loading: aggregated.loading && aggregated.sessions.length === 0,
    failed: aggregated.failed,
    more: aggregated.more,
    retry: retryAll,
    reorder: pinnedReorderAvailable(aggregated, groupFilters) ? reorder : undefined,
    catalog: {
      sessions: aggregated.sessions,
      paging: aggregated.paging,
      hasMore: aggregated.more,
      failed: aggregated.anyFailed,
      loadMore,
      retry: retryAll,
    },
    computerBySessionId: aggregated.computerBySessionId,
    badgeOf,
  };
}
