import type {
  InfiniteData,
  InfiniteQueryObserverResult,
  QueryClient,
  UseQueryResult,
} from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";
import type { DataScope } from "@/systems/workspace";

import type { SessionCatalogFacetsPayload } from "../hooks/use-computer-sessions-sources";
import {
  getLabeledCatalogGateStore,
  isLabeledCatalogDeniedError,
  LABELED_CATALOG_GATED_QUERY_OPTIONS,
  type LabeledCatalogGateEntry,
  type LabeledCatalogGateStore,
} from "./session-labeled-catalog-gate";
import { LABELED_HEAD_BARRIER_RECOVERY_QUERY_OPTIONS } from "./session-labeled-head-denial";
import { isComputerLinkDeniedError } from "./session-unlabeled-catalog-denial";
import {
  SESSION_CATALOG_NOOP,
  unavailableCatalogResult,
  type SessionCatalogPageView,
  type SessionCatalogResult,
} from "./session-catalog-helpers";
import type { SessionCatalogPageResponse, SessionListFilters } from "../types";

export function resolveCatalogQueryControls(input: {
  active: boolean;
  labelHead: boolean;
  storedGate: LabeledCatalogGateEntry | null;
  scope: DataScope | null;
  emptyRemoteMatch: boolean;
  labeledQuery: boolean;
  gateStore: LabeledCatalogGateStore | null;
  computerId: ComputerId;
  scoped: SessionListFilters;
  targetQueryHash: string;
}) {
  const {
    active,
    labelHead,
    storedGate,
    scope,
    emptyRemoteMatch,
    labeledQuery,
    gateStore,
    computerId,
    scoped,
    targetQueryHash,
  } = input;
  const isHeadRead = labeledQuery && labelHead;
  const headDecision = isHeadRead
    ? (gateStore?.evaluateHeadRead(scoped, computerId, scoped.profile, targetQueryHash) ?? "ok")
    : "ok";
  const queryEnabled =
    active ||
    (!isHeadRead && storedGate?.kind === "retryable" && scope !== null && !emptyRemoteMatch);
  const headNeedsRecovery = isHeadRead && headDecision !== "ok";
  // `#841/#846`: denied labeled readers keep main recovery triggers; only retryable (503) pauses for Retry.
  const gateQueryOpts = headNeedsRecovery
    ? LABELED_HEAD_BARRIER_RECOVERY_QUERY_OPTIONS
    : storedGate?.kind === "retryable"
      ? LABELED_CATALOG_GATED_QUERY_OPTIONS
      : {};
  const resetToken = labeledQuery
    ? (gateStore?.getResetTokenForFilters(computerId, scoped) ?? 0)
    : 0;
  return { isHeadRead, headDecision, queryEnabled, gateQueryOpts, resetToken };
}

export function deriveCatalogGateEvaluation(input: {
  active: boolean;
  withFacets: boolean;
  labeledQuery: boolean;
  storedGate: LabeledCatalogGateEntry | null;
  computerDenied: boolean;
  headDecision: string;
  page: InfiniteQueryObserverResult<InfiniteData<SessionCatalogPageResponse>>;
  facets: UseQueryResult<SessionCatalogFacetsPayload>;
}) {
  const {
    active,
    withFacets,
    labeledQuery,
    storedGate,
    computerDenied,
    headDecision,
    page,
    facets,
  } = input;
  const livePageError = active && (page.isError || page.isFetchNextPageError);
  const liveLinkDenied =
    (livePageError && isComputerLinkDeniedError(page.error)) ||
    (active && withFacets && facets.isError && isComputerLinkDeniedError(facets.error));
  const liveSelectorDenied =
    !liveLinkDenied &&
    ((livePageError && isLabeledCatalogDeniedError(page.error)) ||
      (active && withFacets && facets.isError && isLabeledCatalogDeniedError(facets.error)));
  const liveDenied = liveLinkDenied || liveSelectorDenied;
  const liveRetryable =
    labeledQuery &&
    livePageError &&
    !liveDenied &&
    (headDecision === "awaiting_read" || page.isFetchNextPageError || page.data !== undefined);
  const liveGateError = livePageError ? page.error : facets.error;

  let effectiveGate: LabeledCatalogGateEntry | null = null;
  if (labeledQuery) {
    if (liveDenied) {
      effectiveGate = {
        kind: "denied",
        retrying: false,
        fromHead: storedGate?.fromHead ?? page.data === undefined,
      };
    } else if (storedGate?.kind === "denied") {
      effectiveGate = storedGate;
    } else if (liveRetryable && !storedGate?.retrying) {
      effectiveGate = {
        kind: "retryable",
        retrying: false,
        fromHead: storedGate?.fromHead ?? !page.isFetchNextPageError,
      };
    } else {
      effectiveGate = storedGate;
    }
  }

  const headCandidateReady =
    active &&
    !computerDenied &&
    !livePageError &&
    headDecision === "validate_candidate" &&
    page.data !== undefined;

  const isDeniedOutcome =
    !headCandidateReady &&
    (effectiveGate?.kind === "denied" ||
      (active && computerDenied) ||
      (active && headDecision === "denied") ||
      (active && headDecision === "validate_candidate" && livePageError));

  return {
    liveLinkDenied,
    liveSelectorDenied,
    liveGateError,
    effectiveGate,
    gateKind: effectiveGate?.kind ?? null,
    gateRetrying: effectiveGate?.retrying ?? false,
    gateFromHead: effectiveGate?.fromHead ?? false,
    autoFillActive: active && effectiveGate === null && headDecision === "ok",
    headCandidateReady,
    isDeniedOutcome,
  };
}

