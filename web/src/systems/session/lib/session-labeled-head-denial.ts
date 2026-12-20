import { type Locale, getLocale } from "@compozy/i18n";
import { hashKey, type Query, type QueryClient } from "@tanstack/react-query";

import { LOCAL_COMPUTER_ID, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";

import type { SessionListFilters } from "../types";
import { sessionCatalogPageQueryOptions } from "./session-catalog-options";
import {
  cancelLabeledCatalogQueryWithoutRevert,
  classifyLabeledCatalogKey,
  isLabeledCatalogDeniedError,
  isLabeledCatalogQuery,
  purgeLabeledCatalogQueryData,
  type LabeledCatalogDeniedSelectorMeta,
  type LabeledCatalogKeyInfo,
} from "./session-labeled-catalog-gate-keys";
import { isComputerLinkDeniedError } from "./session-unlabeled-catalog-denial";

export type LabeledHeadGateDecision = "denied" | "awaiting_read" | "validate_candidate" | "ok";

export interface LabeledHeadAcceptanceTarget {
  computerId: ComputerId;
  profileId: string | undefined;
  filters: SessionListFilters;
  queryHash?: string;
}

/** Explicit TanStack Query `meta` tag marking the `#785` head readers that can validate & accept heads (`#828`). */
export const LABELED_HEAD_QUERY_META = {
  labeledHeadReader: true,
} as const;

export const LABELED_HEAD_BARRIER_RECOVERY_QUERY_OPTIONS = {
  staleTime: 0,
  refetchOnMount: "always" as const,
} as const;

export function isLabeledHeadQuery(query: { meta?: Record<string, unknown> } | undefined): boolean {
  return query?.meta?.labeledHeadReader === true;
}

/**
 * Query option overrides for explicit `#785` grouped head readers: always stamps
 * `LABELED_HEAD_QUERY_META` (`#828`) and forces a fresh recovery fetch on mount while denied or
 * barrier-blocked (`#759`, `#776`, `#784`).
 */
export function labeledHeadRecoveryQueryOptions(needsRecovery: boolean) {
  return needsRecovery
    ? { meta: LABELED_HEAD_QUERY_META, ...LABELED_HEAD_BARRIER_RECOVERY_QUERY_OPTIONS }
    : { meta: LABELED_HEAD_QUERY_META };
}

export function labeledHeadDenialKey(computerId: ComputerId, profileId: string): string {
  return `${normalizeComputerId(computerId)}\u0000${profileId.trim()}`;
}

/**
 * Bounded per-`(computer, profile)` tracker for `403` denials on explicit labeled head readers
 * (`#714`, `#721`, `#749`, `#776`, `#783`, `#786`, `#807`, `#825`, `#828`, `#838`).
 */
export class LabeledHeadDenialTracker {
  private readonly deniedEpoch = new Map<string, number>();
  /**
   * Persistent per-`(computer, profile)` reset epoch (`#776`, `#825`): retained across denial
   * release to drop late pre-reset `200`s and require each head reader to validate a post-reset `200`.
   */
  private readonly barrierEpoch = new Map<string, number>();
  /** Wall-clock timestamp (`Date.now()`) of the latest denial transition per `(computer, profile)` (`#842`). */
  private readonly barrierTimeMs = new Map<string, number>();
  /**
   * Latest release epoch stamped with the fetch-start epoch of the accepted head (`#807`, `#838-(1)`).
   */
  private readonly releasedEpoch = new Map<string, number>();

  recordDenied(
    computerId: ComputerId,
    profileId: string | undefined,
    epoch: number,
    nowMs = Date.now()
  ): boolean {
    const trimmed = profileId?.trim();
    if (!trimmed) return false;
    const key = labeledHeadDenialKey(computerId, trimmed);
    const prev = this.deniedEpoch.get(key);
    this.deniedEpoch.set(key, epoch);
    this.barrierEpoch.set(key, Math.max(this.barrierEpoch.get(key) ?? 0, epoch));
    this.barrierTimeMs.set(key, Math.max(this.barrierTimeMs.get(key) ?? 0, nowMs));
    return prev === undefined;
  }

  getDeniedEpoch(computerId: ComputerId, profileId: string | undefined): number {
    const trimmed = profileId?.trim();
    if (!trimmed) return 0;
    return this.deniedEpoch.get(labeledHeadDenialKey(computerId, trimmed)) ?? 0;
  }

  getBarrierEpoch(computerId: ComputerId, profileId: string | undefined): number {
    const trimmed = profileId?.trim();
    if (!trimmed) return 0;
    return this.barrierEpoch.get(labeledHeadDenialKey(computerId, trimmed)) ?? 0;
  }

  getBarrierTimeMs(computerId: ComputerId, profileId: string | undefined): number {
    const trimmed = profileId?.trim();
    if (!trimmed) return 0;
    return this.barrierTimeMs.get(labeledHeadDenialKey(computerId, trimmed)) ?? 0;
  }

  getReleasedEpoch(computerId: ComputerId, profileId: string | undefined): number {
    const trimmed = profileId?.trim();
    if (!trimmed) return 0;
    return this.releasedEpoch.get(labeledHeadDenialKey(computerId, trimmed)) ?? 0;
  }

  isFetchAfterRelease(
    computerId: ComputerId,
    profileId: string | undefined,
    startedEpoch: number
  ): boolean {
    const released = this.getReleasedEpoch(computerId, profileId);
    return released === 0 || startedEpoch > released;
  }

  getBarrierEpochForFilters(computerId: ComputerId, filters: SessionListFilters): number {
    if (filters.all_profiles) return 0;
    return this.getBarrierEpoch(computerId, filters.profile);
  }

  getBarrierEpochForLabeledInfo(info: LabeledCatalogKeyInfo): number {
    return this.getBarrierEpochForFilters(info.computerId, info.filters);
  }

  getDeniedEpochForInfo(
    info: LabeledCatalogKeyInfo,
    query?: { meta?: Record<string, unknown> }
  ): number {
    if (!info.isHead || info.filters.all_profiles) return 0;
    if (query !== undefined && !isLabeledHeadQuery(query)) return 0;
    return this.getDeniedEpoch(info.computerId, info.filters.profile);
  }

  isDenied(computerId: ComputerId, profileId: string | undefined): boolean {
    return this.getDeniedEpoch(computerId, profileId) > 0;
  }

  isDeniedForInfo(
    info: LabeledCatalogKeyInfo,
    query?: { meta?: Record<string, unknown> }
  ): boolean {
    return this.getDeniedEpochForInfo(info, query) > 0;
  }

  clear(computerId: ComputerId, profileId: string | undefined, releaseEpoch?: number): boolean {
    const trimmed = profileId?.trim();
    if (!trimmed) return false;
    const key = labeledHeadDenialKey(computerId, trimmed);
    const deleted = this.deniedEpoch.delete(key);
    if (releaseEpoch !== undefined) {
      this.releasedEpoch.set(key, Math.max(this.releasedEpoch.get(key) ?? 0, releaseEpoch));
    }
    return deleted;
  }

  get size(): number {
    return this.deniedEpoch.size;
  }

  get barrierSize(): number {
    return this.barrierEpoch.size;
  }
}

export function isOfflineHeadDenied(
  tracker: LabeledHeadDenialTracker,
  filters: SessionListFilters,
  computerId: ComputerId = LOCAL_COMPUTER_ID
): boolean {
  if (filters.all_profiles) return false;
  return tracker.isDenied(computerId, filters.profile);
}

export function resolveHeadQueryHash(
  filters: SessionListFilters,
  computerId: ComputerId,
  queryHash?: string
): string {
  return (
    queryHash ?? hashKey(sessionCatalogPageQueryOptions(filters, undefined, computerId).queryKey)
  );
}

function matchesProfileLabeledResetTarget(
  query: Query,
  normalizedComputer: string,
  targetProfile: string,
  triggeringQueryHash: string
): boolean {
  if (query.queryHash === triggeringQueryHash) return false;
  const key = query.queryKey;
  if (
    key.length < 7 ||
    key[0] !== "computer" ||
    typeof key[1] !== "string" ||
    key[2] !== "sessions" ||
    key[3] !== "list" ||
    (key[5] !== "page" && key[5] !== "board" && key[5] !== "facets")
  ) {
    return false;
  }
  if (normalizeComputerId(key[1]) !== normalizedComputer) return false;
  const filters = key[6];
  if (!filters || typeof filters !== "object") return false;
  const typed = filters as SessionListFilters;
  if (!isLabeledCatalogQuery(typed)) return false;
  const queryProfile = typed.profile?.trim() ?? "";
  if (targetProfile) {
    if (queryProfile !== targetProfile && !typed.all_profiles) return false;
  } else if (queryProfile !== "") {
    return false;
  }
  return true;
}

/**
 * `#825` Rule 1 + `#835` Rule 1 + `#849`: on transition into head denial for `(computer, profile)`,
 * cancels (with `revert: false` so unmount/cancel never restores pre-denial data) and physically
 * resets EVERY label-constrained query of that `(computer, profile)` — including already-denied
 * selectors (which retain their logical denial in the gate, never in query data) — without touching
 * unlabeled queries (`#823`). Clears stale pre-denial retryable gate state (`#820`).
 */
export function resetProfileLabeledQueries(
  input: {
    queryClient: QueryClient;
    computerId: ComputerId;
    profileId: string | undefined;
    triggeringQueryHash: string;
    deniedSelectors: ReadonlyMap<string, LabeledCatalogDeniedSelectorMeta>;
    pendingTimers?: Set<ReturnType<typeof setTimeout>>;
    onResetQuery?: (info: LabeledCatalogKeyInfo) => void;
  },
  locale: Locale = getLocale()
): number {
  const {
    queryClient,
    computerId,
    profileId,
    triggeringQueryHash,
    deniedSelectors,
    pendingTimers,
    onResetQuery,
  } = input;
  const normalizedComputer = normalizeComputerId(computerId);
  const targetProfile = profileId?.trim() ?? "";
  const matching = queryClient.getQueryCache().findAll({
    predicate: q =>
      matchesProfileLabeledResetTarget(q, normalizedComputer, targetProfile, triggeringQueryHash),
  });
  if (matching.length === 0) return 0;
  const cache = queryClient.getQueryCache();
  const refetchHashes = new Set<string>();
  for (const query of matching) {
    const info = classifyLabeledCatalogKey(query.queryKey);
    if (info) onResetQuery?.(info);
    const denied = info && deniedSelectors.get(info.denialSelectorHash);
    cancelLabeledCatalogQueryWithoutRevert(query);
    if (query.getObserversCount() === 0) {
      // reset() destroys the GC timer. No observer will restart it here.
      cache.remove(query);
    } else if (denied) {
      purgeLabeledCatalogQueryData(query, denied.error, locale);
    } else {
      refetchHashes.add(query.queryHash);
      query.reset();
    }
  }
  // Defer active-query refetch by one turn so React commits the head-denial render first:
  // child reads gated on the denied head disable/unmount (`isActive() === false`) with zero
  // spurious fetches, while independent active surfaces (Window B `#835`, Pinned/Board `#822`,
  // partitions `#828`) refetch automatically at an epoch strictly after the recorded denial.
  if (refetchHashes.size > 0) {
    const handle = setTimeout(() => {
      if (pendingTimers) {
        if (!pendingTimers.has(handle)) return;
        pendingTimers.delete(handle);
      }
      void queryClient.refetchQueries({
        type: "active",
        predicate: q =>
          refetchHashes.has(q.queryHash) &&
          q.state.status === "pending" &&
          q.state.fetchStatus === "idle",
      });
    }, 0);
    pendingTimers?.add(handle);
  }
  return matching.length;
}

/**
 * Evaluates a head read against profile head denial, persistent head-403 reset epoch, and selector
 * denial (`#759`, `#776`, `#783`, `#785`, `#824`, `#825`).
 */
export function evaluateLabeledHeadRead(input: {
  tracker: LabeledHeadDenialTracker;
  verifiedFetchEpoch: ReadonlyMap<string, number>;
  settledSuccessFetchEpoch: ReadonlyMap<string, number>;
  filters: SessionListFilters;
  computerId: ComputerId;
  profileId: string | undefined;
  linkDenied: boolean;
  selectorDenied: boolean;
  selectorLastDenialEpoch: number;
  queryClient: QueryClient;
  queryHash?: string;
}): LabeledHeadGateDecision {
  const {
    tracker,
    verifiedFetchEpoch,
    settledSuccessFetchEpoch,
    filters,
    computerId,
    profileId,
    linkDenied,
    selectorDenied,
    selectorLastDenialEpoch,
    queryHash,
  } = input;
  if (linkDenied) return "denied";
  const effectiveProfile = filters.all_profiles ? undefined : (profileId ?? filters.profile);
  const targetHash = resolveHeadQueryHash(filters, computerId, queryHash);
  const deniedEpoch = tracker.getDeniedEpoch(computerId, effectiveProfile);
  const barrierEpoch = tracker.getBarrierEpoch(computerId, effectiveProfile);
  const requiredEpoch = Math.max(deniedEpoch, barrierEpoch, selectorLastDenialEpoch);
  const verifiedEpoch = verifiedFetchEpoch.get(targetHash) ?? 0;
  const blockedByBarrier = barrierEpoch > 0 && verifiedEpoch <= barrierEpoch;
  if (deniedEpoch === 0 && !selectorDenied) {
    if (!blockedByBarrier) return "ok";
    // The barrier still suppresses placeholders and stale offline rows. An
    // empty head after recovery has no access verdict of its own yet.
    if (input.queryClient.getQueryCache().get(targetHash)?.state.data === undefined) {
      return "awaiting_read";
    }
  }
  const settledEpoch = settledSuccessFetchEpoch.get(targetHash) ?? 0;
  if (settledEpoch > requiredEpoch) {
    return "validate_candidate";
  }
  return "denied";
}

export function resolveLabeledHeadKeyInfo(
  queryClient: QueryClient,
  filters: SessionListFilters,
  computerId: ComputerId,
  queryHash?: string
): LabeledCatalogKeyInfo | null {
  if (queryHash) {
    // `#831-(1)`: O(1) QueryCache hash lookup instead of scanning all queries per render.
    const found = queryClient.getQueryCache().get(queryHash);
    if (found) return classifyLabeledCatalogKey(found.queryKey);
  }
  return isLabeledCatalogQuery(filters)
    ? classifyLabeledCatalogKey(
        sessionCatalogPageQueryOptions(filters, undefined, computerId).queryKey
      )
    : null;
}

/** Evaluates a head read directly against `LabeledGateState` and `LabeledHeadDenialTracker`. */
export function evaluateStoreHeadRead(input: {
  queryClient: QueryClient;
  tracker: LabeledHeadDenialTracker;
  entries: ReadonlyMap<string, { kind: string }>;
  deniedSelectors: ReadonlyMap<string, unknown>;
  lastDenialEpoch: ReadonlyMap<string, number>;
  verifiedFetchEpoch: ReadonlyMap<string, number>;
  settledSuccessFetchEpoch: ReadonlyMap<string, number>;
  linkDenied: boolean;
  filters: SessionListFilters;
  computerId: ComputerId;
  profileId: string | undefined;
  queryHash?: string;
}): LabeledHeadGateDecision {
  const info = resolveLabeledHeadKeyInfo(
    input.queryClient,
    input.filters,
    input.computerId,
    input.queryHash
  );
  const selectorDenied =
    info !== null &&
    (input.deniedSelectors.has(info.denialSelectorHash) ||
      input.entries.get(info.gateHash)?.kind === "denied");
  const selectorLastDenialEpoch = info
    ? (input.lastDenialEpoch.get(info.denialSelectorHash) ?? 0)
    : 0;
  return evaluateLabeledHeadRead({
    queryClient: input.queryClient,
    tracker: input.tracker,
    verifiedFetchEpoch: input.verifiedFetchEpoch,
    settledSuccessFetchEpoch: input.settledSuccessFetchEpoch,
    filters: input.filters,
    computerId: input.computerId,
    profileId: input.profileId,
    linkDenied: input.linkDenied,
    selectorDenied,
    selectorLastDenialEpoch,
    queryHash: input.queryHash,
  });
}

/** Seeds denied `(computer, profile)` explicit head reads already present in `queryClient` at store creation. */
export function seedPreexistingDeniedHeads(
  queryClient: QueryClient,
  onDeniedHead: (computerId: ComputerId, profileId: string | undefined) => void
): void {
  for (const query of queryClient.getQueryCache().getAll()) {
    const info = classifyLabeledCatalogKey(query.queryKey);
    if (
      info &&
      query.state.status === "error" &&
      isLabeledHeadQuery(query) &&
      !isComputerLinkDeniedError(query.state.error) &&
      isLabeledCatalogDeniedError(query.state.error)
    ) {
      onDeniedHead(info.computerId, info.filters.profile);
    }
  }
}
