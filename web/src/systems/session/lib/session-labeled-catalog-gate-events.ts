import type { Query, QueryClient } from "@tanstack/react-query";

import {
  defaultLabeledCatalogGateError,
  isEqualGateEntry,
  purgeLabeledCatalogQueryData,
  resolveLabeledCatalogErrorTransition,
  type LabeledCatalogDeniedSelectorMeta,
  type LabeledCatalogGateEntry,
  type LabeledCatalogKeyInfo,
} from "./session-labeled-catalog-gate-keys";
import {
  classifyMultiPageSuccess,
  clearLabeledGateSelector,
  deleteLabeledGateState,
  purgeLabeledDeniedSelector,
  type LabeledGateState,
} from "./session-labeled-catalog-gate-transitions";
import {
  isLabeledHeadReadInfo,
  resolveHeadQueryHash,
  type LabeledHeadAcceptanceTarget,
  type LabeledHeadDenialTracker,
} from "./session-labeled-head-denial";
import {
  isComputerLinkDeniedError,
  type UnlabeledCatalogDenialStore,
} from "./session-unlabeled-catalog-denial";

/** Processes a labeled catalog query `error` cache event; returns `true` when listeners should emit. */
export function applyLabeledCatalogErrorEvent(input: {
  state: LabeledGateState;
  headDenials: LabeledHeadDenialTracker;
  computerDenials: UnlabeledCatalogDenialStore;
  query: Query<unknown, Error, unknown, readonly unknown[]>;
  info: LabeledCatalogKeyInfo;
  error: unknown;
  existing: LabeledCatalogGateEntry | undefined;
  selectorDenied: LabeledCatalogDeniedSelectorMeta | undefined;
  startedEpoch: number;
  headBarrierEpoch: number;
  minDenialEpoch: number;
  recordAndPurgeFamily: (info: LabeledCatalogKeyInfo, err: Error) => void;
  recordSelectorDenial: (cid: string, selectorHash: string, err: Error) => boolean;
  recordHeadDenialIfHead: (info: LabeledCatalogKeyInfo) => boolean;
}): boolean {
  const {
    state,
    headDenials,
    computerDenials,
    query,
    info,
    error,
    existing,
    selectorDenied,
    startedEpoch,
    headBarrierEpoch,
    minDenialEpoch,
    recordAndPurgeFamily,
    recordSelectorDenial,
    recordHeadDenialIfHead,
  } = input;
  if (isComputerLinkDeniedError(error)) {
    deleteLabeledGateState(state, info.gateHash);
    return false;
  }
  const transition = resolveLabeledCatalogErrorTransition({
    info,
    error,
    hadData: query.state.data !== undefined,
    existing,
    selectorDenied,
    existingError: state.errors.get(info.gateHash),
  });
  const { deniedNow, staleContinuation, shouldGate, nextKind, fromHead, err } = transition;
  if (!deniedNow && computerDenials.isDenied(info.computerId)) return false;
  const preDenial =
    (minDenialEpoch > 0 && startedEpoch <= minDenialEpoch) ||
    computerDenials.isQueryPreDenial(info.computerId, query.queryHash);
  if (!deniedNow && preDenial) {
    purgeLabeledCatalogQueryData(query, selectorDenied?.error ?? defaultLabeledCatalogGateError());
    return false;
  }
  if (
    !deniedNow &&
    headBarrierEpoch > 0 &&
    (state.verifiedFetchEpoch.get(query.queryHash) ?? 0) <= headBarrierEpoch
  ) {
    purgeLabeledCatalogQueryData(query, err);
    return false;
  }
  if (!shouldGate) return false;
  recordAndPurgeFamily(info, err);
  if (staleContinuation) {
    state.entries.set(info.gateHash, {
      kind: "retryable",
      retrying: false,
      fromHead: false,
      staleRestart: true,
    });
    return true;
  }
  const selectorChanged =
    nextKind === "denied" &&
    (deniedNow || !selectorDenied) &&
    recordSelectorDenial(info.computerId, info.denialSelectorHash, err);
  // Only a transition into denied (`!selectorDenied`) from a real 403 whose fetch started after
  // the latest release advances/recreates the profile head denial & barrier (#749, #786, #807).
  const headDeniedChanged =
    deniedNow &&
    !selectorDenied &&
    headDenials.isFetchAfterRelease(info.computerId, info.filters.profile, startedEpoch) &&
    recordHeadDenialIfHead(info);
  const nextEntry: LabeledCatalogGateEntry = { kind: nextKind, retrying: false, fromHead };
  if (selectorChanged || headDeniedChanged || !isEqualGateEntry(existing, nextEntry)) {
    state.entries.set(info.gateHash, nextEntry);
    return true;
  }
  return false;
}