export function buildActiveCatalogResult(input: {
  catalog: SessionCatalogPageView;
  headHashProp: { headQueryHash?: string };
  withFacets: boolean;
  facets: UseQueryResult<SessionCatalogFacetsPayload>;
  autoFillHasError: boolean;
  headCandidateReady: boolean;
  computerId: ComputerId;
  scoped: SessionListFilters;
  targetQueryHash: string;
  loadMore: () => void;
  retry: () => void;
}): SessionCatalogResult {
  const {
    catalog,
    headHashProp,
    withFacets,
    facets,
    autoFillHasError,
    headCandidateReady,
    computerId,
    scoped,
    targetQueryHash,
    loadMore,
    retry,
  } = input;
  const denied =
    catalog.denied || (withFacets && facets.isError && isLabeledCatalogDeniedError(facets.error));
  return {
    ...catalog,
    ...headHashProp,
    facets: withFacets ? facets.data?.facets : undefined,
    total: (withFacets ? facets.data?.facets.all : undefined) ?? catalog.total,
    failed: autoFillHasError || (withFacets && facets.isError),
    ...(denied ? { denied: true as boolean } : {}),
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
    loadMore,
    retry,
  };
}

export function syncCatalogGateToStore(input: {
  queryClient: QueryClient | undefined;
  targetQueryHash: string;
  labeledQuery: boolean;
  headDecision: string;
  computerDenied: boolean;
  gateKind: LabeledCatalogGateEntry["kind"] | null;
  gateRetrying: boolean;
  gateFromHead: boolean;
  liveLinkDenied: boolean;
  liveSelectorDenied: boolean;
  liveGateError: unknown;
}) {
  const {
    queryClient,
    targetQueryHash,
    labeledQuery,
    headDecision,
    computerDenied,
    gateKind,
    gateRetrying,
    gateFromHead,
    liveLinkDenied,
    liveSelectorDenied,
    liveGateError,
  } = input;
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
}

export function resolveSessionCatalogOutcome(input: {
  active: boolean;
  labeledQuery: boolean;
  withFacets: boolean;
  isHeadRead: boolean;
  targetQueryHash: string;
  computerId: ComputerId;
  scoped: SessionListFilters;
  queryClient: QueryClient | undefined;
  gateEval: ReturnType<typeof deriveCatalogGateEvaluation>;
  catalog: SessionCatalogPageView;
  page: InfiniteQueryObserverResult<InfiniteData<SessionCatalogPageResponse>>;
  facets: UseQueryResult<SessionCatalogFacetsPayload>;
  autoFill: { hasError: boolean; loadMore: () => void; resetBudget: () => void };
}): SessionCatalogResult {
  const {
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
  } = input;
  const headHashProp = isHeadRead ? { headQueryHash: targetQueryHash } : {};
  const { effectiveGate, headCandidateReady } = gateEval;

  if (gateEval.isDeniedOutcome) {
    return unavailableCatalogResult({
      loading: false,
      denied: true,
      retry: SESSION_CATALOG_NOOP,
      ...headHashProp,
    });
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
      ...unavailableCatalogResult({
        loading: false,
        retry: SESSION_CATALOG_NOOP,
        ...headHashProp,
      }),
      total: 0,
      working: 0,
      needsYou: 0,
      failed: false,
      countUnavailable: undefined,
    };
  }
  return buildActiveCatalogResult({
    catalog,
    headHashProp,
    withFacets,
    facets,
    autoFillHasError: autoFill.hasError,
    headCandidateReady,
    computerId,
    scoped,
    targetQueryHash,
    loadMore: autoFill.loadMore,
    retry: () => {
      autoFill.resetBudget();
      if (labeledQuery) void page.refetch();
      else catalog.retry();
      if (withFacets) void facets.refetch();
    },
  });
}
