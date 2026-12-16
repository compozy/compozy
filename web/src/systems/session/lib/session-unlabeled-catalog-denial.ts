import type { Query, QueryClient } from "@tanstack/react-query";

import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";

import type { SessionListFilters } from "../types";
import { sessionKeys } from "./query-keys";
import { isLabeledCatalogQuery } from "./session-labeled-catalog-gate";
import { isDeniedLabelReadError } from "./session-list-together-availability";

const DEFAULT_UNLABELED_DENIED_ERROR = new Error("Session catalog access denied");

function classifyUnlabeledCatalogKey(
  queryKey: readonly unknown[]
): { computerId: string; isHead: boolean } | null {
  if (
    queryKey.length < 7 ||
    queryKey[0] !== "computer" ||
    typeof queryKey[1] !== "string" ||
    queryKey[2] !== "sessions" ||
    queryKey[3] !== "list" ||
    (queryKey[5] !== "page" && queryKey[5] !== "board")
  ) {
    return null;
  }
  const filters = queryKey[6];
  if (!filters || typeof filters !== "object") return null;
  if (isLabeledCatalogQuery(filters as SessionListFilters)) return null;
  const isHead = queryKey[5] === "board" || queryKey.length === 7 || queryKey[7] === "first-page";
  return {
    computerId: normalizeComputerId(queryKey[1]),
    isHead,
  };
}

function purgeUnlabeledQuery(
  query: Query<unknown, Error, unknown, readonly unknown[]>,
  preserveError: Error
): void {
  const needsPurge =
    query.state.data !== undefined ||
    query.state.dataUpdatedAt !== 0 ||
    query.state.isInvalidated !== false ||
    query.state.status !== "error" ||
    query.state.error !== preserveError;
  if (!needsPurge) return;
  query.setState({
    data: undefined,
    dataUpdatedAt: 0,
    isInvalidated: false,
    status: "error",
    error: preserveError,
    errorUpdatedAt: query.state.errorUpdatedAt || Date.now(),
  });
}

/**
 * Shared QueryClient-scoped sticky denial store for ordinary unfiltered Together reads across
 * List and Kanban (`_spec.md:225`, `_uiux.md:80`).
 *
 * - A 403 on any page immediately purges every cached list query for that computer (blocking both
 *   subsequent 503 polls and offline cache fallback from resurfacing denied rows) and keeps the
 *   source denied without Retry until a genuine post-403 authorized head 200 settles.
 * - Tracks a monotonic denial epoch per computer so pre-403 in-flight 200s are dropped even if
 *   they arrive after a later authorized 200.
 * - Leaves plain `200 -> 503` transient errors untouched so cached rows and Retry stay intact.
 */
export class UnlabeledCatalogDenialStore {
  private readonly deniedComputers = new Map<string, Error>();
  private readonly lastDeniedEpoch = new Map<string, number>();
  private readonly activeFetchEpoch = new Map<string, number>();
  private readonly listeners = new Set<() => void>();
  private readonly queryClient: QueryClient;
  private eventEpoch = 0;
  private version = 0;

  constructor(queryClient: QueryClient) {
    this.queryClient = queryClient;
    queryClient.getQueryCache().subscribe(event => {
      if (event.type === "removed") {
        this.activeFetchEpoch.delete(event.query.queryHash);
        return;
      }
      if (event.type !== "updated") return;
      const info = classifyUnlabeledCatalogKey(event.query.queryKey);
      if (!info) return;

      if (event.action.type === "fetch") {
        this.eventEpoch += 1;
        this.activeFetchEpoch.set(event.query.queryHash, this.eventEpoch);
        return;
      }

      if (event.action.type === "error") {
        if (isDeniedLabelReadError(event.action.error)) {
          this.recordDenied(info.computerId, event.action.error);
          return;
        }
        const deniedError = this.deniedComputers.get(info.computerId);
        if (deniedError) {
          // 200 -> 403 -> 503: keep cached data purged without advancing the denial epoch.
          purgeUnlabeledQuery(event.query, deniedError);
        }
        return;
      }

      if (event.action.type === "success") {
        const deniedError = this.deniedComputers.get(info.computerId);
        const lastDenial = this.lastDeniedEpoch.get(info.computerId) ?? 0;
        if (event.action.manual === true) {
          if (deniedError) purgeUnlabeledQuery(event.query, deniedError);
          return;
        }
        const startedEpoch = this.activeFetchEpoch.get(event.query.queryHash) ?? 0;
        if (lastDenial > 0 && startedEpoch <= lastDenial) {
          purgeUnlabeledQuery(event.query, deniedError ?? DEFAULT_UNLABELED_DENIED_ERROR);
          return;
        }
        if (!deniedError) return;
        if (!info.isHead) {
          purgeUnlabeledQuery(event.query, deniedError);
          return;
        }
        this.deniedComputers.delete(info.computerId);
        this.emit();
      }
    });
  }

  recordDenied(computerId: ComputerId, error: unknown): void {
    const cid = normalizeComputerId(computerId);
    this.eventEpoch += 1;
    this.lastDeniedEpoch.set(cid, this.eventEpoch);
    const err = error instanceof Error ? error : DEFAULT_UNLABELED_DENIED_ERROR;
    const changed = !this.deniedComputers.has(cid);
    this.deniedComputers.set(cid, err);
    this.purgeComputerListQueries(cid, err);
    if (changed) this.emit();
  }

  isDenied(computerId: ComputerId): boolean {
    return this.deniedComputers.has(normalizeComputerId(computerId));
  }

  getVersion = (): number => this.version;

  subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener);
    return () => {
      this.listeners.delete(listener);
    };
  };

  private emit(): void {
    this.version += 1;
    for (const listener of this.listeners) listener();
  }

  private purgeComputerListQueries(computerId: string, err: Error): void {
    const listPrefix = sessionKeys.forComputer(computerId).lists();
    for (const query of this.queryClient.getQueryCache().findAll({ queryKey: listPrefix })) {
      const kind = query.queryKey[5];
      if (kind !== "page" && kind !== "board") continue;
      purgeUnlabeledQuery(query, err);
    }
  }
}

const unlabeledDenialStores = new WeakMap<QueryClient, UnlabeledCatalogDenialStore>();

export function getUnlabeledCatalogDenialStore(
  queryClient: QueryClient | undefined
): UnlabeledCatalogDenialStore | null {
  if (!queryClient) return null;
  let store = unlabeledDenialStores.get(queryClient);
  if (!store) {
    store = new UnlabeledCatalogDenialStore(queryClient);
    unlabeledDenialStores.set(queryClient, store);
  }
  return store;
}

export function isUnlabeledCatalogDenied(
  queryClient: QueryClient | undefined,
  computerId: ComputerId
): boolean {
  const store = queryClient ? unlabeledDenialStores.get(queryClient) : undefined;
  return store ? store.isDenied(computerId) : false;
}