/** Processes a labeled catalog query `success` cache event; returns `true` when listeners should emit. */
export function applyLabeledCatalogSuccessEvent(input: {
  queryClient: QueryClient;
  state: LabeledGateState;
  headDenials: LabeledHeadDenialTracker;
  computerDenials: UnlabeledCatalogDenialStore;
  query: Query<unknown, Error, unknown, readonly unknown[]>;
  info: LabeledCatalogKeyInfo;
  action: { manual?: boolean; data: unknown };
  existing: LabeledCatalogGateEntry | undefined;
  selectorDenied: LabeledCatalogDeniedSelectorMeta | undefined;
  startedEpoch: number;
  headDeniedEpoch: number;
  headBarrierEpoch: number;
  minDenialEpoch: number;
  recordAndPurgeFamily: (info: LabeledCatalogKeyInfo, err: Error) => void;
}): boolean {
  const {
    queryClient,
    state,
    computerDenials,
    query,
    info,
    action,
    existing,
    selectorDenied,
    startedEpoch,
    headDeniedEpoch,
    headBarrierEpoch,
    minDenialEpoch,
    recordAndPurgeFamily,
  } = input;
  if (action.manual === true) {
    if (!existing && !selectorDenied && headDeniedEpoch === 0 && headBarrierEpoch === 0) {
      return false;
    }
    purgeLabeledCatalogQueryData(query, state.errors.get(info.gateHash) ?? selectorDenied?.error);
    return false;
  }
  const preDenial =
    (minDenialEpoch > 0 && startedEpoch <= minDenialEpoch) ||
    computerDenials.isQueryPreDenial(info.computerId, query.queryHash);
  if (preDenial) {
    purgeLabeledCatalogQueryData(query, selectorDenied?.error ?? defaultLabeledCatalogGateError());
    return false;
  }
  const prevSettled = state.settledSuccessFetchEpoch.get(query.queryHash) ?? 0;
  if (startedEpoch > prevSettled) {
    state.settledSuccessFetchEpoch.set(query.queryHash, startedEpoch);
  }
  // `#783`: raw 200 cache events NEVER release a head denial or barrier. Consumers run their own
  // source-specific validation and explicitly call `acceptValidatedHead` on success.
  if (isLabeledHeadReadInfo(info)) {
    const alreadyVerifiedAfterBarrier =
      headDeniedEpoch === 0 &&
      !selectorDenied &&
      existing?.kind !== "denied" &&
      headBarrierEpoch > 0 &&
      (state.verifiedFetchEpoch.get(query.queryHash) ?? 0) > headBarrierEpoch;
    if (alreadyVerifiedAfterBarrier) {
      if (startedEpoch > (state.verifiedFetchEpoch.get(query.queryHash) ?? 0)) {
        state.verifiedFetchEpoch.set(query.queryHash, startedEpoch);
      }
      return false;
    }
    const underDenialOrBarrier =
      headDeniedEpoch > 0 ||
      headBarrierEpoch > 0 ||
      Boolean(selectorDenied) ||
      existing?.kind === "denied";
    if (underDenialOrBarrier) {
      return true;
    }
    if (existing?.kind === "retryable") {
      if (info.isMultiPage) {
        const decision = classifyMultiPageSuccess({
          info,
          data: action.data,
          existing,
          selectorDenied,
        });
        if (decision.kind === "invalid_contract") {
          recordAndPurgeFamily(info, decision.err);
          if (!isEqualGateEntry(existing, decision.nextEntry)) {
            state.entries.set(info.gateHash, decision.nextEntry);
            return true;
          }
          return false;
        }
      }
      return clearLabeledGateSelector(state, info.gateHash, info.denialSelectorHash);
    }
    return false;
  }
  const recordVerified = (): boolean => {
    const prevVerified = state.verifiedFetchEpoch.get(query.queryHash) ?? 0;
    if (startedEpoch > prevVerified) {
      state.verifiedFetchEpoch.set(query.queryHash, startedEpoch);
    }
    return (
      headBarrierEpoch > 0 && prevVerified <= headBarrierEpoch && startedEpoch > headBarrierEpoch
    );
  };
  if (info.isMultiPage) {
    const decision = classifyMultiPageSuccess({
      info,
      data: action.data,
      existing,
      selectorDenied,
    });
    if (decision.kind === "purge_continuation") {
      purgeLabeledCatalogQueryData(query, state.errors.get(info.gateHash) ?? selectorDenied?.error);
      return false;
    }
    if (decision.kind === "invalid_contract") {
      recordAndPurgeFamily(info, decision.err);
      if (decision.nextEntry.kind === "denied") {
        purgeLabeledDeniedSelector(
          queryClient,
          state,
          info.computerId,
          info.denialSelectorHash,
          decision.err
        );
      }
      if (!isEqualGateEntry(existing, decision.nextEntry)) {
        state.entries.set(info.gateHash, decision.nextEntry);
        return true;
      }
      return false;
    }
    if (decision.kind === "ignore_continuation") {
      return recordVerified();
    }
  }
  const clearedBarrier = recordVerified();
  if (!existing && !selectorDenied) {
    return clearedBarrier;
  }
  return clearLabeledGateSelector(state, info.gateHash, info.denialSelectorHash) || clearedBarrier;
}

