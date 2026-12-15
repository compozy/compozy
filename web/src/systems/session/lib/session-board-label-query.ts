import { fetchSessionLabelCatalog, fetchSessionRootLabels } from "../adapters/session-labels-api";
import {
  isRemoteComputerId,
  LOCAL_COMPUTER_ID,
  normalizeComputerId,
  type ComputerId,
} from "@/lib/computer-scope";
import type { DataScope } from "@/systems/workspace";

import { sessionCatalogScopedFilters } from "./session-catalog-scope";
import {
  buildSharedLabelFacets,
  findFacetByGroupRef,
  normalizeLabelDraftKey,
  sourceCatalogKey,
  type SharedLabelFacet,
} from "./session-labels-model";
import type { CompiledSourceLabelRead } from "./session-labels-query-model";
import type {
  SessionLabelBucket,
  SessionLabelRef,
  SessionLabelSourceCatalog,
} from "./session-labels-types";
import type {
  BoardLabelDropPlan,
  SessionBoardLabelColumnIdentity,
} from "./session-board-label-columns";
import type { SessionListSort } from "./session-list-preferences";
import type { SessionCatalogPageResponse, SessionListFilters, SessionPayload } from "../types";

export {
  collectLabelSortedBoardEntries,
  groupBoardColumnThreadRows,
  mergeBoardOrderedEntries,
  type BoardMergeSourceEntry,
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
 * Validates that a label-projection page response honors the thread contract.
 * A legacy 200 response that drops `label_root_id` or returns a non-thread unit when threads
 * were requested is rejected so child sessions never become synthetic root cards.
 */
export function isValidBoardLabelProjectionPage(
  page: SessionCatalogPageResponse,
  options: {
    requestedThreads: boolean;
    requestedLabelSort?: boolean;
    expectedCatalogRevision?: string;
  }
): boolean {
  if (
    options.expectedCatalogRevision &&
    page.label_catalog_revision !== undefined &&
    page.label_catalog_revision !== options.expectedCatalogRevision
  ) {
    return false;
  }
  if (options.requestedThreads) {
    if (page.page.unit !== undefined && page.page.unit !== "threads") return false;
    for (const row of page.sessions) {
      if (!row.label_root_id) return false;
    }
  }
  if (options.requestedLabelSort) {
    for (const row of page.sessions) {
      if (row.label_root_id === row.id && row.label_sort_key === undefined) {
        return false;
      }
    }
  }
  return true;
}

export interface HeadBucketStatus {
  settled: boolean;
  error: boolean;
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

export function focusMovedBoardLabelTarget(input: {
  bandComputerId?: ComputerId;
  cardId: string;
  targetBucketId: string | null;
  sourceBucketId: string | null;
}): void {
  const root = input.bandComputerId
    ? (document.querySelector(
        `[data-testid="sessions-board-label-band-${input.bandComputerId}"]`
      ) ?? document)
    : document;
  const destCol = root.querySelector(
    `[data-testid="board-label-column-${input.targetBucketId ?? "none"}"]`
  );
  const movedTarget =
    destCol?.querySelector<HTMLElement>(`[data-testid="board-label-card-move-${input.cardId}"]`) ??
    destCol?.querySelector<HTMLElement>(`[data-testid="session-board-card-${input.cardId}"]`);
  if (movedTarget) {
    movedTarget.focus();
    return;
  }
  const sourceHeading =
    root.querySelector<HTMLElement>(
      `[data-testid="board-label-column-heading-${input.sourceBucketId ?? "none"}"]`
    ) ??
    root.querySelector<HTMLElement>(
      `[data-testid="board-label-column-${input.sourceBucketId ?? "none"}"] header button`
    );
  sourceHeading?.focus();
}

export function boardSourceStatusSummary(
  sources: readonly SessionLabelSourceCatalog[],
  computerFilter?: ComputerId
): {
  errorSources: SessionLabelSourceCatalog[];
  unsupportedSources: SessionLabelSourceCatalog[];
  offlineSources: SessionLabelSourceCatalog[];
} {
  const scoped =
    computerFilter !== undefined
      ? sources.filter(
          src => normalizeComputerId(src.computerId) === normalizeComputerId(computerFilter)
        )
      : sources;
  return {
    errorSources: scoped.filter(src => src.status === "error"),
    unsupportedSources: scoped.filter(src => src.status === "unsupported"),
    offlineSources: scoped.filter(src => src.status === "offline"),
  };
}

export function isLocalOnlySource(computerId: ComputerId): boolean {
  return normalizeComputerId(computerId) === LOCAL_COMPUTER_ID;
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
        expectedCatalogRevision: spec.src.revision,
      })
    ) {
      headStatusBySource.set(spec.sk, {
        settled: true,
        error: true,
        missingAxis: spec.compiled.missingGroupingAxis,
      });
      headFailedSources.push(spec.src);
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
  return { sourceBuckets, missingAxisTotals, headStatusBySource, headFailedSources };
}

/**
 * Refreshes current root & catalog revisions before retrying a partially failed `Create and move`
 * assignment, ensuring concurrent edits in other categories are preserved and zero second
 * create requests are issued.
 */
export async function reconcileRemoteCreateRetry(input: {
  workspaceId: string;
  sessionId: string;
  computerId: ComputerId;
  computerName: string;
  profileId: string;
  groupId: string;
  proposedName: string;
  createdLabelId: string;
  fallbackRootRevision: string;
  fallbackCatalogRevision: string;
}): Promise<
  | {
      ok: true;
      labelId: string;
      expectedRootRevision: string;
      expectedCatalogRevision: string;
    }
  | { ok: false; error: string }
