import type { QueryClient } from "@tanstack/react-query";

import { LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";

import type { SessionCatalogPageResponse, SessionListFilters } from "../types";
import { isValidSessionCatalogPageLabelContract } from "./session-catalog-label-contract";
import { sessionCatalogPageQueryOptions } from "./session-catalog-options";
import {
  classifyLabeledCatalogKey,
  defaultLabeledCatalogGateError,
  DENIED_HEAD_GATE_ENTRY,
  findLabeledCatalogQueryByGateHash,
  hasRemainingDeniedSelectorQuery,
  isEqualGateEntry,
  isLabeledCatalogDeniedError,
  isLabeledCatalogQuery,
  purgeDeniedSelectorQueries,
  purgeLabeledCatalogFamilyQueries,
  purgeLabeledCatalogQueryData,
  resolveInvalidLabeledPageGate,
  resolveLabeledCatalogErrorTransition,
  resolveLabeledCatalogKeyForSet,
  resolveLabeledCatalogQueryComputerId,
  type LabeledCatalogDeniedSelectorMeta,
  type LabeledCatalogGateEntry,
  type LabeledCatalogKeyInfo,
  type LabeledCatalogPrefixMeta,
} from "./session-labeled-catalog-gate-keys";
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
  private readonly entries = new Map<string, LabeledCatalogGateEntry>();
  private readonly errors = new Map<string, Error>();
  private readonly prefixes = new Map<string, LabeledCatalogPrefixMeta>();
  private readonly deniedSelectors = new Map<string, LabeledCatalogDeniedSelectorMeta>();
  private readonly lastDenialEpoch = new Map<string, number>();
  private readonly activeFetchEpoch = new Map<string, number>();
  private readonly lastHeadFetchEpoch = new Map<string, number>();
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
        this.activeFetchEpoch.delete(event.query.queryHash);
        const removed = classifyLabeledCatalogKey(event.query.queryKey);
        if (removed?.isHead) this.lastHeadFetchEpoch.delete(removed.gateHash);
        if (
          removed &&
          !this.deniedSelectors.has(removed.denialSelectorHash) &&
          event.query.state.fetchStatus !== "fetching" &&
          !hasRemainingDeniedSelectorQuery(this.queryClient, removed)
        ) {
          this.lastDenialEpoch.delete(removed.denialSelectorHash);
          if (!this.entries.has(removed.gateHash)) this.prefixes.delete(removed.gateHash);
        }
        return;
      }
      if (event.type !== "updated") return;
      const info = classifyLabeledCatalogKey(event.query.queryKey);
      if (!info) return;
      if (event.action.type === "fetch") {
        this.eventEpoch += 1;
        this.activeFetchEpoch.set(event.query.queryHash, this.eventEpoch);
        if (
          info.isHead &&
          (this.entries.has(info.gateHash) ||
            this.deniedSelectors.has(info.denialSelectorHash) ||
            this.lastDenialEpoch.has(info.denialSelectorHash))
        ) {
          this.lastHeadFetchEpoch.set(info.gateHash, this.eventEpoch);
        }
        return;
      }
      const existing = this.entries.get(info.gateHash);
      const selectorDenied = this.deniedSelectors.get(info.denialSelectorHash);
      const startedEpoch = this.activeFetchEpoch.get(event.query.queryHash) ?? 0;
      const minDenialEpoch = this.lastDenialEpoch.get(info.denialSelectorHash) ?? 0;

      if (event.action.type === "error") {
        if (isComputerLinkDeniedError(event.action.error)) {
          this.deleteGateState(info.gateHash);
          return;
        }
        const transition = resolveLabeledCatalogErrorTransition({
          info,
          error: event.action.error,
          hadData: event.query.state.data !== undefined,
          existing,
          selectorDenied,
          existingError: this.errors.get(info.gateHash),
        });
        const { deniedNow, staleContinuation, shouldGate, nextKind, fromHead, err } = transition;
        if (!deniedNow && this.computerDenials.isDenied(info.computerId)) return;
        const isPreDenial =
          (minDenialEpoch > 0 && startedEpoch <= minDenialEpoch) ||
          this.computerDenials.isQueryPreDenial(info.computerId, event.query.queryHash);
        if (!deniedNow && isPreDenial) {
          purgeLabeledCatalogQueryData(
            event.query,
            selectorDenied?.error ?? defaultLabeledCatalogGateError()
          );
          return;
        }
        if (!shouldGate) return;
        this.errors.set(info.gateHash, err);
        this.recordPrefix(info.gateHash, info);
        this.purgeFamily(info.gateHash, info, err);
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
          (deniedNow || !selectorDenied) &&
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
          purgeLabeledCatalogQueryData(
            event.query,
            this.errors.get(info.gateHash) ?? selectorDenied?.error
          );
          return;
        }
        if (
          (minDenialEpoch > 0 && startedEpoch <= minDenialEpoch) ||
          this.computerDenials.isQueryPreDenial(info.computerId, event.query.queryHash)
        ) {
          purgeLabeledCatalogQueryData(
            event.query,
            selectorDenied?.error ?? defaultLabeledCatalogGateError()
          );
          return;
        }

        if (info.isMultiPage) {
          const pageData = event.action.data as SessionCatalogPageResponse | undefined;
          const invalidContract =
            pageData !== undefined &&
            !isValidSessionCatalogPageLabelContract(info.filters, pageData);
          if (!info.isHead && (existing || selectorDenied)) {
            purgeLabeledCatalogQueryData(
              event.query,
              this.errors.get(info.gateHash) ?? selectorDenied?.error
            );
            return;
          }
          if (invalidContract) {
            const { err, nextEntry } = resolveInvalidLabeledPageGate(
              existing,
              selectorDenied,
              info.isHead
            );
            this.errors.set(info.gateHash, err);
            this.recordPrefix(info.gateHash, info);
            this.purgeFamily(info.gateHash, info, err);
            if (nextEntry.kind === "denied") {
              this.purgeDeniedSelector(info.computerId, info.denialSelectorHash, err);
            }
            if (!isEqualGateEntry(existing, nextEntry)) {
              this.entries.set(info.gateHash, nextEntry);
              this.emit();
            }
            return;
          }
          if (!info.isHead) return;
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
    const computerId =
      family?.computerId ??
      (this.computerDenials.hasAnyDenied()
        ? resolveLabeledCatalogQueryComputerId(this.queryClient, gateHash)
        : null);
    if (
      (family && this.deniedSelectors.has(family.denialSelectorHash)) ||
      (computerId !== null && this.computerDenials.isDenied(computerId))
    ) {
      return direct?.kind === "denied" ? direct : DENIED_HEAD_GATE_ENTRY;
    }
    return direct;
  }

  /** Resolves the gate entry for `(filters, computerId)`; 403 selector/link denials override retryable entries (`#464`). */
  getForFilters(
    filters: SessionListFilters,
    computerId: ComputerId = LOCAL_COMPUTER_ID
  ): LabeledCatalogGateEntry | null {
    if (!isLabeledCatalogQuery(filters)) return null;
    const headKey = sessionCatalogPageQueryOptions(filters, undefined, computerId).queryKey;
    const info = classifyLabeledCatalogKey(headKey);
    if (!info) return null;
    const direct = this.entries.get(info.gateHash);
    if (
      this.deniedSelectors.has(info.denialSelectorHash) ||
      this.computerDenials.isDenied(info.computerId)
    ) {
      return direct?.kind === "denied" ? direct : DENIED_HEAD_GATE_ENTRY;
    }
    return direct ?? null;
  }

  /** True when `(filters, computerId)` is denied (403) across any sort/revision, blocking offline fallback. */
  isDeniedForOfflineFallback(
    filters: SessionListFilters,
    computerId: ComputerId = LOCAL_COMPUTER_ID
  ): boolean {
    return this.getForFilters(filters, computerId)?.kind === "denied";
  }

  getSnapshotVersion = (): number => this.version;
  get trackedHeadFetchEpochCount(): number {
    return this.lastHeadFetchEpoch.size;
  }
  get trackedActiveFetchEpochCount(): number {
    return this.activeFetchEpoch.size;
  }
  get trackedLastDenialEpochCount(): number {
    return this.lastDenialEpoch.size;
  }

  get trackedPrefixCount(): number {
    return this.prefixes.size;
  }

  set(
    gateHash: string,
    entry: LabeledCatalogGateEntry,
    error?: unknown,
    queryKey?: readonly unknown[]
  ): void {
    const { query: resolvedQuery, info: keyInfo } = resolveLabeledCatalogKeyForSet(
      this.queryClient,
      gateHash,
      queryKey
    );
    const existingFamily = this.prefixes.get(gateHash);
    const targetCid = keyInfo?.computerId ?? existingFamily?.computerId ?? null;
    if (isComputerLinkDeniedError(error)) {
      if (targetCid && !this.computerDenials.isDenied(targetCid)) {
        this.computerDenials.recordDenied(targetCid, error);
      }
      this.deleteGateState(gateHash);
      return;
    }
    const targetSelector = keyInfo?.denialSelectorHash ?? existingFamily?.denialSelectorHash;
    if (
      entry.kind === "denied" &&
      !isLabeledCatalogDeniedError(error) &&
      targetCid !== null &&
      this.computerDenials.isDenied(targetCid) &&
      (!targetSelector || !this.deniedSelectors.has(targetSelector))
    ) {
      return;
    }
    const err = error instanceof Error ? error : this.errors.get(gateHash);
    if (err) this.errors.set(gateHash, err);
    const family = keyInfo ? this.recordPrefix(gateHash, keyInfo) : existingFamily;
    if (!family && resolvedQuery) purgeLabeledCatalogQueryData(resolvedQuery, err);
    const alreadyDeniedSelector =
      family !== undefined && this.deniedSelectors.has(family.denialSelectorHash);
    const effectiveEntry =
      alreadyDeniedSelector && entry.kind !== "denied" ? DENIED_HEAD_GATE_ENTRY : entry;
    const prev = this.entries.get(gateHash);
    if (
      isEqualGateEntry(prev, effectiveEntry) &&
      (effectiveEntry.kind !== "denied" || alreadyDeniedSelector)
    ) {
      return;
    }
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
    if (!selectorChanged && isEqualGateEntry(prev, effectiveEntry)) return;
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
      if (isComputerLinkDeniedError(outcome.error)) {
        const cid =
          this.prefixes.get(gateHash)?.computerId ??
          resolveLabeledCatalogQueryComputerId(this.queryClient, gateHash);
        if (cid && !this.computerDenials.isDenied(cid)) {
          this.computerDenials.recordDenied(cid, outcome.error);
        }
        return;
      }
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
      const minDenialEpoch = family
        ? (this.lastDenialEpoch.get(family.denialSelectorHash) ?? 0)
        : 0;
      const headQueryHash =
        findLabeledCatalogQueryByGateHash(this.queryClient, gateHash)?.queryHash ?? gateHash;
      if (
        (minDenialEpoch > 0 && (this.lastHeadFetchEpoch.get(gateHash) ?? 0) <= minDenialEpoch) ||
        (family &&
          (this.computerDenials.isDenied(family.computerId) ||
            this.computerDenials.isQueryPreDenial(family.computerId, headQueryHash)))
      ) {
        return;
      }
      if (
        filters &&
        !isValidSessionCatalogPageLabelContract(filters, outcome.data as SessionCatalogPageResponse)
      ) {
        const { err, nextEntry } = resolveInvalidLabeledPageGate(
          this.get(gateHash) ?? undefined,
          undefined,
          true
        );
        this.set(gateHash, nextEntry, err);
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

  private deleteGateState(gateHash: string): boolean {
    const deleted = this.entries.delete(gateHash);
    this.errors.delete(gateHash);
    this.prefixes.delete(gateHash);
    this.lastHeadFetchEpoch.delete(gateHash);
    return deleted;
  }

  private clearSelector(gateHash: string, denialSelectorHash?: string): void {
    let changed = this.deleteGateState(gateHash);
    if (denialSelectorHash) {
      if (this.deniedSelectors.delete(denialSelectorHash)) changed = true;
      for (const [hash, meta] of this.prefixes) {
        if (meta.denialSelectorHash === denialSelectorHash && this.deleteGateState(hash)) {
          changed = true;
        }
      }
    }
    if (changed) this.emit();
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
    const { prefix, isMultiPage, denialSelectorHash, computerId } = info;
    const family = { prefix, isMultiPage, denialSelectorHash, computerId };
    this.prefixes.set(gateHash, family);
    return family;
  }

  private recordSelectorDenial(cid: string, selectorHash: string, error: Error): boolean {
    const selectorChanged = !this.deniedSelectors.has(selectorHash);
    this.eventEpoch += 1;
    this.lastDenialEpoch.set(selectorHash, this.eventEpoch);
    this.deniedSelectors.set(selectorHash, { error, computerId: cid, epoch: this.eventEpoch });
    this.purgeDeniedSelector(cid, selectorHash, error);
    return selectorChanged;
  }

  private purgeDeniedSelector(cid: string, selectorHash: string, preserveError?: Error): void {
    for (const [hash, meta] of this.prefixes) {
      if (meta.denialSelectorHash === selectorHash && this.entries.get(hash)?.kind !== "denied") {
        this.entries.delete(hash);
      }
    }
    purgeDeniedSelectorQueries(this.queryClient, cid, selectorHash, preserveError);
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
