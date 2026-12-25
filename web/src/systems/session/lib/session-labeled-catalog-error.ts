import { type Locale } from "@compozy/i18n";
import type { Query } from "@tanstack/react-query";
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
  deleteLabeledGateState,
  type LabeledGateState,
} from "./session-labeled-catalog-gate-transitions";
import { isLabeledHeadQuery, type LabeledHeadDenialTracker } from "./session-labeled-head-denial";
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
  locale: Locale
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
