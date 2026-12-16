import { hashKey, type Query, type QueryClient } from "@tanstack/react-query";

import { LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";

import { SessionApiError } from "../adapters/session-api-errors";
import { SessionLabelApiError } from "../adapters/session-labels-api";
import type { SessionCatalogPageResponse, SessionListFilters } from "../types";
import { isValidSessionCatalogPageLabelContract } from "./session-catalog-label-contract";
import { sessionCatalogPageQueryOptions } from "./session-catalog-options";

export interface LabeledCatalogGateEntry {
  kind: "denied" | "retryable";
  retrying: boolean;
  /** True when page 1 / head itself errored or failed validation; false for continuation-only failures. */
  fromHead: boolean;
}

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

const DEFAULT_GATED_ERROR = new Error("Labeled session catalog unavailable");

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

interface LabeledCatalogKeyInfo {
  gateHash: string;
  prefix: readonly unknown[];
  filters: SessionListFilters;
  isHead: boolean;
  isMultiPage: boolean;
}

function classifyLabeledCatalogKey(queryKey: readonly unknown[]): LabeledCatalogKeyInfo | null {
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

  if (queryKey.length === 7 && (queryKey[5] === "page" || queryKey[5] === "board")) {
    return {
      gateHash: hashKey(queryKey),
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

function purgeQueryCachedData(
  query: Query<unknown, Error, unknown, readonly unknown[]>,
  preserveError?: Error
): void {
  const effectiveError =
    preserveError ?? (query.state.error instanceof Error ? query.state.error : DEFAULT_GATED_ERROR);
  const needsPurge =
    query.state.data !== undefined ||
    query.state.dataUpdatedAt !== 0 ||
    query.state.isInvalidated !== false ||
    query.state.status !== "error" ||
    query.state.error !== effectiveError;
  if (!needsPurge) return;
  query.setState({
    data: undefined,
    dataUpdatedAt: 0,
    isInvalidated: false,
    status: "error",
    error: effectiveError,
    errorUpdatedAt: query.state.errorUpdatedAt || Date.now(),
  });
}

export class LabeledCatalogGateStore {
  private readonly entries = new Map<string, LabeledCatalogGateEntry>();
  private readonly errors = new Map<string, Error>();
  private readonly prefixes = new Map<
    string,
    { prefix: readonly unknown[]; isMultiPage: boolean }
  >();
  private readonly listeners = new Set<() => void>();
  private readonly queryClient: QueryClient;
  private version = 0;

  constructor(queryClient: QueryClient) {
    this.queryClient = queryClient;
    queryClient.getQueryCache().subscribe(event => {
      if (event.type !== "updated") return;
      const info = classifyLabeledCatalogKey(event.query.queryKey);
      if (!info) return;
      const existing = this.entries.get(info.gateHash);

      if (event.action.type === "error") {
        const deniedNow = isLabeledCatalogDeniedError(event.action.error);
        const hadData = event.query.state.data !== undefined;
        const isContinuation = info.isMultiPage && !info.isHead;
        const shouldGate = existing !== undefined || deniedNow || isContinuation || hadData;
        if (!shouldGate) return;
        const nextKind: LabeledCatalogGateEntry["kind"] =
          existing?.kind === "denied" || deniedNow ? "denied" : "retryable";
        const fromHead = info.isMultiPage
          ? Boolean(existing?.fromHead) || info.isHead
          : existing
            ? existing.fromHead || !hadData
            : !hadData;
        const err =
          event.action.error instanceof Error ? event.action.error : this.errors.get(info.gateHash);
        if (err) this.errors.set(info.gateHash, err);
        this.prefixes.set(info.gateHash, { prefix: info.prefix, isMultiPage: info.isMultiPage });
        this.purgeFamily(info.gateHash, info.prefix, info.isMultiPage, err);
        if (
          !existing ||
          existing.kind !== nextKind ||
          existing.retrying ||
          existing.fromHead !== fromHead
        ) {
          this.entries.set(info.gateHash, { kind: nextKind, retrying: false, fromHead });
          this.emit();
        }
        return;
      }

      if (event.action.type === "success") {
        if (event.action.manual === true) {
          if (!existing) return;
          // Manual setQueryData must never resurrect denied/gated rows or mark cache fresh.
          purgeQueryCachedData(event.query, this.errors.get(info.gateHash));
          return;
        }

        if (info.isMultiPage) {
          const pageData = event.action.data as SessionCatalogPageResponse | undefined;
          const invalidContract =
            pageData !== undefined &&
            !isValidSessionCatalogPageLabelContract(info.filters, pageData);
          if (!info.isHead) {
            if (existing) {
              purgeQueryCachedData(event.query, this.errors.get(info.gateHash));
              return;
            }
            if (invalidContract) {
              const err = new Error("Invalid labeled catalog continuation page");
              this.errors.set(info.gateHash, err);
              this.prefixes.set(info.gateHash, { prefix: info.prefix, isMultiPage: true });
              this.purgeFamily(info.gateHash, info.prefix, true, err);
              this.entries.set(info.gateHash, {
                kind: "retryable",
                retrying: false,
                fromHead: false,
              });
              this.emit();
            }
            return;
          }

          if (invalidContract) {
            const err = new Error("Invalid labeled catalog head page");
            const nextKind: LabeledCatalogGateEntry["kind"] =
              existing?.kind === "denied" ? "denied" : "retryable";
            this.errors.set(info.gateHash, err);
            this.prefixes.set(info.gateHash, { prefix: info.prefix, isMultiPage: true });
            this.purgeFamily(info.gateHash, info.prefix, true, err);
            if (
              !existing ||
              existing.kind !== nextKind ||
              existing.retrying ||
              !existing.fromHead
            ) {
              this.entries.set(info.gateHash, {
                kind: nextKind,
                retrying: false,
                fromHead: true,
              });
              this.emit();
            }
            return;
          }
        }

        if (!existing) return;
        // Genuine non-manual head network success clears denial and retryable gates.
        this.entries.delete(info.gateHash);
        this.errors.delete(info.gateHash);
        this.prefixes.delete(info.gateHash);
        this.emit();
      }
    });
  }

  get(gateHash: string): LabeledCatalogGateEntry | null {
    return this.entries.get(gateHash) ?? null;
  }

  getSnapshotVersion(): number {
    return this.version;
  }

  set(
    gateHash: string,
    entry: LabeledCatalogGateEntry,
    error?: unknown,
    queryKey?: readonly unknown[]
  ): void {
    const err = error instanceof Error ? error : this.errors.get(gateHash);
    if (err) this.errors.set(gateHash, err);
    if (queryKey) {
      const info = classifyLabeledCatalogKey(queryKey);
      if (info) {
        this.prefixes.set(gateHash, { prefix: info.prefix, isMultiPage: info.isMultiPage });
      }
    }
    const family = this.prefixes.get(gateHash);
    if (family) {
      this.purgeFamily(gateHash, family.prefix, family.isMultiPage, err);
    } else {
      const query = this.queryClient.getQueryCache().findAll({
        predicate: q =>
          q.queryHash === gateHash || classifyLabeledCatalogKey(q.queryKey)?.gateHash === gateHash,
      })[0];
      if (query) {
        const info = classifyLabeledCatalogKey(query.queryKey);
        if (info) {
          this.prefixes.set(gateHash, { prefix: info.prefix, isMultiPage: info.isMultiPage });
          this.purgeFamily(gateHash, info.prefix, info.isMultiPage, err);
        } else {
          purgeQueryCachedData(query, err);
        }
      }
    }
    const prev = this.entries.get(gateHash);
    if (
      prev &&
      prev.kind === entry.kind &&
      prev.retrying === entry.retrying &&
      prev.fromHead === entry.fromHead
    ) {
      return;
    }
    this.entries.set(gateHash, entry);
    this.emit();
  }

  /** Transitions a retryable gate into `retrying: true`. Returns false when denied or already retrying. */
  markRetrying(gateHash: string): boolean {
    const prev = this.entries.get(gateHash);
    if (!prev || prev.kind === "denied" || prev.retrying) return false;
    this.entries.set(gateHash, { ...prev, retrying: true });
    this.emit();
    return true;
  }

  /** Applies the settled outcome of an explicit page-1 `refetch()` to a gated entry. */
  applyRetryOutcome(
    gateHash: string,
    outcome: { isError: boolean; error?: unknown; data?: unknown },
    filters?: SessionListFilters
  ): void {
    if (outcome.isError) {
      const deniedNow = isLabeledCatalogDeniedError(outcome.error);
      this.set(
        gateHash,
        { kind: deniedNow ? "denied" : "retryable", retrying: false, fromHead: true },
        outcome.error
      );
      return;
    }
    if (outcome.data !== undefined) {
      if (
        filters &&
        !isValidSessionCatalogPageLabelContract(filters, outcome.data as SessionCatalogPageResponse)
      ) {
        const prev = this.entries.get(gateHash);
        this.set(
          gateHash,
          {
            kind: prev?.kind === "denied" ? "denied" : "retryable",
            retrying: false,
            fromHead: true,
          },
          new Error("Invalid labeled catalog head page")
        );
        return;
      }
      this.clear(gateHash);
      return;
    }
    const prev = this.entries.get(gateHash);
    if (prev?.retrying) {
      this.entries.set(gateHash, { ...prev, retrying: false });
      this.emit();
    }
  }

  clear(gateHash: string): void {
    const had = this.entries.delete(gateHash);
    this.errors.delete(gateHash);
    this.prefixes.delete(gateHash);
    if (had) this.emit();
  }

  subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener);
    return () => {
      this.listeners.delete(listener);
    };
  };

  private purgeFamily(
    gateHash: string,
    prefix: readonly unknown[],
    isMultiPage: boolean,
    preserveError?: Error
  ): void {
    const cache = this.queryClient.getQueryCache();
    if (!isMultiPage) {
      const query = cache.findAll({ predicate: q => q.queryHash === gateHash })[0];
      if (query) purgeQueryCachedData(query, preserveError);
      return;
    }
    const queries = cache.findAll({
      queryKey: prefix,
      predicate: q => classifyLabeledCatalogKey(q.queryKey)?.gateHash === gateHash,
    });
    for (const query of queries) {
      purgeQueryCachedData(query, preserveError);
    }
  }

  private emit(): void {
    this.version += 1;
    for (const listener of this.listeners) {
      listener();
    }
  }
}

const stores = new WeakMap<QueryClient, LabeledCatalogGateStore>();

export function getLabeledCatalogGateStore(
  queryClient: QueryClient | undefined
): LabeledCatalogGateStore | null {
  if (!queryClient) return null;
  let store = stores.get(queryClient);
  if (!store) {
    store = new LabeledCatalogGateStore(queryClient);
    stores.set(queryClient, store);
  }
  return store;
}
