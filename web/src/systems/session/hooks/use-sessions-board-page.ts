import {
  hashKey,
  QueryClientContext,
  useInfiniteQuery,
  type QueryClient,
} from "@tanstack/react-query";
import { useContext, useEffect } from "react";

import { LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";

import { emptyBoardShelf } from "../lib/session-board-label-status";
import { sessionBoardPageOptions } from "../lib/session-catalog-options";
import {
  getLabeledCatalogGateStore,
  isLabeledCatalogDeniedError,
  isLabeledCatalogQuery,
  LABELED_CATALOG_GATED_QUERY_OPTIONS,
  type LabeledCatalogGateEntry,
} from "../lib/session-labeled-catalog-gate";
import type { SessionCatalogPageResponse, SessionListFilters } from "../types";
import { useLabeledCatalogGate } from "./use-labeled-catalog-gate";
import type { SessionsBoardFailure, SessionsBoardPage } from "./use-sessions-board";
import { useUnlabeledCatalogDenialStore } from "./use-unlabeled-catalog-denial";

const NOOP = () => {};
const NO_SESSIONS: SessionsBoardPage["sessions"] = [];

interface BoardPageQuerySnapshot {
  data: { pages: SessionCatalogPageResponse[] } | undefined;
  error: unknown;
  isError: boolean;
  isFetchNextPageError: boolean;
  isLoading: boolean;
  isFetching: boolean;
  hasNextPage: boolean;
  isFetchingNextPage: boolean;
  refetch: () => Promise<{ isError: boolean; error: unknown }>;
  fetchNextPage: (opts?: { cancelRefetch?: boolean }) => Promise<unknown>;
}

function deriveBoardPageEffectiveGate(input: {
  enabled: boolean;
  labeledQuery: boolean;
  storedGate: LabeledCatalogGateEntry | null;
  page: BoardPageQuerySnapshot;
}): { livePageError: boolean; effectiveGate: LabeledCatalogGateEntry | null } {
  const { enabled, labeledQuery, storedGate, page } = input;
  const livePageError = enabled && (page.isError || page.isFetchNextPageError);
  const liveDenied = livePageError && isLabeledCatalogDeniedError(page.error);
  const livePostSuccessRetryable =
    labeledQuery &&
    livePageError &&
    !liveDenied &&
    (page.isFetchNextPageError || page.data !== undefined);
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
  return { livePageError, effectiveGate };
}

function resolveSessionsBoardPageResult(input: {
  enabled: boolean;
  effectiveGate: LabeledCatalogGateEntry | null;
  computerDenied: boolean;
  queryClient: QueryClient | undefined;
  targetQueryHash: string;
  page: BoardPageQuerySnapshot;
  sessions: SessionsBoardPage["sessions"];
  options?: { onRetryFromPageOne?: () => void };
}): SessionsBoardPage {
  const {
    enabled,
    effectiveGate,
    computerDenied,
    queryClient,
    targetQueryHash,
    page,
    sessions,
    options,
  } = input;
  if (!enabled) return emptyBoardShelf();

  if (effectiveGate?.kind === "denied") {
    return {
      sessions: [],
      loading: false,
      failure: null,
      denied: true,
      retrying: false,
      fetching: page.isFetching,
      hasMore: false,
      loadingMore: false,
      loadMore: NOOP,
      retry: NOOP,
      total: undefined,
    };
  }

  if (effectiveGate?.staleRestart) {
    return {
      sessions: [],
      loading: true,
      failure: null,
      retrying: false,
      fetching: true,
      hasMore: false,
      loadingMore: false,
      loadMore: NOOP,
      retry: NOOP,
      total: undefined,
    };
  }

  if (effectiveGate?.kind === "retryable") {
    const retryFromPageOne = () => {
      const store = getLabeledCatalogGateStore(queryClient);
      if (effectiveGate.retrying || (store && !store.markRetrying(targetQueryHash))) return;
      options?.onRetryFromPageOne?.();
      void page.refetch().then(result => {
        store?.applyRetryOutcome(targetQueryHash, result);
      });
    };
    return {
      sessions: [],
      loading: false,
      failure: "initial",
      retrying: effectiveGate.retrying,
      fetching: effectiveGate.retrying || page.isFetching,
      hasMore: false,
      loadingMore: false,
      loadMore: NOOP,
      retry: retryFromPageOne,
      total: undefined,
    };
  }

  const denied = (page.isError && isLabeledCatalogDeniedError(page.error)) || computerDenied;
  const failure: SessionsBoardFailure | null =
    denied || !page.isError
      ? null
      : page.data === undefined
        ? "initial"
        : page.isFetchNextPageError
          ? "more"
          : "refresh";
  return {
    sessions: denied ? [] : sessions,
    loading: page.isLoading,
    failure,
    ...(denied ? { denied: true } : {}),
    retrying: !denied && failure !== null && page.isFetching,
    fetching: page.isFetching,
    hasMore: denied ? false : page.hasNextPage,
    loadingMore: denied ? false : page.isFetchingNextPage,
    loadMore: () => {
      if (!denied && !page.isFetching) void page.fetchNextPage({ cancelRefetch: false });
    },
    retry: () => {
      if (denied || page.isFetching) return;
      if (failure === "more") void page.fetchNextPage();
      else void page.refetch();
    },
    total: denied ? undefined : (page.data?.pages[0]?.page.total ?? undefined),
  };
}

/**
 * Single-profile Kanban board infinite reader (one Status column, Archive, or Later).
 *
 * Under active label constraints, reuses the `QueryClient`-scoped `LabeledCatalogGateStore`
 * (`#313` / `#335`): a 403 or continuation/post-success 503 drops cached cards and totals
 * immediately, suppresses background polls/remount resurrections, and restarts Retry from page 1.
 * Ordinary unfiltered board reads preserve their exact existing continuation behavior.
 */
export function useSessionsBoardPage(
  filters: SessionListFilters,
  enabled: boolean,
  computerId: ComputerId = LOCAL_COMPUTER_ID,
  options?: { onRetryFromPageOne?: () => void }
): SessionsBoardPage {
  const queryClient = useContext(QueryClientContext);
  const computerDenialStore = useUnlabeledCatalogDenialStore(queryClient);
  const computerDenied = computerDenialStore?.isDenied(computerId) ?? false;
  const pageOptions = sessionBoardPageOptions(filters, computerId);
  const labeledQuery = isLabeledCatalogQuery(pageOptions.queryKey[6]);
  const targetQueryHash = hashKey(pageOptions.queryKey);
  const storedGate = useLabeledCatalogGate(queryClient, targetQueryHash, labeledQuery);
  const queryEnabled = enabled || storedGate?.kind === "retryable";
  const page = useInfiniteQuery({
    ...pageOptions,
    enabled: queryEnabled,
    // `#846`: denied pages keep main's 60s/15s poll, remount, reconnect, and SSE invalidation;
    // only retryable (503) pages pause auto-refetch while awaiting explicit user Retry.
    ...(storedGate?.kind === "retryable" ? LABELED_CATALOG_GATED_QUERY_OPTIONS : {}),
  });

  // Its own value, so a read that changed no page keeps the array.
  const pages = page.data?.pages;
  const sessions = pages ? pages.flatMap(item => item.sessions) : NO_SESSIONS;

  const { livePageError, effectiveGate } = deriveBoardPageEffectiveGate({
    enabled,
    labeledQuery,
    storedGate,
    page,
  });

  const gateKind = effectiveGate?.kind ?? null;
  const gateRetrying = effectiveGate?.retrying ?? false;
  const gateFromHead = effectiveGate?.fromHead ?? false;
  const gateStaleRestart = Boolean(effectiveGate?.staleRestart);
  useEffect(() => {
    if (!labeledQuery || gateKind === null) return;
    const store = getLabeledCatalogGateStore(queryClient);
    if (gateStaleRestart) {
      if (!gateRetrying && store?.markRetrying(targetQueryHash)) {
        options?.onRetryFromPageOne?.();
        // react-doctor-disable-next-line react-doctor/query-no-query-in-effect -- one-shot guarded page-1 restart triggered by external LabeledCatalogGateStore.staleRestart
        void page.refetch().then(result => {
          store.applyRetryOutcome(targetQueryHash, result);
        });
      }
      return;
    }
    store?.set(
      targetQueryHash,
      { kind: gateKind, retrying: gateRetrying, fromHead: gateFromHead },
      livePageError ? page.error : undefined
    );
  }, [
    gateFromHead,
    gateKind,
    gateRetrying,
    gateStaleRestart,
    labeledQuery,
    livePageError,
    options,
    page,
    queryClient,
    targetQueryHash,
  ]);

  return resolveSessionsBoardPageResult({
    enabled,
    effectiveGate,
    computerDenied,
    queryClient,
    targetQueryHash,
    page,
    sessions,
    options,
  });
}
