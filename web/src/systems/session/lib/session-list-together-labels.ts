import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import type { DataScope } from "@/systems/workspace";

import { isValidSessionCatalogPageLabelContract } from "./session-catalog-label-contract";
import { asListContext, withCatalogAncestors } from "./session-catalog-ancestors";
import { sourceCatalogKey, type SharedLabelFacet } from "./session-labels-model";
import {
  buildCommonLabelRankMap,
  commonLabelSortTuple,
  compareCommonLabelSortTuples,
  type CommonLabelSortTuple,
} from "./session-labels-query-model";
import { normalizeSessionListFilters } from "./session-list-query";
import {
  togetherPageTarget,
  type NextTogetherComputer,
  type TogetherFlatPageEntry,
  type TogetherMergedRow,
} from "./session-list-together";
import type { SessionCatalogPageResponse, SessionListFilters, SessionPayload } from "../types";

/** Re-exports the single shared catalog page label contract check for wire and cached reads. */
export function isValidTogetherLabelPage(
  filters: SessionListFilters,
  page: SessionCatalogPageResponse
): boolean {
  return isValidSessionCatalogPageLabelContract(filters, page);
}

/** True when a catalog read error represents revoked/forbidden access (403) rather than a retryable failure. */
export function isDeniedLabelReadError(error: unknown): boolean {
  if (!error || typeof error !== "object") return false;
  if (Reflect.get(error, "status") === 403) return true;
  const code = Reflect.get(error, "code") ?? Reflect.get(error, "labelCode");
  return code === "session_label_forbidden";
}

export interface TogetherLabelSpecFailure {
  kind: "error" | "denied";
  sinceDataUpdateCount: number;
}

export interface TogetherLabelQuerySlotState {
  specKey: string;
  cursor: string | undefined;
  filters: SessionListFilters;
  active: boolean;
}

export interface TogetherLabelQueryResultState {
  data?: SessionCatalogPageResponse;
  isError: boolean;
  error?: unknown;
  dataUpdateCount: number;
}

export function isFailedTogetherLabelSlot(
  filters: SessionListFilters,
  query: Pick<TogetherLabelQueryResultState, "data" | "isError"> | undefined
): boolean {
  if (!query) return false;
  if (query.isError) return true;
  return Boolean(query.data && !isValidTogetherLabelPage(filters, query.data));
}

/**
 * Reconciles per-profile failure gating for label-constrained Together reads:
 * - Any failed or invalid head/continuation page removes the whole profile (`specKey`) from live
 *   merge/counts and drops its saved continuation cursors so stale rows never leak and failed
 *   cursors never replay.
 * - Healthy sibling profiles on the same computer keep both their rows and continuation cursors.
 * - A failed/denied profile recovers only when its page-1 (`cursor: undefined`) query delivers a
 *   newer valid response (`dataUpdateCount > sinceDataUpdateCount`).
 */
