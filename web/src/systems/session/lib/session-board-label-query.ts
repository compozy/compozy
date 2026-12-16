import { isRemoteComputerId, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import type { DataScope } from "@/systems/workspace";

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
import type { SessionCatalogPageResponse, SessionListFilters, SessionPayload } from "../types";

export {
  isBoardForbiddenError,
  pruneMultiBoardCursors,
  reconcileRemoteCreateRetry,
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

function isValidSessionLabelSortKey(
  key: SessionPayload["label_sort_key"],
  expectedRootId?: string
): boolean {
  if (!key || typeof key !== "object") return false;
  if (typeof key.root_id !== "string" || key.root_id.trim() === "") return false;
  if (expectedRootId && key.root_id !== expectedRootId) return false;
  if (typeof key.created_at !== "string" || key.created_at.trim() === "") return false;
  if (key.value_id !== null && typeof key.value_id !== "string") return false;
  if (typeof key.archived !== "boolean") return false;
  if (
    key.position !== null &&
    (typeof key.position !== "number" || !Number.isFinite(key.position))
  ) {
    return false;
  }
  return true;
}

/**
 * Validates that a label-projection page response honors the daemon wire contract:
 * singular `page.unit === "thread"` for `label_view=threads`, exact requested
 * `label_catalog_revision`, `label_buckets` when grouped, `label_root_id` with contextual roots
 * on `sessions` and `ancestors`, and valid `label_sort_key` when `sort="label"`.
 */
export function isValidBoardLabelProjectionPage(
  page: SessionCatalogPageResponse,
  options: {
    requestedThreads: boolean;
    requestedLabelSort?: boolean;
    requestedGroupBy?: boolean;
    expectedCatalogRevision?: string;
  }
): boolean {
  if (options.expectedCatalogRevision) {
    if (
      typeof page.label_catalog_revision !== "string" ||
      page.label_catalog_revision !== options.expectedCatalogRevision
    ) {
      return false;
    }
  }
  if (options.requestedGroupBy && !Array.isArray(page.label_buckets)) {
    return false;
  }
  if (options.requestedThreads) {
    if (page.page?.unit !== "thread") return false;
    const byId = new Map<string, SessionPayload>();
    for (const row of page.sessions) byId.set(row.id, row);
    for (const ancestor of page.ancestors ?? []) byId.set(ancestor.id, ancestor);
    for (const row of page.sessions) {
      if (typeof row.label_root_id !== "string" || row.label_root_id.trim() === "") return false;
      if (row.label_root_id !== row.id) {
        const root = byId.get(row.label_root_id);
        if (!root || root.label_root_id !== root.id) return false;
      }
    }
    for (const ancestor of page.ancestors ?? []) {
      if (typeof ancestor.label_root_id !== "string" || ancestor.label_root_id.trim() === "") {
        return false;
      }
    }
  }
  if (options.requestedLabelSort) {
    for (const row of page.sessions) {
      if (!isValidSessionLabelSortKey(row.label_sort_key, row.label_root_id || undefined)) {
        return false;
      }
    }
    for (const ancestor of page.ancestors ?? []) {
      if (
        ancestor.label_root_id === ancestor.id &&
        !isValidSessionLabelSortKey(ancestor.label_sort_key, ancestor.id)
      ) {
        return false;
      }
    }
  }
  return true;
}

export interface HeadBucketStatus {
  settled: boolean;
  error: boolean;
  denied?: boolean;
  missingAxis: boolean;
  buckets?: readonly SessionLabelBucket[];
  missingAxisTotal?: number;
}

/**
 * Returns true ONLY when the source's head query has cleanly settled and confirmed exact count 0
 * for the target bucket. Unknown / pending / errored counts return false.
 */
export function isHeadConfirmedZeroBucket(
  head: HeadBucketStatus | undefined,
  localBucketId: string | null,
  isMissingColumn: boolean
): boolean {
  if (!head || !head.settled || head.error) return false;
  if (head.missingAxis) {
    if (!isMissingColumn) return true;
    return head.missingAxisTotal === 0;
  }
  if (head.buckets === undefined) return false;
  if (isMissingColumn) {
    const entry = head.buckets.find(bucket => bucket.label_id === null);
    return (entry?.total ?? 0) === 0;
  }
  if (localBucketId === null) return true;
  const entry = head.buckets.find(bucket => bucket.label_id === localBucketId);
  return (entry?.total ?? 0) === 0;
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
    if (
      query.isError ||
      !query.data ||
      !isValidBoardLabelProjectionPage(query.data, {
        requestedThreads: true,
        requestedLabelSort: Boolean(spec.compiled.params.label_sort_group),
        requestedGroupBy: !spec.compiled.missingGroupingAxis,
        expectedCatalogRevision: spec.compiled.params.label_catalog_revision ?? spec.src.revision,
      })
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
