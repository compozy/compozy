import { getLocale } from "@compozy/i18n";
import type { Query, QueryClient } from "@tanstack/react-query";

import { LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";

import type { SessionListFilters } from "../types";
import { sessionCatalogPageQueryOptions } from "./session-catalog-options";
import {
  classifyLabeledCatalogKey,
  DENIED_HEAD_GATE_ENTRY,
  isLabeledCatalogQuery,
  purgeLabeledCatalogFamilyQueries,
  resolveLabeledCatalogQueryComputerId,
  type LabeledCatalogGateEntry,
  type LabeledCatalogKeyInfo,
  type LabeledCatalogPrefixMeta,
} from "./session-labeled-catalog-gate-keys";
import {
  applyValidatedHeadAcceptance,
  dispatchLabeledCatalogCacheEvent,
} from "./session-labeled-catalog-gate-events";
import {
  applyLabeledCatalogSet,
  clearLabeledGateSelector,
  createLabeledGateState,
  deleteLabeledGateState,
  recordLabeledGatePrefix,
  recordLabeledGateSelectorDenial,
  resolveLabeledCatalogRetryOutcome,
  trackLabeledQueryHash,
} from "./session-labeled-catalog-gate-transitions";
import {
  evaluateStoreHeadRead,
  isLabeledHeadQuery,
  isOfflineHeadDenied,
  LabeledHeadDenialTracker,
  resetProfileLabeledQueries,
  resolveLabeledHeadKeyInfo,
  seedPreexistingDeniedHeads,
  type LabeledHeadAcceptanceTarget,
  type LabeledHeadGateDecision,
} from "./session-labeled-head-denial";
import {
  getUnlabeledCatalogDenialStore,
  type UnlabeledCatalogDenialStore,
} from "./session-unlabeled-catalog-denial";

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
  private readonly state = createLabeledGateState();
  private readonly headDenials = new LabeledHeadDenialTracker();
  private readonly listeners = new Set<() => void>();
  private readonly pendingResetTimers = new Set<ReturnType<typeof setTimeout>>();
  private readonly queryClient: QueryClient;
  private readonly computerDenials: UnlabeledCatalogDenialStore;
  private readonly unsubscribeCache: () => void;
  private readonly unsubscribeComputerDenials: () => void;
  private resetCheckQueued = false;
  private eventEpoch = 0;
  private familyPurgeCount = 0;
  private profileResetCount = 0;
  private version = 0;

  constructor(queryClient: QueryClient) {
    this.queryClient = queryClient;
    this.computerDenials = getUnlabeledCatalogDenialStore(queryClient)!;
    this.unsubscribeComputerDenials = this.computerDenials.subscribe(() => this.emit());
    // Seed O(1) hash indexes for any labeled queries already in QueryCache at store creation.
    for (const query of queryClient.getQueryCache().getAll()) {
      const info = classifyLabeledCatalogKey(query.queryKey);
      if (info) trackLabeledQueryHash(this.state, query.queryHash, info);
    }
    this.unsubscribeCache = queryClient.getQueryCache().subscribe(event => {
      if (event.type === "removed" || event.type === "observerRemoved") {
        this.checkResetTimersAfterRemoval();
      }
      const shouldEmit = dispatchLabeledCatalogCacheEvent(
        {
          event,
          queryClient: this.queryClient,
          state: this.state,
          headDenials: this.headDenials,
          computerDenials: this.computerDenials,
          nextEventEpoch: () => {
            this.eventEpoch += 1;
            return this.eventEpoch;
          },
          recordAndPurgeFamily: (targetInfo, targetErr) =>
            this.recordAndPurgeFamily(targetInfo, targetErr),
          recordSelectorDenial: (cid, selectorHash, targetErr) =>
            this.recordSelectorDenial(cid, selectorHash, targetErr),
          recordHeadDenialIfHead: (targetInfo, targetQuery) =>
            this.recordHeadDenialIfHead(targetInfo, targetQuery),
        },
        getLocale()
      );
      if (shouldEmit) this.emit();
    });
    seedPreexistingDeniedHeads(queryClient, (computerId, profileId) => {
      this.eventEpoch += 1;
      this.headDenials.recordDenied(computerId, profileId, this.eventEpoch);
    });
  }

  /** Cancels any pending deferred reset-refetch timers and unsubscribes from QueryCache (`#859-(4)`). */
  dispose(): void {
    this.clearPendingResetTimers();
    this.unsubscribeCache();
    this.unsubscribeComputerDenials();
    this.listeners.clear();
    stores.delete(this.queryClient);
  }

  // A client clear emits a removal for every key. Inspect the survivors once,
  // after the batch, and only when there is a deferred refetch to cancel.
  private checkResetTimersAfterRemoval(): void {
    if (!this.pendingResetTimers.size || this.resetCheckQueued) return;
    this.resetCheckQueued = true;
    queueMicrotask(() => {
      this.resetCheckQueued = false;
      if (
        this.pendingResetTimers.size &&
        this.queryClient
          .getQueryCache()
          .getAll()
          .every(q => q.getObserversCount() === 0)
      ) {
        this.clearPendingResetTimers();
      }
    });
  }

  private clearPendingResetTimers(): void {
    for (const handle of this.pendingResetTimers) {
      clearTimeout(handle);
    }
    this.pendingResetTimers.clear();
  }

  /** Monotonic reset token for `(computerId, filters)` to bust memoized placeholder data across resets (`#859-(1)`). */
  getResetTokenForFilters(computerId: ComputerId, filters: SessionListFilters): number {
    if (filters.all_profiles) return this.profileResetCount;
    return this.headDenials.getBarrierEpoch(computerId, filters.profile);
  }

  get(gateHash: string): LabeledCatalogGateEntry | null {
    const family = this.state.prefixes.get(gateHash);
    const computerId =
      family?.computerId ??
      (this.computerDenials.hasAnyDenied()
        ? resolveLabeledCatalogQueryComputerId(this.queryClient, gateHash)
        : null);
    return this.resolveEntry(gateHash, family?.denialSelectorHash, computerId);
  }

  /** Resolves the gate entry for `(filters, computerId)`; 403 selector/link denials override retryable entries (`#464`). */
  getForFilters(
    filters: SessionListFilters,
    computerId: ComputerId = LOCAL_COMPUTER_ID
  ): LabeledCatalogGateEntry | null {
    if (!isLabeledCatalogQuery(filters)) return null;
    const info = classifyLabeledCatalogKey(
      sessionCatalogPageQueryOptions(filters, undefined, computerId).queryKey
    );
    return info ? this.resolveEntry(info.gateHash, info.denialSelectorHash, info.computerId) : null;
  }

  private resolveEntry(
    gateHash: string,
    selectorHash: string | undefined,
    computerId: string | null
  ): LabeledCatalogGateEntry | null {
    const direct = this.state.entries.get(gateHash) ?? null;
    if (
      (selectorHash !== undefined && this.state.deniedSelectors.has(selectorHash)) ||
      (computerId !== null && this.computerDenials.isDenied(computerId))
    ) {
      return direct?.kind === "denied" ? direct : DENIED_HEAD_GATE_ENTRY;
    }
    return direct;
  }

  /** True when `(filters, computerId)` is denied (403), blocking offline fallback (`#714`, `#825`). */
  isDeniedForOfflineFallback(
    filters: SessionListFilters,
    computerId: ComputerId = LOCAL_COMPUTER_ID
  ): boolean {
    if (!isLabeledCatalogQuery(filters)) return false;
    return (
      isOfflineHeadDenied(this.headDenials, filters, computerId) ||
      this.getForFilters(filters, computerId)?.kind === "denied"
    );
  }

  isOfflinePageAllowedAfterDenial(
    computerId: ComputerId,
    profileId: string | undefined,
    queryHash: string,
    dataUpdatedAt: number
  ): boolean {
    const barrierEpoch = this.headDenials.getBarrierEpoch(computerId, profileId);
    if (barrierEpoch === 0) return true;
    const settledEpoch = this.state.settledSuccessFetchEpoch.get(queryHash);
    return settledEpoch !== undefined
      ? settledEpoch > barrierEpoch
      : dataUpdatedAt > this.headDenials.getBarrierTimeMs(computerId, profileId);
  }

  /** True when `(computerId, profileId)` has an uncleared `403` labeled head read (`#714`). */
  isHeadDenied(computerId: ComputerId, profileId: string | undefined): boolean {
    return this.headDenials.isDenied(computerId, profileId);
  }

  /** True when a head query is denied by profile denial, selector/link gate, or head reset epoch (`#714`, `#824`, `#825`). */
  isHeadQueryDenied(
    filters: SessionListFilters,
    computerId: ComputerId,
    profileId: string | undefined,
    queryHash?: string
  ): boolean {
    return this.evaluateHeadRead(filters, computerId, profileId, queryHash) !== "ok";
  }

  /** Shared head read access evaluator (`#759`, `#776`, `#783`, `#785`, `#824`, `#825`). */
  evaluateHeadRead(
    filters: SessionListFilters,
    computerId: ComputerId,
    profileId: string | undefined,
    queryHash?: string
  ): LabeledHeadGateDecision {
    return evaluateStoreHeadRead({
      queryClient: this.queryClient,
      tracker: this.headDenials,
      entries: this.state.entries,
      deniedSelectors: this.state.deniedSelectors,
      lastDenialEpoch: this.state.lastDenialEpoch,
      verifiedFetchEpoch: this.state.verifiedFetchEpoch,
      settledSuccessFetchEpoch: this.state.settledSuccessFetchEpoch,
      linkDenied: this.computerDenials.isDenied(computerId),
      filters,
      computerId,
      profileId,
      queryHash,
    });
  }

  /** Explicit consumer-only release after source-specific head validation succeeds (`#783`, `#838-(1)`). */
  acceptValidatedHead(target: LabeledHeadAcceptanceTarget): boolean {
    const info = resolveLabeledHeadKeyInfo(
      this.queryClient,
      target.filters,
      target.computerId,
      target.queryHash
    );
    const changed = applyValidatedHeadAcceptance({
      state: this.state,
      headDenials: this.headDenials,
      computerDenials: this.computerDenials,
      target,
      info,
    });
    if (changed) this.emit();
    return changed;
  }

  getSnapshotVersion = (): number => this.version;
  get currentEventEpoch(): number {
    return this.eventEpoch;
  }
  get purgeCount(): number {
    return this.familyPurgeCount;
  }
  get resetCount(): number {
    return this.profileResetCount;
  }
  get trackedEntryCount(): number {
    return this.state.entries.size;
  }
  get trackedErrorCount(): number {
    return this.state.errors.size;
  }
  get trackedDeniedHeadCount(): number {
    return this.headDenials.size;
  }
  get trackedHeadFetchEpochCount(): number {
    return this.state.lastHeadFetchEpoch.size;
  }
  get trackedActiveFetchEpochCount(): number {
    return this.state.activeFetchEpoch.size;
  }
  get trackedLastDenialEpochCount(): number {
    return this.state.lastDenialEpoch.size;
  }
  get trackedPrefixCount(): number {
    return this.state.prefixes.size;
  }

  set(
    gateHash: string,
    entry: LabeledCatalogGateEntry,
    error?: unknown,
    queryKey?: readonly unknown[]
  ): void {
    const changed = applyLabeledCatalogSet(
      {
        queryClient: this.queryClient,
        state: this.state,
        computerDenials: this.computerDenials,
        gateHash,
        entry,
        error,
        queryKey,
        purgeFamily: (hash, family, err) => this.purgeFamily(hash, family, err),
        recordSelectorDenial: (cid, selectorHash, err) =>
          this.recordSelectorDenial(cid, selectorHash, err),
      },
      getLocale()
    );
    if (changed) this.emit();
  }

  /** Transitions a retryable gate into `retrying: true`. Returns false when denied or already retrying. */
  markRetrying(gateHash: string): boolean {
    const prev = this.get(gateHash);
    if (!prev || prev.kind === "denied" || prev.retrying) return false;
    this.state.entries.set(gateHash, { ...prev, retrying: true });
    this.emit();
    return true;
  }

  /** Applies the settled outcome of an explicit page-1 `refetch()` to a gated entry. */
  applyRetryOutcome(
    gateHash: string,
    outcome: { isError: boolean; error?: unknown; data?: unknown },
    filters?: SessionListFilters
  ): void {
    const currentEntry = this.get(gateHash);
    const action = resolveLabeledCatalogRetryOutcome(
      this.queryClient,
      gateHash,
      outcome,
      filters,
      currentEntry,
      this.state,
      this.computerDenials,
      getLocale()
    );
    if (
      action.kind === "link_denied" &&
      action.computerId &&
      !this.computerDenials.isDenied(action.computerId)
    ) {
      this.computerDenials.recordDenied(action.computerId, action.error);
    } else if (action.kind === "set") {
      this.set(gateHash, action.entry, action.error);
    } else if (action.kind === "clear") {
      this.clear(gateHash);
    } else if (action.kind === "stop_retrying" && currentEntry) {
      this.state.entries.set(gateHash, { ...currentEntry, retrying: false });
      this.emit();
    }
  }

  clear(gateHash: string): void {
    const family = this.state.prefixes.get(gateHash);
    if (clearLabeledGateSelector(this.state, gateHash, family?.denialSelectorHash)) {
      this.emit();
    }
  }

  private recordHeadDenialIfHead(
    info: LabeledCatalogKeyInfo | null,
    query: Query<unknown, Error, unknown, readonly unknown[]>
  ): boolean {
    if (!info || !info.isHead || info.filters.all_profiles || !isLabeledHeadQuery(query)) {
      return false;
    }
    // `#825` Rule 1 + `#835` Rule 1: record denial & barrier epoch FIRST, then cancel+reset all
    // other label-constrained queries of `(computer, profile)`.
    this.eventEpoch += 1;
    const transitioned = this.headDenials.recordDenied(
      info.computerId,
      info.filters.profile,
      this.eventEpoch
    );
    if (transitioned) {
      this.profileResetCount += 1;
      resetProfileLabeledQueries(
        {
          queryClient: this.queryClient,
          computerId: info.computerId,
          profileId: info.filters.profile,
          triggeringQueryHash: query.queryHash,
          deniedSelectors: this.state.deniedSelectors,
          pendingTimers: this.pendingResetTimers,
          onResetQuery: resetInfo => {
            const entry = this.state.entries.get(resetInfo.gateHash);
            if (entry && entry.kind !== "denied") {
              deleteLabeledGateState(this.state, resetInfo.gateHash);
            }
          },
        },
        getLocale()
      );
    }
    return transitioned;
  }

  private recordAndPurgeFamily(info: LabeledCatalogKeyInfo, err: Error): void {
    this.state.errors.set(info.gateHash, err);
    recordLabeledGatePrefix(this.state, info.gateHash, info);
    this.purgeFamily(info.gateHash, info, err);
  }

  private purgeFamily(gateHash: string, meta: LabeledCatalogPrefixMeta, err?: Error): void {
    this.familyPurgeCount += 1;
    const nowMs = Date.now();
    this.state.lastFamilyPurgeTimeMs.set(
      gateHash,
      Math.max(this.state.lastFamilyPurgeTimeMs.get(gateHash) ?? 0, nowMs)
    );
    purgeLabeledCatalogFamilyQueries(
      this.queryClient,
      gateHash,
      meta.prefix,
      meta.isMultiPage,
      err,
      getLocale()
    );
  }

  private recordSelectorDenial(cid: string, selectorHash: string, error: Error): boolean {
    this.eventEpoch += 1;
    return recordLabeledGateSelectorDenial(
      this.queryClient,
      this.state,
      cid,
      selectorHash,
      error,
      this.eventEpoch,
      getLocale()
    );
  }

  subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  };

  private emit(): void {
    this.version += 1;
    for (const listener of this.listeners) listener();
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

/** True when `(filters, computerId)` is denied (403) in the `QueryClient`-scoped gate store. */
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