export function reconcileTogetherLabelFailures(options: {
  slots: readonly TogetherLabelQuerySlotState[];
  queries: readonly (TogetherLabelQueryResultState | undefined)[];
  previousFailed: Readonly<Record<string, TogetherLabelSpecFailure>>;
  previousBySource: Readonly<Record<string, string[]>>;
}): {
  failed: Record<string, TogetherLabelSpecFailure>;
  bySource: Record<string, string[]>;
  changed: boolean;
} {
  const { slots, queries, previousFailed, previousBySource } = options;
  const headBySpec = new Map<
    string,
    { slot: TogetherLabelQuerySlotState; query: TogetherLabelQueryResultState | undefined }
  >();
  const detectedBySpec = new Map<string, "error" | "denied">();

  for (let index = 0; index < slots.length; index++) {
    const slot = slots[index]!;
    const query = queries[index];
    if (slot.cursor === undefined) {
      headBySpec.set(slot.specKey, { slot, query });
    }
    if (!slot.active || !isFailedTogetherLabelSlot(slot.filters, query)) continue;
    const kind = isDeniedLabelReadError(query?.error) ? "denied" : "error";
    if (detectedBySpec.get(slot.specKey) !== "denied") {
      detectedBySpec.set(slot.specKey, kind);
    }
  }

  const nextFailed: Record<string, TogetherLabelSpecFailure> = {};
  const nextBySource: Record<string, string[]> = { ...previousBySource };
  let changed = false;

  for (const [specKey, entry] of Object.entries(previousFailed)) {
    const head = headBySpec.get(specKey);
    if (!head || !head.slot.active) {
      changed = true;
      continue;
    }
    const detected = detectedBySpec.get(specKey);
    if (detected) {
      const sinceDataUpdateCount = head.query?.dataUpdateCount ?? entry.sinceDataUpdateCount;
      nextFailed[specKey] = { kind: detected, sinceDataUpdateCount };
      if (entry.kind !== detected || entry.sinceDataUpdateCount !== sinceDataUpdateCount) {
        changed = true;
      }
      if (specKey in nextBySource) {
        delete nextBySource[specKey];
        changed = true;
      }
      continue;
    }
    const headQuery = head.query;
    const headRecovered =
      Boolean(headQuery) &&
      !headQuery!.isError &&
      Boolean(headQuery!.data) &&
      isValidTogetherLabelPage(head.slot.filters, headQuery!.data!) &&
      headQuery!.dataUpdateCount > entry.sinceDataUpdateCount;
    if (headRecovered) {
      changed = true;
      if (specKey in nextBySource) {
        delete nextBySource[specKey];
        changed = true;
      }
    } else {
      nextFailed[specKey] = entry;
      if (specKey in nextBySource) {
        delete nextBySource[specKey];
        changed = true;
      }
    }
  }

  for (const [specKey, kind] of detectedBySpec) {
    if (specKey in nextFailed) continue;
    const head = headBySpec.get(specKey);
    nextFailed[specKey] = {
      kind,
      sinceDataUpdateCount: head?.query?.dataUpdateCount ?? 0,
    };
    changed = true;
    if (specKey in nextBySource) {
      delete nextBySource[specKey];
      changed = true;
    }
  }

  return {
    failed: changed ? nextFailed : (previousFailed as Record<string, TogetherLabelSpecFailure>),
    bySource: changed ? nextBySource : (previousBySource as Record<string, string[]>),
    changed,
  };
}

/** Builds a stable signature over translated per-source specs, revisions, order, and readiness. */
export function buildTogetherContinuationSignature(input: {
  scope: DataScope | null;
  shelf: string;
  sort: string;
  hasLabelConstraints: boolean;
  labelBucketKey: string | null;
  querySpecs: readonly {
    specKey: string;
    source: { read: string };
    emptyRemoteMatch: boolean;
    filters: SessionListFilters;
  }[];
  labelSortFacet: SharedLabelFacet | undefined;
}): string {
  const specs = input.querySpecs.map(spec => ({
    key: spec.specKey,
    read: spec.source.read,
    empty: spec.emptyRemoteMatch,
    filters: normalizeSessionListFilters({
      ...spec.filters,
      skip_total: spec.filters.skip_total ?? true,
    }),
  }));
  let labelOrder: string[][] | null = null;
  if (input.hasLabelConstraints && input.labelSortFacet) {
    labelOrder = [];
    for (const choice of input.labelSortFacet.options) {
      if (choice.archived) continue;
      const entries: string[] = [];
      for (const [sk, entry] of choice.bySource) {
        entries.push(`${sk}\u0000${entry.label.id}`);
      }
      entries.sort();
      labelOrder.push(entries);
    }
  }
  return JSON.stringify([
    input.scope,
    input.shelf,
    input.sort,
    input.hasLabelConstraints,
    input.labelBucketKey,
    specs,
    labelOrder,
  ]);
}

export interface TogetherLabelThreadUnit {
  rootKey: string;
  tuple: CommonLabelSortTuple;
  rows: TogetherMergedRow[];
}

export interface TogetherLabelMergeResult {
  rows: TogetherMergedRow[];
  units: TogetherLabelThreadUnit[];
  next: NextTogetherComputer | null;
}