> {
  const rootScope = {
    workspaceId: input.workspaceId,
    sessionId: input.sessionId,
    profile: input.profileId,
  };
  const [freshRoot, freshCatalog] = await Promise.all([
    fetchSessionRootLabels(rootScope, undefined, input.computerId).catch(() => null),
    fetchSessionLabelCatalog(
      { profile: input.profileId, archived: false },
      undefined,
      input.computerId
    ).catch(() => null),
  ]);
  const freshLabels = Array.isArray(freshCatalog?.labels) ? freshCatalog.labels : null;
  const resolvedLabelId =
    freshLabels === null
      ? input.createdLabelId
      : (freshLabels.find(item => item.id === input.createdLabelId)?.id ??
        freshLabels.find(
          item =>
            item.group_id === input.groupId &&
            normalizeLabelDraftKey(item.name) === normalizeLabelDraftKey(input.proposedName)
        )?.id);
  if (!resolvedLabelId) {
    return {
      ok: false,
      error: `${input.proposedName} is no longer active on ${input.computerName}. Refresh and try again.`,
    };
  }
  return {
    ok: true,
    labelId: resolvedLabelId,
    expectedRootRevision:
      typeof freshRoot?.revision === "string" && freshRoot.revision.trim()
        ? freshRoot.revision
        : input.fallbackRootRevision,
    expectedCatalogRevision:
      typeof freshCatalog?.revision === "string" && freshCatalog.revision.trim()
        ? freshCatalog.revision
        : input.fallbackCatalogRevision,
  };
}

export interface RemoteCreatePendingState {
  card: SessionPayload;
  plan: Extract<BoardLabelDropPlan, { kind: "remote_create" }>;
  createdLabelId?: string;
  createdCatalogRevision?: string;
  error?: string;
}

export interface BoardOwnerUiState {
  ownerKey: string;
  draggingCard: SessionPayload | null;
  hoverColumnKey: string | null;
  pendingCardId: string | null;
  focusMoveCard: { seq: number; cardId: string } | null;
  successFocus: {
    seq: number;
    cardId: string;
    cardComputer: ComputerId;
    targetBucketId: string | null;
    sourceBucketId: string | null;
  } | null;
  boardNotice: { tone: "error" | "status"; text: string } | null;
  remoteCreate: RemoteCreatePendingState | null;
}

export function emptyBoardOwnerUiState(ownerKey: string): BoardOwnerUiState {
  return {
    ownerKey,
    draggingCard: null,
    hoverColumnKey: null,
    pendingCardId: null,
    focusMoveCard: null,
    successFocus: null,
    boardNotice: null,
    remoteCreate: null,
  };
}

export function resolveBoardSourceBucketId(options: {
  card: SessionPayload;
  cardComputer: ComputerId;
  fallbackProfileId: string;
  facet: SharedLabelFacet | undefined;
  columns: readonly SessionBoardLabelColumnIdentity[];
}): string | null {
  const { card, cardComputer, fallbackProfileId, facet, columns } = options;
  const cardSk = sourceCatalogKey(cardComputer, card.profile_name || fallbackProfileId);
  const localGroupId = facet?.bySource.get(cardSk)?.group?.id ?? null;
  const currentInGroup = localGroupId
    ? (card.session_labels ?? []).find(label => label.group_id === localGroupId)
    : undefined;
  if (!currentInGroup) return null;
  const matchedCol = columns.find(
    col => col.bucketId !== null && col.sourceLabelId.get(cardSk) === currentInGroup.id
  );
  return matchedCol?.bucketId ?? currentInGroup.id;
}

export function resolveBoardTargetBucketId(options: {
  card: SessionPayload;
  cardComputer: ComputerId;
  fallbackProfileId: string;
  plan: Exclude<BoardLabelDropPlan, { kind: "noop" | "refuse" | "remote_create" }>;
  columns: readonly SessionBoardLabelColumnIdentity[];
  targetColumn?: SessionBoardLabelColumnIdentity;
}): string | null {
  const { card, cardComputer, fallbackProfileId, plan, columns, targetColumn } = options;
  if (targetColumn !== undefined) return targetColumn.bucketId;
  if (plan.kind === "clear") return null;
  const cardSk = sourceCatalogKey(cardComputer, card.profile_name || fallbackProfileId);
  return (
    columns.find(col => col.bucketId !== null && col.sourceLabelId.get(cardSk) === plan.labelId)
      ?.bucketId ?? plan.labelId
  );
}

export function resolveBoardLabelFacet(options: {
  groupRef: SessionLabelRef | null;
  facets: readonly SharedLabelFacet[];
  together: boolean;
  bandComputerId: ComputerId | undefined;
  sourceCatalog: SessionLabelSourceCatalog | undefined;
  sk: string;
}): SharedLabelFacet | undefined {
  const { groupRef, facets, together, bandComputerId, sourceCatalog, sk } = options;
  if (!groupRef) return undefined;
  const sharedFacet = findFacetByGroupRef(facets, groupRef);
  if (together || bandComputerId === undefined || !sourceCatalog) return sharedFacet;
  const ownGroupId = sharedFacet?.bySource.get(sk)?.group?.id ?? null;
  const ownFacets = buildSharedLabelFacets([sourceCatalog]);
  return (
    (ownGroupId ? ownFacets.find(candidate => candidate.group?.id === ownGroupId) : undefined) ??
    findFacetByGroupRef(ownFacets, groupRef) ??
    sharedFacet
  );
}
