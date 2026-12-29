import { type Locale, getLocale } from "@compozy/i18n";
import { isRemoteComputerId, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import type { DataScope } from "@/systems/workspace";

import {
  expectedActiveGroupLabelIds,
  isValidSessionCatalogPageLabelContract,
  type LabelBucketsValidationOptions,
} from "./session-catalog-label-contract";
import { sessionCatalogScopedFilters } from "./session-catalog-scope";
import { sourceCatalogKey, type SharedLabelFacet } from "./session-labels-model";
import {
  compileLabelReadForSource,
  type CompiledSourceLabelRead,
} from "./session-labels-query-model";
import type {
  SessionLabelBucket,
  SessionLabelRef,
  SessionLabelSourceCatalog,
  SessionLabelViewState,
} from "./session-labels-types";
import { isBoardForbiddenError, type BoardSpecFailureState } from "./session-board-label-retry";
import type {
  LabeledHeadAcceptanceTarget,
  LabeledHeadGateDecision,
} from "./session-labeled-head-denial";
import { computerReadFilters } from "./session-list-filter";
import type { SessionListSort } from "./session-list-preferences";
import type { TogetherWorkspaceMatchState } from "./session-together-frontier";
import type { SessionCatalogPageResponse, SessionListFilters } from "../types";

export {
  applyBoardLabelRetryResult,
  emptyBoardLabelPagingState,
  isBoardForbiddenError,
  isLabelConstrainedBoardFilters,
  pruneMultiBoardCursors,
  reconcileBoardLabelPagingFailures,
  reconcileRemoteCreateRetry,
  serializeMatchedWorkspaces,
  type BoardLabelPagingState,
  type BoardSpecFailureState,
} from "./session-board-label-retry";
export {
  boardSourceStatusSummary,
  collectLabelSortedBoardEntries,
  emptyBoardOwnerUiState,
  focusMovedBoardLabelTarget,
  groupBoardColumnThreadRows,
  isLocalOnlySource,
  mergeBoardOrderedEntries,
  resolveBoardLabelFacet,
  resolveBoardSourceBucketId,
  resolveBoardSourceColumnKey,
  resolveBoardTargetBucketId,
  updateDeniedSourcesByColumn,
  type BoardMergeSourceEntry,
  type BoardOwnerUiState,
  type RemoteCreatePendingState,
} from "./session-board-label-merge";

export interface ScopedLabelBoardQuery {
  filters: SessionListFilters;
  emptyRemoteMatch: boolean;
  workspaceMatchState: TogetherWorkspaceMatchState;
}

export interface SessionsBoardLabelReadContext {
  baseFilters: SessionListFilters;
  matchedWorkspaceIdsByComputer: ReadonlyMap<ComputerId, readonly string[] | undefined>;
  sort: SessionListSort;
}

/**
 * Applies project/workspace boundaries, shared active-board filters (`exclude_instance_main`,
 * automation filter, shelf), and compiled label predicates/sort for one concrete `(computerId, profileId)`
 * board source. Never widens a project-scoped remote read to all workspaces.
 */
export function scopeLabelBoardFilters(options: {
  source: Pick<SessionLabelSourceCatalog, "computerId" | "profileId"> & {
    status?: SessionLabelSourceCatalog["status"];
  };
  scope: DataScope | null;
  matchedWorkspaceIdsByComputer?: ReadonlyMap<ComputerId, readonly string[] | undefined>;
  baseFilters: SessionListFilters;
  compiled: CompiledSourceLabelRead;
  extra?: Partial<SessionListFilters>;
}): ScopedLabelBoardQuery {
  const { source, scope, matchedWorkspaceIdsByComputer, baseFilters, compiled, extra } = options;
  const cid = normalizeComputerId(source.computerId);
  const merged: SessionListFilters = {
    ...computerReadFilters(baseFilters, !isRemoteComputerId(cid)),
    ...compiled.params,
    ...(compiled.params.label_sort_group ? { sort: "label" as const } : {}),
    ...extra,
  };
  if (!isRemoteComputerId(cid)) {
    return {
      filters: sessionCatalogScopedFilters(scope, merged, { profile: source.profileId }),
      emptyRemoteMatch: false,
      workspaceMatchState: "matched",
    };
  }
  if (scope?.kind === "project") {
    const hasEntry = matchedWorkspaceIdsByComputer?.has(cid) ?? false;
    const matched = matchedWorkspaceIdsByComputer?.get(cid);
    if (matched && matched.length > 0) {
      return {
        filters: {
          ...merged,
          all_workspaces: true,
          workspace_ids: [...matched],
          profile: source.profileId,
        },
        emptyRemoteMatch: false,
        workspaceMatchState: "matched",
      };
    }
    const isPending =
      (hasEntry && matched === undefined) || (matched === undefined && source.status === "loading");
    if (isPending) {
      return {
        filters: { ...merged, all_workspaces: true, profile: source.profileId },
        emptyRemoteMatch: false,
        workspaceMatchState: "pending",
      };
    }
    return {
      filters: { ...merged, all_workspaces: true, profile: source.profileId },
      emptyRemoteMatch: true,
      workspaceMatchState: "confirmed_empty",
    };
  }
  const remoteScope: DataScope | null = scope?.kind === "user" ? scope : { kind: "all" };
  return {
    filters: sessionCatalogScopedFilters(remoteScope, merged, { profile: source.profileId }),
    emptyRemoteMatch: false,
    workspaceMatchState: "matched",
  };
}

/**
 * Validates that a label-projection page response honors the shared daemon wire contract
 * (`session-catalog-label-contract.ts`) against its exact effective `filters` without constructing
 * a synthetic query.
 */
export function isValidBoardLabelProjectionPage(
  page: SessionCatalogPageResponse,
  filters: SessionListFilters,
  options?: LabelBucketsValidationOptions,
  locale: Locale = getLocale()
): boolean {
  return isValidSessionCatalogPageLabelContract(filters, page, options, locale);
}

export interface HeadBucketStatus {
  settled: boolean;
  error: boolean;
  denied?: boolean;
  confirmedEmpty?: boolean;
  missingAxis: boolean;
  buckets?: readonly SessionLabelBucket[];
  missingAxisTotal?: number;
}

/**
 * Returns true ONLY when the source's head query has cleanly settled and confirmed exact count 0
 * for the target bucket. Unknown / pending / errored counts or absent bucket entries return false.
 */
export function isHeadConfirmedZeroBucket(
  head: HeadBucketStatus | undefined,
  localBucketId: string | null,
  isMissingColumn: boolean
): boolean {
  if (!head || !head.settled || head.error) return false;
  if (head.confirmedEmpty) return true;
  if (head.missingAxis) {
    if (!isMissingColumn) return true;
    return head.missingAxisTotal === 0;
  }
  if (head.buckets === undefined) return false;
  if (isMissingColumn) {
    const entry = head.buckets.find(bucket => bucket.label_id === null);
    return entry !== undefined && entry.total === 0;
  }
  if (localBucketId === null) return true;
  const entry = head.buckets.find(bucket => bucket.label_id === localBucketId);
  return entry !== undefined && entry.total === 0;
}

export interface HeadSpecInput {
  src: SessionLabelSourceCatalog;
  sk: string;
  compiled: CompiledSourceLabelRead;
  filters: SessionListFilters;
  emptyRemoteMatch: boolean;
  enabled: boolean;
}

export interface HeadQueryResultLike {
  isLoading: boolean;
  isError: boolean;
  error?: unknown;
  data?: SessionCatalogPageResponse;
}

/** Evaluates per-source head bucket & missing-axis totals with projection and zero-count invariants. */
export function evaluateBoardLabelHeadQueries(
  headSpecs: readonly HeadSpecInput[],
  headQueries: readonly (HeadQueryResultLike | undefined)[],
  evaluateHeadRead?: (
    computerId: ComputerId,
    profileId: string,
    filters: SessionListFilters
  ) => LabeledHeadGateDecision,
  locale: Locale = getLocale()
) {
  const sourceBuckets = new Map<string, readonly SessionLabelBucket[]>();
  const missingAxisTotals = new Map<string, number>();
  const headStatusBySource = new Map<string, HeadBucketStatus>();
  const headFailedSources: SessionLabelSourceCatalog[] = [];
  const headDeniedSources: SessionLabelSourceCatalog[] = [];
  const acceptedHeads: LabeledHeadAcceptanceTarget[] = [];

  headSpecs.forEach((spec, index) => {
    if (spec.emptyRemoteMatch || spec.compiled.impossible) {
      headStatusBySource.set(spec.sk, {
        settled: true,
        error: false,
        confirmedEmpty: true,
        missingAxis: spec.compiled.missingGroupingAxis,
        buckets: [],
        missingAxisTotal: 0,
      });
      if (spec.compiled.missingGroupingAxis) missingAxisTotals.set(spec.sk, 0);
      else sourceBuckets.set(spec.sk, []);
      return;
    }
    const decision =
      evaluateHeadRead?.(spec.src.computerId, spec.src.profileId, spec.filters) ?? "ok";
    if (spec.src.status === "offline" && decision !== "ok") {
      headStatusBySource.set(spec.sk, {
        settled: true,
        error: true,
        denied: true,
        missingAxis: spec.compiled.missingGroupingAxis,
      });
      headDeniedSources.push(spec.src);
      return;
    }
    if (spec.src.status !== "ok" || !spec.enabled) return;
    if (decision === "denied") {
      headStatusBySource.set(spec.sk, {
        settled: true,
        error: true,
        denied: true,
        missingAxis: spec.compiled.missingGroupingAxis,
      });
      headDeniedSources.push(spec.src);
      return;
    }
    const query = headQueries[index];
    if (!query || query.isLoading) {
      headStatusBySource.set(spec.sk, {
        settled: false,
        error: false,
        missingAxis: spec.compiled.missingGroupingAxis,
      });
      return;
    }
    const expectedActiveLabelIds =
      !spec.compiled.missingGroupingAxis && spec.compiled.sourceGroupId
        ? expectedActiveGroupLabelIds(spec.src, spec.compiled.sourceGroupId)
        : undefined;
    const validMissingAxisTotal =
      !spec.compiled.missingGroupingAxis ||
      (typeof query.data?.page.total === "number" &&
        Number.isSafeInteger(query.data.page.total) &&
        query.data.page.total >= 0);
    if (
      query.isError ||
      !query.data ||
      !isValidSessionCatalogPageLabelContract(
        spec.filters,
        query.data,
        expectedActiveLabelIds ? { expectedActiveLabelIds } : undefined,
        locale
      ) ||
      !validMissingAxisTotal
    ) {
      const denied =
        decision === "validate_candidate" || (query.isError && isBoardForbiddenError(query.error));
      headStatusBySource.set(spec.sk, {
        settled: true,
        error: true,
        denied,
        missingAxis: spec.compiled.missingGroupingAxis,
      });
      if (denied) headDeniedSources.push(spec.src);
      else headFailedSources.push(spec.src);
      return;
    }
    if (decision === "validate_candidate") {
      acceptedHeads.push({
        computerId: spec.src.computerId,
        profileId: spec.src.profileId,
        filters: spec.filters,
      });
    }
    if (spec.compiled.missingGroupingAxis) {
      const total = query.data.page.total;
      if (total != null) missingAxisTotals.set(spec.sk, total);
      headStatusBySource.set(spec.sk, {
        settled: true,
        error: false,
        missingAxis: true,
        missingAxisTotal: total ?? undefined,
      });
      return;
    }
    if (query.data.label_buckets !== undefined) {
      sourceBuckets.set(spec.sk, query.data.label_buckets);
    }
    headStatusBySource.set(spec.sk, {
      settled: true,
      error: false,
      missingAxis: false,
      buckets: query.data.label_buckets,
    });
  });

  if (sourceBuckets.size === 0 && missingAxisTotals.size > 0) {
    for (const sk of missingAxisTotals.keys()) sourceBuckets.set(sk, []);
  }
  return {
    sourceBuckets,
    missingAxisTotals,
    headStatusBySource,
    headFailedSources,
    headDeniedSources,
    acceptedHeads,
  };
}

export function buildBoardLabelHeadSpecs(options: {
  activeSources: readonly SessionLabelSourceCatalog[];
  labelView: SessionLabelViewState;
  facets: readonly SharedLabelFacet[];
  useCommonSort: boolean;
  scope: DataScope | null;
  matchedWorkspaceIdsByComputer?: ReadonlyMap<ComputerId, readonly string[] | undefined>;
  baseFilters: SessionListFilters;
  groupRef: SessionLabelRef | null;
  facet: SharedLabelFacet | undefined;
}) {
  const {
    activeSources,
    labelView,
    facets,
    useCommonSort,
    scope,
    matchedWorkspaceIdsByComputer,
    baseFilters,
    groupRef,
    facet,
  } = options;
  return activeSources.map(src => {
    const compiled = compileLabelReadForSource({
      view: labelView,
      facets,
      source: src,
      mode: "board",
      useCommonSortOrder: useCommonSort,
    });
    const scoped = scopeLabelBoardFilters({
      source: src,
      scope,
      matchedWorkspaceIdsByComputer,
      baseFilters,
      compiled,
      extra: {
        limit: 1,
        label_view: "threads",
        ...(compiled.missingGroupingAxis ? { skip_total: false } : {}),
      },
    });
    return {
      src,
      sk: sourceCatalogKey(src.computerId, src.profileId),
      compiled,
      emptyRemoteMatch: scoped.emptyRemoteMatch,
      filters: scoped.filters,
      enabled:
        Boolean(groupRef && facet) &&
        src.status === "ok" &&
        !compiled.blockedByCatalog &&
        !compiled.impossible &&
        scoped.workspaceMatchState === "matched" &&
        scope !== null,
    };
  });
}

export interface BoardLabelColumnPaneTotalPlan {
  sk: string;
  srcStatus: SessionLabelSourceCatalog["status"];
  emptyRemoteMatch: boolean;
  impossible: boolean;
  localBucketId: string | null;
}

/**
 * Resolves a label-column header count for both open and folded columns, subtracting unavailable
 * sources from the head sum and returning `undefined` whenever zero healthy sources remain so
 * unavailable columns never masquerade as a real `0`.
 */
export function resolveBoardLabelColumnPaneTotalCount(input: {
  columnBucketId: string | null;
  columnCount: number | undefined;
  plans: readonly BoardLabelColumnPaneTotalPlan[];
  unavailableSources: ReadonlySet<string>;
  activeFailed: Readonly<Record<string, BoardSpecFailureState>>;
  pagingBySource: ReadonlyMap<string, unknown>;
  headStatusBySource?: ReadonlyMap<string, HeadBucketStatus>;
  hasTotal: boolean;
  summedTotal: number;
}): number | undefined {
  const {
    columnBucketId,
    columnCount,
    plans,
    unavailableSources,
    activeFailed,
    pagingBySource,
    headStatusBySource,
    hasTotal,
    summedTotal,
  } = input;
  let unavailableHeadCount = 0;
  for (const plan of plans) {
    if (!unavailableSources.has(plan.sk)) continue;
    const head = headStatusBySource?.get(plan.sk);
    if (!head || head.error) continue;
    if (head.missingAxis) {
      if (columnBucketId === null) unavailableHeadCount += head.missingAxisTotal ?? 0;
    } else if (head.buckets) {
      const targetId = columnBucketId === null ? null : plan.localBucketId;
      const entry = head.buckets.find(bucket => bucket.label_id === targetId);
      unavailableHeadCount += entry?.total ?? 0;
    }
  }
  let hasHealthySource = false;
  let hasUnavailableSource = false;
  for (const plan of plans) {
    const head = headStatusBySource?.get(plan.sk);
    if (plan.emptyRemoteMatch || plan.impossible) {
      hasHealthySource = true;
      continue;
    }
    if (plan.srcStatus !== "ok") {
      hasUnavailableSource = true;
      continue;
    }
    if (plan.sk in activeFailed || head?.error || (head && !head.settled)) {
      hasUnavailableSource = true;
      continue;
    }
    if (columnBucketId !== null && plan.localBucketId === null) {
      hasHealthySource = true;
      continue;
    }
    if (isHeadConfirmedZeroBucket(head, plan.localBucketId, columnBucketId === null)) {
      hasHealthySource = true;
      continue;
    }
    if (pagingBySource.has(plan.sk) || (head?.settled && !head.error)) {
      hasHealthySource = true;
    } else {
      hasUnavailableSource = true;
    }
  }
  if (!hasHealthySource && hasUnavailableSource) {
    return undefined;
  }
  if (columnCount !== undefined) {
    return Math.max(0, columnCount - unavailableHeadCount);
  }
  if (hasTotal) return summedTotal;
  return hasHealthySource && !hasUnavailableSource ? 0 : undefined;
}