/**
 * Merges whole root threads across multiple computers under one shared label sort order
 * (`ADR-002`, `_spec.md` §Combined reads #4–5, UT-009).
 *
 * - Ranks each root thread by `commonLabelSortTuple` (`valueClass ASC, commonRank ASC,
 *   archivedSourceOrder ASC, archivedPosition ASC, archivedValueId ASC, createdAt DESC,
 *   rootId DESC, computerId ASC, profileId ASC`).
 * - Keeps every thread's members & context ancestors intact (never merging by session ID alone).
 * - Bounds the emitted prefix by the earliest unfinished live source's tail tuple and reports
 *   only the blocking source whose cursor must advance next.
 */
export function mergeTogetherLabelThreads(
  entries: readonly TogetherFlatPageEntry[],
  options: {
    facet: SharedLabelFacet | undefined;
    sourceOrder: readonly string[];
  }
): TogetherLabelMergeResult {
  const rankMap = buildCommonLabelRankMap(options.facet, options.sourceOrder);
  const sourceOrderIndex = new Map(options.sourceOrder.map((key, index) => [key, index]));
  const allUnits: TogetherLabelThreadUnit[] = [];
  let next: NextTogetherComputer | null = null;
  let frontier: CommonLabelSortTuple | null = null;

  for (let entryIndex = 0; entryIndex < entries.length; entryIndex++) {
    const entry = entries[entryIndex]!;
    const computerId = normalizeComputerId(entry.source.key);
    const offline = entry.source.read === "offline";
    const target = togetherPageTarget(entry);
    const trackTail = entries.length > 1 && target !== null;

    // Group rows by (computerId, profile, rootId) keeping source member order intact.
    const grouped = new Map<
      string,
      { rootSession: SessionPayload; rows: TogetherMergedRow[]; profileId: string }
    >();
    const rootOrder: string[] = [];
    const ancestorsById = new Map<string, SessionPayload>();
    for (const ancestor of entry.ancestors ?? []) {
      ancestorsById.set(ancestor.id, ancestor);
    }

    for (const session of entry.sessions) {
      const profileId = entry.profileId ?? (session.profile_name || "default");
      const rootId = session.label_root_id || session.id;
      const rootKey = `${computerId}\u0000${profileId}\u0000${rootId}`;
      const row: TogetherMergedRow = {
        session,
        computerId: entry.source.key,
        computerName: entry.source.name,
        offline,
      };
      const existing = grouped.get(rootKey);
      if (existing) {
        existing.rows.push(row);
        if (session.id === rootId) existing.rootSession = session;
      } else {
        grouped.set(rootKey, { rootSession: session, rows: [row], profileId });
        rootOrder.push(rootKey);
      }
    }

    let sourceTail: CommonLabelSortTuple | null = null;
    for (const rootKey of rootOrder) {
      const bucket = grouped.get(rootKey)!;
      const sk = sourceCatalogKey(computerId, bucket.profileId);
      const localGroupId = options.facet?.bySource.get(sk)?.group?.id ?? null;
      const rootId = bucket.rootSession.label_root_id || bucket.rootSession.id;
      const labelSource =
        bucket.rootSession.id === rootId
          ? bucket.rootSession
          : (ancestorsById.get(rootId) ?? bucket.rootSession);
      const sortKey =
        labelSource.label_sort_key ??
        bucket.rootSession.label_sort_key ??
        bucket.rows.find(item => item.session.label_sort_key)?.session.label_sort_key;
      // Live label-sorted rows must carry the server's `label_sort_key`; only cached offline rows
      // may fall back to `session_labels` because offline reads reuse prior non-sorted pages.
      if (!offline && !sortKey?.root_id?.trim()) continue;
      const fallbackLabel =
        offline && !sortKey && localGroupId
          ? (labelSource.session_labels ?? []).find(label => label.group_id === localGroupId)
          : undefined;
      const derivedSortKey =
        sortKey ??
        (fallbackLabel
          ? {
              value_id: fallbackLabel.id,
              position: fallbackLabel.position,
              archived: fallbackLabel.archived,
              created_at: labelSource.created_at,
              root_id: labelSource.id,
            }
          : undefined);
      const tuple = commonLabelSortTuple({
        sortKey: derivedSortKey,
        session: labelSource,
        computerId,
        profileId: bucket.profileId,
        rankMap,
        sourceIndex: sourceOrderIndex.get(sk) ?? entryIndex,
      });
      allUnits.push({ rootKey, tuple, rows: bucket.rows });
      if (trackTail && (!sourceTail || compareCommonLabelSortTuples(tuple, sourceTail) > 0)) {
        sourceTail = tuple;
      }
    }

    if (
      target &&
      (!next ||
        (frontier && (!sourceTail || compareCommonLabelSortTuples(sourceTail, frontier) < 0)))
    ) {
      next = target;
      frontier = sourceTail;
    }
  }

  allUnits.sort((left, right) => compareCommonLabelSortTuples(left.tuple, right.tuple));

  let emitCount = allUnits.length;
  if (frontier) {
    let low = 0;
    let high = allUnits.length;
    while (low < high) {
      const mid = Math.floor((low + high) / 2);
      if (compareCommonLabelSortTuples(allUnits[mid]!.tuple, frontier) > 0) high = mid;
      else low = mid + 1;
    }
    emitCount = high;
  }

  const emittedUnits = allUnits.slice(0, emitCount);
  const emittedRows: TogetherMergedRow[] = [];
  for (const unit of emittedUnits) {
    for (const row of unit.rows) emittedRows.push(row);
  }

  // Attach context ancestors for emitted threads.
  const hierarchyEntries = entries.filter(entry => entry.ancestors !== undefined);
  if (hierarchyEntries.length === 0) {
    return { rows: emittedRows, units: emittedUnits, next };
  }
  const context: TogetherMergedRow[] = [];
  for (const entry of hierarchyEntries) {
    for (const ancestor of entry.ancestors ?? []) {
      context.push({
        session: asListContext(ancestor),
        computerId: entry.source.key,
        computerName: entry.source.name,
        offline: entry.source.read === "offline",
      });
    }
  }
  return {
    rows: withCatalogAncestors(emittedRows, context, row => row.session),
    units: emittedUnits,
    next,
  };
}

