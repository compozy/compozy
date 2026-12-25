import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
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
  compareSessionThreadSortKeys,
  sessionThreadSortKey,
  togetherPageTarget,
  type NextTogetherComputer,
  type SessionThreadSortKey,
  type TogetherFlatPageEntry,
  type TogetherMergedRow,
} from "./session-list-together";
import type { SessionListSort } from "./session-list-preferences";
import type { SessionCatalogPageResponse, SessionListFilters, SessionPayload } from "../types";

/** Re-exports the single shared catalog page label contract check for wire and cached reads. */
export function isValidTogetherLabelPage(
  filters: SessionListFilters,
  page: SessionCatalogPageResponse,
  locale: Locale = getLocale()
): boolean {
  return isValidSessionCatalogPageLabelContract(filters, page, undefined, locale);
}

export {
  buildTogetherFlatAvailability,
  isDeniedLabelReadError,
  isFailedTogetherLabelSlot,
  reconcileTogetherLabelFailures,
  type TogetherDeniedFailure,
  type TogetherLabelQueryResultState,
  type TogetherLabelQuerySlotState,
  type TogetherLabelSpecFailure,
  type TogetherRetryableFailure,
} from "./session-list-together-availability";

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

/**
 * Merges individual label-page rows (`label_view: "rows"`, e.g. Kanban Status columns,
 * Status label swimlanes, and Archive/Later shelves) across sources using the exact Go
 * `session_label_page.go` non-label row ordering (key, direction, and descending row ID tie-break),
 * without grouping child sessions under their root.
 */
export function mergeTogetherLabelRows(
  entries: readonly TogetherFlatPageEntry[],
  sort: SessionListSort,
  locale: Locale = getLocale()
): { rows: TogetherMergedRow[]; next: NextTogetherComputer | null } {
  const keyed: Array<{ row: TogetherMergedRow; key: SessionThreadSortKey }> = [];
  let next: NextTogetherComputer | null = null;
  let tailKey: SessionThreadSortKey | null = null;

  for (const entry of entries) {
    const computerId = normalizeComputerId(entry.source.key);
    const target = togetherPageTarget(entry);
    const trackTail = entries.length > 1 && target !== null;
    let tail: SessionThreadSortKey | null = null;
    const offline = entry.source.read === "offline";

    for (const session of entry.sessions) {
      const profileId =
        entry.profileId ?? (session.profile_id || session.profile_name || "default");
      const row: TogetherMergedRow = {
        session,
        computerId: entry.source.key,
        computerName: entry.source.name,
        offline,
      };
      const key = sessionThreadSortKey(
        {
          owner: session,
          ownerId: session.id,
          computerId,
          profileId,
        },
        sort,
        locale
      );
      keyed.push({ row, key });
      if (trackTail && (!tail || compareSessionThreadSortKeys(key, tail) > 0)) {
        tail = key;
      }
    }

    if (
      target &&
      (!next || (tailKey && (!tail || compareSessionThreadSortKeys(tail, tailKey) < 0)))
    ) {
      next = target;
      tailKey = tail;
    }
  }

  keyed.sort((left, right) => compareSessionThreadSortKeys(left.key, right.key));

  let end = keyed.length;
  if (tailKey) {
    let start = 0;
    while (start < end) {
      const mid = Math.floor((start + end) / 2);
      if (compareSessionThreadSortKeys(keyed[mid]!.key, tailKey) > 0) end = mid;
      else start = mid + 1;
    }
  }

  const visible: TogetherMergedRow[] = [];
  for (let i = 0; i < end; i++) visible.push(keyed[i]!.row);
  return { rows: visible, next };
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
export function sumTogetherLabelBuckets(
  options: {
    facet: SharedLabelFacet;
    sources: ReadonlyArray<{
      computerId: ComputerId;
      profileId: string;
      hasGroup: boolean;
      buckets?: ReadonlyArray<{ label_id: string | null; total: number }>;
      missingAxisTotal?: number;
    }>;
  },
  locale: Locale = getLocale()
): TogetherLabelBucketSummary[] {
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
    name: m.session_list_no_value({ value: facet.group?.name ?? "label" }, { locale }),
    color: null,
    archived: false,
    total: missingTotal,
  });

  return result;
}
