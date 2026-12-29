import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
import { hashKey, type Query, type QueryClient } from "@tanstack/react-query";

import { isRemoteComputerId, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";

import { SessionApiError } from "../adapters/session-api-errors";
import { SessionLabelApiError } from "../adapters/session-labels-api";
import type { SessionListFilters } from "../types";
import { SESSION_CATALOG_ALL_PAGES } from "./query-keys";
import { sessionCatalogPageQueryOptions } from "./session-catalog-options";

export interface LabeledCatalogGateEntry {
  kind: "denied" | "retryable";
  retrying: boolean;
  /** True when page 1 / head itself errored or failed validation; false for continuation-only failures. */
  fromHead: boolean;
  /** True while a `409 session_label_stale` continuation is automatically restarting from page 1. */
  staleRestart?: boolean;
}

export interface LabeledCatalogPrefixMeta {
  prefix: readonly unknown[];
  isMultiPage: boolean;
  denialSelectorHash: string;
  computerId: string;
}

export interface LabeledCatalogDeniedSelectorMeta {
  error: Error;
  computerId: string;
  epoch: number;
}

export const DENIED_HEAD_GATE_ENTRY: LabeledCatalogGateEntry = {
  kind: "denied",
  retrying: false,
  fromHead: true,
};

/**
 * Query options applied while a labeled catalog query is gated so remounts, second windows,
 * filter toggles, focus/reconnect, and poll intervals never auto-refetch or resurrect stale rows.
 * Explicit `invalidateQueries` and manual page-1 `refetch()` still execute cleanly.
 */
export const LABELED_CATALOG_GATED_QUERY_OPTIONS = {
  staleTime: Infinity,
  retryOnMount: false,
  refetchOnMount: false,
  refetchOnWindowFocus: false,
  refetchOnReconnect: false,
  refetchInterval: false,
} as const;

/**
 * `#849/#857`: cancels any in-flight fetch on a label-constrained query with `revert: false` so a
 * subsequent unmount, slot drop, or `cancelQueries` can never restore TanStack's `#revertState`.
 */
export function cancelLabeledCatalogQueryWithoutRevert(
  query: Query<unknown, Error, unknown, readonly unknown[]>
): void {
  if (query.state.fetchStatus === "fetching" || query.state.fetchStatus === "paused") {
    void query.cancel({ revert: false, silent: true });
  }
}

export function purgeLabeledCatalogQueryData(
  query: Query<unknown, Error, unknown, readonly unknown[]>,
  preserveError?: Error,
  locale: Locale = getLocale()
): void {
  cancelLabeledCatalogQueryWithoutRevert(query);
  const effectiveError =
    preserveError ??
    (query.state.error instanceof Error
      ? query.state.error
      : defaultLabeledCatalogGateError(locale));
  const needsPurge =
    query.state.fetchStatus !== "idle" ||
    query.state.data !== undefined ||
    query.state.dataUpdatedAt !== 0 ||
    query.state.isInvalidated !== false ||
    query.state.status !== "error" ||
    query.state.error !== effectiveError;
  if (!needsPurge) return;
  query.setState({
    // A silent cancel emits no idle transition. TanStack only collects idle queries.
    fetchStatus: "idle",
    data: undefined,
    dataUpdatedAt: 0,
    isInvalidated: false,
    status: "error",
    error: effectiveError,
    errorUpdatedAt: query.state.errorUpdatedAt || Date.now(),
  });
}

/** Discard a restored snapshot. Active readers need a new network result. */
export function resetStaleLabeledQuery(queryClient: QueryClient, query: Query): void {
  if (query.getObserversCount() === 0) {
    queryClient.getQueryCache().remove(query);
    return;
  }
  void queryClient.resetQueries({ queryKey: query.queryKey, exact: true });
}

export function purgeLabeledCatalogFamilyQueries(
  queryClient: QueryClient,
  gateHash: string,
  prefix: readonly unknown[],
  isMultiPage: boolean,
  preserveError?: Error,
  locale: Locale = getLocale()
): void {
  const cache = queryClient.getQueryCache();
  if (!isMultiPage) {
    const query = cache.get(gateHash);
    if (query) purgeLabeledCatalogQueryData(query, preserveError, locale);
    return;
  }
  const queries = cache.findAll({
    queryKey: prefix,
    predicate: q => classifyLabeledCatalogKey(q.queryKey)?.gateHash === gateHash,
  });
  for (const query of queries) {
    purgeLabeledCatalogQueryData(query, preserveError, locale);
  }
}

export function purgeDeniedSelectorQueries(
  queryClient: QueryClient,
  computerId: string,
  denialSelectorHash: string,
  preserveError?: Error,
  locale: Locale = getLocale()
): void {
  const queries = queryClient.getQueryCache().findAll({
    queryKey: ["computer", computerId, "sessions", "list"],
    predicate: q =>
      classifyLabeledCatalogKey(q.queryKey)?.denialSelectorHash === denialSelectorHash,
  });
  for (const query of queries) {
    purgeLabeledCatalogQueryData(query, preserveError, locale);
  }
}

export function isEqualGateEntry(
  a: LabeledCatalogGateEntry | undefined,
  b: LabeledCatalogGateEntry
): boolean {
  return (
    a !== undefined &&
    a.kind === b.kind &&
    a.retrying === b.retrying &&
    a.fromHead === b.fromHead &&
    Boolean(a.staleRestart) === Boolean(b.staleRestart)
  );
}

export function hasRemainingDeniedSelectorQuery(
  queryClient: QueryClient,
  info: Pick<LabeledCatalogKeyInfo, "computerId" | "denialSelectorHash">
): boolean {
  return (
    queryClient.getQueryCache().findAll({
      queryKey: ["computer", info.computerId, "sessions", "list"],
      predicate: q =>
        classifyLabeledCatalogKey(q.queryKey)?.denialSelectorHash === info.denialSelectorHash,
    }).length > 0
  );
}

export function findLabeledCatalogQueryByGateHash(queryClient: QueryClient, gateHash: string) {
  return queryClient.getQueryCache().findAll({
    predicate: q =>
      q.queryHash === gateHash || classifyLabeledCatalogKey(q.queryKey)?.gateHash === gateHash,
  })[0];
}

export function resolveLabeledCatalogKeyForSet(
  queryClient: QueryClient,
  gateHash: string,
  queryKey?: readonly unknown[]
): {
  query: Query<unknown, Error, unknown, readonly unknown[]> | undefined;
  info: LabeledCatalogKeyInfo | null;
} {
  const query = findLabeledCatalogQueryByGateHash(queryClient, gateHash);
  const info =
    (queryKey ? classifyLabeledCatalogKey(queryKey) : null) ??
    (query ? classifyLabeledCatalogKey(query.queryKey) : null);
  return { query, info };
}

export function resolveLabeledCatalogQueryComputerId(
  queryClient: QueryClient,
  gateHash: string
): string | null {
  const query = findLabeledCatalogQueryByGateHash(queryClient, gateHash);
  return query ? (classifyLabeledCatalogKey(query.queryKey)?.computerId ?? null) : null;
}

export function resolveInvalidLabeledPageGate(
  existing: LabeledCatalogGateEntry | undefined,
  selectorDenied: LabeledCatalogDeniedSelectorMeta | undefined,
  isHead: boolean,
  locale: Locale
): { err: Error; nextEntry: LabeledCatalogGateEntry } {
  const nextKind: LabeledCatalogGateEntry["kind"] =
    isHead && (existing?.kind === "denied" || selectorDenied !== undefined)
      ? "denied"
      : "retryable";
  return {
    err: new Error(
      isHead
        ? m.session_list_invalid_labeled_catalog_head_page({}, { locale })
        : m.session_list_invalid_labeled_catalog_continuation_page({}, { locale })
    ),
    nextEntry: { kind: nextKind, retrying: false, fromHead: isHead },
  };
}

export function resolveLabeledCatalogErrorTransition(
  input: {
    info: LabeledCatalogKeyInfo;
    error: unknown;
    hadData: boolean;
    existing: LabeledCatalogGateEntry | undefined;
    selectorDenied: { error: Error } | undefined;
    existingError: Error | undefined;
  },
  locale: Locale
): {
  shouldGate: boolean;
  deniedNow: boolean;
  staleContinuation: boolean;
  nextKind: LabeledCatalogGateEntry["kind"];
  fromHead: boolean;
  err: Error;
} {
  const { info, error, hadData, existing, selectorDenied, existingError } = input;
  const deniedNow = isLabeledCatalogDeniedError(error);
  const isContinuation = info.isMultiPage && !info.isHead;
  const staleContinuation =
    !deniedNow &&
    existing?.kind !== "denied" &&
    selectorDenied === undefined &&
    !existing?.staleRestart &&
    isLabeledCatalogStaleError(error) &&
    (isContinuation || (!info.isMultiPage && hadData));
  // A lost link says nothing about the rows. They stay for the offline view of the computer.
  const linkLost = isRemoteComputerId(info.computerId) && isComputerLinkLostError(error);
  const shouldGate =
    existing !== undefined ||
    selectorDenied !== undefined ||
    deniedNow ||
    (!linkLost && (isContinuation || hadData));
  const nextKind: LabeledCatalogGateEntry["kind"] =
    existing?.kind === "denied" || selectorDenied !== undefined || deniedNow
      ? "denied"
      : "retryable";
  const fromHead = info.isMultiPage
    ? Boolean(existing?.fromHead) || info.isHead
    : existing
      ? existing.fromHead || !hadData
      : !hadData;
  const err =
    error instanceof Error
      ? error
      : (existingError ?? selectorDenied?.error ?? defaultLabeledCatalogGateError(locale));
  return { shouldGate, deniedNow, staleContinuation, nextKind, fromHead, err };
}

/** The codes of a request that the linked computer never answered. */
const COMPUTER_LINK_LOST_CODES: ReadonlySet<unknown> = new Set([
  "computer_offline",
  "computer_request_failed",
  "computer_response_timeout",
]);

function isComputerLinkLostError(error: unknown): boolean {
  if (typeof error !== "object" || error === null) return false;
  return COMPUTER_LINK_LOST_CODES.has(Reflect.get(error, "code"));
}

export function defaultLabeledCatalogGateError(locale: Locale): Error {
  return new Error(m.session_list_labeled_session_catalog_unavailable({}, { locale }));
}

export function isLabeledCatalogDeniedError(error: unknown): boolean {
  if (error instanceof SessionApiError) {
    return error.status === 403 || error.code === "session_label_forbidden";
  }
  if (error instanceof SessionLabelApiError) {
    return error.status === 403 || error.labelCode === "session_label_forbidden";
  }
  if (typeof error === "object" && error !== null) {
    const status = Reflect.get(error, "status");
    if (status === 403) return true;
    const code = Reflect.get(error, "code");
    if (code === "session_label_forbidden" || code === "forbidden") return true;
    const labelCode = Reflect.get(error, "labelCode");
    return labelCode === "session_label_forbidden";
  }
  return false;
}

/**
 * Returns `true` for HTTP 409 `session_label_stale` (without requiring `current_revision`),
 * signaling that a stale continuation chain must drop its tail and restart from page 1 (`#435`/`#437`).
 */
export function isLabeledCatalogStaleError(error: unknown): boolean {
  if (error instanceof SessionApiError) {
    return error.status === 409 && error.code === "session_label_stale";
  }
  if (error instanceof SessionLabelApiError) {
    return error.status === 409 && error.labelCode === "session_label_stale";
  }
  if (typeof error === "object" && error !== null) {
    const status = Reflect.get(error, "status");
    if (status !== 409) return false;
    const code = Reflect.get(error, "code");
    const labelCode = Reflect.get(error, "labelCode");
    return code === "session_label_stale" || labelCode === "session_label_stale";
  }
  return false;
}

export function isLabeledCatalogQuery(filters: SessionListFilters | undefined): boolean {
  if (!filters) return false;
  return Boolean(
    filters.label_catalog_revision ||
    filters.label_sort_group ||
    filters.label_group_by ||
    filters.label_bucket ||
    filters.unlabeled ||
    filters.label?.length ||
    filters.exclude_label?.length ||
    filters.without_label_group?.length ||
    filters.label_sort_order?.length ||
    filters.label_view === "threads" ||
    filters.label_view === "rows" ||
    filters.sort === "label"
  );
}

export interface LabeledCatalogKeyInfo {
  gateHash: string;
  denialSelectorHash: string;
  computerId: string;
  prefix: readonly unknown[];
  filters: SessionListFilters;
  isHead: boolean;
  isMultiPage: boolean;
}

function hasExplicitLabelSelector(filters: SessionListFilters): boolean {
  return Boolean(
    filters.unlabeled ||
    filters.label?.length ||
    filters.exclude_label?.length ||
    filters.without_label_group?.length ||
    filters.label_group_by ||
    filters.label_bucket !== undefined
  );
}

function canonicalDenialSelectorHash(
  computerId: string,
  workspaceSegment: unknown,
  filters: SessionListFilters
): string {
  const {
    sort: _sort,
    label_sort_order: _sortOrder,
    label_catalog_revision: _revision,
    skip_total: _skipTotal,
    limit: _limit,
    include_health: _health,
    include_ancestors: _ancestors,
    ancestor_scope: _ancestorScope,
    include_labels: _includeLabels,
    label_view: _labelView,
    ...rest
  } = filters;
  if (hasExplicitLabelSelector(filters)) {
    delete rest.label_sort_group;
  }
  return hashKey(["denial-selector", computerId, workspaceSegment, filters.limit === 1, rest]);
}

export function classifyLabeledCatalogKey(
  queryKey: readonly unknown[]
): LabeledCatalogKeyInfo | null {
  if (
    queryKey.length < 7 ||
    queryKey[0] !== "computer" ||
    typeof queryKey[1] !== "string" ||
    queryKey[2] !== "sessions" ||
    queryKey[3] !== "list"
  ) {
    return null;
  }
  const filters = queryKey[6];
  if (!filters || typeof filters !== "object") return null;
  const typedFilters = filters as SessionListFilters;
  if (!isLabeledCatalogQuery(typedFilters)) return null;
  const computerId = queryKey[1];
  const denialSelectorHash = canonicalDenialSelectorHash(computerId, queryKey[4], typedFilters);

  // A query that reads every page is a head without other pages.
  const readsAllPages =
    queryKey.length === 8 && queryKey[5] === "page" && queryKey[7] === SESSION_CATALOG_ALL_PAGES;
  if (
    readsAllPages ||
    (queryKey.length === 7 && (queryKey[5] === "page" || queryKey[5] === "board"))
  ) {
    return {
      gateHash: hashKey(queryKey),
      denialSelectorHash,
      computerId,
      prefix: queryKey,
      filters: typedFilters,
      isHead: true,
      isMultiPage: false,
    };
  }

  if (queryKey.length === 8 && queryKey[5] === "page" && typeof queryKey[7] === "string") {
    const pageTag = queryKey[7];
    const isHead = pageTag === "first-page";
    if (!isHead && !pageTag.startsWith("cursor:")) return null;
    const { skip_total: _skipTotal, ...canonicalFilters } = typedFilters;
    const scopePrefix = queryKey.slice(0, 6);
    const headKey = [...scopePrefix, canonicalFilters, "first-page"] as const;
    return {
      gateHash: hashKey(headKey),
      denialSelectorHash,
      computerId,
      prefix: scopePrefix,
      filters: typedFilters,
      isHead,
      isMultiPage: true,
    };
  }

  return null;
}

/**
 * Returns the canonical `QueryClient` gate hash for any labeled catalog query key:
 * - 7-item infinite `"page"` or `"board"` key -> `hashKey(queryKey)`
 * - 8-item cursor-addressed `"page"` key (`"first-page"` or `"cursor:*"`) -> `hashKey([...prefix, "first-page"])`
 * - 8-item `"page"` key with `"all-pages"` -> `hashKey(queryKey)`
 * Returns `null` for non-labeled or non-catalog keys.
 */
export function labeledCatalogHeadQueryHash(queryKey: readonly unknown[]): string | null {
  return classifyLabeledCatalogKey(queryKey)?.gateHash ?? null;
}

/**
 * Convenience helper for 8-item multi-source readers (`sessionCatalogPageQueryOptions`):
 * returns the canonical `"first-page"` gate hash, or `null` when `filters` has no label constraints.
 */
export function labeledCatalogPageHeadHash(
  filters: SessionListFilters,
  computerId: ComputerId = LOCAL_COMPUTER_ID
): string | null {
  if (!isLabeledCatalogQuery(filters)) return null;
  const headKey = sessionCatalogPageQueryOptions(filters, undefined, computerId).queryKey;
  return labeledCatalogHeadQueryHash(headKey);
}

/**
 * Returns the sort-independent denial selector hash for `(computerId, scope, label selector)`,
 * or `null` when `filters` has no label constraints.
 */
export function labeledCatalogDenialSelectorHash(
  filters: SessionListFilters,
  computerId: ComputerId = LOCAL_COMPUTER_ID
): string | null {
  if (!isLabeledCatalogQuery(filters)) return null;
  const headKey = sessionCatalogPageQueryOptions(filters, undefined, computerId).queryKey;
  return classifyLabeledCatalogKey(headKey)?.denialSelectorHash ?? null;
}
