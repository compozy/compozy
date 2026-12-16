import type { QueryClient } from "@tanstack/react-query";

import { LOCAL_COMPUTER_ID, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";

import type { SessionListFilters } from "../types";
import { sessionKeys } from "./query-keys";
import { expectedActiveGroupLabelIds } from "./session-catalog-label-contract";
import {
  classifyLabeledCatalogKey,
  isLabeledCatalogDeniedError,
  type LabeledCatalogKeyInfo,
} from "./session-labeled-catalog-gate-keys";
import type { CompiledSourceLabelRead } from "./session-labels-query-model";
import type { SessionLabelSourceCatalog } from "./session-labels-types";
import { isComputerLinkDeniedError } from "./session-unlabeled-catalog-denial";

export interface LabeledHeadValidationMeta {
  expectedActiveLabelIds?: readonly string[];
  requireSafeTotal?: boolean;
}

/**
 * Builds source-specific head contract metadata attached to grouped/missing-axis `limit: 1`
 * head queries so `LabeledCatalogGateStore` validates the exact same active label IDs and
 * missing-axis total rule as the consumer before releasing a profile head-403 denial (`#761`).
 */
export function buildLabeledHeadValidationMeta(
  source: Pick<SessionLabelSourceCatalog, "labels">,
  compiled: Pick<CompiledSourceLabelRead, "sourceGroupId" | "missingGroupingAxis">
): LabeledHeadValidationMeta {
  if (compiled.missingGroupingAxis) {
    return { requireSafeTotal: true };
  }
  if (compiled.sourceGroupId) {
    return {
      expectedActiveLabelIds: expectedActiveGroupLabelIds(source, compiled.sourceGroupId),
    };
  }
  return {};
}

/**
 * Query option overrides for grouped `limit: 1` head queries: attaches source-specific contract
 * metadata (`#761`) and forces a fresh recovery fetch on mount when the profile is head-denied so
 * a pre-denial cached 200 within `staleTime` cannot stall recovery (`#759`).
 */
export function labeledHeadRecoveryQueryOptions(
  source: Pick<SessionLabelSourceCatalog, "labels">,
  compiled: Pick<CompiledSourceLabelRead, "sourceGroupId" | "missingGroupingAxis">,
  profileHeadDenied: boolean
) {
  return {
    meta: buildLabeledHeadValidationMeta(source, compiled) as Record<string, unknown>,
    ...(profileHeadDenied ? { staleTime: 0, refetchOnMount: "always" as const } : {}),
  };
}

/** Resolves source-specific head contract requirements from `query.meta` or cached catalog (`#761`). */
export function resolveLabeledHeadValidationMeta(
  queryClient: QueryClient,
  info: LabeledCatalogKeyInfo,
  queryMeta: Record<string, unknown> | undefined
): LabeledHeadValidationMeta {
  const rawExpected = queryMeta?.expectedActiveLabelIds;
  const expectedActiveLabelIds = Array.isArray(rawExpected)
    ? rawExpected.filter((id): id is string => typeof id === "string")
    : undefined;
  const requireSafeTotal =
    queryMeta?.requireSafeTotal === true ||
    (isLabeledHeadReadInfo(info) &&
      !info.filters.label_group_by &&
      info.filters.skip_total === false);
  if (expectedActiveLabelIds !== undefined || !info.filters.label_group_by) {
    return {
      ...(expectedActiveLabelIds !== undefined ? { expectedActiveLabelIds } : {}),
      ...(requireSafeTotal ? { requireSafeTotal } : {}),
    };
  }
  const profileId = info.filters.profile?.trim();
  if (profileId) {
    const cachedCatalog = queryClient.getQueryData<Pick<SessionLabelSourceCatalog, "labels">>(
      sessionKeys.forComputer(info.computerId).labelCatalogForProfile(profileId)
    );
    if (cachedCatalog?.labels) {
      return {
        expectedActiveLabelIds: expectedActiveGroupLabelIds(
          cachedCatalog,
          info.filters.label_group_by
        ),
      };
    }
  }
  return {};
}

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
