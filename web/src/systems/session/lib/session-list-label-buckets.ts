import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
import { sessionListParentId } from "./session-hierarchy";
import type { SharedLabelChoice, SharedLabelFacet } from "./session-labels-model";
import type {
  SessionLabelBucket,
  SessionLabelPayload,
  SessionLabelRef,
} from "./session-labels-types";
import type { OfflineLabelProfileMatch } from "./session-offline-catalog";
import { sessionRowKeyFor } from "./session-row-ref";
import type { SessionCatalogPageResponse, SessionPayload } from "../types";

export interface LabelBucketSpec {
  key: string;
  bucketId: string | null;
  /** Per-profile bucket target map when aggregating multiple profiles on one computer. */
  bucketIdBySource?: ReadonlyMap<string, string | null>;
  /** Per-profile server head counts when aggregating multiple profiles on one computer. */
  countBySource?: ReadonlyMap<string, number>;
  /** Test ID suffix for `${testIdPrefix}-label-section-${testIdSuffix}`. */
  testIdSuffix: string;
  /** Fold key identifier (`null` for `No {group}`). */
  foldBucketId: string | null;
  name: string;
  color: string | null;
  archived: boolean;
  /** Server-reported live total (`undefined` when offline or unavailable). */
  count: number | undefined;
  /** True when built strictly from cached offline matches (never displays cached length as total). */
  offline?: boolean;
}

function sharedChoiceKey(choice: SharedLabelChoice): string {
  return choice.archived || choice.ambiguous
    ? `${choice.anchor.computerId}:${choice.anchor.profileId}:${choice.anchor.id}`
    : choice.label.name_key;
}

export function missingGroupDisplayName(
  facet: SharedLabelFacet | undefined,
  groupRef: SessionLabelRef
): string {
  return facet?.group?.name || groupRef.fallbackGroupName || groupRef.fallbackName || "label";
}

export function resolveSingleProfileLabelBuckets(
  options: {
    facet: SharedLabelFacet | undefined;
    groupRef: SessionLabelRef;
    sourceKey: string;
    missingAxis: boolean;
    serverBuckets: readonly SessionLabelBucket[] | undefined;
    missingAxisTotal: number | undefined;
  },
  locale: Locale = getLocale()
): LabelBucketSpec[] {
  const { facet, groupRef, sourceKey, missingAxis, serverBuckets, missingAxisTotal } = options;
  const missingName = missingGroupDisplayName(facet, groupRef);

  if (missingAxis || !facet || !facet.group) {
    if (missingAxisTotal === undefined || missingAxisTotal <= 0) return [];
    return [
      {
        key: "__none__",
        bucketId: null,
        testIdSuffix: "none",
        foldBucketId: null,
        name: m.session_list_no_value({ value: missingName }, { locale }),
        color: null,
        archived: false,
        count: missingAxisTotal,
      },
    ];
  }

  const counts = new Map<string, number>();
  const archivedFromServer = new Map<string, NonNullable<SessionLabelBucket["archived_label"]>>();
  for (const bucket of serverBuckets ?? []) {
    counts.set(bucket.label_id ?? "__none__", bucket.total);
    if (bucket.label_id && bucket.archived_label) {
      archivedFromServer.set(bucket.label_id, bucket.archived_label);
    }
  }
  const hasServerCounts = serverBuckets !== undefined;
  const seen = new Set<string>();
  const result: LabelBucketSpec[] = [];

  for (const choice of facet.options) {
    const local = choice.bySource.get(sourceKey);
    if (!local) continue;
    const count = counts.get(local.label.id) ?? 0;
    // List hides empty label sections; archived buckets appear only when used (`_uiux.md` §E).
    if (hasServerCounts && count === 0) continue;
    if (!hasServerCounts && choice.archived) continue;
    seen.add(local.label.id);
    result.push({
      key: local.label.id,
      bucketId: local.label.id,
      testIdSuffix: local.label.id,
      foldBucketId: local.label.id,
      name: choice.label.name,
      color: choice.label.color,
      archived: choice.archived,
      count,
    });
  }

  for (const [id, archivedLabel] of archivedFromServer) {
    if (seen.has(id)) continue;
    const count = counts.get(id) ?? 0;
    if (count === 0) continue;
    result.push({
      key: id,
      bucketId: id,
      testIdSuffix: id,
      foldBucketId: id,
      name: archivedLabel.name,
      color: archivedLabel.color,
      archived: true,
      count,
    });
  }

  const missingCount = counts.get("__none__") ?? 0;
  if (!hasServerCounts || missingCount > 0) {
    result.push({
      key: "__none__",
      bucketId: null,
      testIdSuffix: "none",
      foldBucketId: null,
      name: m.session_list_no_value({ value: missingName }, { locale }),
      color: null,
      archived: false,
      count: missingCount,
    });
  }
  return result;
}

