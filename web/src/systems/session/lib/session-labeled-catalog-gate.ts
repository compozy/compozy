import type { Query, QueryClient } from "@tanstack/react-query";

import { isDeniedLabelQueryError } from "../hooks/use-multi-profile-cursor-pages";
import type { SessionListFilters } from "../types";

export interface LabeledCatalogGateEntry {
  kind: "denied" | "retryable";
  retrying: boolean;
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
    filters.sort === "label"
  );
}

function purgeQueryCachedData(
  query: Query<unknown, Error, unknown, readonly unknown[]>,
  preserveError?: Error
): void {
  const needsPurge =
    query.state.data !== undefined ||
    query.state.dataUpdatedAt !== 0 ||
    query.state.isInvalidated !== false ||
    (preserveError !== undefined && query.state.status !== "error");
  if (!needsPurge) return;
  query.setState({
    data: undefined,
    dataUpdatedAt: 0,
    isInvalidated: false,
    ...(preserveError !== undefined ? { status: "error", error: preserveError } : {}),
  });
}

function isLabeledInfiniteCatalogKey(queryKey: readonly unknown[]): boolean {
  if (queryKey.length !== 7 || queryKey[5] !== "page") return false;
  const filters = queryKey[6];
  if (!filters || typeof filters !== "object") return false;
  return isLabeledCatalogQuery(filters as SessionListFilters);
}

class LabeledCatalogGateStore {
  private readonly entries = new Map<string, LabeledCatalogGateEntry>();
  private readonly errors = new Map<string, Error>();
  private readonly listeners = new Set<() => void>();
  private readonly queryClient: QueryClient;

  constructor(queryClient: QueryClient) {
    this.queryClient = queryClient;
    queryClient.getQueryCache().subscribe(event => {
      if (event.type !== "updated") return;
      const queryHash = event.query.queryHash;
      const existing = this.entries.get(queryHash);

      if (event.action.type === "error") {
        const deniedNow = isDeniedLabelQueryError(event.action.error);
        const postSuccessRetryable =
          !deniedNow &&
          event.query.state.data !== undefined &&
          isLabeledInfiniteCatalogKey(event.query.queryKey);
        const shouldGate =
          existing !== undefined ||
          (isLabeledInfiniteCatalogKey(event.query.queryKey) &&
            (deniedNow || postSuccessRetryable));
        if (!shouldGate) return;
        const nextKind: LabeledCatalogGateEntry["kind"] =
          existing?.kind === "denied" || deniedNow ? "denied" : "retryable";
        if (event.action.error instanceof Error) {
          this.errors.set(queryHash, event.action.error);
        }
        purgeQueryCachedData(event.query);
        if (!existing || existing.kind !== nextKind || existing.retrying) {
          this.entries.set(queryHash, { kind: nextKind, retrying: false });
          this.emit();
        }
        return;
      }

      if (!existing) return;

      if (event.action.type === "success") {
        if (event.action.manual === true) {
          // Manual setQueryData must never resurrect denied/gated rows or mark cache fresh.
          purgeQueryCachedData(event.query, this.errors.get(queryHash));
          return;
        }
        // Genuine non-manual network success clears denial and retryable gates.
        this.entries.delete(queryHash);
        this.errors.delete(queryHash);
        this.emit();
      }
    });
  }

  get(queryHash: string): LabeledCatalogGateEntry | null {
    return this.entries.get(queryHash) ?? null;
  }

  set(queryHash: string, entry: LabeledCatalogGateEntry, error?: unknown): void {
    if (error instanceof Error) {
      this.errors.set(queryHash, error);
    }
    const prev = this.entries.get(queryHash);
    const query = this.queryClient
      .getQueryCache()
      .findAll({ predicate: q => q.queryHash === queryHash })[0];
    if (query) {
      purgeQueryCachedData(query);
    }
    if (prev && prev.kind === entry.kind && prev.retrying === entry.retrying) return;
    this.entries.set(queryHash, entry);
    this.emit();
  }

  clear(queryHash: string): void {
    const had = this.entries.delete(queryHash);
    this.errors.delete(queryHash);
    if (had) this.emit();
  }

  subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener);
    return () => {
      this.listeners.delete(listener);
    };
  };

  private emit(): void {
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
