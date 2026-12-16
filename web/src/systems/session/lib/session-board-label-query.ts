import { isRemoteComputerId, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import type { DataScope } from "@/systems/workspace";

import {
  isValidSessionCatalogPageLabelContract,
  isValidSourceGroupedBuckets,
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
import { isBoardForbiddenError } from "./session-board-label-retry";
import type { SessionListSort } from "./session-list-preferences";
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
  resolveBoardTargetBucketId,
  type BoardMergeSourceEntry,
  type BoardOwnerUiState,
  type RemoteCreatePendingState,
} from "./session-board-label-merge";

export interface ScopedLabelBoardQuery {
  filters: SessionListFilters;
  emptyRemoteMatch: boolean;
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
  source: Pick<SessionLabelSourceCatalog, "computerId" | "profileId">;
  scope: DataScope | null;
  matchedWorkspaceIdsByComputer?: ReadonlyMap<ComputerId, readonly string[] | undefined>;
  baseFilters: SessionListFilters;
  compiled: CompiledSourceLabelRead;
  extra?: Partial<SessionListFilters>;
}): ScopedLabelBoardQuery {
  const { source, scope, matchedWorkspaceIdsByComputer, baseFilters, compiled, extra } = options;
  const merged: SessionListFilters = {
    ...baseFilters,
    ...compiled.params,
    ...(compiled.params.label_sort_group ? { sort: "label" as const } : {}),
    ...extra,
  };
  const cid = normalizeComputerId(source.computerId);
  if (!isRemoteComputerId(cid)) {
    return {
      filters: sessionCatalogScopedFilters(scope, merged, { profile: source.profileId }),
      emptyRemoteMatch: false,
    };
  }
  if (scope?.kind === "project") {
    const matched = matchedWorkspaceIdsByComputer?.get(cid);
    if (!matched || matched.length === 0) {
      return {
        filters: { ...merged, all_workspaces: true, profile: source.profileId },
        emptyRemoteMatch: true,
      };
    }
    return {
      filters: {
        ...merged,
        all_workspaces: true,
        workspace_ids: [...matched],
        profile: source.profileId,
      },
      emptyRemoteMatch: false,
    };
  }
  const remoteScope: DataScope | null = scope?.kind === "user" ? scope : { kind: "all" };
  return {
    filters: sessionCatalogScopedFilters(remoteScope, merged, { profile: source.profileId }),
    emptyRemoteMatch: false,
  };
}

/**
 * Validates that a label-projection page response honors the shared daemon wire contract
 * (`session-catalog-label-contract.ts`). Prefer passing the exact effective `filters` so
 * `label_view: "rows"` vs `"threads"`, `sort`, `label_group_by`, and `label_catalog_revision`
 * are validated directly without constructing a synthetic query.
 */
export function isValidBoardLabelProjectionPage(
  page: SessionCatalogPageResponse,
  options:
    | SessionListFilters
    | {
        filters?: SessionListFilters;
        requestedThreads?: boolean;
        requestedLabelSort?: boolean;
        requestedGroupBy?: boolean;
        expectedCatalogRevision?: string;
      }
): boolean {
  if ("filters" in options && options.filters) {
    return isValidSessionCatalogPageLabelContract(options.filters, page);
  }
  if (
    "requestedThreads" in options ||
    "requestedLabelSort" in options ||
    "requestedGroupBy" in options ||
    "expectedCatalogRevision" in options
  ) {
    return isValidSessionCatalogPageLabelContract(
      {
        label_view: options.requestedThreads ? "threads" : "rows",
        ...(options.requestedLabelSort ? { sort: "label" as const } : {}),
        ...(options.requestedGroupBy ? { label_group_by: "__board_group__" } : {}),
        ...(options.expectedCatalogRevision
          ? { label_catalog_revision: options.expectedCatalogRevision }
          : {}),
      },
      page
    );
  }
  return isValidSessionCatalogPageLabelContract(options as SessionListFilters, page);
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
  headQueries: readonly (HeadQueryResultLike | undefined)[]
) {
  const sourceBuckets = new Map<string, readonly SessionLabelBucket[]>();
  const missingAxisTotals = new Map<string, number>();
  const headStatusBySource = new Map<string, HeadBucketStatus>();
  const headFailedSources: SessionLabelSourceCatalog[] = [];
  const headDeniedSources: SessionLabelSourceCatalog[] = [];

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
    if (spec.src.status !== "ok" || !spec.enabled) return;
    const query = headQueries[index];
    if (!query || query.isLoading) {
      headStatusBySource.set(spec.sk, {
        settled: false,
        error: false,
        missingAxis: spec.compiled.missingGroupingAxis,
      });
      return;
    }
    const validGroupedBuckets =
      spec.compiled.missingGroupingAxis ||
      isValidSourceGroupedBuckets(query.data?.label_buckets, spec.src, spec.compiled.sourceGroupId);
    const validMissingAxisTotal =
      !spec.compiled.missingGroupingAxis ||
      (typeof query.data?.page.total === "number" &&
        Number.isSafeInteger(query.data.page.total) &&
        query.data.page.total >= 0);
    if (
      query.isError ||
      !query.data ||
      !isValidBoardLabelProjectionPage(query.data, {
        requestedThreads: true,
        requestedLabelSort: Boolean(spec.compiled.params.label_sort_group),
        requestedGroupBy: !spec.compiled.missingGroupingAxis,
        expectedCatalogRevision: spec.compiled.params.label_catalog_revision ?? spec.src.revision,
      }) ||
      !validGroupedBuckets ||
      !validMissingAxisTotal
    ) {
      const denied = query.isError && isBoardForbiddenError(query.error);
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
        !scoped.emptyRemoteMatch &&
        scope !== null,
    };
  });
}
