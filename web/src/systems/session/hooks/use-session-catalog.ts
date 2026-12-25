import { useLocale } from "@compozy/i18n/react";
import {
  hashKey,
  QueryClientContext,
  useInfiniteQuery,
  useQuery,
  type InfiniteQueryObserverResult,
  type InfiniteData,
} from "@tanstack/react-query";
import { useContext, useEffect, useRef } from "react";
import { LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import { useProfileReadScope, type ProfileScopeParams } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";
import {
  advanceCatalogAutoFill,
  initialCatalogAutoFillState,
  startCatalogLoadMoreBatch,
  type CatalogAutoFillState,
} from "../lib/session-catalog-auto-fill";
import {
  deriveCatalogGateEvaluation,
  resolveCatalogQueryControls,
  resolveSessionCatalogOutcome,
  syncCatalogGateToStore,
} from "../lib/session-catalog-gate-helpers";
import {
  createSessionCatalogPlaceholderData,
  scopedCatalogFilters,
  SESSION_CATALOG_NOOP,
  unavailableCatalogPageView,
  type SessionCatalogPageView,
  type SessionCatalogResult,
} from "../lib/session-catalog-helpers";
import { sessionCatalogOptions, sessionFacetsOptions } from "../lib/session-catalog-options";
import { sessionCatalogPagesRows } from "../lib/session-catalog-ancestors";
import {
  isLabeledCatalogDeniedError,
  isLabeledCatalogQuery,
} from "../lib/session-labeled-catalog-gate";
import { LABELED_HEAD_QUERY_META } from "../lib/session-labeled-head-denial";
import { buildSessionListThreads } from "../lib/session-list-threads";
import type { SessionCatalogPageResponse, SessionListFilters } from "../types";
import { useLabeledCatalogGate, useLabeledCatalogGateStore } from "./use-labeled-catalog-gate";
import { useUnlabeledCatalogDenialStore } from "./use-unlabeled-catalog-denial";

export { scopedCatalogFilters, type SessionCatalogPageView, type SessionCatalogResult };

const NOOP = SESSION_CATALOG_NOOP;

function useSessionCatalogAutoFill(input: {
  active: boolean;
  minThreads: number;
  queryKeySignature: string;
  page: InfiniteQueryObserverResult<InfiniteData<SessionCatalogPageResponse>>;
  sessions: readonly SessionCatalogPageResponse["sessions"][number][];
}) {
  const locale = useLocale();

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
  const threadCount =
    minThreads > 0 ? buildSessionListThreads(sessions, "", undefined, locale).length : 0;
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
    /** Explicit `#785`/`#828` head-reader marker (never inferred from `limit: 1`). */
    labelHead?: boolean;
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
  const computerDenialStore = useUnlabeledCatalogDenialStore(queryClient);
  const computerDenied = computerDenialStore?.isDenied(computerId) ?? false;
  const storedGate = useLabeledCatalogGate(queryClient, targetQueryHash, labeledQuery);
  const gateStore = useLabeledCatalogGateStore(queryClient, labeledQuery);
  const { isHeadRead, headDecision, queryEnabled, gateQueryOpts, resetToken } =
    resolveCatalogQueryControls({
      active,
      labelHead: options.labelHead === true,
      storedGate,
      scope,
      emptyRemoteMatch,
      labeledQuery,
      gateStore,
      computerId,
      scoped,
      targetQueryHash,
    });
  const { q: _search, ...population } = pageOptions.queryKey[6];
  const populationKey = JSON.stringify(population);
  const page = useInfiniteQuery({
    ...pageOptions,
    ...(isHeadRead ? { meta: LABELED_HEAD_QUERY_META } : {}),
    enabled: queryEnabled,
    ...gateQueryOpts,
    placeholderData: createSessionCatalogPlaceholderData({
      disabled: storedGate !== null || headDecision !== "ok",
      computerId,
      profileId: scoped.profile,
      populationKey,
      resetToken,
      gateStore,
    }),
  });
  const withFacets = options.facets === true;
  const facets = useQuery({
    ...sessionFacetsOptions(scoped, computerId),
    enabled: active && withFacets,
  });

  const gateEval = deriveCatalogGateEvaluation({
    active,
    withFacets,
    labeledQuery,
    storedGate,
    computerDenied,
    headDecision,
    page,
    facets,
  });
  const { gateKind, gateRetrying, gateFromHead, autoFillActive } = gateEval;
  useEffect(() => {
    syncCatalogGateToStore({
      queryClient,
      targetQueryHash,
      labeledQuery,
      headDecision,
      computerDenied,
      gateKind,
      gateRetrying,
      gateFromHead,
      liveLinkDenied: gateEval.liveLinkDenied,
      liveSelectorDenied: gateEval.liveSelectorDenied,
      liveGateError: gateEval.liveGateError,
    });
  }, [
    computerDenied,
    gateEval.liveGateError,
    gateEval.liveLinkDenied,
    gateEval.liveSelectorDenied,
    gateFromHead,
    gateKind,
    gateRetrying,
    headDecision,
    labeledQuery,
    queryClient,
    targetQueryHash,
  ]);

  const catalog = sessionCatalogPageView(page);
  const autoFill = useSessionCatalogAutoFill({
    active: autoFillActive,
    minThreads: options.minThreads ?? 0,
    queryKeySignature,
    page,
    sessions: autoFillActive ? catalog.sessions : [],
  });

  return resolveSessionCatalogOutcome({
    active,
    labeledQuery,
    withFacets,
    isHeadRead,
    targetQueryHash,
    computerId,
    scoped,
    queryClient,
    gateEval,
    catalog,
    page,
    facets,
    autoFill,
  });
}

export function sessionCatalogPageView(
  page: InfiniteQueryObserverResult<InfiniteData<SessionCatalogPageResponse>>
): SessionCatalogPageView {
  const pageDenied =
    (page.isError || page.isFetchNextPageError) && isLabeledCatalogDeniedError(page.error);
  if (pageDenied) {
    return unavailableCatalogPageView({ loading: false, denied: true, retry: NOOP });
  }
  const firstPage = page.data?.pages[0];
  return {
    sessions: sessionCatalogPagesRows(page.data?.pages),
    total: firstPage?.page.total ?? undefined,
    ...(firstPage?.label_buckets !== undefined ? { labelBuckets: firstPage.label_buckets } : {}),
    ...(firstPage?.label_catalog_revision !== undefined
      ? { labelCatalogRevision: firstPage.label_catalog_revision }
      : {}),
    ...(firstPage?.instance_threads ? { instanceThreads: firstPage.instance_threads } : {}),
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