export interface MultiProfileHeadEntry {
  sourceKey: string;
  missingGroupingAxis: boolean;
  response: SessionCatalogPageResponse;
}

function addSourceCount(map: Map<string, number>, key: string, delta: number) {
  map.set(key, (map.get(key) ?? 0) + delta);
}

/**
 * Aggregates exact bucket totals across all healthy profiles on one computer, preserving that
 * computer's own active choice order, keeping archived IDs distinct from recreated active labels,
 * rolling missing-axis profiles into `No {group}`, and hiding empty buckets.
 */
export function aggregateMultiProfileLabelBuckets(
  options: {
    computerFacet: SharedLabelFacet | undefined;
    fallbackFacet: SharedLabelFacet | undefined;
    groupRef: SessionLabelRef;
    entries: readonly MultiProfileHeadEntry[];
  },
  locale: Locale = getLocale()
): LabelBucketSpec[] {
  const { computerFacet, fallbackFacet, groupRef, entries } = options;
  const facet = computerFacet ?? fallbackFacet;
  const missingName = missingGroupDisplayName(facet, groupRef);

  const choiceBySourceLabel = new Map<string, SharedLabelChoice>();
  for (const choice of computerFacet?.options ?? []) {
    for (const [sk, match] of choice.bySource) {
      choiceBySourceLabel.set(`${sk}::${match.label.id}`, choice);
    }
  }

  const activeCounts = new Map<
    string,
    {
      choice: SharedLabelChoice;
      count: number;
      bySource: Map<string, string | null>;
      countBySource: Map<string, number>;
    }
  >();
  const archivedEntries = new Map<
    string,
    {
      labelId: string;
      label: SessionLabelPayload;
      count: number;
      bySource: Map<string, string | null>;
      countBySource: Map<string, number>;
    }
  >();
  let noneCount = 0;
  const noneBySource = new Map<string, string | null>();
  const noneCountBySource = new Map<string, number>();

  for (const entry of entries) {
    if (entry.missingGroupingAxis) {
      const total = entry.response.page.total ?? 0;
      if (total > 0) {
        noneCount += total;
        noneBySource.set(entry.sourceKey, null);
        addSourceCount(noneCountBySource, entry.sourceKey, total);
      }
      continue;
    }
    for (const bucket of entry.response.label_buckets ?? []) {
      if (bucket.total <= 0) continue;
      if (bucket.label_id === null) {
        noneCount += bucket.total;
        noneBySource.set(entry.sourceKey, null);
        addSourceCount(noneCountBySource, entry.sourceKey, bucket.total);
        continue;
      }
      const choice = choiceBySourceLabel.get(`${entry.sourceKey}::${bucket.label_id}`);
      if (choice && !choice.archived) {
        const key = sharedChoiceKey(choice);
        let acc = activeCounts.get(key);
        if (!acc) {
          acc = { choice, count: 0, bySource: new Map(), countBySource: new Map() };
          activeCounts.set(key, acc);
        }
        acc.count += bucket.total;
        acc.bySource.set(entry.sourceKey, bucket.label_id);
        addSourceCount(acc.countBySource, entry.sourceKey, bucket.total);
        continue;
      }
      const archivedLabel = bucket.archived_label ?? choice?.label;
      if (!archivedLabel) continue;
      const archivedKey = `archived:${entry.sourceKey}:${bucket.label_id}`;
      let acc = archivedEntries.get(archivedKey);
      if (!acc) {
        acc = {
          labelId: bucket.label_id,
          label: archivedLabel,
          count: 0,
          bySource: new Map(),
          countBySource: new Map(),
        };
        archivedEntries.set(archivedKey, acc);
      }
      acc.count += bucket.total;
      acc.bySource.set(entry.sourceKey, bucket.label_id);
      addSourceCount(acc.countBySource, entry.sourceKey, bucket.total);
    }
  }

  const result: LabelBucketSpec[] = [];
  for (const choice of computerFacet?.options ?? []) {
    if (choice.archived) continue;
    const key = sharedChoiceKey(choice);
    const acc = activeCounts.get(key);
    if (!acc || acc.count <= 0) continue;
    const singleId = acc.bySource.size === 1 ? ([...acc.bySource.values()][0] ?? null) : null;
    const suffix = singleId ?? key;
    result.push({
      key,
      bucketId: singleId,
      bucketIdBySource: acc.bySource,
      countBySource: acc.countBySource,
      testIdSuffix: suffix,
      foldBucketId: suffix,
      name: choice.label.name,
      color: choice.label.color,
      archived: false,
      count: acc.count,
    });
  }

  for (const [key, acc] of archivedEntries) {
    if (acc.count <= 0) continue;
    result.push({
      key,
      bucketId: acc.labelId,
      bucketIdBySource: acc.bySource,
      countBySource: acc.countBySource,
      testIdSuffix: acc.labelId,
      foldBucketId: acc.labelId,
      name: acc.label.name,
      color: acc.label.color,
      archived: true,
      count: acc.count,
    });
  }

  if (noneCount > 0) {
    result.push({
      key: "__none__",
      bucketId: null,
      bucketIdBySource: noneBySource,
      countBySource: noneCountBySource,
      testIdSuffix: "none",
      foldBucketId: null,
      name: m.session_list_no_value({ value: missingName }, { locale }),
      color: null,
      archived: false,
      count: noneCount,
    });
  }

  return result;
}

