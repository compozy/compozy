import {
  hashKey,
  keepPreviousData,
  QueryClientContext,
  useInfiniteQuery,
  useQuery,
  type InfiniteQueryObserverResult,
  type InfiniteData,
  type QueryClient,
} from "@tanstack/react-query";
import { useContext, useEffect, useRef, useSyncExternalStore } from "react";
import { isRemoteComputerId, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import { useProfileReadScope, type ProfileScopeParams } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";
import {
  advanceCatalogAutoFill,
  initialCatalogAutoFillState,
  startCatalogLoadMoreBatch,
  type CatalogAutoFillState,
} from "../lib/session-catalog-auto-fill";
import { sessionCatalogOptions, sessionFacetsOptions } from "../lib/session-catalog-options";
import { sessionCatalogPagesRows } from "../lib/session-catalog-ancestors";
import { sessionCatalogScopedFilters } from "../lib/session-catalog-scope";
import {
  getLabeledCatalogGateStore,
  isLabeledCatalogQuery,
  type LabeledCatalogGateEntry,
} from "../lib/session-labeled-catalog-gate";
import type { SessionLabelBucket } from "../lib/session-labels-types";
import type { SessionFacetsData } from "../lib/session-list-multi-profile-merge";
import { buildSessionListThreads } from "../lib/session-list-threads";
import type { SessionCatalogPageResponse, SessionListFilters, SessionPayload } from "../types";
import { isDeniedLabelQueryError } from "./use-multi-profile-cursor-pages";

export interface SessionCatalogPageView {
  sessions: SessionPayload[];
  total: number | undefined;
  labelBuckets?: SessionLabelBucket[];
  labelCatalogRevision?: string;
  working: number | undefined;
  needsYou: number | undefined;
  loading: boolean;
  placeholder: boolean;
  loadingMore: boolean;
  failed: boolean;
  denied?: boolean;
  countUnavailable?: boolean;
  loadMoreFailed: boolean;
  hasMore: boolean;
  paging: boolean;
  loadMore: () => void;
  retry: () => void;
}

export interface SessionCatalogResult extends SessionCatalogPageView {
  facets: SessionFacetsData["facets"] | undefined;
}

const NOOP = () => undefined;
const NOOP_SUBSCRIBE = () => NOOP;

function useLabeledCatalogGate(
  queryClient: QueryClient | undefined,
  queryHash: string,
  enabled: boolean
): LabeledCatalogGateEntry | null {
  const store = enabled ? getLabeledCatalogGateStore(queryClient) : null;
  return useSyncExternalStore(
    store ? store.subscribe : NOOP_SUBSCRIBE,
    () => (store ? store.get(queryHash) : null),
    () => null
  );
}

function unavailableCatalogResult(
  overrides: Pick<SessionCatalogResult, "loading" | "retry"> & { denied?: boolean }
): SessionCatalogResult {
  return {
    sessions: [],
    total: undefined,
    working: undefined,
    needsYou: undefined,
    facets: undefined,
    loading: overrides.loading,
    placeholder: false,
    loadingMore: false,
    failed: true,
    ...(overrides.denied ? { denied: true } : {}),
    countUnavailable: true,
    loadMoreFailed: false,
    hasMore: false,
    paging: false,
    loadMore: NOOP,
    retry: overrides.retry,
  };
}

export function scopedCatalogFilters(
  scope: DataScope | null,
  filters: SessionListFilters,
  lens: ProfileScopeParams,
  computerId: ComputerId | undefined,
  matchedWorkspaceIds: readonly string[] | null | undefined
): { scoped: SessionListFilters; emptyRemoteMatch: boolean } {
  if (isRemoteComputerId(computerId) && scope?.kind === "project" && matchedWorkspaceIds != null) {
    if (matchedWorkspaceIds.length === 0) {
      return {
        scoped: { ...filters, all_workspaces: true, ...lens },
        emptyRemoteMatch: true,
      };
    }
    return {
      scoped: {
        ...filters,
        all_workspaces: true,
        workspace_ids: [...matchedWorkspaceIds],
        ...lens,
      },
      emptyRemoteMatch: false,
    };
  }
  return {
    scoped: sessionCatalogScopedFilters(scope, filters, lens),
    emptyRemoteMatch: false,
  };
}

function useSessionCatalogAutoFill(input: {
  active: boolean;
  minThreads: number;
  queryKeySignature: string;
  page: InfiniteQueryObserverResult<InfiniteData<SessionCatalogPageResponse>>;
  sessions: readonly SessionCatalogPageResponse["sessions"][number][];
}) {
  const { active, minThreads, queryKeySignature, page, sessions } = input;
  const {
    data,
    fetchNextPage,
    hasNextPage,
    isError,
    isFetchNextPageError,
    isFetching,
    isPlaceholderData,
  } = page;
  const autoFillRef = useRef<CatalogAutoFillState | null>(null);
  const loadedPageCount = data?.pages.length ?? 0;
  const nextCursor = data?.pages.at(-1)?.page.next_cursor ?? undefined;
  const threadCount = minThreads > 0 ? buildSessionListThreads(sessions, "").length : 0;
  const rowCount = sessions.length;
  const hasError = isError || isFetchNextPageError;

  useEffect(() => {
    if (!active || minThreads <= 0) return;
    const previous = autoFillRef.current ?? initialCatalogAutoFillState();
    const { state, shouldFetch } = advanceCatalogAutoFill(previous, {
      key: queryKeySignature,
      minThreads,
      loadedPageCount,
      rowCount,
      threadCount,
      hasNextPage,
      nextCursor,
      isFetching,
      isError: hasError,
      isPlaceholderData,
    });
    autoFillRef.current = state;
    if (shouldFetch) {
      void fetchNextPage({ cancelRefetch: false }).catch(() => undefined);
    }
  }, [
    active,
    fetchNextPage,
    hasError,
    hasNextPage,
    isFetching,
    isPlaceholderData,
    loadedPageCount,
    minThreads,
    nextCursor,
    queryKeySignature,
    rowCount,
    threadCount,
  ]);

  const loadMore = () => {
    if (!isFetching && !isPlaceholderData && hasNextPage) {
      if (minThreads > 0) {
        autoFillRef.current = startCatalogLoadMoreBatch({
          key: queryKeySignature,
          minThreads,
          threadCount,
          loadedPageCount,
          rowCount,
          nextCursor,
        });
      }
      void fetchNextPage({ cancelRefetch: false }).catch(() => undefined);
    }
  };

  const resetBudget = () => {
    if (minThreads > 0 && autoFillRef.current) {
      autoFillRef.current = { ...autoFillRef.current, autoPagesUsed: 0 };
    }
  };

  return { hasError, loadMore, resetBudget };
}

/**
 * One session catalog for a data scope: a project, User (`@user`), or
 * every project. `null` — an unsettled scope — reads nothing; it never
 * widens to the aggregate. `lens` overrides the read profile lens (a
 * Group-by profile group reads exactly one profile).
 */
export function useSessionCatalog(
  scope: DataScope | null,
  filters: SessionListFilters = {},
  enabled = true,
  options: {
    facets?: boolean;
    lens?: ProfileScopeParams;
    computerId?: ComputerId;
    matchedWorkspaceIds?: readonly string[] | null;
    /** Minimum top-level threads to load initially and per "Load more" press. */
    minThreads?: number;
  } = {}
): SessionCatalogResult {
  const { params } = useProfileReadScope();
  const queryClient = useContext(QueryClientContext);
  const computerId = options.computerId ?? LOCAL_COMPUTER_ID;
  const { scoped, emptyRemoteMatch } = scopedCatalogFilters(
    scope,
    filters,
    options.lens ?? params,
    options.computerId,
    options.matchedWorkspaceIds
  );
  const active = enabled && scope !== null && !emptyRemoteMatch;
  const pageOptions = sessionCatalogOptions(scoped, computerId);
  const queryKeySignature = JSON.stringify(pageOptions.queryKey);
  const targetQueryHash = hashKey(pageOptions.queryKey);
  const labeledQuery = isLabeledCatalogQuery(scoped);
  const storedGate = useLabeledCatalogGate(queryClient, targetQueryHash, labeledQuery);

  const { q: _search, ...population } = pageOptions.queryKey[6];
  const populationKey = JSON.stringify(population);
  const queryEnabled = active || (storedGate !== null && scope !== null && !emptyRemoteMatch);
  const page = useInfiniteQuery({
    ...pageOptions,
    enabled: queryEnabled,
    ...(storedGate !== null
      ? {
          staleTime: Infinity,
          retryOnMount: false,
          refetchOnMount: false,
          refetchOnWindowFocus: false,
          refetchOnReconnect: false,
        }
      : {}),
    placeholderData: (previousData, previousQuery) => {
      if (storedGate !== null) return undefined;
      if (previousQuery?.queryKey[1] !== computerId) return undefined;
      const previousFilters = previousQuery?.queryKey[6];
      if (!previousFilters || typeof previousFilters !== "object") return undefined;
      const { q: _previousSearch, ...previousPopulation } = previousFilters;
      return JSON.stringify(previousPopulation) === populationKey
        ? keepPreviousData(previousData)
        : undefined;
    },
  });
  const withFacets = options.facets === true;
  const facets = useQuery({
    ...sessionFacetsOptions(scoped, computerId),
    enabled: active && withFacets,
  });

  const livePageError = active && (page.isError || page.isFetchNextPageError);
  const liveDenied =
    (livePageError && isDeniedLabelQueryError(page.error)) ||
    (active && withFacets && facets.isError && isDeniedLabelQueryError(facets.error));
  const livePostSuccessRetryable =
    labeledQuery &&
    livePageError &&
    !liveDenied &&
    (page.isFetchNextPageError || page.data !== undefined);
  const liveGateError = livePageError ? page.error : facets.error;

  const effectiveGate: LabeledCatalogGateEntry | null = !labeledQuery
    ? null
    : liveDenied
      ? { kind: "denied", retrying: false }
      : storedGate?.kind === "denied"
        ? storedGate
        : livePostSuccessRetryable && !storedGate?.retrying
          ? { kind: "retryable", retrying: false }
          : storedGate;

  const gateKind = effectiveGate?.kind ?? null;
  const gateRetrying = effectiveGate?.retrying ?? false;
  useEffect(() => {
    if (!labeledQuery || gateKind === null) return;
    const store = getLabeledCatalogGateStore(queryClient);
    if (!store) return;
    store.set(targetQueryHash, { kind: gateKind, retrying: gateRetrying }, liveGateError);
  }, [gateKind, gateRetrying, labeledQuery, liveGateError, queryClient, targetQueryHash]);

  const catalog = sessionCatalogPageView(page);
  const autoFill = useSessionCatalogAutoFill({
    active: active && effectiveGate === null,
    minThreads: options.minThreads ?? 0,
    queryKeySignature,
    page,
    sessions: effectiveGate !== null ? [] : catalog.sessions,
  });

  if (effectiveGate?.kind === "denied") {
    return unavailableCatalogResult({ loading: false, denied: true, retry: NOOP });
  }

  if (effectiveGate?.kind === "retryable") {
    const retryFromPageOne = () => {
      if (effectiveGate.retrying) return;
      autoFill.resetBudget();
      const store = getLabeledCatalogGateStore(queryClient);
      store?.set(targetQueryHash, { kind: "retryable", retrying: true });
      void page.refetch().then(result => {
        if (result.isError) {
          const deniedNow = isDeniedLabelQueryError(result.error);
          store?.set(
            targetQueryHash,
            { kind: deniedNow ? "denied" : "retryable", retrying: false },
            result.error
          );
          return;
        }
        if (result.data) {
          store?.clear(targetQueryHash);
        }
      });
      if (withFacets) void facets.refetch();
    };
    return unavailableCatalogResult({
      loading: active && effectiveGate.retrying,
      retry: retryFromPageOne,
    });
  }

  if (!active) {
    return {
      ...catalog,
      sessions: [],
      total: 0,
      working: 0,
      needsYou: 0,
      loading: false,
      placeholder: false,
      loadingMore: false,
      failed: false,
      loadMoreFailed: false,
      hasMore: false,
      paging: false,
      facets: undefined,
      retry: NOOP,
      loadMore: NOOP,
    };
  }
  return {
    ...catalog,
    facets: withFacets ? facets.data?.facets : undefined,
    total: (withFacets ? facets.data?.facets.all : undefined) ?? catalog.total,
    failed: autoFill.hasError || (withFacets && facets.isError),
    ...(catalog.denied || (withFacets && facets.isError && isDeniedLabelQueryError(facets.error))
      ? { denied: true as boolean }
      : {}),
    loadMore: autoFill.loadMore,
    retry: () => {
      autoFill.resetBudget();
      if (labeledQuery) {
        void page.refetch();
      } else {
        catalog.retry();
      }
      if (withFacets) void facets.refetch();
    },
  };
}

export function sessionCatalogPageView(
  page: InfiniteQueryObserverResult<InfiniteData<SessionCatalogPageResponse>>
): SessionCatalogPageView {
  const pageDenied =
    (page.isError || page.isFetchNextPageError) && isDeniedLabelQueryError(page.error);
  if (pageDenied) {
    return {
      sessions: [],
      total: undefined,
      working: undefined,
      needsYou: undefined,
      loading: false,
      placeholder: false,
      loadingMore: false,
      failed: true,
      denied: true,
      countUnavailable: true,
      loadMoreFailed: false,
      hasMore: false,
      paging: false,
      loadMore: NOOP,
      retry: NOOP,
    };
  }
  const firstPage = page.data?.pages[0];
  return {
    sessions: sessionCatalogPagesRows(page.data?.pages),
    total: firstPage?.page.total ?? undefined,
    ...(firstPage?.label_buckets !== undefined ? { labelBuckets: firstPage.label_buckets } : {}),
    ...(firstPage?.label_catalog_revision !== undefined
      ? { labelCatalogRevision: firstPage.label_catalog_revision }
      : {}),
    /** Running sessions under the same scope and filters as `total` (#1926). */
    working: page.data?.pages[0]?.page.working ?? undefined,
    /** Sessions needing you under the same scope and filters as `total`. */
    needsYou: page.data?.pages[0]?.page.needs_you ?? undefined,
    loading: page.isLoading,
    /** The rows shown belong to a previous search while the current one loads. */
    placeholder: page.isPlaceholderData,
    /** Appending another page beneath already-visible rows. */
    loadingMore: page.isFetchingNextPage,
    failed: page.isError || page.isFetchNextPageError,
    /** True specifically when a continuation (`fetchNextPage`) failed, vs an initial/refresh failure. */
    loadMoreFailed: page.isFetchNextPageError,
    hasMore: !page.isPlaceholderData && page.hasNextPage,
    paging: page.isPlaceholderData || page.isFetchingNextPage,
    loadMore: () => {
      if (!page.isFetching && !page.isPlaceholderData && page.hasNextPage)
        void page.fetchNextPage({ cancelRefetch: false }).catch(() => undefined);
    },
    retry: () => {
      if (page.isFetchNextPageError) {
        void page.fetchNextPage({ cancelRefetch: false }).catch(() => undefined);
      } else {
        void page.refetch();
      }
    },
  };
}
