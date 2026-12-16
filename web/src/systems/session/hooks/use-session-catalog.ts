import {
  hashKey,
  keepPreviousData,
  QueryClientContext,
  useInfiniteQuery,
  useQuery,
  type InfiniteQueryObserverResult,
  type InfiniteData,
} from "@tanstack/react-query";
import { useContext, useEffect, useRef } from "react";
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
  isLabeledCatalogDeniedError,
  isLabeledCatalogQuery,
  LABELED_CATALOG_GATED_QUERY_OPTIONS,
  type LabeledCatalogGateEntry,
} from "../lib/session-labeled-catalog-gate";
import {
  LABELED_HEAD_BARRIER_RECOVERY_QUERY_OPTIONS,
  LABELED_HEAD_QUERY_META,
  type LabeledHeadAcceptanceTarget,
} from "../lib/session-labeled-head-denial";
import type { SessionLabelBucket } from "../lib/session-labels-types";
import type { SessionFacetsData } from "../lib/session-list-multi-profile-merge";
import { buildSessionListThreads } from "../lib/session-list-threads";
import { isComputerLinkDeniedError } from "../lib/session-unlabeled-catalog-denial";
import type { SessionCatalogPageResponse, SessionListFilters, SessionPayload } from "../types";
import { useLabeledCatalogGate, useLabeledCatalogGateStore } from "./use-labeled-catalog-gate";
import { useUnlabeledCatalogDenialStore } from "./use-unlabeled-catalog-denial";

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
  /** Present when a post-barrier head candidate awaits consumer validation (`#783`). */
  headAcceptanceTarget?: LabeledHeadAcceptanceTarget;
  /** Canonical QueryCache hash of the consumed head query for offline denial checks (`#824`). */
  headQueryHash?: string;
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

function unavailableCatalogPageView(
  overrides: Pick<SessionCatalogPageView, "loading" | "retry"> & {
    denied?: boolean;
    headQueryHash?: string;
  }
): SessionCatalogPageView {
  return {
    sessions: [],
    total: undefined,
    working: undefined,
    needsYou: undefined,
    loading: overrides.loading,
    placeholder: false,
    loadingMore: false,
    failed: true,
    ...(overrides.denied ? { denied: true } : {}),
    ...(overrides.headQueryHash ? { headQueryHash: overrides.headQueryHash } : {}),
    countUnavailable: true,
    loadMoreFailed: false,
    hasMore: false,
    paging: false,
    loadMore: NOOP,
    retry: overrides.retry,
  };
}