export interface TogetherLabelBucketSummary {
  /** Key: shared choice anchor key for active/archived values, or `"none"` for missing. */
  key: string;
  labelIdBySource: ReadonlyMap<string, string | null>;
  name: string;
  color: string | null;
  archived: boolean;
  total: number;
}

/**
 * Sums exact per-bucket root counts across disjoint responding sources (`_spec.md` §Combined reads #5).
 * Sources without the grouping axis contribute their entire matching thread count to `"none"`.
 */
export function sumTogetherLabelBuckets(options: {
  facet: SharedLabelFacet;
  sources: ReadonlyArray<{
    computerId: ComputerId;
    profileId: string;
    hasGroup: boolean;
    buckets?: ReadonlyArray<{ label_id: string | null; total: number }>;
    missingAxisTotal?: number;
  }>;
}): TogetherLabelBucketSummary[] {
  const { facet, sources } = options;
  const countsBySourceBucket = new Map<string, number>();
  let missingTotal = 0;

  for (const source of sources) {
    const sk = sourceCatalogKey(source.computerId, source.profileId);
    if (!source.hasGroup) {
      missingTotal += source.missingAxisTotal ?? 0;
      continue;
    }
    for (const bucket of source.buckets ?? []) {
      if (bucket.label_id === null) {
        missingTotal += bucket.total;
      } else {
        countsBySourceBucket.set(`${sk}\u0000${bucket.label_id}`, bucket.total);
      }
    }
  }

  const result: TogetherLabelBucketSummary[] = [];
  for (const choice of facet.options) {
    let total = 0;
    const labelIdBySource = new Map<string, string | null>();
    for (const [sk, entry] of choice.bySource) {
      labelIdBySource.set(sk, entry.label.id);
      total += countsBySourceBucket.get(`${sk}\u0000${entry.label.id}`) ?? 0;
    }
    result.push({
      key: `${choice.anchor.computerId}:${choice.anchor.profileId}:${choice.anchor.id}`,
      labelIdBySource,
      name: choice.label.name,
      color: choice.label.color,
      archived: choice.archived,
      total,
    });
  }

  const missingMap = new Map<string, string | null>();
  for (const source of sources) {
    missingMap.set(sourceCatalogKey(source.computerId, source.profileId), null);
  }
  result.push({
    key: "none",
    labelIdBySource: missingMap,
    name: `No ${facet.group?.name ?? "label"}`,
    color: null,
    archived: false,
    total: missingTotal,
  });

  return result;
}
