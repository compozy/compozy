import type { QueryClient } from "@tanstack/react-query";

import { LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";

import type { SessionCatalogPageResponse, SessionListFilters } from "../types";
import { isValidSessionCatalogPageLabelContract } from "./session-catalog-label-contract";
import { sessionCatalogPageQueryOptions } from "./session-catalog-options";
import {
  classifyLabeledCatalogKey,
  defaultLabeledCatalogGateError,
  findLabeledCatalogQueryByGateHash,
  isEqualGateEntry,
  isLabeledCatalogDeniedError,
  isLabeledCatalogQuery,
  isLabeledCatalogStaleError,
  purgeDeniedSelectorQueries,
  purgeLabeledCatalogFamilyQueries,
  purgeLabeledCatalogQueryData,
  type LabeledCatalogGateEntry,
  type LabeledCatalogKeyInfo,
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
} from "./session-labeled-catalog-gate-keys";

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
  private readonly deniedSelectors = new Map<
    string,
    { error: Error; computerId: string; epoch: number }
  >();
  private readonly activeFetchEpoch = new Map<string, number>();
  private readonly lastHeadFetchEpoch = new Map<string, number>();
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
      const info = classifyLabeledCatalogKey(event.query.queryKey);
      if (!info) return;
      if (event.action.type === "fetch") {
        this.eventEpoch += 1;
        this.activeFetchEpoch.set(event.query.queryHash, this.eventEpoch);
        if (info.isHead) this.lastHeadFetchEpoch.set(info.gateHash, this.eventEpoch);
        return;
      }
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
        this.recordPrefix(info.gateHash, info);
        purgeLabeledCatalogFamilyQueries(
          this.queryClient,
          info.gateHash,
          info.prefix,
          info.isMultiPage,
          err
        );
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
        const selectorChanged =
          nextKind === "denied" &&
          this.recordSelectorDenial(info.computerId, info.denialSelectorHash, err);
        const nextEntry: LabeledCatalogGateEntry = { kind: nextKind, retrying: false, fromHead };
        if (selectorChanged || !isEqualGateEntry(existing, nextEntry)) {
          this.entries.set(info.gateHash, nextEntry);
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
        const startedEpoch = this.activeFetchEpoch.get(event.query.queryHash) ?? 0;
        if (selectorDenied && startedEpoch <= selectorDenied.epoch) {
          // Drop any 200 outcome whose request started before the 403 denial epoch (#487).
          purgeLabeledCatalogQueryData(event.query, selectorDenied.error);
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
              this.recordPrefix(info.gateHash, info);
              purgeLabeledCatalogFamilyQueries(
                this.queryClient,
                info.gateHash,
                info.prefix,
                true,
                err
              );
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
            this.recordPrefix(info.gateHash, info);
            purgeLabeledCatalogFamilyQueries(
              this.queryClient,
              info.gateHash,
              info.prefix,
              true,
              err
            );
            if (nextKind === "denied") {
              this.purgeDeniedSelector(info.computerId, info.denialSelectorHash, err);
            }
            const nextEntry: LabeledCatalogGateEntry = {
              kind: nextKind,
              retrying: false,
              fromHead: true,
            };
            if (!isEqualGateEntry(existing, nextEntry)) {
              this.entries.set(info.gateHash, nextEntry);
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
      if (info) this.recordPrefix(gateHash, info);
    }
    let family = this.prefixes.get(gateHash);
    if (!family) {
      const query = findLabeledCatalogQueryByGateHash(this.queryClient, gateHash);
      const info = query ? classifyLabeledCatalogKey(query.queryKey) : null;
      if (info) family = this.recordPrefix(gateHash, info);
      else if (query) purgeLabeledCatalogQueryData(query, err);
    }
    const alreadyDeniedSelector =
      family !== undefined && this.deniedSelectors.has(family.denialSelectorHash);
    const effectiveEntry: LabeledCatalogGateEntry =
      alreadyDeniedSelector && entry.kind !== "denied"
        ? { kind: "denied", retrying: false, fromHead: true }
        : entry;
    const prev = this.entries.get(gateHash);
    if (
      isEqualGateEntry(prev, effectiveEntry) &&
      (effectiveEntry.kind !== "denied" || alreadyDeniedSelector)
    ) {
      return;
    }
    if (family) {
      purgeLabeledCatalogFamilyQueries(
        this.queryClient,
        gateHash,
        family.prefix,
        family.isMultiPage,
        err
      );
    }
    const selectorChanged =
      effectiveEntry.kind === "denied" &&
      family !== undefined &&
      !alreadyDeniedSelector &&
      this.recordSelectorDenial(
        family.computerId,
        family.denialSelectorHash,
        err ?? defaultLabeledCatalogGateError()
      );
    if (!selectorChanged && isEqualGateEntry(prev, effectiveEntry)) {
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
      const family = this.prefixes.get(gateHash);
      const selectorDenied = family
        ? this.deniedSelectors.get(family.denialSelectorHash)
        : undefined;
      if (selectorDenied && (this.lastHeadFetchEpoch.get(gateHash) ?? 0) <= selectorDenied.epoch) {
        return;
      }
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

  private recordPrefix(gateHash: string, info: LabeledCatalogKeyInfo) {
    const family = {
      prefix: info.prefix,
      isMultiPage: info.isMultiPage,
      denialSelectorHash: info.denialSelectorHash,
      computerId: info.computerId,
    };
    this.prefixes.set(gateHash, family);
    return family;
  }

  private recordSelectorDenial(
    computerId: string,
    denialSelectorHash: string,
    error: Error
  ): boolean {
    const selectorChanged = !this.deniedSelectors.has(denialSelectorHash);
    this.eventEpoch += 1;
    this.deniedSelectors.set(denialSelectorHash, {
      error,
      computerId,
      epoch: this.eventEpoch,
    });
    this.purgeDeniedSelector(computerId, denialSelectorHash, error);
    return selectorChanged;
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
    purgeDeniedSelectorQueries(this.queryClient, computerId, denialSelectorHash, preserveError);
  }

  subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener);
    return () => {
      this.listeners.delete(listener);
    };
  };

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
