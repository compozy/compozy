import type { QueryClient } from "@tanstack/react-query";

import type { SessionCatalogPageResponse, SessionListFilters } from "../types";
import { isValidSessionCatalogPageLabelContract } from "./session-catalog-label-contract";
import {
  classifyLabeledCatalogKey,
  DENIED_HEAD_GATE_ENTRY,
  findLabeledCatalogQueryByGateHash,
  hasRemainingDeniedSelectorQuery,
  isEqualGateEntry,
  isLabeledCatalogDeniedError,
  purgeDeniedSelectorQueries,
  resolveInvalidLabeledPageGate,
  resolveLabeledCatalogKeyForSet,
  resolveLabeledCatalogQueryComputerId,
  type LabeledCatalogDeniedSelectorMeta,
  type LabeledCatalogGateEntry,
  type LabeledCatalogKeyInfo,
  type LabeledCatalogPrefixMeta,
} from "./session-labeled-catalog-gate-keys";
import {
  isComputerLinkDeniedError,
  type UnlabeledCatalogDenialStore,
} from "./session-unlabeled-catalog-denial";

export interface LabeledGateState {
  entries: Map<string, LabeledCatalogGateEntry>;
  errors: Map<string, Error>;
  prefixes: Map<string, LabeledCatalogPrefixMeta>;
  deniedSelectors: Map<string, LabeledCatalogDeniedSelectorMeta>;
  lastDenialEpoch: Map<string, number>;
  activeFetchEpoch: Map<string, number>;
  settledSuccessFetchEpoch: Map<string, number>;
  verifiedFetchEpoch: Map<string, number>;
  lastHeadFetchEpoch: Map<string, number>;
}

export function createLabeledGateState(): LabeledGateState {
  return {
    entries: new Map(),
    errors: new Map(),
    prefixes: new Map(),
    deniedSelectors: new Map(),
    lastDenialEpoch: new Map(),
    activeFetchEpoch: new Map(),
    settledSuccessFetchEpoch: new Map(),
    verifiedFetchEpoch: new Map(),
    lastHeadFetchEpoch: new Map(),
  };
}

export function recordLabeledGatePrefix(
  state: LabeledGateState,
  gateHash: string,
  info: LabeledCatalogKeyInfo
): LabeledCatalogPrefixMeta {
  const family: LabeledCatalogPrefixMeta = {
    prefix: info.prefix,
    isMultiPage: info.isMultiPage,
    denialSelectorHash: info.denialSelectorHash,
    computerId: info.computerId,
  };
  state.prefixes.set(gateHash, family);
  return family;
}

export function recordLabeledGateSelectorDenial(
  queryClient: QueryClient,
  state: LabeledGateState,
  cid: string,
  selectorHash: string,
  error: Error,
  epoch: number
): boolean {
  const selectorChanged = !state.deniedSelectors.has(selectorHash);
  state.lastDenialEpoch.set(selectorHash, epoch);
  state.deniedSelectors.set(selectorHash, { error, computerId: cid, epoch });
  purgeLabeledDeniedSelector(queryClient, state, cid, selectorHash, error);
  return selectorChanged;
}

export function deleteLabeledGateState(state: LabeledGateState, gateHash: string): boolean {
  const deleted = state.entries.delete(gateHash);
  state.errors.delete(gateHash);
  state.prefixes.delete(gateHash);
  state.lastHeadFetchEpoch.delete(gateHash);
  return deleted;
}

export function clearLabeledGateSelector(
  state: LabeledGateState,
  gateHash: string,
  denialSelectorHash?: string
): boolean {
  let changed = deleteLabeledGateState(state, gateHash);
  if (denialSelectorHash) {
    if (state.deniedSelectors.delete(denialSelectorHash)) changed = true;
    for (const [hash, meta] of state.prefixes) {
      if (meta.denialSelectorHash === denialSelectorHash && deleteLabeledGateState(state, hash)) {
        changed = true;
      }
    }
  }
  return changed;
}

export function purgeLabeledDeniedSelector(
  queryClient: QueryClient,
  state: LabeledGateState,
  cid: string,
  selectorHash: string,
  preserveError?: Error
): void {
  for (const [hash, meta] of state.prefixes) {
    if (meta.denialSelectorHash === selectorHash && state.entries.get(hash)?.kind !== "denied") {
      state.entries.delete(hash);
    }
  }
  purgeDeniedSelectorQueries(queryClient, cid, selectorHash, preserveError);
}

