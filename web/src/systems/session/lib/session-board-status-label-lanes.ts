import { isRemoteComputerId, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";

import type { ComputerSessionsSource } from "../hooks/use-computer-sessions-sources";
import type { BoardStatusLaneBucket } from "./session-board-multi-specs";
import {
  formatSharedChoiceTitle,
  sourceCatalogKey,
  type SharedLabelChoice,
  type SharedLabelFacet,
} from "./session-labels-model";
import type {
  SessionLabelBucket,
  SessionLabelPayload,
  SessionLabelRef,
  SessionLabelSourceCatalog,
} from "./session-labels-types";
import type { SessionRowComputerInfo } from "./session-list-computer";
import type { OfflineGroupedLabelBucket } from "./session-list-label-buckets";

export interface BoardStatusLabelLane {
  /** Stable lane key (shared anchor key, archived key, or `"none"`). */
  key: string;
  /** Bucket contract consumed by `useSessionsBoardStatusLane`. */
  bucket: BoardStatusLaneBucket;
  /** Fold identifier for `sessionLabelFoldKey("board-lane", ...)`. */
  foldBucketId: string | null;
  /** Suffix for `sessions-board-label-lane-${testIdSuffix}`. */
  testIdSuffix: string;
  name: string;
  color: string | null;
  archived: boolean;
  /** Optional disambiguation when a value exists only on one source in multi-source mode. */
  sourceQualification?: string;
  /** Exact server head total across responding healthy sources (`undefined` if offline/unknown). */
  count: number | undefined;
  /** Per-source head counts so a lane can drop failed/denied profiles from its header total. */
  countBySource: ReadonlyMap<string, number>;
  /** True when built strictly from cached offline matches (never displays cached count as live). */
  offline?: boolean;
}

function addCount(map: Map<string, number>, key: string, delta: number) {
  map.set(key, (map.get(key) ?? 0) + delta);
}

function choiceAnchorKey(choice: SharedLabelChoice): string {
  return `${choice.anchor.computerId}:${choice.anchor.profileId}:${choice.anchor.id}`;
}

export function statusLaneGroupTitle(
  facet: SharedLabelFacet | undefined,
  sharedFacet: SharedLabelFacet | undefined,
  groupRef: SessionLabelRef
): string {
  return (
    facet?.group?.name ||
    sharedFacet?.group?.name ||
    groupRef.fallbackGroupName ||
    groupRef.fallbackName ||
    "label"
  );
}

/**
 * Builds authoritative Kanban Status label swimlanes in catalog/shared order:
 * active values first, used archived values next, and `No {group}` last.
 * Empty buckets (confirmed `0` across every settled source) stay hidden; missing-axis sources
 * contribute their totals to `No {group}`.
 */
export function buildBoardStatusLabelLanes(options: {
  groupRef: SessionLabelRef;
  facet: SharedLabelFacet | undefined;
  sharedFacet: SharedLabelFacet | undefined;
  activeSources: readonly SessionLabelSourceCatalog[];
  sourceBuckets: ReadonlyMap<string, readonly SessionLabelBucket[]>;
  missingAxisTotals: ReadonlyMap<string, number>;
  multiSource: boolean;
  offlineBuckets?: readonly OfflineGroupedLabelBucket[];
}): BoardStatusLabelLane[] {
  const {
    groupRef,
    facet,
    sharedFacet,
    activeSources,
    sourceBuckets,
    missingAxisTotals,
    multiSource,
    offlineBuckets,
  } = options;
  const effectiveFacet = facet ?? sharedFacet;
  const groupTitle = statusLaneGroupTitle(facet, sharedFacet, groupRef);

  if (offlineBuckets) {
    return buildOfflineStatusLabelLanes({
      offlineBuckets,
      facet: effectiveFacet,
      activeSources,
      multiSource,
    });
  }

  const activeCounts = new Map<string, { total: number; bySource: Map<string, number> }>();
  const archivedEntries = new Map<
    string,
    {
      labelId: string;
      sourceKey: string;
      sourceName: string;
      label: SessionLabelPayload;
      total: number;
      bySource: Map<string, number>;
    }
  >();
  let missingTotal = 0;
  let hasMissingData = false;
  const missingCountBySource = new Map<string, number>();

  const choiceBySourceLabel = new Map<string, SharedLabelChoice>();
  for (const choice of effectiveFacet?.options ?? []) {
    for (const [sk, match] of choice.bySource) {
      choiceBySourceLabel.set(`${sk}::${match.label.id}`, choice);
    }
  }

  const sourceByKey = new Map(
    activeSources.map(src => [sourceCatalogKey(src.computerId, src.profileId), src])
  );

  for (const [sk, total] of missingAxisTotals) {
    hasMissingData = true;
    missingTotal += total;
    if (total > 0) addCount(missingCountBySource, sk, total);
  }

  for (const [sk, buckets] of sourceBuckets) {
    const src = sourceByKey.get(sk);
    for (const bucket of buckets) {
      if (bucket.label_id === null) {
        hasMissingData = true;
        missingTotal += bucket.total;
        if (bucket.total > 0) addCount(missingCountBySource, sk, bucket.total);
        continue;
      }
      const choice = choiceBySourceLabel.get(`${sk}::${bucket.label_id}`);
      if (choice && !choice.archived) {
        const key = choiceAnchorKey(choice);
        let acc = activeCounts.get(key);
        if (!acc) {
          acc = { total: 0, bySource: new Map() };
          activeCounts.set(key, acc);
        }
        acc.total += bucket.total;
        if (bucket.total > 0) addCount(acc.bySource, sk, bucket.total);
        continue;
      }
      if (bucket.total <= 0) continue;
      const archivedLabel = bucket.archived_label ?? choice?.label;
      if (!archivedLabel) continue;
      const archivedKey = `archived:${sk}:${bucket.label_id}`;
      let acc = archivedEntries.get(archivedKey);
      if (!acc) {
        acc = {
          labelId: bucket.label_id,
          sourceKey: sk,
          sourceName: src?.computerName ?? "",
          label: archivedLabel,
          total: 0,
          bySource: new Map(),
        };
        archivedEntries.set(archivedKey, acc);
      }
      acc.total += bucket.total;
      addCount(acc.bySource, sk, bucket.total);
    }
  }

  const lanes: BoardStatusLabelLane[] = [];
  for (const choice of effectiveFacet?.options ?? []) {
    if (choice.archived) continue;
    const key = choiceAnchorKey(choice);
    const acc = activeCounts.get(key);
    if (!acc || acc.total <= 0) continue;
    const labelIdBySource = new Map<string, string | null>();
    for (const [sk, match] of choice.bySource) {
      if (sourceByKey.has(sk)) labelIdBySource.set(sk, match.label.id);
    }
    if (labelIdBySource.size === 0) continue;
    const singleId = labelIdBySource.size === 1 ? ([...labelIdBySource.values()][0] ?? null) : null;
    const suffix = singleId ?? choice.label.name_key;
    lanes.push({
      key,
      bucket: { key, isMissing: false, labelIdBySource },
      foldBucketId: singleId ?? key,
      testIdSuffix: suffix,
      name: choice.label.name,
      color: choice.label.color,
      archived: false,
      sourceQualification:
        multiSource && choice.bySource.size === 1
          ? formatSharedChoiceTitle(choice, true)
              .slice(choice.label.name.length)
              .replace(/^ · /, "")
          : undefined,
      count: acc.total,
      countBySource: acc.bySource,
    });
  }

  for (const [key, acc] of archivedEntries) {
    if (acc.total <= 0) continue;
    const labelIdBySource = new Map<string, string | null>([[acc.sourceKey, acc.labelId]]);
    lanes.push({
      key,
      bucket: { key, isMissing: false, labelIdBySource },
      foldBucketId: acc.labelId,
      testIdSuffix: acc.labelId,
      name: acc.label.name,
      color: acc.label.color,
      archived: true,
      sourceQualification: multiSource && acc.sourceName ? acc.sourceName : undefined,
      count: acc.total,
      countBySource: acc.bySource,
    });
  }

  if (hasMissingData && missingTotal > 0) {
    const labelIdBySource = new Map<string, string | null>();
    for (const src of activeSources) {
      labelIdBySource.set(sourceCatalogKey(src.computerId, src.profileId), null);
    }
    lanes.push({
      key: "none",
      bucket: { key: "none", isMissing: true, labelIdBySource },
      foldBucketId: null,
      testIdSuffix: "none",
      name: `No ${groupTitle}`,
      color: null,
      archived: false,
      count: missingTotal,
      countBySource: missingCountBySource,
    });
  }

  return lanes;
}

function buildOfflineStatusLabelLanes(options: {
  offlineBuckets: readonly OfflineGroupedLabelBucket[];
  facet: SharedLabelFacet | undefined;
  activeSources: readonly SessionLabelSourceCatalog[];
  multiSource: boolean;
}): BoardStatusLabelLane[] {
  const { offlineBuckets, facet, activeSources } = options;
  const activeSourceKeys = new Set(
    activeSources.map(src => sourceCatalogKey(src.computerId, src.profileId))
  );
  return offlineBuckets.map(({ bucket }) => {
    const isMissing = bucket.bucketId === null && bucket.testIdSuffix === "none";
    const labelIdBySource = new Map<string, string | null>();
    if (isMissing) {
      for (const sk of activeSourceKeys) labelIdBySource.set(sk, null);
    } else {
      const choice = facet?.options.find(
        option =>
          !option.archived &&
          (option.label.name_key === bucket.key ||
            choiceAnchorKey(option) === bucket.key ||
            option.anchor.id === bucket.bucketId)
      );
      if (choice) {
        for (const [sk, match] of choice.bySource) {
          if (activeSourceKeys.has(sk)) labelIdBySource.set(sk, match.label.id);
        }
      } else if (bucket.bucketId) {
        for (const sk of activeSourceKeys) labelIdBySource.set(sk, bucket.bucketId);
      }
    }
    return {
      key: isMissing ? "none" : bucket.key,
      bucket: { key: isMissing ? "none" : bucket.key, isMissing, labelIdBySource },
      foldBucketId: bucket.foldBucketId,
      testIdSuffix: bucket.testIdSuffix,
      name: bucket.name,
      color: bucket.color,
      archived: bucket.archived,
      count: undefined,
      countBySource: new Map(),
      offline: true,
    };
  });
}

/**
 * Computes the effective lane header count:
 * - Offline lanes never fabricate live totals (`undefined`).
 * - When expanded and all 5 Status columns report exact counts with zero unavailable specs,
 *   sums those 5 Status counts so row-mode child preference (`hideChildren`) matches the cards.
 * - When any profile in the lane failed or was denied, subtracts unavailable sources from
 *   `countBySource` (returning `undefined` if zero healthy sources remain).
 */
export function boardStatusLaneEffectiveCount(options: {
  lane: BoardStatusLabelLane;
  collapsed: boolean;
  columnCounts: readonly (number | undefined)[];
  unavailableSpecKeys: ReadonlySet<string>;
}): number | undefined {
  const { lane, collapsed, columnCounts, unavailableSpecKeys } = options;
  if (lane.offline) return undefined;
  const hasUnavailable = unavailableSpecKeys.size > 0;
  if (!collapsed && columnCounts.length > 0 && columnCounts.every(c => typeof c === "number")) {
    const sum = columnCounts.reduce((acc, c) => acc + (c ?? 0), 0);
    if (!hasUnavailable || sum > 0) return sum;
  }
  if (!hasUnavailable) return lane.count;
  if (lane.countBySource.size === 0) return undefined;
  let healthySum = 0;
  let healthySources = 0;
  for (const [sk, count] of lane.countBySource) {
    if (unavailableSpecKeys.has(sk)) continue;
    healthySum += count;
    healthySources += 1;
  }
  return healthySources > 0 ? healthySum : undefined;
}

export function formatBoardStatusLaneAriaLabel(
  lane: BoardStatusLabelLane,
  displayCount: number | undefined,
  partial: boolean
): string {
  const parts = [lane.name];
  if (lane.archived) parts.push("Archived");
  if (lane.sourceQualification) parts.push(lane.sourceQualification);
  const base = parts.join(" · ");
  if (lane.offline) return `${base}, cached offline matches`;
  if (displayCount === undefined) return `${base}, count unavailable`;
  return partial ? `${base}, ${displayCount} (partial)` : `${base}, ${displayCount}`;
}

/**
 * Synthesizes `ComputerSessionsSource[]` for `useSessionsBoardStatusLane` when rendering
 * outside a Separate computer band (Single-computer, Scoped remote, or Together).
 */
export function buildBoardStatusLaneSources(options: {
  activeSources: readonly SessionLabelSourceCatalog[];
  bandSource?: ComputerSessionsSource;
  matchedWorkspaceIdsByComputer?: ReadonlyMap<ComputerId, readonly string[] | undefined>;
  writableComputers?: ReadonlySet<ComputerId>;
  computerBySessionId?: ReadonlyMap<string, SessionRowComputerInfo>;
}): ComputerSessionsSource[] {
  const {
    activeSources,
    bandSource,
    matchedWorkspaceIdsByComputer,
    writableComputers,
    computerBySessionId,
  } = options;
  if (bandSource) return [bandSource];

  const infoByComputer = new Map<ComputerId, SessionRowComputerInfo>();
  for (const info of computerBySessionId?.values() ?? []) {
    const cid = normalizeComputerId(info.id);
    if (!infoByComputer.has(cid)) infoByComputer.set(cid, info);
  }

  const byComputer = new Map<ComputerId, SessionLabelSourceCatalog[]>();
  for (const src of activeSources) {
    const cid = normalizeComputerId(src.computerId);
    const list = byComputer.get(cid) ?? [];
    list.push(src);
    byComputer.set(cid, list);
  }

  const sources: ComputerSessionsSource[] = [];
  for (const [cid, list] of byComputer) {
    const first = list[0]!;
    const isLocal = !isRemoteComputerId(cid);
    const allOffline = list.every(item => item.status === "offline");
    const info = infoByComputer.get(cid);
    const canOperate = allOffline
      ? false
      : writableComputers
        ? writableComputers.has(cid)
        : isLocal;
    sources.push({
      key: cid,
      isLocal,
      computer: {
        id: cid,
        name: info?.name ?? first.computerName,
        platform: info?.platform ?? "linux",
        iconKind: info?.iconKind ?? "desktop",
        local: isLocal,
      } as unknown as ComputerSessionsSource["computer"],
      name: info?.name ?? first.computerName,
      read: allOffline ? "offline" : "ok",
      detail: "",
      count: null,
      laterCount: 0,
      working: 0,
      needsYou: 0,
      canOperate,
      canCreate: canOperate,
      facets: undefined,
      workspaces: [],
      workspacesLoading: false,
      workspacesError: false,
      matchedWorkspaceIds: matchedWorkspaceIdsByComputer?.get(cid) ?? null,
      retry: () => undefined,
    });
  }
  return sources;
}
