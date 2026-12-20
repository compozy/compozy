import { type Locale, getLocale } from "@compozy/i18n";
import type { Query, QueryCacheNotifyEvent, QueryClient } from "@tanstack/react-query";

import {
  classifyLabeledCatalogKey,
  defaultLabeledCatalogGateError,
  isEqualGateEntry,
  purgeLabeledCatalogQueryData,
  resetStaleLabeledQuery,
  resolveLabeledCatalogErrorTransition,
  type LabeledCatalogDeniedSelectorMeta,
  type LabeledCatalogGateEntry,
  type LabeledCatalogKeyInfo,
} from "./session-labeled-catalog-gate-keys";
import {
  classifyMultiPageSuccess,
  clearLabeledGateSelector,
  deleteLabeledGateState,
  pruneRemovedLabeledQueryState,
  purgeLabeledDeniedSelector,
  trackLabeledQueryHash,
  type LabeledGateState,
} from "./session-labeled-catalog-gate-transitions";
import {
  isLabeledHeadQuery,
  resolveHeadQueryHash,
  type LabeledHeadAcceptanceTarget,
  type LabeledHeadDenialTracker,
} from "./session-labeled-head-denial";
import {
  isComputerLinkDeniedError,
  type UnlabeledCatalogDenialStore,
} from "./session-unlabeled-catalog-denial";

/** Processes a labeled catalog query `error` cache event; returns `true` when listeners should emit. */
export function applyLabeledCatalogErrorEvent(
  input: {
    state: LabeledGateState;
    headDenials: LabeledHeadDenialTracker;
    computerDenials: UnlabeledCatalogDenialStore;
    query: Query<unknown, Error, unknown, readonly unknown[]>;
    info: LabeledCatalogKeyInfo;
    error: unknown;
    existing: LabeledCatalogGateEntry | undefined;
    selectorDenied: LabeledCatalogDeniedSelectorMeta | undefined;
    startedEpoch: number;
    minDenialEpoch: number;
    recordAndPurgeFamily: (info: LabeledCatalogKeyInfo, err: Error) => void;
    recordSelectorDenial: (cid: string, selectorHash: string, err: Error) => boolean;
    recordHeadDenialIfHead: (
      info: LabeledCatalogKeyInfo,
      query: Query<unknown, Error, unknown, readonly unknown[]>
    ) => boolean;
  },
  locale: Locale = getLocale()
): boolean {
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
    minDenialEpoch,
    recordAndPurgeFamily,
    recordSelectorDenial,
    recordHeadDenialIfHead,
  } = input;
  if (isComputerLinkDeniedError(error)) {
    if (!computerDenials.isDenied(info.computerId)) {
      computerDenials.recordDenied(info.computerId, error);
    }
    return deleteLabeledGateState(state, info.gateHash);
  }
  const { err, deniedNow, staleContinuation, shouldGate, nextKind, fromHead } =
    resolveLabeledCatalogErrorTransition(
      {
        info,
        error,
        hadData: query.state.data !== undefined,
        existing,
        selectorDenied,
        existingError: state.errors.get(info.gateHash),
      },
      locale
    );
  const preDenial =
    (minDenialEpoch > 0 && startedEpoch <= minDenialEpoch) ||
    computerDenials.isQueryPreDenial(info.computerId, query.queryHash);
  if (!deniedNow && preDenial) {
    purgeLabeledCatalogQueryData(
      query,
      selectorDenied?.error ?? defaultLabeledCatalogGateError(locale),
      locale
    );
    return false;
  }
  if (!shouldGate) return false;
  if (selectorDenied && nextKind === "denied") {
    // Siblings already lost their old data on the first denial. Their pending
    // responses can now establish recovery, even if this read failed again.
    if (deniedNow && info.isMultiPage && !info.isHead) {
      // A denied continuation still invalidates its own pagination chain.
      recordAndPurgeFamily(info, err);
    } else {
      purgeLabeledCatalogQueryData(query, selectorDenied.error, locale);
    }
    return false;
  }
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
  // `#787/#807/#825/#828/#838-(2)`: record profile head denial and run the `#825` cancel+reset
  // ONLY when `(computer, profile)` transitions from NOT denied to denied on an explicit `#785`
  // head reader's post-release 403.
  const wasProfileDenied = headDenials.isDenied(info.computerId, info.filters.profile);
  const headDeniedChanged =
    deniedNow &&
    !selectorDenied &&
    !wasProfileDenied &&
    isLabeledHeadQuery(query) &&
    headDenials.isFetchAfterRelease(info.computerId, info.filters.profile, startedEpoch) &&
    recordHeadDenialIfHead(info, query);
  const nextEntry: LabeledCatalogGateEntry = { kind: nextKind, retrying: false, fromHead };
  if (selectorChanged || headDeniedChanged || !isEqualGateEntry(existing, nextEntry)) {
    state.entries.set(info.gateHash, nextEntry);
    return true;
  }
  return false;
}

