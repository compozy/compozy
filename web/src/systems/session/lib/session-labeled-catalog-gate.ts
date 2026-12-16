import type { QueryClient } from "@tanstack/react-query";

import { LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";

import type { SessionCatalogPageResponse, SessionListFilters } from "../types";
import { isValidSessionCatalogPageLabelContract } from "./session-catalog-label-contract";
import { sessionCatalogPageQueryOptions } from "./session-catalog-options";
import {
  classifyLabeledCatalogKey,
  defaultLabeledCatalogGateError,
  isLabeledCatalogDeniedError,
  isLabeledCatalogQuery,
  isLabeledCatalogStaleError,
  LABELED_CATALOG_GATED_QUERY_OPTIONS,
  labeledCatalogDenialSelectorHash,
  labeledCatalogHeadQueryHash,
  labeledCatalogPageHeadHash,
  purgeLabeledCatalogQueryData,
  type LabeledCatalogGateEntry,
} from "./session-labeled-catalog-gate-keys";

export {
  isLabeledCatalogDeniedError,
  isLabeledCatalogQuery,
  isLabeledCatalogStaleError,
  LABELED_CATALOG_GATED_QUERY_OPTIONS,
  labeledCatalogDenialSelectorHash,
  labeledCatalogHeadQueryHash,
  labeledCatalogPageHeadHash,
  type LabeledCatalogGateEntry,
};

export class LabeledCatalogGateStore {
  private readonly entries = new Map<string, LabeledCatalogGateEntry>();
  private readonly errors = new Map<string, Error>();
  private readonly prefixes = new Map<
    string,
    {
      prefix: readonly unknown[];
      isMultiPage: boolean;
      denialSelectorHash: string;
      computerId: string;
    }
  >();
  private readonly deniedSelectors = new Map<string, { error: Error; computerId: string }>();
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
      const selectorDenied = this.deniedSelectors.get(info.denialSelectorHash);

      if (event.action.type === "error") {
        const deniedNow = isLabeledCatalogDeniedError(event.action.error);
        const hadData = event.query.state.data !== undefined;
        const isContinuation = info.isMultiPage && !info.isHead;
        const staleContinuation =
          !deniedNow &&
          existing?.kind !== "denied" &&
          selectorDenied === undefined &&
          !existing?.staleRestart &&
          isLabeledCatalogStaleError(event.action.error) &&
          (isContinuation || (!info.isMultiPage && hadData));
        const shouldGate =
          existing !== undefined ||
          selectorDenied !== undefined ||
          deniedNow ||
          isContinuation ||
          hadData;
        if (!shouldGate) return;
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
          event.action.error instanceof Error
            ? event.action.error
            : (this.errors.get(info.gateHash) ??
              selectorDenied?.error ??
              defaultLabeledCatalogGateError());
        this.errors.set(info.gateHash, err);
        this.prefixes.set(info.gateHash, {
          prefix: info.prefix,
          isMultiPage: info.isMultiPage,
          denialSelectorHash: info.denialSelectorHash,
          computerId: info.computerId,
        });
        this.purgeFamily(info.gateHash, info.prefix, info.isMultiPage, err);
        if (staleContinuation) {
          this.entries.set(info.gateHash, {
            kind: "retryable",
            retrying: false,
            fromHead: false,
            staleRestart: true,
          });
          this.emit();
          return;
        }
        let selectorChanged = false;
        if (nextKind === "denied") {
          selectorChanged = !this.deniedSelectors.has(info.denialSelectorHash);
          this.deniedSelectors.set(info.denialSelectorHash, {
            error: err,
            computerId: info.computerId,
          });
          this.purgeDeniedSelector(info.computerId, info.denialSelectorHash, err);
        }
        if (
          selectorChanged ||
          !existing ||
          existing.kind !== nextKind ||
          existing.retrying ||
          existing.staleRestart ||
          existing.fromHead !== fromHead
        ) {
          this.entries.set(info.gateHash, { kind: nextKind, retrying: false, fromHead });
          this.emit();
        }
        return;
      }

      if (event.action.type === "success") {
        if (event.action.manual === true) {
          if (!existing && !selectorDenied) return;
          // Manual setQueryData must never resurrect denied/gated rows or mark cache fresh.
          purgeLabeledCatalogQueryData(
            event.query,
            this.errors.get(info.gateHash) ?? selectorDenied?.error
          );
          return;
        }

        if (info.isMultiPage) {
          const pageData = event.action.data as SessionCatalogPageResponse | undefined;
          const invalidContract =
            pageData !== undefined &&
            !isValidSessionCatalogPageLabelContract(info.filters, pageData);
          if (!info.isHead) {
            if (existing || selectorDenied) {
              purgeLabeledCatalogQueryData(
                event.query,
                this.errors.get(info.gateHash) ?? selectorDenied?.error
              );
              return;
            }
            if (invalidContract) {
              const err = new Error("Invalid labeled catalog continuation page");
              this.errors.set(info.gateHash, err);
              this.prefixes.set(info.gateHash, {
                prefix: info.prefix,
                isMultiPage: true,
                denialSelectorHash: info.denialSelectorHash,
                computerId: info.computerId,
              });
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
              existing?.kind === "denied" || selectorDenied !== undefined ? "denied" : "retryable";
            this.errors.set(info.gateHash, err);
            this.prefixes.set(info.gateHash, {
              prefix: info.prefix,
              isMultiPage: true,
              denialSelectorHash: info.denialSelectorHash,
              computerId: info.computerId,
            });
            this.purgeFamily(info.gateHash, info.prefix, true, err);
            if (nextKind === "denied") {
              this.purgeDeniedSelector(info.computerId, info.denialSelectorHash, err);
            }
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

        if (!existing && !selectorDenied) return;
        // Genuine non-manual head network success clears denial and retryable gates for this selector.
        this.clearSelector(info.gateHash, info.denialSelectorHash);
      }
    });
  }

  get(gateHash: string): LabeledCatalogGateEntry | null {
    const direct = this.entries.get(gateHash) ?? null;
    const family = this.prefixes.get(gateHash);
    if (family && this.deniedSelectors.has(family.denialSelectorHash)) {
      return direct?.kind === "denied"
        ? direct
        : { kind: "denied", retrying: false, fromHead: true };
    }
    return direct;
  }

  /**
   * Resolves the effective gate entry for `(filters, computerId)`, matching both exact query-family
   * gates (including retryable 503s) and sort-independent 403 selector denials. Selector denials
   * always win over any retryable or staleRestart entry for the same source and selector (`#464`).
   */
  getForFilters(
    filters: SessionListFilters,
    computerId: ComputerId = LOCAL_COMPUTER_ID
  ): LabeledCatalogGateEntry | null {
    if (!isLabeledCatalogQuery(filters)) return null;
    const headKey = sessionCatalogPageQueryOptions(filters, undefined, computerId).queryKey;
    const info = classifyLabeledCatalogKey(headKey);
    if (!info) return null;
    const direct = this.entries.get(info.gateHash);
    if (this.deniedSelectors.has(info.denialSelectorHash)) {
      return direct?.kind === "denied"
        ? direct
        : { kind: "denied", retrying: false, fromHead: true };
    }
    return direct ?? null;
  }

  /**
   * Returns `true` when `(filters, computerId)` is denied (403) for that source and label selector
   * across any sort, blocking offline cache fallbacks and compatible-cache resurrection until an
   * authorized 200 head response settles.
   */
  isDeniedForOfflineFallback(
    filters: SessionListFilters,
    computerId: ComputerId = LOCAL_COMPUTER_ID
  ): boolean {
    return this.getForFilters(filters, computerId)?.kind === "denied";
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
        this.prefixes.set(gateHash, {
          prefix: info.prefix,
          isMultiPage: info.isMultiPage,
          denialSelectorHash: info.denialSelectorHash,
          computerId: info.computerId,
        });
      }
    }
    let family = this.prefixes.get(gateHash);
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
          family = {
            prefix: info.prefix,
            isMultiPage: info.isMultiPage,
            denialSelectorHash: info.denialSelectorHash,
            computerId: info.computerId,
          };
          this.prefixes.set(gateHash, family);
          this.purgeFamily(gateHash, info.prefix, info.isMultiPage, err);
        } else {
          purgeLabeledCatalogQueryData(query, err);
        }
      }
    }
    const effectiveEntry: LabeledCatalogGateEntry =
      family && this.deniedSelectors.has(family.denialSelectorHash) && entry.kind !== "denied"
        ? { kind: "denied", retrying: false, fromHead: true }
        : entry;
    let selectorChanged = false;
    if (effectiveEntry.kind === "denied" && family) {
      selectorChanged = !this.deniedSelectors.has(family.denialSelectorHash);
      this.deniedSelectors.set(family.denialSelectorHash, {
        error: err ?? defaultLabeledCatalogGateError(),
        computerId: family.computerId,
      });
      this.purgeDeniedSelector(family.computerId, family.denialSelectorHash, err);
    }
    const prev = this.entries.get(gateHash);
    if (
      !selectorChanged &&
      prev &&
      prev.kind === effectiveEntry.kind &&
      prev.retrying === effectiveEntry.retrying &&
      prev.fromHead === effectiveEntry.fromHead &&
      Boolean(prev.staleRestart) === Boolean(effectiveEntry.staleRestart)
    ) {
      return;
    }
    this.entries.set(gateHash, effectiveEntry);
    this.emit();
  }

  /** Transitions a retryable gate into `retrying: true`. Returns false when denied or already retrying. */
  markRetrying(gateHash: string): boolean {
    const prev = this.get(gateHash);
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
      const deniedNow =
        isLabeledCatalogDeniedError(outcome.error) || this.get(gateHash)?.kind === "denied";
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
        const prev = this.get(gateHash);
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
    const prev = this.get(gateHash);
    if (prev?.retrying) {
      this.entries.set(gateHash, { ...prev, retrying: false });
      this.emit();
    }
  }

  clear(gateHash: string): void {
    const family = this.prefixes.get(gateHash);
    this.clearSelector(gateHash, family?.denialSelectorHash);
  }

  private clearSelector(gateHash: string, denialSelectorHash?: string): void {
    let changed = this.entries.delete(gateHash);
    this.errors.delete(gateHash);
    this.prefixes.delete(gateHash);
    if (denialSelectorHash) {
      if (this.deniedSelectors.delete(denialSelectorHash)) changed = true;
      for (const [hash, meta] of this.prefixes) {
        if (meta.denialSelectorHash !== denialSelectorHash) continue;
        if (this.entries.delete(hash)) changed = true;
        this.errors.delete(hash);
        this.prefixes.delete(hash);
      }
    }
    if (changed) this.emit();
  }

  private purgeDeniedSelector(
    computerId: string,
    denialSelectorHash: string,
    preserveError?: Error
  ): void {
    for (const [hash, meta] of this.prefixes) {
      if (meta.denialSelectorHash !== denialSelectorHash) continue;
      const entry = this.entries.get(hash);
      if (entry && entry.kind !== "denied") {
        this.entries.delete(hash);
      }
    }
    const queries = this.queryClient.getQueryCache().findAll({
      queryKey: ["computer", computerId, "sessions", "list"],
      predicate: q =>
        classifyLabeledCatalogKey(q.queryKey)?.denialSelectorHash === denialSelectorHash,
    });
    for (const query of queries) {
      purgeLabeledCatalogQueryData(query, preserveError);
    }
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
      if (query) purgeLabeledCatalogQueryData(query, preserveError);
      return;
    }
    const queries = cache.findAll({
      queryKey: prefix,
      predicate: q => classifyLabeledCatalogKey(q.queryKey)?.gateHash === gateHash,
    });
    for (const query of queries) {
      purgeLabeledCatalogQueryData(query, preserveError);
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

/**
 * Convenience query for offline cache readers: returns `true` when `(filters, computerId)` is
 * denied (403) in the `QueryClient`-scoped gate store across any sort.
 */
export function isLabeledCatalogDeniedForOfflineFallback(
  queryClient: QueryClient | undefined,
  filters: SessionListFilters,
  computerId: ComputerId = LOCAL_COMPUTER_ID
): boolean {
  return (
    getLabeledCatalogGateStore(queryClient)?.isDeniedForOfflineFallback(filters, computerId) ??
    false
  );
}
