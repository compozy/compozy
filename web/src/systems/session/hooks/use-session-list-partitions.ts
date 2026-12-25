import { getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import { InfiniteQueryObserver, useQueryClient } from "@tanstack/react-query";
import { useEffect, useMemo, useRef, useSyncExternalStore } from "react";

import { LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";

import {
  advanceCatalogAutoFill,
  initialCatalogAutoFillState,
  startCatalogLoadMoreBatch,
  type CatalogAutoFillState,
} from "../lib/session-catalog-auto-fill";
import { normalizeSessionListFilters } from "../lib/session-list-query";
import {
  projectPartitionRows,
  type PendingSessionLayoutEdit,
  SESSION_LIST_ROOT_FOLDER,
  sessionListPartitionOptions,
} from "../lib/session-list-partitions";
import { buildSessionListThreads } from "../lib/session-list-threads";
import type { SessionFolderPayload, SessionListFilters } from "../types";
import type { SessionFoldSet } from "../lib/session-sidebar-scope";
import { sessionCatalogPageView } from "./use-session-catalog";

export type SessionListPartitionPage = ReturnType<typeof sessionCatalogPageView> & {
  countOnly: boolean;
  showNavigation: boolean;
};
export type SessionListPartitions = ReadonlyMap<string, SessionListPartitionPage>;

export function useSessionListPartitions(
  filters: SessionListFilters,
  folders: readonly SessionFolderPayload[] | undefined,
  folds: SessionFoldSet,
  enabled: boolean,
  debouncing: boolean,
  edits: readonly PendingSessionLayoutEdit[] | undefined,
  computerId: ComputerId = LOCAL_COMPUTER_ID,
  minThreads = 0
) {
  const locale = useLocale();

  const client = useQueryClient();
  const filterKey = JSON.stringify(normalizeSessionListFilters(filters));
  const containerKey = JSON.stringify(
    folders?.length
      ? [
          [SESSION_LIST_ROOT_FOLDER, false],
          ...folders.map(folder => [folder.id, !filters.q && folds.has(folder.id)]),
        ]
      : []
  );
  const source = useMemo(
    () =>
      createPartitionSource(
        client,
        JSON.parse(filterKey),
        JSON.parse(containerKey),
        enabled,
        computerId
      ),
    [client, computerId, containerKey, enabled, filterKey]
  );
  const results = useSyncExternalStore(source.subscribe, source.getSnapshot, source.getSnapshot);
  const manual = filters.sort === "manual";
  const autoFillRef = useRef<Map<string, CatalogAutoFillState> | null>(null);

  useEffect(() => {
    if (!enabled || debouncing || minThreads <= 0 || source.entries.length === 0) return;
    const states = autoFillRef.current ?? new Map<string, CatalogAutoFillState>();
    autoFillRef.current = states;
    const prefix = `${computerId}|${filterKey}|`;
    for (const key of states.keys()) {
      if (!key.startsWith(prefix)) states.delete(key);
    }
    source.entries.forEach(({ folder, countOnly, observer }, index) => {
      if (countOnly) return;
      const result = results[index];
      if (!result) return;
      const page = sessionCatalogPageView(result);
      const partitionKey = `${prefix}${folder}`;
      const previous =
        states.get(partitionKey) ?? initialCatalogAutoFillState(partitionKey, minThreads);
      const { state, shouldFetch } = advanceCatalogAutoFill(previous, {
        key: partitionKey,
        minThreads,
        loadedPageCount: result.data?.pages.length ?? 0,
        rowCount: page.sessions.length,
        threadCount: buildSessionListThreads(page.sessions, "", undefined, getLocale()).length,
        hasNextPage: result.hasNextPage,
        nextCursor: result.data?.pages.at(-1)?.page.next_cursor ?? undefined,
        isFetching: result.isFetching,
        isError: result.isError || result.isFetchNextPageError,
        isPlaceholderData: result.isPlaceholderData,
      });
      states.set(partitionKey, state);
      if (shouldFetch) {
        void observer.fetchNextPage({ cancelRefetch: false }).catch(() => undefined);
      }
    });
  }, [computerId, debouncing, enabled, filterKey, minThreads, results, source]);

  // Group selection subscribes to these rows. Keep optimistic rows stable between updates.
  return useMemo(() => {
    if (source.entries.length === 0) return undefined;
    const pages = new Map(
      source.entries.map(({ folder, countOnly }, index) => {
        const result = results[index]!;
        const page = sessionCatalogPageView(result);
        const partitionKey = `${computerId}|${filterKey}|${folder}`;
        return [
          folder,
          {
            ...page,
            countOnly,
            // Debouncing blocks actions but only actual load-more activity gets a footer.
            showNavigation:
              page.paging || page.hasMore || (page.failed && page.sessions.length > 0),
            placeholder: page.placeholder || debouncing,
            paging: page.paging || debouncing,
            hasMore: page.hasMore && !debouncing,
            loading: enabled && result.isPending && !result.isError,
            sessions: countOnly ? [] : page.sessions,
            loadMore: () => {
              if (countOnly || debouncing) return;
              if (!result.isFetching && !result.isPlaceholderData && result.hasNextPage) {
                if (minThreads > 0) {
                  const states = autoFillRef.current ?? new Map<string, CatalogAutoFillState>();
                  autoFillRef.current = states;
                  states.set(
                    partitionKey,
                    startCatalogLoadMoreBatch({
                      key: partitionKey,
                      minThreads,
                      threadCount: buildSessionListThreads(page.sessions, "", undefined, locale)
                        .length,
                      loadedPageCount: result.data?.pages.length ?? 0,
                      rowCount: page.sessions.length,
                      nextCursor: result.data?.pages.at(-1)?.page.next_cursor ?? undefined,
                    })
                  );
                }
                page.loadMore();
              }
            },
            retry: () => {
              if (minThreads > 0 && autoFillRef.current) {
                const current = autoFillRef.current.get(partitionKey);
                if (current) {
                  autoFillRef.current.set(partitionKey, { ...current, autoPagesUsed: 0 });
                }
              }
              page.retry();
            },
          },
        ] as const;
      })
    );
    const root = pages.get(SESSION_LIST_ROOT_FOLDER)!;
    const { sessions, folderOf } = projectPartitionRows(pages, edits, manual);
    return {
      pages,
      folderOf,
      catalog: {
        ...root,
        sessions,
        loading: [...pages.values()].some(page => page.loading),
        facets: undefined,
      },
    };
  }, [
    source,
    results,
    edits,
    manual,
    enabled,
    debouncing,
    computerId,
    filterKey,
    minThreads,
    locale,
  ]);
}

// One observer per container keeps its cursor in an infinite-query envelope,
// while the external-store snapshot stays stable between query notifications.
function createPartitionSource(
  client: ReturnType<typeof useQueryClient>,
  scoped: SessionListFilters,
  containers: [string, boolean][],
  enabled: boolean,
  computerId: ComputerId
) {
  const entries = containers.map(([folder, countOnly]) => ({
    folder,
    countOnly,
    observer: new InfiniteQueryObserver(client, {
      ...sessionListPartitionOptions(scoped, folder, countOnly, computerId),
      enabled,
      // A fold changes one request. Other containers already refresh on
      // catalog invalidation and need not refetch just because they remount.
      refetchOnMount: query => query.state.isInvalidated,
    }),
  }));
  const read = () => entries.map(({ observer }) => observer.getCurrentResult());
  let snapshot = read();
  return {
    entries,
    subscribe: (notify: () => void) => {
      const subscriptions = entries.map(({ observer }) => observer.subscribe(notify));
      return () => subscriptions.forEach(unsubscribe => unsubscribe());
    },
    getSnapshot: () => {
      const next = read();
      if (next.some((entry, index) => entry !== snapshot[index])) snapshot = next;
      return snapshot;
    },
  };
}