export type LabeledCatalogRetryAction =
  | { kind: "link_denied"; computerId: string | null; error: unknown }
  | { kind: "set"; entry: LabeledCatalogGateEntry; error: unknown }
  | { kind: "clear" }
  | { kind: "stop_retrying" }
  | { kind: "noop" };

/** Decides the gate-store transition for a settled explicit page-1 `refetch()` outcome. */
export function resolveLabeledCatalogRetryOutcome(
  queryClient: QueryClient,
  gateHash: string,
  outcome: { isError: boolean; error?: unknown; data?: unknown },
  filters: SessionListFilters | undefined,
  currentEntry: LabeledCatalogGateEntry | null,
  state: LabeledGateState,
  computerDenials: UnlabeledCatalogDenialStore
): LabeledCatalogRetryAction {
  const family = state.prefixes.get(gateHash);
  const minDenialEpoch = family ? (state.lastDenialEpoch.get(family.denialSelectorHash) ?? 0) : 0;
  const lastHeadFetchEpoch = state.lastHeadFetchEpoch.get(gateHash) ?? 0;
  if (outcome.isError) {
    if (isComputerLinkDeniedError(outcome.error)) {
      const cid = family?.computerId ?? resolveLabeledCatalogQueryComputerId(queryClient, gateHash);
      return { kind: "link_denied", computerId: cid, error: outcome.error };
    }
    const denied = isLabeledCatalogDeniedError(outcome.error) || currentEntry?.kind === "denied";
    return {
      kind: "set",
      entry: { kind: denied ? "denied" : "retryable", retrying: false, fromHead: true },
      error: outcome.error,
    };
  }
  if (outcome.data !== undefined) {
    const headHash =
      findLabeledCatalogQueryByGateHash(queryClient, gateHash)?.queryHash ?? gateHash;
    const preDenial =
      (minDenialEpoch > 0 && lastHeadFetchEpoch <= minDenialEpoch) ||
      (family !== undefined &&
        (computerDenials.isDenied(family.computerId) ||
          computerDenials.isQueryPreDenial(family.computerId, headHash)));
    if (preDenial) return { kind: "noop" };
    if (
      filters &&
      !isValidSessionCatalogPageLabelContract(filters, outcome.data as SessionCatalogPageResponse)
    ) {
      const { err, nextEntry } = resolveInvalidLabeledPageGate(
        currentEntry ?? undefined,
        undefined,
        true
      );
      return { kind: "set", entry: nextEntry, error: err };
    }
    return { kind: "clear" };
  }
  return currentEntry?.retrying ? { kind: "stop_retrying" } : { kind: "noop" };
}

export type LabeledCatalogSetDecision =
  | { kind: "link_denied"; computerId: string | null }
  | { kind: "ignore" }
  | {
      kind: "apply";
      keyInfo: LabeledCatalogKeyInfo | null;
      resolvedQuery: ReturnType<typeof resolveLabeledCatalogKeyForSet>["query"];
      err: Error | undefined;
      alreadyDeniedSelector: boolean;
      effectiveEntry: LabeledCatalogGateEntry;
      skipNoChange: boolean;
    };