function unavailableCatalogResult(
  overrides: Pick<SessionCatalogResult, "loading" | "retry"> & {
    denied?: boolean;
    headQueryHash?: string;
  }
): SessionCatalogResult {
  return { ...unavailableCatalogPageView(overrides), facets: undefined };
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
  const isHeadRead = labeledQuery && options.labelHead === true;
  const headDecision = isHeadRead
    ? (gateStore?.evaluateHeadRead(scoped, computerId, scoped.profile, targetQueryHash) ?? "ok")
    : "ok";

  const { q: _search, ...population } = pageOptions.queryKey[6];
  const populationKey = JSON.stringify(population);
  const queryEnabled = active || (storedGate !== null && scope !== null && !emptyRemoteMatch);
  const headNeedsRecovery = isHeadRead && headDecision !== "ok";
  const page = useInfiniteQuery({
    ...pageOptions,
    ...(isHeadRead ? { meta: LABELED_HEAD_QUERY_META } : {}),
    enabled: queryEnabled,
    ...(storedGate?.kind === "denied"
      ? LABELED_CATALOG_GATED_QUERY_OPTIONS
      : headNeedsRecovery
        ? LABELED_HEAD_BARRIER_RECOVERY_QUERY_OPTIONS
        : storedGate !== null
          ? LABELED_CATALOG_GATED_QUERY_OPTIONS
          : {}),
    placeholderData: (previousData, previousQuery) => {
      if (storedGate !== null || headDecision !== "ok") return undefined;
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
  const liveLinkDenied =
    (livePageError && isComputerLinkDeniedError(page.error)) ||
    (active && withFacets && facets.isError && isComputerLinkDeniedError(facets.error));
  const liveSelectorDenied =
    !liveLinkDenied &&
    ((livePageError && isLabeledCatalogDeniedError(page.error)) ||
      (active && withFacets && facets.isError && isLabeledCatalogDeniedError(facets.error)));
  const liveDenied = liveLinkDenied || liveSelectorDenied;
  const livePostSuccessRetryable =
    labeledQuery &&
    livePageError &&
    !liveDenied &&
    (page.isFetchNextPageError || page.data !== undefined);
  const liveGateError = livePageError ? page.error : facets.error;

  const effectiveGate: LabeledCatalogGateEntry | null = !labeledQuery
    ? null
    : liveDenied
      ? {
          kind: "denied",
          retrying: false,
          fromHead: storedGate?.fromHead ?? page.data === undefined,
        }
      : storedGate?.kind === "denied"
        ? storedGate
        : livePostSuccessRetryable && !storedGate?.retrying
          ? {
              kind: "retryable",
              retrying: false,
              fromHead: storedGate?.fromHead ?? !page.isFetchNextPageError,
            }
          : storedGate;

  const gateKind = effectiveGate?.kind ?? null;
  const gateRetrying = effectiveGate?.retrying ?? false;
  const gateFromHead = effectiveGate?.fromHead ?? false;
  useEffect(() => {
    if (!labeledQuery || gateKind === null || headDecision === "validate_candidate") return;
    // Never write a link-wide or projected computer denial back as a persistent selector denial (#570).
    if (gateKind === "denied" && (liveLinkDenied || (computerDenied && !liveSelectorDenied))) {
      return;
    }
    const store = getLabeledCatalogGateStore(queryClient);
    if (!store) return;
    store.set(
      targetQueryHash,
      { kind: gateKind, retrying: gateRetrying, fromHead: gateFromHead },
      liveGateError
    );
  }, [
    computerDenied,
    gateFromHead,
    gateKind,
    gateRetrying,
    headDecision,
    labeledQuery,
    liveGateError,
    liveLinkDenied,
    liveSelectorDenied,
    queryClient,
    targetQueryHash,
  ]);

  const catalog = sessionCatalogPageView(page);
  const headCandidateReady =
    active &&
    !computerDenied &&
    !livePageError &&
    headDecision === "validate_candidate" &&
    page.data !== undefined;
  const autoFill = useSessionCatalogAutoFill({
    active: active && effectiveGate === null && headDecision === "ok",
    minThreads: options.minThreads ?? 0,
    queryKeySignature,
    page,
    sessions: effectiveGate !== null || headDecision !== "ok" ? [] : catalog.sessions,
  });
  const headHashProp = isHeadRead ? { headQueryHash: targetQueryHash } : {};

  if (
    !headCandidateReady &&
    (effectiveGate?.kind === "denied" ||
      (active && computerDenied) ||
      (active && headDecision === "denied") ||
      (active && headDecision === "validate_candidate" && livePageError))
  ) {
    return unavailableCatalogResult({ loading: false, denied: true, retry: NOOP, ...headHashProp });
  }

  if (!headCandidateReady && effectiveGate?.kind === "retryable") {
    const retryFromPageOne = () => {
      const store = getLabeledCatalogGateStore(queryClient);
      if (effectiveGate.retrying || (store && !store.markRetrying(targetQueryHash))) return;
      autoFill.resetBudget();
      void page.refetch().then(result => {
        store?.applyRetryOutcome(targetQueryHash, result);
      });
      if (withFacets) void facets.refetch();
    };
    return unavailableCatalogResult({
      loading: active && effectiveGate.retrying,
      retry: retryFromPageOne,
      ...headHashProp,
    });
  }

  if (!active) {
    return {
      ...catalog,
      ...headHashProp,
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
    ...headHashProp,
    facets: withFacets ? facets.data?.facets : undefined,
    total: (withFacets ? facets.data?.facets.all : undefined) ?? catalog.total,
    failed: autoFill.hasError || (withFacets && facets.isError),
    ...(catalog.denied ||
    (withFacets && facets.isError && isLabeledCatalogDeniedError(facets.error))
      ? { denied: true as boolean }
      : {}),
    ...(headCandidateReady
      ? {
          headAcceptanceTarget: {
            computerId,
            profileId: scoped.profile,
            filters: scoped,
            queryHash: targetQueryHash,
          },
        }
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
