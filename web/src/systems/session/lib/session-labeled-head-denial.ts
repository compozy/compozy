import { hashKey, type QueryClient } from "@tanstack/react-query";

import { LOCAL_COMPUTER_ID, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";

import type { SessionListFilters } from "../types";
import { sessionCatalogOptions, sessionCatalogPageQueryOptions } from "./session-catalog-options";
import {
  classifyLabeledCatalogKey,
  isLabeledCatalogDeniedError,
  isLabeledCatalogQuery,
  type LabeledCatalogKeyInfo,
} from "./session-labeled-catalog-gate-keys";
import { normalizeSessionListFilters } from "./session-list-query";
import { isComputerLinkDeniedError } from "./session-unlabeled-catalog-denial";

export type LabeledHeadGateDecision = "denied" | "validate_candidate" | "ok";

export interface LabeledHeadAcceptanceTarget {
  computerId: ComputerId;
  profileId: string | undefined;
  filters: SessionListFilters;
  queryHash?: string;
}

export const LABELED_HEAD_BARRIER_RECOVERY_QUERY_OPTIONS = {
  staleTime: 0,
  refetchOnMount: "always" as const,
} as const;

/**
 * Query option overrides for grouped `limit: 1` head queries: forces a fresh recovery fetch on
 * mount while the profile or selector is head-denied or barrier-blocked so a pre-denial cached
 * 200 within `staleTime` cannot stall recovery (`#759`, `#776`, `#784`).
 */
export function labeledHeadRecoveryQueryOptions(needsRecovery: boolean) {
  return needsRecovery ? LABELED_HEAD_BARRIER_RECOVERY_QUERY_OPTIONS : {};
}

/**
 * Bounded per-`(computer, profile)` tracker for `403` denials on labeled head reads (`limit === 1`)
 * across Together List label sections, Separate List label sections, Kanban Label columns, and
 * Kanban Status label swimlanes (`#714`, `#721`, `#749`, `#776`, `#783`, `#786`, `#807`).
 */
export function isLabeledHeadFilters(filters: SessionListFilters): boolean {
  return (
    filters.limit === 1 &&
    !filters.all_profiles &&
    typeof filters.profile === "string" &&
    filters.profile.trim() !== ""
  );
}

export function isLabeledHeadReadInfo(info: LabeledCatalogKeyInfo): boolean {
  return info.isHead && isLabeledHeadFilters(info.filters);
}

export function labeledHeadDenialKey(computerId: ComputerId, profileId: string): string {
  return `${normalizeComputerId(computerId)}\u0000${profileId.trim()}`;
}

export class LabeledHeadDenialTracker {
  private readonly deniedEpoch = new Map<string, number>();
  /**
   * Persistent per-`(computer, profile)` barrier recording the latest head-403 epoch (`#776/#777`).
   * Releasing the active denial (`clear`) deletes `deniedEpoch` but keeps `barrierEpoch` so
   * pre-barrier cached or in-flight reads on other selectors still require their own post-barrier 200.
   */
  private readonly barrierEpoch = new Map<string, number>();
  /**
   * Latest release epoch per `(computer, profile)` (`#807-(1)`): mirror of `barrierEpoch` so a
   * stale 403 whose fetch started before the latest release cannot re-record a profile denial.
   */
  private readonly releasedEpoch = new Map<string, number>();

  recordDenied(computerId: ComputerId, profileId: string | undefined, epoch: number): boolean {
    const trimmed = profileId?.trim();
    if (!trimmed) return false;
    const key = labeledHeadDenialKey(computerId, trimmed);
    const prev = this.deniedEpoch.get(key);
    this.deniedEpoch.set(key, epoch);
    this.barrierEpoch.set(key, Math.max(this.barrierEpoch.get(key) ?? 0, epoch));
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

  getEpochForInfo(info: LabeledCatalogKeyInfo): number {
    return isLabeledHeadReadInfo(info)
      ? this.getDeniedEpoch(info.computerId, info.filters.profile)
      : 0;
  }

  isDenied(computerId: ComputerId, profileId: string | undefined): boolean {
    return this.getDeniedEpoch(computerId, profileId) > 0;
  }

  isDeniedForInfo(info: LabeledCatalogKeyInfo): boolean {
    return this.getEpochForInfo(info) > 0;
  }

  recordIfHead(info: LabeledCatalogKeyInfo | null, epoch: number): boolean {
    if (!info || !isLabeledHeadReadInfo(info)) return false;
    return this.recordDenied(info.computerId, info.filters.profile, epoch);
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

/** True when a specific labeled page/head query has not yet verified a post-barrier 200 (`#776/#777`). */
export function isPageBlockedByHeadBarrier(
  tracker: LabeledHeadDenialTracker,
  verifiedFetchEpoch: ReadonlyMap<string, number>,
  filters: SessionListFilters,
  cursor: string | undefined,
  computerId: ComputerId = LOCAL_COMPUTER_ID,
  profileId?: string,
  queryHash?: string
): boolean {
  if (filters.all_profiles) return false;
  const barrier = tracker.getBarrierEpoch(computerId, profileId ?? filters.profile);
  if (barrier === 0) return false;
  const targetHash =
    queryHash ?? hashKey(sessionCatalogPageQueryOptions(filters, cursor, computerId).queryKey);
  return (verifiedFetchEpoch.get(targetHash) ?? 0) <= barrier;
}

/**
 * Shared decision helper used by every labeled head reader (`#759`, `#776`, `#783`, `#785`):
 * - `"denied"`: blocked with no fresh post-barrier 200 candidate yet (hide rows/counts, 0 Retry).
 * - `"validate_candidate"`: fresh post-barrier 200 arrived while denied/barrier-blocked; consumer
 *   must run source-specific validation and either accept (releasing the denial) or keep denied.
 * - `"ok"`: no active denial or barrier block.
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
  if (deniedEpoch === 0 && !selectorDenied && !blockedByBarrier) {
    return "ok";
  }
  const settledEpoch = settledSuccessFetchEpoch.get(targetHash) ?? 0;
  if (settledEpoch > requiredEpoch) {
    return "validate_candidate";
  }
  return "denied";
}

function sameStringList(
  left: readonly string[] | undefined,
  right: readonly string[] | undefined
): boolean {
  const a = left ?? [];
  const b = right ?? [];
  return a.length === b.length && a.every((value, index) => value === b[index]);
}

function matchesVerifiedOfflineScope(
  verified: SessionListFilters,
  wanted: SessionListFilters
): boolean {
  if ((verified.profile?.trim() ?? "") !== (wanted.profile?.trim() ?? "")) return false;
  if ((verified.workspace_id ?? "") !== (wanted.workspace_id ?? "")) return false;
  if (Boolean(verified.all_workspaces) !== Boolean(wanted.all_workspaces)) return false;
  if (!sameStringList(verified.workspace_ids, wanted.workspace_ids)) return false;
  if ((verified.label_group_by ?? "") !== (wanted.label_group_by ?? "")) return false;
  if ((verified.label_sort_group ?? "") !== (wanted.label_sort_group ?? "")) return false;
  if (Boolean(verified.unlabeled) !== Boolean(wanted.unlabeled)) return false;
  if (!sameStringList(verified.label, wanted.label)) return false;
  if (!sameStringList(verified.exclude_label, wanted.exclude_label)) return false;
  if (!sameStringList(verified.without_label_group, wanted.without_label_group)) return false;
  if (wanted.label_bucket !== undefined && verified.label_bucket !== wanted.label_bucket) {
    return false;
  }
  return true;
}

/** True when offline fallback for `filters` is blocked by an unverified per-profile head-403 barrier (`#776/#777`). */
export function isOfflineBlockedByHeadBarrier(
  queryClient: QueryClient,
  tracker: LabeledHeadDenialTracker,
  verifiedFetchEpoch: ReadonlyMap<string, number>,
  filters: SessionListFilters,
  computerId: ComputerId = LOCAL_COMPUTER_ID
): boolean {
  if (filters.all_profiles) return false;
  const barrier = tracker.getBarrierEpoch(computerId, filters.profile);
  if (barrier === 0) return false;
  const pageHeadHash = hashKey(
    sessionCatalogPageQueryOptions(filters, undefined, computerId).queryKey
  );
  if ((verifiedFetchEpoch.get(pageHeadHash) ?? 0) > barrier) return false;
  const infiniteHeadHash = hashKey(sessionCatalogOptions(filters, computerId).queryKey);
  if ((verifiedFetchEpoch.get(infiniteHeadHash) ?? 0) > barrier) return false;
  const normalizedComputer = normalizeComputerId(computerId);
  const wanted = normalizeSessionListFilters(filters);
  for (const query of queryClient.getQueryCache().getAll()) {
    if ((verifiedFetchEpoch.get(query.queryHash) ?? 0) <= barrier) continue;
    const info = classifyLabeledCatalogKey(query.queryKey);
    if (!info || normalizeComputerId(info.computerId) !== normalizedComputer) continue;
    if (matchesVerifiedOfflineScope(info.filters, wanted)) return false;
  }
  return true;
}

export function resolveLabeledHeadKeyInfo(
  queryClient: QueryClient,
  filters: SessionListFilters,
  computerId: ComputerId,
  queryHash?: string
): LabeledCatalogKeyInfo | null {
  if (queryHash) {
    const found = queryClient.getQueryCache().findAll({
      predicate: q => q.queryHash === queryHash,
    })[0];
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

/** Seeds denied `(computer, profile)` head reads already present in `queryClient` at store creation. */
export function seedPreexistingDeniedHeads(
  queryClient: QueryClient,
  onDeniedHead: (computerId: ComputerId, profileId: string | undefined) => void
): void {
  for (const query of queryClient.getQueryCache().getAll()) {
    const info = classifyLabeledCatalogKey(query.queryKey);
    if (
      info &&
      query.state.status === "error" &&
      isLabeledHeadReadInfo(info) &&
      !isComputerLinkDeniedError(query.state.error) &&
      isLabeledCatalogDeniedError(query.state.error)
    ) {
      onDeniedHead(info.computerId, info.filters.profile);
    }
  }
}