/**
 * Computes the effective section header count excluding unavailable profiles (`#212`).
 * Offline buckets never report cached match counts as live totals (`#250`, `#254`).
 */
export function labelBucketEffectiveCount(
  bucket: LabelBucketSpec,
  unavailableSpecKeys?: ReadonlySet<string>,
  healthyTotal?: number
): number | undefined {
  if (bucket.offline) return undefined;
  if (!unavailableSpecKeys || unavailableSpecKeys.size === 0) {
    return healthyTotal ?? bucket.count;
  }
  if (healthyTotal !== undefined) return healthyTotal;
  if (!bucket.countBySource || bucket.countBySource.size === 0) return undefined;
  let healthySum = 0;
  let healthySources = 0;
  for (const [sk, count] of bucket.countBySource) {
    if (unavailableSpecKeys.has(sk)) continue;
    healthySum += count;
    healthySources += 1;
  }
  return healthySources > 0 ? healthySum : undefined;
}

/** Accessible label for a single-computer label section header. */
export function formatLabelBucketAriaLabel(
  bucket: LabelBucketSpec,
  displayCount: number | undefined,
  partial = false,
  locale: Locale = getLocale()
): string {
  const base = bucket.archived
    ? m.session_list_name_archived({ name: bucket.name }, { locale })
    : bucket.name;
  if (bucket.offline) return m.session_list_base_cached_offline_matches({ base }, { locale });
  if (displayCount === undefined)
    return m.session_list_base_count_unavailable({ base }, { locale });
  return partial
    ? m.session_list_base_display_count_partial({ base, display_count: displayCount }, { locale })
    : `${base}, ${displayCount}`;
}

export interface OfflineGroupedLabelBucket {
  bucket: LabelBucketSpec;
  sessions: SessionPayload[];
}

function appendBucketThreadRows(
  target: Map<string, SessionPayload>,
  session: SessionPayload,
  rowsById: ReadonlyMap<string, SessionPayload>
) {
  target.set(sessionRowKeyFor(session), session);
  const visited = new Set<string>([session.id]);
  let parentId = sessionListParentId(session);
  while (parentId && !visited.has(parentId)) {
    visited.add(parentId);
    const parent = rowsById.get(parentId);
    if (!parent) break;
    const key = sessionRowKeyFor(parent);
    if (!target.has(key)) target.set(key, parent);
    parentId = sessionListParentId(parent);
  }
}

/**
 * Partitions cached offline label matches (`readCachedOfflineLabelMatchesForComputer`) into
 * read-only grouped sections without fabricating live totals (`count: undefined`).
 * Rows whose root lacks explicit `session_labels` on a profile that owns the grouping axis
 * fail closed and are omitted rather than guessing `No {group}`.
 */
