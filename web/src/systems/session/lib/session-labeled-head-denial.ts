import type { QueryClient } from "@tanstack/react-query";

import { LOCAL_COMPUTER_ID, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";

import type { SessionListFilters } from "../types";
import {
  classifyLabeledCatalogKey,
  isLabeledCatalogDeniedError,
  type LabeledCatalogKeyInfo,
} from "./session-labeled-catalog-gate-keys";
import { isComputerLinkDeniedError } from "./session-unlabeled-catalog-denial";

/**
 * Bounded per-`(computer, profile)` tracker for `403` denials on labeled head reads (`limit === 1`)
 * across Together List label sections, Kanban Label columns, and Kanban Status label swimlanes
 * (`#714`, `#717`, `#721`, `#722`).
 * Keeps at most one epoch per `(computer, profile)` (never per bucket, revision, or sort) and
 * clears only on a genuine post-denial `200` labeled head for that `(computer, profile)`.
 */
export function isLabeledHeadReadInfo(info: LabeledCatalogKeyInfo): boolean {
  return (
    info.isHead &&
    info.filters.limit === 1 &&
    !info.filters.all_profiles &&
    typeof info.filters.profile === "string" &&
    info.filters.profile.trim() !== ""
  );
}

export function labeledHeadDenialKey(computerId: ComputerId, profileId: string): string {
  return `${normalizeComputerId(computerId)}\u0000${profileId.trim()}`;
}

export class LabeledHeadDenialTracker {
  private readonly deniedEpoch = new Map<string, number>();

  recordDenied(computerId: ComputerId, profileId: string | undefined, epoch: number): boolean {
    const trimmed = profileId?.trim();
    if (!trimmed) return false;
    const key = labeledHeadDenialKey(computerId, trimmed);
    const prev = this.deniedEpoch.get(key);
    this.deniedEpoch.set(key, epoch);
    return prev === undefined;
  }

  getDeniedEpoch(computerId: ComputerId, profileId: string | undefined): number {
    const trimmed = profileId?.trim();
    if (!trimmed) return 0;
    return this.deniedEpoch.get(labeledHeadDenialKey(computerId, trimmed)) ?? 0;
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

  clear(computerId: ComputerId, profileId: string | undefined): boolean {
    const trimmed = profileId?.trim();
    if (!trimmed) return false;
    return this.deniedEpoch.delete(labeledHeadDenialKey(computerId, trimmed));
  }

  clearIfHead(info: LabeledCatalogKeyInfo): boolean {
    if (!isLabeledHeadReadInfo(info)) return false;
    return this.clear(info.computerId, info.filters.profile);
  }

  get size(): number {
    return this.deniedEpoch.size;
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
