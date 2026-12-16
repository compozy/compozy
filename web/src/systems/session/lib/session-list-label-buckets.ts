import type { SharedLabelChoice, SharedLabelFacet } from "./session-labels-model";
import type {
  SessionLabelBucket,
  SessionLabelPayload,
  SessionLabelRef,
} from "./session-labels-types";
import type { SessionCatalogPageResponse } from "../types";

export interface LabelBucketSpec {
  key: string;
  bucketId: string | null;
  /** Per-profile bucket target map when aggregating multiple profiles on one computer. */
  bucketIdBySource?: ReadonlyMap<string, string | null>;
  /** Test ID suffix for `${testIdPrefix}-label-section-${testIdSuffix}`. */
  testIdSuffix: string;
  /** Fold key identifier (`null` for `No {group}`). */
  foldBucketId: string | null;
  name: string;
  color: string | null;
  archived: boolean;
  count: number;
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

export function resolveSingleProfileLabelBuckets(options: {
  facet: SharedLabelFacet | undefined;
  groupRef: SessionLabelRef;
  sourceKey: string;
  missingAxis: boolean;
  serverBuckets: readonly SessionLabelBucket[] | undefined;
  missingAxisTotal: number | undefined;
}): LabelBucketSpec[] {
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
        name: `No ${missingName}`,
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
      name: `No ${missingName}`,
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

/**
 * Aggregates exact bucket totals across all healthy profiles on one computer, preserving that
 * computer's own active choice order, keeping archived IDs distinct from recreated active labels,
 * rolling missing-axis profiles into `No {group}`, and hiding empty buckets.
 */
export function aggregateMultiProfileLabelBuckets(options: {
  computerFacet: SharedLabelFacet | undefined;
  fallbackFacet: SharedLabelFacet | undefined;
  groupRef: SessionLabelRef;
  entries: readonly MultiProfileHeadEntry[];
}): LabelBucketSpec[] {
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
    { choice: SharedLabelChoice; count: number; bySource: Map<string, string | null> }
  >();
  const archivedEntries = new Map<
    string,
    {
      labelId: string;
      label: SessionLabelPayload;
      count: number;
      bySource: Map<string, string | null>;
    }
  >();
  let noneCount = 0;
  const noneBySource = new Map<string, string | null>();

  for (const entry of entries) {
    if (entry.missingGroupingAxis) {
      const total = entry.response.page.total ?? 0;
      if (total > 0) {
        noneCount += total;
        noneBySource.set(entry.sourceKey, null);
      }
      continue;
    }
    for (const bucket of entry.response.label_buckets ?? []) {
      if (bucket.total <= 0) continue;
      if (bucket.label_id === null) {
        noneCount += bucket.total;
        noneBySource.set(entry.sourceKey, null);
        continue;
      }
      const choice = choiceBySourceLabel.get(`${entry.sourceKey}::${bucket.label_id}`);
      if (choice && !choice.archived) {
        const key = sharedChoiceKey(choice);
        let acc = activeCounts.get(key);
        if (!acc) {
          acc = { choice, count: 0, bySource: new Map() };
          activeCounts.set(key, acc);
        }
        acc.count += bucket.total;
        acc.bySource.set(entry.sourceKey, bucket.label_id);
        continue;
      }
      const archivedLabel = bucket.archived_label ?? choice?.label;
      if (!archivedLabel) continue;
      const archivedKey = `archived:${entry.sourceKey}:${bucket.label_id}`;
      let acc = archivedEntries.get(archivedKey);
      if (!acc) {
        acc = { labelId: bucket.label_id, label: archivedLabel, count: 0, bySource: new Map() };
        archivedEntries.set(archivedKey, acc);
      }
      acc.count += bucket.total;
      acc.bySource.set(entry.sourceKey, bucket.label_id);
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
      testIdSuffix: "none",
      foldBucketId: null,
      name: `No ${missingName}`,
      color: null,
      archived: false,
      count: noneCount,
    });
  }

  return result;
}
