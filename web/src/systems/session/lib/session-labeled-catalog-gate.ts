import type { QueryClient } from "@tanstack/react-query";

import { LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";

import type { SessionListFilters } from "../types";
import { sessionCatalogPageQueryOptions } from "./session-catalog-options";
import {
  classifyLabeledCatalogKey,
  defaultLabeledCatalogGateError,
  DENIED_HEAD_GATE_ENTRY,
  isEqualGateEntry,
  isLabeledCatalogQuery,
  purgeLabeledCatalogFamilyQueries,
  purgeLabeledCatalogQueryData,
  resolveLabeledCatalogQueryComputerId,
  type LabeledCatalogGateEntry,
  type LabeledCatalogKeyInfo,
  type LabeledCatalogPrefixMeta,
} from "./session-labeled-catalog-gate-keys";
import {
  applyLabeledCatalogErrorEvent,
  applyLabeledCatalogSuccessEvent,
  applyValidatedHeadAcceptance,
} from "./session-labeled-catalog-gate-events";
import {
  clearLabeledGateSelector,
  createLabeledGateState,
  deleteLabeledGateState,
  pruneRemovedLabeledQueryState,
  recordLabeledGatePrefix,
  recordLabeledGateSelectorDenial,
  resolveLabeledCatalogRetryOutcome,
  resolveLabeledCatalogSetDecision,
} from "./session-labeled-catalog-gate-transitions";
import {
  evaluateStoreHeadRead,
  isLabeledHeadReadInfo,
  isOfflineBlockedByHeadBarrier,
  isOfflineHeadDenied,
  isPageBlockedByHeadBarrier,
  LabeledHeadDenialTracker,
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
  private readonly queryClient: QueryClient;
  private readonly computerDenials: UnlabeledCatalogDenialStore;
  private eventEpoch = 0;
  private familyPurgeCount = 0;
  private version = 0;

  constructor(queryClient: QueryClient) {
    this.queryClient = queryClient;
    this.computerDenials = getUnlabeledCatalogDenialStore(queryClient)!;
    this.computerDenials.subscribe(() => this.emit());
    queryClient.getQueryCache().subscribe(event => {
      if (event.type === "removed") {
        pruneRemovedLabeledQueryState(this.queryClient, event.query, this.state);
        return;
      }
      if (event.type !== "updated") return;
      const info = classifyLabeledCatalogKey(event.query.queryKey);
      if (!info) return;
      if (event.action.type === "fetch") {
        this.eventEpoch += 1;
        this.state.activeFetchEpoch.set(event.query.queryHash, this.eventEpoch);
        if (
          info.isHead &&
          (this.state.entries.has(info.gateHash) ||
            this.state.deniedSelectors.has(info.denialSelectorHash) ||
            this.state.lastDenialEpoch.has(info.denialSelectorHash) ||
            this.headDenials.isDeniedForInfo(info) ||
            this.headDenials.getBarrierEpochForLabeledInfo(info) > 0)
        ) {
          this.state.lastHeadFetchEpoch.set(info.gateHash, this.eventEpoch);
        }
        return;
      }
      const existing = this.state.entries.get(info.gateHash);
      const selectorDenied = this.state.deniedSelectors.get(info.denialSelectorHash);
      const startedEpoch = this.state.activeFetchEpoch.get(event.query.queryHash) ?? 0;
      const headDeniedEpoch = this.headDenials.getEpochForInfo(info);
      const headBarrierEpoch = this.headDenials.getBarrierEpochForLabeledInfo(info);
      const minDenialEpoch = Math.max(
        this.state.lastDenialEpoch.get(info.denialSelectorHash) ?? 0,
        headDeniedEpoch,
        headBarrierEpoch
      );

      if (event.action.type === "error") {
        if (
          applyLabeledCatalogErrorEvent({
            state: this.state,
            headDenials: this.headDenials,
            computerDenials: this.computerDenials,
            query: event.query,
            info,
            error: event.action.error,
            existing,
            selectorDenied,
            startedEpoch,
            headBarrierEpoch,
            minDenialEpoch,
            recordAndPurgeFamily: (targetInfo, targetErr) =>
              this.recordAndPurgeFamily(targetInfo, targetErr),
            recordSelectorDenial: (cid, selectorHash, targetErr) =>
              this.recordSelectorDenial(cid, selectorHash, targetErr),
            recordHeadDenialIfHead: targetInfo => this.recordHeadDenialIfHead(targetInfo),
          })
        ) {
          this.emit();
        }
        return;
      }

      if (event.action.type === "success") {
        if (
          applyLabeledCatalogSuccessEvent({
            queryClient: this.queryClient,
            state: this.state,
            headDenials: this.headDenials,
            computerDenials: this.computerDenials,
            query: event.query,
            info,
            action: event.action,
            existing,
            selectorDenied,
            startedEpoch,
            headDeniedEpoch,
            headBarrierEpoch,
            minDenialEpoch,
            recordAndPurgeFamily: (targetInfo, targetErr) =>
              this.recordAndPurgeFamily(targetInfo, targetErr),
          })
        ) {
          this.emit();
        }
      }
    });
    seedPreexistingDeniedHeads(queryClient, (computerId, profileId) => {
      this.eventEpoch += 1;
      this.headDenials.recordDenied(computerId, profileId, this.eventEpoch);
    });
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

  /** True when `(filters, computerId)` is denied (403) or unverified after a head-403 barrier, blocking offline fallback. */
  isDeniedForOfflineFallback(
    filters: SessionListFilters,
    computerId: ComputerId = LOCAL_COMPUTER_ID
  ): boolean {
    if (!isLabeledCatalogQuery(filters)) return false;
    return (
      isOfflineHeadDenied(this.headDenials, filters, computerId) ||
      this.getForFilters(filters, computerId)?.kind === "denied" ||
      isOfflineBlockedByHeadBarrier(
        this.queryClient,
        this.headDenials,
        this.state.verifiedFetchEpoch,
        filters,
        computerId
      )
    );
  }

  /** True when `(computerId, profileId)` has an uncleared `403` labeled head read (`#714`). */
  isHeadDenied(computerId: ComputerId, profileId: string | undefined): boolean {
    return this.headDenials.isDenied(computerId, profileId);
  }

  /** True when a head query is denied by profile denial, selector/link gate, or head-403 barrier (`#714`, `#749`, `#776`). */
  isHeadQueryDenied(
    filters: SessionListFilters,
    computerId: ComputerId,
    profileId: string | undefined,
    queryHash?: string
  ): boolean {
    return this.evaluateHeadRead(filters, computerId, profileId, queryHash) !== "ok";
  }

  /** Shared head read access evaluator (`#759`, `#776`, `#783`, `#785`). */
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

  /** Explicit consumer-only release after source-specific head validation succeeds (`#783`). */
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
      nextReleaseEpoch: () => {
        this.eventEpoch += 1;
        return this.eventEpoch;
      },
    });
    if (changed) this.emit();
    return changed;
  }

  /** True when a labeled page query has not yet verified its own post-barrier 200 (`#776/#777`). */
  isPageBlockedByHeadBarrier(
    filters: SessionListFilters,
    cursor: string | undefined,
    computerId: ComputerId = LOCAL_COMPUTER_ID,
    queryHash?: string
  ): boolean {
    return isPageBlockedByHeadBarrier(
      this.headDenials,
      this.state.verifiedFetchEpoch,
      filters,
      cursor,
      computerId,
      undefined,
      queryHash
    );
  }

  getSnapshotVersion = (): number => this.version;
  get currentEventEpoch(): number {
    return this.eventEpoch;
  }
  get purgeCount(): number {
    return this.familyPurgeCount;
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
    const existingFamily = this.state.prefixes.get(gateHash);
    const prev = this.state.entries.get(gateHash);
    const decision = resolveLabeledCatalogSetDecision(
      this.queryClient,
      gateHash,
      entry,
      error,
      queryKey,
      this.state,
      this.computerDenials
    );
    if (decision.kind === "link_denied") {
      if (decision.computerId && !this.computerDenials.isDenied(decision.computerId)) {
        this.computerDenials.recordDenied(decision.computerId, error);
      }
      deleteLabeledGateState(this.state, gateHash);
      return;
    }
    if (decision.kind === "ignore") return;
    const { keyInfo, resolvedQuery, err, alreadyDeniedSelector, effectiveEntry, skipNoChange } =
      decision;
    if (err) this.state.errors.set(gateHash, err);
    const family = keyInfo
      ? recordLabeledGatePrefix(this.state, gateHash, keyInfo)
      : existingFamily;
    if (!family && resolvedQuery) purgeLabeledCatalogQueryData(resolvedQuery, err);
    if (skipNoChange) return;
    if (family) this.purgeFamily(gateHash, family, err);
    const selectorChanged =
      effectiveEntry.kind === "denied" &&
      family !== undefined &&
      !alreadyDeniedSelector &&
      this.recordSelectorDenial(
        family.computerId,
        family.denialSelectorHash,
        err ?? defaultLabeledCatalogGateError()
      );
    // `set()` never records profile head denials: only a real 403 cache event does (`#807-(1)`).
    if (!selectorChanged && isEqualGateEntry(prev, effectiveEntry)) return;
    this.state.entries.set(gateHash, effectiveEntry);
    this.emit();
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
      this.computerDenials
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

  private recordHeadDenialIfHead(info: LabeledCatalogKeyInfo | null): boolean {
    if (!info || !isLabeledHeadReadInfo(info)) return false;
    this.eventEpoch += 1;
    return this.headDenials.recordIfHead(info, this.eventEpoch);
  }

  private recordAndPurgeFamily(info: LabeledCatalogKeyInfo, err: Error): void {
    this.state.errors.set(info.gateHash, err);
    recordLabeledGatePrefix(this.state, info.gateHash, info);
    this.purgeFamily(info.gateHash, info, err);
  }

  private purgeFamily(gateHash: string, meta: LabeledCatalogPrefixMeta, err?: Error): void {
    this.familyPurgeCount += 1;
    purgeLabeledCatalogFamilyQueries(
      this.queryClient,
      gateHash,
      meta.prefix,
      meta.isMultiPage,
      err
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
      this.eventEpoch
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