export function buildOfflineGroupedLabelBuckets(
  options: {
    computerFacet: SharedLabelFacet | undefined;
    fallbackFacet: SharedLabelFacet | undefined;
    groupRef: SessionLabelRef;
    byProfile: readonly OfflineLabelProfileMatch[];
  },
  locale: Locale = getLocale()
): OfflineGroupedLabelBucket[] {
  const { computerFacet, fallbackFacet, groupRef, byProfile } = options;
  const facet = computerFacet ?? fallbackFacet;
  const missingName = missingGroupDisplayName(facet, groupRef);

  const choiceBySourceLabel = new Map<string, SharedLabelChoice>();
  for (const choice of facet?.options ?? []) {
    for (const [sk, match] of choice.bySource) {
      choiceBySourceLabel.set(`${sk}::${match.label.id}`, choice);
    }
  }

  const activeRows = new Map<
    string,
    { choice: SharedLabelChoice; singleLabelId: string | null; rows: Map<string, SessionPayload> }
  >();
  const archivedRows = new Map<
    string,
    { labelId: string; label: SessionLabelPayload; rows: Map<string, SessionPayload> }
  >();
  const noneRows = new Map<string, SessionPayload>();

  for (const entry of byProfile) {
    const rowsById = new Map<string, SessionPayload>();
    for (const row of entry.sessions) rowsById.set(row.id, row);
    for (const ancestor of entry.ancestors) {
      if (!rowsById.has(ancestor.id)) rowsById.set(ancestor.id, ancestor);
    }

    for (const session of entry.sessions) {
      if (entry.missingGroupingAxis || !entry.sourceGroupId) {
        appendBucketThreadRows(noneRows, session, rowsById);
        continue;
      }
      const rootId =
        session.label_root_id ?? (!sessionListParentId(session) ? session.id : undefined);
      const root = rootId ? rowsById.get(rootId) : undefined;
      if (!root || !Array.isArray(root.session_labels)) continue;
      const inGroup = root.session_labels.filter(label => label.group_id === entry.sourceGroupId);
      if (inGroup.length === 0) {
        appendBucketThreadRows(noneRows, session, rowsById);
        continue;
      }
      for (const assigned of inGroup) {
        const choice = choiceBySourceLabel.get(`${entry.sourceKey}::${assigned.id}`);
        if (choice && !choice.archived) {
          const key = sharedChoiceKey(choice);
          let acc = activeRows.get(key);
          if (!acc) {
            const singleLabelId = choice.bySource.size === 1 ? assigned.id : null;
            acc = { choice, singleLabelId, rows: new Map() };
            activeRows.set(key, acc);
          }
          appendBucketThreadRows(acc.rows, session, rowsById);
          continue;
        }
        const archivedKey = `archived:${entry.sourceKey}:${assigned.id}`;
        let acc = archivedRows.get(archivedKey);
        if (!acc) {
          acc = { labelId: assigned.id, label: choice?.label ?? assigned, rows: new Map() };
          archivedRows.set(archivedKey, acc);
        }
        appendBucketThreadRows(acc.rows, session, rowsById);
      }
    }
  }

  const result: OfflineGroupedLabelBucket[] = [];
  for (const choice of facet?.options ?? []) {
    if (choice.archived) continue;
    const key = sharedChoiceKey(choice);
    const acc = activeRows.get(key);
    if (!acc || acc.rows.size === 0) continue;
    const suffix = acc.singleLabelId ?? key;
    result.push({
      bucket: {
        key,
        bucketId: acc.singleLabelId,
        testIdSuffix: suffix,
        foldBucketId: suffix,
        name: choice.label.name,
        color: choice.label.color,
        archived: false,
        count: undefined,
        offline: true,
      },
      sessions: [...acc.rows.values()],
    });
  }

  for (const [key, acc] of archivedRows) {
    if (acc.rows.size === 0) continue;
    result.push({
      bucket: {
        key,
        bucketId: acc.labelId,
        testIdSuffix: acc.labelId,
        foldBucketId: acc.labelId,
        name: acc.label.name,
        color: acc.label.color,
        archived: true,
        count: undefined,
        offline: true,
      },
      sessions: [...acc.rows.values()],
    });
  }

  if (noneRows.size > 0) {
    result.push({
      bucket: {
        key: "__none__",
        bucketId: null,
        testIdSuffix: "none",
        foldBucketId: null,
        name: m.session_list_no_value({ value: missingName }, { locale }),
        color: null,
        archived: false,
        count: undefined,
        offline: true,
      },
      sessions: [...noneRows.values()],
    });
  }

  return result;
}