/** Processes a labeled catalog query `success` cache event; returns `true` when listeners should emit. */
export function applyLabeledCatalogSuccessEvent(
  input: {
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
  },
  locale: Locale = getLocale()
): boolean {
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
    // `#853-(5)`: never drop optimistic `setQueryData` writes (e.g. pinned reorder) after recovery;
    // only block manual writes while the query/profile/computer is actively gated or denied.
    if (
      !existing &&
      !selectorDenied &&
      headDeniedEpoch === 0 &&
      !computerDenials.isDenied(info.computerId)
    ) {
      return false;
    }
    purgeLabeledCatalogQueryData(
      query,
      state.errors.get(info.gateHash) ?? selectorDenied?.error,
      locale
    );
    return false;
  }
  // `#825` Rule 2: drop any late `200` whose fetch started before the latest denial/reset epoch.
  const preDenial =
    (minDenialEpoch > 0 && startedEpoch <= minDenialEpoch) ||
    computerDenials.isQueryPreDenial(info.computerId, query.queryHash);
  if (preDenial) {
    if (
      selectorDenied ||
      existing?.kind === "denied" ||
      computerDenials.isDenied(info.computerId)
    ) {
      purgeLabeledCatalogQueryData(
        query,
        selectorDenied?.error ?? defaultLabeledCatalogGateError(locale),
        locale
      );
    } else {
      resetStaleLabeledQuery(queryClient, query);
    }
    return false;
  }
  const prevSettled = state.settledSuccessFetchEpoch.get(query.queryHash) ?? 0;
  if (startedEpoch > prevSettled) {
    state.settledSuccessFetchEpoch.set(query.queryHash, startedEpoch);
  }
  // `#783/#828`: raw `200` cache events on explicit head readers NEVER release a head denial or
  // barrier. Consumers run their own source-specific validation and call `acceptValidatedHead`.
  if (isLabeledHeadQuery(query)) {
    const alreadyVerifiedAfterBarrier =
      headDeniedEpoch === 0 &&
      !selectorDenied &&
      existing === undefined &&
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
        const decision = classifyMultiPageSuccess(
          {
            info,
            data: action.data,
            existing,
            selectorDenied,
          },
          locale
        );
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
  if (info.isMultiPage) {
    const decision = classifyMultiPageSuccess(
      {
        info,
        data: action.data,
        existing,
        selectorDenied,
      },
      locale
    );
    if (decision.kind === "purge_continuation") {
      purgeLabeledCatalogQueryData(
        query,
        state.errors.get(info.gateHash) ?? selectorDenied?.error,
        locale
      );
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
          decision.err,
          locale
        );
      }
      if (!isEqualGateEntry(existing, decision.nextEntry)) {
        state.entries.set(info.gateHash, decision.nextEntry);
        return true;
      }
      return false;
    }
    if (decision.kind === "ignore_continuation") {
      return false;
    }
  }
  if (!existing && !selectorDenied) {
    return false;
  }
  return clearLabeledGateSelector(state, info.gateHash, info.denialSelectorHash);
}