/** Commits consumer-validated head acceptance, clearing active denial while keeping the barrier (`#776/#783`). */
export function applyValidatedHeadAcceptance(input: {
  state: LabeledGateState;
  headDenials: LabeledHeadDenialTracker;
  computerDenials: UnlabeledCatalogDenialStore;
  target: LabeledHeadAcceptanceTarget;
  info: LabeledCatalogKeyInfo | null;
  nextReleaseEpoch: () => number;
}): boolean {
  const { state, headDenials, computerDenials, target, info, nextReleaseEpoch } = input;
  const { computerId, profileId, filters, queryHash } = target;
  if (computerDenials.isDenied(computerId)) return false;
  const effectiveProfile = filters.all_profiles ? undefined : (profileId ?? filters.profile);
  const targetHash = resolveHeadQueryHash(filters, computerId, queryHash);
  const settledEpoch = state.settledSuccessFetchEpoch.get(targetHash) ?? 0;
  if (settledEpoch === 0) return false;
  const selectorEpoch = info ? (state.lastDenialEpoch.get(info.denialSelectorHash) ?? 0) : 0;
  const requiredEpoch = Math.max(
    headDenials.getDeniedEpoch(computerId, effectiveProfile),
    headDenials.getBarrierEpoch(computerId, effectiveProfile),
    selectorEpoch
  );
  if (settledEpoch <= requiredEpoch) return false;
  const prevVerified = state.verifiedFetchEpoch.get(targetHash) ?? 0;
  const barrier = headDenials.getBarrierEpoch(computerId, effectiveProfile);
  if (settledEpoch > prevVerified) {
    state.verifiedFetchEpoch.set(targetHash, settledEpoch);
  }
  const clearedBarrier = barrier > 0 && prevVerified <= barrier && settledEpoch > barrier;
  const clearedHead = headDenials.isDenied(computerId, effectiveProfile)
    ? headDenials.clear(computerId, effectiveProfile, nextReleaseEpoch())
    : false;
  const clearedSelector = info
    ? clearLabeledGateSelector(state, info.gateHash, info.denialSelectorHash)
    : false;
  return clearedHead || clearedBarrier || clearedSelector;
}