/** Resolves link-denial precedence and effective entry for `LabeledCatalogGateStore.set`. */
export function resolveLabeledCatalogSetDecision(
  queryClient: QueryClient,
  gateHash: string,
  entry: LabeledCatalogGateEntry,
  error: unknown,
  queryKey: readonly unknown[] | undefined,
  state: LabeledGateState,
  computerDenials: UnlabeledCatalogDenialStore
): LabeledCatalogSetDecision {
  const existingFamily = state.prefixes.get(gateHash);
  const existingError = state.errors.get(gateHash);
  const prevEntry = state.entries.get(gateHash);
  const { query: resolvedQuery, info: keyInfo } = resolveLabeledCatalogKeyForSet(
    queryClient,
    gateHash,
    queryKey
  );
  const targetCid = keyInfo?.computerId ?? existingFamily?.computerId ?? null;
  if (isComputerLinkDeniedError(error)) {
    return { kind: "link_denied", computerId: targetCid };
  }
  const targetSelector = keyInfo?.denialSelectorHash ?? existingFamily?.denialSelectorHash;
  if (
    entry.kind === "denied" &&
    !isLabeledCatalogDeniedError(error) &&
    targetCid !== null &&
    computerDenials.isDenied(targetCid) &&
    (!targetSelector || !state.deniedSelectors.has(targetSelector))
  ) {
    return { kind: "ignore" };
  }
  const err = error instanceof Error ? error : existingError;
  const alreadyDeniedSelector =
    targetSelector !== undefined && state.deniedSelectors.has(targetSelector);
  const effectiveEntry =
    alreadyDeniedSelector && entry.kind !== "denied" ? DENIED_HEAD_GATE_ENTRY : entry;
  // `set()` never records profile head denials (`#807-(1)`), so a no-change call always skips.
  const skipNoChange =
    isEqualGateEntry(prevEntry, effectiveEntry) &&
    (effectiveEntry.kind !== "denied" || alreadyDeniedSelector);
  return {
    kind: "apply",
    keyInfo,
    resolvedQuery,
    err,
    alreadyDeniedSelector,
    effectiveEntry,
    skipNoChange,
  };
}

export type MultiPageSuccessAction =
  | { kind: "purge_continuation" }
  | { kind: "invalid_contract"; err: Error; nextEntry: LabeledCatalogGateEntry }
  | { kind: "ignore_continuation" }
  | { kind: "head_ok" };

/** Classifies a multi-page labeled catalog query `success` event for generic contract enforcement. */
export function classifyMultiPageSuccess(input: {
  info: LabeledCatalogKeyInfo;
  data: unknown;
  existing: LabeledCatalogGateEntry | undefined;
  selectorDenied: LabeledCatalogDeniedSelectorMeta | undefined;
}): MultiPageSuccessAction {
  const { info, data, existing, selectorDenied } = input;
  if (!info.isHead && (existing || selectorDenied)) {
    return { kind: "purge_continuation" };
  }
  const pageData = data as SessionCatalogPageResponse | undefined;
  if (pageData !== undefined && !isValidSessionCatalogPageLabelContract(info.filters, pageData)) {
    const { err, nextEntry } = resolveInvalidLabeledPageGate(existing, selectorDenied, info.isHead);
    return { kind: "invalid_contract", err, nextEntry };
  }
  return info.isHead ? { kind: "head_ok" } : { kind: "ignore_continuation" };
}

function hasRemainingGateQuery(queryClient: QueryClient, gateHash: string): boolean {
  return (
    queryClient.getQueryCache().findAll({
      predicate: q =>
        q.queryHash === gateHash || classifyLabeledCatalogKey(q.queryKey)?.gateHash === gateHash,
    }).length > 0
  );
}

/** Cleans up epoch, prefix, and transient retryable bookkeeping when a labeled query leaves cache (`#789`). */
export function pruneRemovedLabeledQueryState(
  queryClient: QueryClient,
  query: {
    queryHash: string;
    queryKey: readonly unknown[];
    state: { fetchStatus: string };
  },
  state: LabeledGateState
): void {
  state.activeFetchEpoch.delete(query.queryHash);
  state.settledSuccessFetchEpoch.delete(query.queryHash);
  state.verifiedFetchEpoch.delete(query.queryHash);
  const removed = classifyLabeledCatalogKey(query.queryKey);
  if (removed?.isHead) state.lastHeadFetchEpoch.delete(removed.gateHash);
  if (!removed || query.state.fetchStatus === "fetching") return;
  if (state.deniedSelectors.has(removed.denialSelectorHash)) return;
  const entry = state.entries.get(removed.gateHash);
  if (entry?.kind !== "denied" && !hasRemainingGateQuery(queryClient, removed.gateHash)) {
    state.entries.delete(removed.gateHash);
    state.errors.delete(removed.gateHash);
    state.prefixes.delete(removed.gateHash);
  }
  if (!hasRemainingDeniedSelectorQuery(queryClient, removed)) {
    state.lastDenialEpoch.delete(removed.denialSelectorHash);
    if (!state.entries.has(removed.gateHash)) state.prefixes.delete(removed.gateHash);
  }
}