/** Commits consumer-validated head acceptance, stamping release with accepted fetch start (`#783`, `#838-(1)`). */
export function applyValidatedHeadAcceptance(input: {
  state: LabeledGateState;
  headDenials: LabeledHeadDenialTracker;
  computerDenials: UnlabeledCatalogDenialStore;
  target: LabeledHeadAcceptanceTarget;
  info: LabeledCatalogKeyInfo | null;
}): boolean {
  const { state, headDenials, computerDenials, target, info } = input;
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
  // `#838-(1)`: stamp release with the fetch-start epoch of the accepted head, not accept time.
  const clearedHead = headDenials.isDenied(computerId, effectiveProfile)
    ? headDenials.clear(computerId, effectiveProfile, settledEpoch)
    : false;
  const clearedSelector = info
    ? clearLabeledGateSelector(state, info.gateHash, info.denialSelectorHash)
    : false;
  return clearedHead || clearedBarrier || clearedSelector;
}

/** Dispatches a single TanStack QueryCache event against `LabeledGateState`; returns `true` to emit. */
export function dispatchLabeledCatalogCacheEvent(
  input: {
    event: QueryCacheNotifyEvent;
    queryClient: QueryClient;
    state: LabeledGateState;
    headDenials: LabeledHeadDenialTracker;
    computerDenials: UnlabeledCatalogDenialStore;
    nextEventEpoch: () => number;
    recordAndPurgeFamily: (info: LabeledCatalogKeyInfo, err: Error) => void;
    recordSelectorDenial: (cid: string, selectorHash: string, err: Error) => boolean;
    recordHeadDenialIfHead: (
      info: LabeledCatalogKeyInfo,
      query: Query<unknown, Error, unknown, readonly unknown[]>
    ) => boolean;
  },
  locale: Locale = getLocale()
): boolean {
  const {
    event,
    queryClient,
    state,
    headDenials,
    computerDenials,
    nextEventEpoch,
    recordAndPurgeFamily,
    recordSelectorDenial,
    recordHeadDenialIfHead,
  } = input;
  if (event.type === "removed") {
    pruneRemovedLabeledQueryState(event.query, state);
    return false;
  }
  if (event.type === "added") {
    const added = classifyLabeledCatalogKey(event.query.queryKey);
    if (added) trackLabeledQueryHash(state, event.query.queryHash, added);
    return false;
  }
  if (event.type !== "updated") return false;
  const info = classifyLabeledCatalogKey(event.query.queryKey);
  if (!info) {
    // `#842`: track fetch-start epochs for unlabeled catalog `page`/`board` queries too (without
    // resetting or emitting, preserving `#823`) so offline labeled aggregation excludes pre-denial
    // unlabeled `include_labels=true` copies deterministically.
    const key = event.query.queryKey;
    const isUnlabeledCatalogPage =
      key.length >= 7 &&
      key[0] === "computer" &&
      key[2] === "sessions" &&
      key[3] === "list" &&
      (key[5] === "page" || key[5] === "board");
    if (isUnlabeledCatalogPage) {
      if (event.action.type === "fetch") {
        state.activeFetchEpoch.set(event.query.queryHash, nextEventEpoch());
      } else if (event.action.type === "success" && event.action.manual !== true) {
        const hash = event.query.queryHash;
        // An append retains older pages. Only a full fetch can advance the
        // entire infinite list past a profile barrier. Zero means unknown age.
        if (event.query.state.fetchMeta?.fetchMore) {
          if (!state.settledSuccessFetchEpoch.has(hash))
            state.settledSuccessFetchEpoch.set(hash, 0);
          return false;
        }
        const started = state.activeFetchEpoch.get(hash) ?? 0;
        if (started > (state.settledSuccessFetchEpoch.get(hash) ?? 0)) {
          state.settledSuccessFetchEpoch.set(event.query.queryHash, started);
        }
      }
    }
    return false;
  }
  trackLabeledQueryHash(state, event.query.queryHash, info);
  if (event.action.type === "fetch") {
    const epoch = nextEventEpoch();
    state.activeFetchEpoch.set(event.query.queryHash, epoch);
    if (
      info.isHead &&
      (state.entries.has(info.gateHash) ||
        state.deniedSelectors.has(info.denialSelectorHash) ||
        state.lastDenialEpoch.has(info.denialSelectorHash) ||
        headDenials.isDeniedForInfo(info, event.query) ||
        headDenials.getBarrierEpochForLabeledInfo(info) > 0)
    ) {
      state.lastHeadFetchEpoch.set(info.gateHash, epoch);
    }
    return false;
  }
  const existing = state.entries.get(info.gateHash);
  const selectorDenied = state.deniedSelectors.get(info.denialSelectorHash);
  const startedEpoch = state.activeFetchEpoch.get(event.query.queryHash) ?? 0;
  const headDeniedEpoch = headDenials.getDeniedEpochForInfo(info, event.query);
  const headBarrierEpoch = headDenials.getBarrierEpochForLabeledInfo(info);
  const minDenialEpoch = Math.max(
    state.lastDenialEpoch.get(info.denialSelectorHash) ?? 0,
    headDeniedEpoch,
    headBarrierEpoch
  );
  if (event.action.type === "setState") {
    // `#859-(2)` revert backstop: if a `cancel({ revert: true })` (from any caller, e.g. pinned
    // reorder or folder mutation) ever restores pre-purge data via `query.setState`, clear it at once.
    const restoredData = event.query.state.data;
    if (restoredData === undefined) {
      state.currentData.delete(event.query);
    } else {
      const purgeTimeMs = Math.max(
        state.lastPurgeTimeMs.get(info.denialSelectorHash) ?? 0,
        state.lastFamilyPurgeTimeMs.get(info.gateHash) ?? 0,
        info.filters.all_profiles
          ? 0
          : headDenials.getBarrierTimeMs(info.computerId, info.filters.profile)
      );
      const updated = event.query.state.dataUpdatedAt;
      const restored =
        updated < purgeTimeMs ||
        (updated === purgeTimeMs && state.currentData.get(event.query) !== restoredData);
      if (purgeTimeMs > 0 && restored) {
        if (
          selectorDenied ||
          existing?.kind === "denied" ||
          computerDenials.isDenied(info.computerId)
        ) {
          purgeLabeledCatalogQueryData(
            event.query,
            state.errors.get(info.gateHash) ??
              selectorDenied?.error ??
              defaultLabeledCatalogGateError(locale),
            locale
          );
        } else {
          resetStaleLabeledQuery(queryClient, event.query);
        }
      }
    }
    return false;
  }
  if (event.action.type === "error") {
    return applyLabeledCatalogErrorEvent(
      {
        state,
        headDenials,
        computerDenials,
        query: event.query,
        info,
        error: event.action.error,
        existing,
        selectorDenied,
        startedEpoch,
        minDenialEpoch,
        recordAndPurgeFamily,
        recordSelectorDenial,
        recordHeadDenialIfHead,
      },
      locale
    );
  }
  if (event.action.type === "success") {
    state.currentData.set(event.query, event.query.state.data);
    return applyLabeledCatalogSuccessEvent(
      {
        queryClient,
        state,
        headDenials,
        computerDenials,
        query: event.query,
        info,
        action: event.action,
        existing,
        selectorDenied,
        startedEpoch,
        headDeniedEpoch,
        headBarrierEpoch,
        minDenialEpoch,
        recordAndPurgeFamily,
      },
      locale
    );
  }
  return false;
}
