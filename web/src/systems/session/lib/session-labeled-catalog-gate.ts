import type { QueryClient } from "@tanstack/react-query";

import { LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";

import type { SessionListFilters } from "../types";
import { sessionCatalogPageQueryOptions } from "./session-catalog-options";
import {
  classifyLabeledCatalogKey,
  defaultLabeledCatalogGateError,
  DENIED_HEAD_GATE_ENTRY,
  isEqualGateEntry,
  isLabeledCatalogDeniedError,
  isLabeledCatalogQuery,
  purgeLabeledCatalogFamilyQueries,
  purgeLabeledCatalogQueryData,
  resolveLabeledCatalogErrorTransition,
  resolveLabeledCatalogQueryComputerId,
  type LabeledCatalogGateEntry,
  type LabeledCatalogKeyInfo,
  type LabeledCatalogPrefixMeta,
} from "./session-labeled-catalog-gate-keys";
import {
  classifyMultiPageSuccess,
  clearLabeledGateSelector,
  createLabeledGateState,
  deleteLabeledGateState,
  pruneRemovedLabeledQueryState,
  purgeLabeledDeniedSelector,
  resolveLabeledCatalogRetryOutcome,
  resolveLabeledCatalogSetDecision,
} from "./session-labeled-catalog-gate-transitions";
import {
  isLabeledHeadReadInfo,
  isOfflineHeadDenied,
  LabeledHeadDenialTracker,
  seedPreexistingDeniedHeads,
} from "./session-labeled-head-denial";
import {
  getUnlabeledCatalogDenialStore,
  isComputerLinkDeniedError,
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
            this.headDenials.isDeniedForInfo(info))
        ) {
          this.state.lastHeadFetchEpoch.set(info.gateHash, this.eventEpoch);
        }
        return;
      }
      const existing = this.state.entries.get(info.gateHash);
      const selectorDenied = this.state.deniedSelectors.get(info.denialSelectorHash);
      const startedEpoch = this.state.activeFetchEpoch.get(event.query.queryHash) ?? 0;
      const headDeniedEpoch = this.headDenials.getEpochForInfo(info);
      const minDenialEpoch = Math.max(
        this.state.lastDenialEpoch.get(info.denialSelectorHash) ?? 0,
        headDeniedEpoch
      );

      if (event.action.type === "error") {
        if (isComputerLinkDeniedError(event.action.error)) {
          deleteLabeledGateState(this.state, info.gateHash);
          return;
        }
        const transition = resolveLabeledCatalogErrorTransition({
          info,
          error: event.action.error,
          hadData: event.query.state.data !== undefined,
          existing,
          selectorDenied,
          existingError: this.state.errors.get(info.gateHash),
        });
        const { deniedNow, staleContinuation, shouldGate, nextKind, fromHead, err } = transition;
        if (!deniedNow && this.computerDenials.isDenied(info.computerId)) return;
        if (
          !deniedNow &&
          this.isPreDenial(minDenialEpoch, startedEpoch, info.computerId, event.query.queryHash)
        ) {
          purgeLabeledCatalogQueryData(
            event.query,
            selectorDenied?.error ?? defaultLabeledCatalogGateError()
          );
          return;
        }
        if (!shouldGate) return;
        this.recordAndPurgeFamily(info, err);
        if (staleContinuation) {
          this.state.entries.set(info.gateHash, {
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
          (deniedNow || !selectorDenied) &&
          this.recordSelectorDenial(info.computerId, info.denialSelectorHash, err);
        // Only an actual 403 refusal advances/recreates the profile-level head denial epoch (#749).
        const headDeniedChanged = deniedNow && this.recordHeadDenialIfHead(info);
        const nextEntry: LabeledCatalogGateEntry = { kind: nextKind, retrying: false, fromHead };
        if (selectorChanged || headDeniedChanged || !isEqualGateEntry(existing, nextEntry)) {
          this.state.entries.set(info.gateHash, nextEntry);
          this.emit();
        }
        return;
      }

      if (event.action.type === "success") {
        if (event.action.manual === true) {
          if (!existing && !selectorDenied && headDeniedEpoch === 0) return;
          purgeLabeledCatalogQueryData(
            event.query,
            this.state.errors.get(info.gateHash) ?? selectorDenied?.error
          );
          return;
        }
        if (
          this.isPreDenial(minDenialEpoch, startedEpoch, info.computerId, event.query.queryHash)
        ) {
          purgeLabeledCatalogQueryData(
            event.query,
            selectorDenied?.error ?? defaultLabeledCatalogGateError()
          );
          return;
        }

        if (info.isMultiPage) {
          const action = classifyMultiPageSuccess({
            queryClient: this.queryClient,
            info,
            data: event.action.data,
            queryMeta: event.query.meta,
            existing,
            selectorDenied,
            headDeniedEpoch,
          });
          if (action.kind === "purge_continuation") {
            purgeLabeledCatalogQueryData(
              event.query,
              this.state.errors.get(info.gateHash) ?? selectorDenied?.error
            );
            return;
          }
          if (action.kind === "invalid_contract") {
            this.recordAndPurgeFamily(info, action.err);
            if (action.nextEntry.kind === "denied") {
              purgeLabeledDeniedSelector(
                this.queryClient,
                this.state,
                info.computerId,
                info.denialSelectorHash,
                action.err
              );
            }
            if (!isEqualGateEntry(existing, action.nextEntry)) {
              this.state.entries.set(info.gateHash, action.nextEntry);
              this.emit();
            }
            return;
          }
          if (action.kind === "ignore_continuation") return;
        }

        const clearedHead = this.headDenials.clearIfHead(info);
        if (!existing && !selectorDenied) {
          if (clearedHead) this.emit();
          return;
        }
        if (
          clearLabeledGateSelector(this.state, info.gateHash, info.denialSelectorHash) ||
          clearedHead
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

  /** True when `(filters, computerId)` is denied (403) across any sort/revision or head read, blocking offline fallback. */
  isDeniedForOfflineFallback(
    filters: SessionListFilters,
    computerId: ComputerId = LOCAL_COMPUTER_ID
  ): boolean {
    if (!isLabeledCatalogQuery(filters)) return false;
    if (isOfflineHeadDenied(this.headDenials, filters, computerId)) return true;
    return this.getForFilters(filters, computerId)?.kind === "denied";
  }

  /** True when `(computerId, profileId)` has an uncleared `403` labeled head read (`#714`). */
  isHeadDenied(computerId: ComputerId, profileId: string | undefined): boolean {
    return this.headDenials.isDenied(computerId, profileId);
  }

  /** True when a head query is denied by either the profile head-403 tracker or its own selector/link gate (`#714`, `#749`). */
  isHeadQueryDenied(
    filters: SessionListFilters,
    computerId: ComputerId,
    profileId: string | undefined
  ): boolean {
    return (
      this.headDenials.isDenied(computerId, profileId) ||
      this.getForFilters(filters, computerId)?.kind === "denied"
    );
  }

  getSnapshotVersion = (): number => this.version;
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
      this.computerDenials,
      this.headDenials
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
    const family = keyInfo ? this.recordPrefix(gateHash, keyInfo) : existingFamily;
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
    const headDeniedChanged =
      effectiveEntry.kind === "denied" &&
      isLabeledCatalogDeniedError(error) &&
      this.recordHeadDenialIfHead(keyInfo);
    if (!selectorChanged && !headDeniedChanged && isEqualGateEntry(prev, effectiveEntry)) return;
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

  private isPreDenial(
    minDenialEpoch: number,
    startedEpoch: number,
    computerId: string,
    queryHash: string
  ): boolean {
    return (
      (minDenialEpoch > 0 && startedEpoch <= minDenialEpoch) ||
      this.computerDenials.isQueryPreDenial(computerId, queryHash)
    );
  }

  private recordHeadDenialIfHead(info: LabeledCatalogKeyInfo | null): boolean {
    if (!info || !isLabeledHeadReadInfo(info)) return false;
    this.eventEpoch += 1;
    return this.headDenials.recordIfHead(info, this.eventEpoch);
  }

  private recordAndPurgeFamily(info: LabeledCatalogKeyInfo, err: Error): void {
    this.state.errors.set(info.gateHash, err);
    this.recordPrefix(info.gateHash, info);
    this.purgeFamily(info.gateHash, info, err);
  }

  private purgeFamily(gateHash: string, meta: LabeledCatalogPrefixMeta, err?: Error): void {
    purgeLabeledCatalogFamilyQueries(
      this.queryClient,
      gateHash,
      meta.prefix,
      meta.isMultiPage,
      err
    );
  }

  private recordPrefix(gateHash: string, info: LabeledCatalogKeyInfo): LabeledCatalogPrefixMeta {
    const family = {
      prefix: info.prefix,
      isMultiPage: info.isMultiPage,
      denialSelectorHash: info.denialSelectorHash,
      computerId: info.computerId,
    };
    this.state.prefixes.set(gateHash, family);
    return family;
  }

  private recordSelectorDenial(cid: string, selectorHash: string, error: Error): boolean {
    const selectorChanged = !this.state.deniedSelectors.has(selectorHash);
    this.eventEpoch += 1;
    this.state.lastDenialEpoch.set(selectorHash, this.eventEpoch);
    this.state.deniedSelectors.set(selectorHash, {
      error,
      computerId: cid,
      epoch: this.eventEpoch,
    });
    purgeLabeledDeniedSelector(this.queryClient, this.state, cid, selectorHash, error);
    return selectorChanged;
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
