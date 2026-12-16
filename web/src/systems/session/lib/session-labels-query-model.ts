import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";

import type { SessionPayload } from "../types";
import {
  findChoiceByLabelRef,
  findFacetByGroupRef,
  sourceCatalogKey,
  UNGROUPED_LABEL_GROUP_ID,
  type SharedLabelFacet,
} from "./session-labels-model";
import type {
  SessionLabelQueryParams,
  SessionLabelRef,
  SessionLabelSortKey,
  SessionLabelSourceCatalog,
  SessionLabelViewState,
} from "./session-labels-types";
import { sessionLabelRefKey } from "./session-labels-view-state";

export interface CompiledSourceLabelRead {
  /** True when a required positive predicate has zero matching definitions on this source. */
  impossible: boolean;
  /** True when this source's catalog is not ready/confirmed so a label query cannot safely run. */
  blockedByCatalog: boolean;
  /** Wire query params for this source's `/api/sessions` and `/api/sessions/facets` calls. */
  params: SessionLabelQueryParams;
  /** Source's own group ID for the active `groupBy` / `columnGroup`, or `null` if absent. */
  sourceGroupId: string | null;
  /** True when source is confirmed to lack the active grouping axis (contributes only to Missing). */
  missingGroupingAxis: boolean;
  /** Source's own group ID for `sortGroup`, or `null` when confirmed absent (`label_sort_group=none`). */
  sourceSortGroupId: string | null;
}

/**
 * Compiles per-window label view selections (`include`, `exclude`, `withoutGroups`, `unlabeled`,
 * `sortGroup`, `groupBy`/`columnGroup`) into one source's exact wire parameters (`_spec.md` §Combined reads).
 */
export function compileLabelReadForSource(options: {
  view: SessionLabelViewState;
  facets: readonly SharedLabelFacet[];
  source: SessionLabelSourceCatalog;
  mode: "list" | "board";
  useCommonSortOrder: boolean;
  bucketId?: string | null;
  isPinnedQuery?: boolean;
}): CompiledSourceLabelRead {
  const {
    view,
    facets,
    source,
    mode,
    useCommonSortOrder,
    bucketId,
    isPinnedQuery = false,
  } = options;
  const activeAxisGroup = mode === "board" ? view.columnGroup : view.groupBy;
  const hasAnyLabelConstraint =
    view.unlabeled ||
    view.include.length > 0 ||
    view.exclude.length > 0 ||
    view.withoutGroups.length > 0 ||
    view.sortGroup !== null ||
    activeAxisGroup !== null;

  const catalogReady =
    source.status === "ok" || (source.status === "offline" && source.revision !== "");

  if (!hasAnyLabelConstraint) {
    return {
      impossible: false,
      blockedByCatalog: false,
      params: catalogReady ? { include_labels: true } : {},
      sourceGroupId: null,
      missingGroupingAxis: false,
      sourceSortGroupId: null,
    };
  }

  // An unconfirmed/loading/failed/unsupported catalog (or offline with no cached revision) never
  // proves absence or allows unfiltered fallback.
  if (!catalogReady) {
    return {
      impossible: false,
      blockedByCatalog: true,
      params: {},
      sourceGroupId: null,
      missingGroupingAxis: false,
      sourceSortGroupId: null,
    };
  }

  const sk = sourceCatalogKey(source.computerId, source.profileId);
  const params: SessionLabelQueryParams = {
    include_labels: true,
    label_catalog_revision: source.revision,
  };
  if (!isPinnedQuery) {
    params.label_view = mode === "list" || view.columnGroup !== null ? "threads" : "rows";
  }

  if (view.unlabeled) {
    params.unlabeled = true;
  }

  // Group positive selections by facet key: OR within each facet, AND across facets.
  const positiveByFacet = new Map<string, SessionLabelRef[]>();
  for (const ref of view.include) {
    const resolved = findChoiceByLabelRef(facets, ref);
    const facetKey = resolved?.facet.key ?? `unresolved:${sessionLabelRefKey(ref)}`;
    const list = positiveByFacet.get(facetKey) ?? [];
    list.push(ref);
    positiveByFacet.set(facetKey, list);
  }

  const isSameSourceRef = (ref: SessionLabelRef) =>
    normalizeComputerId(ref.computerId) === normalizeComputerId(source.computerId) &&
    ref.profileId === source.profileId;

  const includeIds = new Set<string>();
  for (const refs of positiveByFacet.values()) {
    let matchedInGroup = 0;
    for (const ref of refs) {
      const resolved = findChoiceByLabelRef(facets, ref);
      if (resolved?.choice.archived) {
        // Archived references stay source- and ID-specific without cross-computer name equivalence.
        if (isSameSourceRef(ref)) {
          includeIds.add(ref.id);
          matchedInGroup++;
        }
        continue;
      }
      const localMatch = resolved?.choice.bySource.get(sk);
      if (localMatch) {
        includeIds.add(localMatch.label.id);
        matchedInGroup++;
      } else if (isSameSourceRef(ref)) {
        // Preserve historical same-source ID even while archived catalogs are pending/failed or
        // after a new active label reuses the same name.
        includeIds.add(ref.id);
        matchedInGroup++;
      }
    }
    if (matchedInGroup === 0) {
      return {
        impossible: true,
        blockedByCatalog: false,
        params,
        sourceGroupId: null,
        missingGroupingAxis: false,
        sourceSortGroupId: null,
      };
    }
  }
  if (includeIds.size > 0) {
    params.label = [...includeIds].sort();
  }

  // Missing exclusions remove nothing on this source; historical same-source archived IDs stay excluded.
  const excludeIds = new Set<string>();
  for (const ref of view.exclude) {
    const resolved = findChoiceByLabelRef(facets, ref);
    if (resolved?.choice.archived) {
      if (isSameSourceRef(ref)) excludeIds.add(ref.id);
      continue;
    }
    const localMatch = resolved?.choice.bySource.get(sk);
    if (localMatch) {
      excludeIds.add(localMatch.label.id);
    } else if (isSameSourceRef(ref)) {
      excludeIds.add(ref.id);
    }
  }
  if (excludeIds.size > 0) {
    params.exclude_label = [...excludeIds].sort();
  }

  // Known absent group satisfies withoutGroups automatically (reduces to true, guarded by revision).
  const withoutGroupIds = new Set<string>();
  for (const ref of view.withoutGroups) {
    const facet = findFacetByGroupRef(facets, ref);
    const localGroup = facet?.bySource.get(sk)?.group;
    if (localGroup) {
      withoutGroupIds.add(localGroup.id);
    }
  }
  if (withoutGroupIds.size > 0) {
    params.without_label_group = [...withoutGroupIds].sort();
  }

  // Sort group & common order projection.
  let sourceSortGroupId: string | null = null;
  if (view.sortGroup && !isPinnedQuery) {
    const sortFacet = findFacetByGroupRef(facets, view.sortGroup);
    const localSortGroup = sortFacet?.bySource.get(sk)?.group ?? null;
    if (localSortGroup) {
      sourceSortGroupId = localSortGroup.id;
      params.label_sort_group = localSortGroup.id;
      if (useCommonSortOrder && sortFacet) {
        const orderedIds = projectSortOrderForSource(sortFacet, source, localSortGroup.id);
        if (orderedIds.length > 0) {
          params.label_sort_order = orderedIds;
        }
      }
    } else {
      params.label_sort_group = "none";
    }
  }

  // Grouping / Kanban column axis.
  let sourceGroupId: string | null = null;
  let missingGroupingAxis = false;
  if (activeAxisGroup && !isPinnedQuery) {
    const groupFacet = findFacetByGroupRef(facets, activeAxisGroup);
    const localGroup = groupFacet?.bySource.get(sk)?.group ?? null;
    if (localGroup) {
      sourceGroupId = localGroup.id;
      params.label_group_by = localGroup.id;
      if (bucketId !== undefined) {
        params.label_bucket = bucketId === null ? "none" : bucketId;
      }
    } else {
      missingGroupingAxis = true;
      if (bucketId !== undefined && bucketId !== null) {
        return {
          impossible: true,
          blockedByCatalog: false,
          params,
          sourceGroupId: null,
          missingGroupingAxis: true,
          sourceSortGroupId,
        };
      }
    }
  }

  return {
    impossible: false,
    blockedByCatalog: false,
    params,
    sourceGroupId,
    missingGroupingAxis,
    sourceSortGroupId,
  };
}

/**
 * Projects a shared facet's common active order onto one source's exact active label IDs
 * in `localGroupId` (`_dx.md` §Combined reads). Preserves every active ID exactly once.
 */
export function projectSortOrderForSource(
  facet: SharedLabelFacet,
  source: SessionLabelSourceCatalog,
  localGroupId: string
): string[] {
  const sk = sourceCatalogKey(source.computerId, source.profileId);
  const activeIds = new Set<string>();
  for (const label of source.labels) {
    if (!label.archived && label.group_id === localGroupId) activeIds.add(label.id);
  }
  if (activeIds.size === 0) return [];
  const ordered: string[] = [];
  const seen = new Set<string>();
  for (const choice of facet.options) {
    if (choice.archived) continue;
    const match = choice.bySource.get(sk);
    if (match && activeIds.has(match.label.id) && !seen.has(match.label.id)) {
      seen.add(match.label.id);
      ordered.push(match.label.id);
    }
  }
  const remaining = source.labels
    .filter(label => !label.archived && label.group_id === localGroupId && !seen.has(label.id))
    .sort((a, b) => a.position - b.position || a.id.localeCompare(b.id));
  for (const label of remaining) {
    ordered.push(label.id);
  }
  return ordered;
}

const RFC3339_TIMESTAMP_RE =
  /^(\d{4})-(\d{2})-(\d{2})[T ](\d{2}):(\d{2}):(\d{2})(?:\.(\d+))?(Z|[+-]\d{2}:\d{2})$/i;

/** Parses an RFC3339/ISO-8601 timestamp into exact UTC nanoseconds matching `internal/store/timestamp.go`. */
export function parseTimestampNanos(value: string | null | undefined): bigint {
  const trimmed = value?.trim();
  if (!trimmed) return 0n;
  const m = RFC3339_TIMESTAMP_RE.exec(trimmed);
  if (!m) {
    const ms = Date.parse(trimmed);
    return Number.isNaN(ms) ? 0n : BigInt(ms) * 1_000_000n;
  }
  const y = Number(m[1]),
    mo = Number(m[2]),
    d = Number(m[3]);
  const h = Number(m[4]),
    mi = Number(m[5]),
    s = Number(m[6]);
  if (mo < 1 || mo > 12 || d < 1 || d > 31 || h > 23 || mi > 59 || s > 59) return 0n;
  const baseMs = Date.UTC(y, mo - 1, d, h, mi, s);
  const check = new Date(baseMs);
  if (
    Number.isNaN(baseMs) ||
    check.getUTCFullYear() !== y ||
    check.getUTCMonth() !== mo - 1 ||
    check.getUTCDate() !== d
  )
    return 0n;
  const off = m[8] ?? "Z";
  let offsetMs = 0;
  if (off !== "Z" && off !== "z") {
    const oh = Number(off.slice(1, 3)),
      om = Number(off.slice(4, 6));
    if (oh > 23 || om > 59) return 0n;
    offsetMs = (off[0] === "-" ? -1 : 1) * (oh * 60 + om) * 60_000;
  }
  return (
    BigInt(Math.trunc((baseMs - offsetMs) / 1000)) * 1_000_000_000n +
    BigInt((m[7] ?? "").slice(0, 9).padEnd(9, "0"))
  );
}

function compareCodePointOrder(left: string, right: string): number {
  return left < right ? -1 : left > right ? 1 : 0;
}

/**
 * Translates a unit's `label_sort_key` into a comparable common rank across computers (`ADR-002`).
 * Classes: 0 = active value, 1 = archived value, 2 = missing value.
 */
export interface CommonLabelSortTuple {
  valueClass: 0 | 1 | 2;
  commonRank: number;
  archivedSourceOrder: number;
  archivedPosition: number;
  archivedValueId: string;
  createdAtMs: number;
  createdAtNanos: bigint;
  rootId: string;
  computerId: string;
  profileId: string;
}

export function buildCommonLabelRankMap(
  facet: SharedLabelFacet | undefined,
  sourceOrder: readonly string[]
): Map<string, { commonRank: number; sourceIndex: number }> {
  const map = new Map<string, { commonRank: number; sourceIndex: number }>();
  if (!facet) return map;
  const sourceIndexOf = new Map(sourceOrder.map((key, index) => [key, index]));
  let activeRank = 0;
  for (const choice of facet.options) {
    if (choice.archived) continue;
    for (const [sk, entry] of choice.bySource) {
      map.set(`${sk}\u0000${entry.label.id}`, {
        commonRank: activeRank,
        sourceIndex: sourceIndexOf.get(sk) ?? Number.MAX_SAFE_INTEGER,
      });
    }
    activeRank++;
  }
  return map;
}

export function commonLabelSortTuple(input: {
  sortKey: SessionLabelSortKey | null | undefined;
  session: SessionPayload;
  computerId: ComputerId;
  profileId: string;
  rankMap: ReadonlyMap<string, { commonRank: number; sourceIndex: number }>;
  sourceIndex: number;
}): CommonLabelSortTuple {
  const cid = normalizeComputerId(input.computerId);
  const sk = sourceCatalogKey(cid, input.profileId);
  const key = input.sortKey;
  const rootId = key?.root_id || input.session.label_root_id || input.session.id;
  const createdIso = key?.created_at || input.session.created_at;
  const createdAtNanos = parseTimestampNanos(createdIso);
  const createdAtMs = Number(createdAtNanos / 1_000_000n);

  if (!key || key.value_id === null) {
    return {
      valueClass: 2,
      commonRank: Number.MAX_SAFE_INTEGER,
      archivedSourceOrder: Number.MAX_SAFE_INTEGER,
      archivedPosition: Number.MAX_SAFE_INTEGER,
      archivedValueId: "",
      createdAtMs,
      createdAtNanos,
      rootId,
      computerId: cid,
      profileId: input.profileId,
    };
  }
  if (key.archived) {
    return {
      valueClass: 1,
      commonRank: Number.MAX_SAFE_INTEGER,
      archivedSourceOrder: input.sourceIndex,
      archivedPosition: key.position ?? Number.MAX_SAFE_INTEGER,
      archivedValueId: key.value_id,
      createdAtMs,
      createdAtNanos,
      rootId,
      computerId: cid,
      profileId: input.profileId,
    };
  }
  const resolved = input.rankMap.get(`${sk}\u0000${key.value_id}`);
  return {
    valueClass: 0,
    commonRank: resolved?.commonRank ?? key.position ?? Number.MAX_SAFE_INTEGER,
    archivedSourceOrder: 0,
    archivedPosition: 0,
    archivedValueId: "",
    createdAtMs,
    createdAtNanos,
    rootId,
    computerId: cid,
    profileId: input.profileId,
  };
}

export function compareCommonLabelSortTuples(
  left: CommonLabelSortTuple,
  right: CommonLabelSortTuple
): number {
  return (
    left.valueClass - right.valueClass ||
    left.commonRank - right.commonRank ||
    left.archivedSourceOrder - right.archivedSourceOrder ||
    left.archivedPosition - right.archivedPosition ||
    compareCodePointOrder(left.archivedValueId, right.archivedValueId) ||
    (left.createdAtNanos === right.createdAtNanos
      ? 0
      : right.createdAtNanos > left.createdAtNanos
        ? 1
        : -1) ||
    compareCodePointOrder(right.rootId, left.rootId) ||
    compareCodePointOrder(left.computerId, right.computerId) ||
    compareCodePointOrder(left.profileId, right.profileId)
  );
}

/**
 * Evaluates cached offline label predicates (`_spec.md` §Combined reads #6).
 * Unknown membership (`session_labels === undefined`) NEVER satisfies `unlabeled`,
 * `without_label_group`, or `exclude_label`!
 */
export function matchesOfflineLabelPredicates(
  rootSession: SessionPayload | undefined,
  params: SessionLabelQueryParams,
  catalog: SessionLabelSourceCatalog | undefined
): boolean {
  const hasPredicates =
    params.unlabeled === true ||
    (params.label?.length ?? 0) > 0 ||
    (params.exclude_label?.length ?? 0) > 0 ||
    (params.without_label_group?.length ?? 0) > 0 ||
    params.label_bucket !== undefined;
  if (!hasPredicates) return true;
  if (!rootSession || !Array.isArray(rootSession.session_labels)) return false;

  const assigned = rootSession.session_labels;
  const assignedIds = new Set(assigned.map(label => label.id));

  if (params.unlabeled && assigned.length > 0) return false;
  if (params.exclude_label?.length && params.exclude_label.some(id => assignedIds.has(id))) {
    return false;
  }
  if (params.without_label_group?.length) {
    for (const groupId of params.without_label_group) {
      if (assigned.some(label => label.group_id === groupId)) return false;
    }
  }
  if (params.label?.length) {
    const groupOf = new Map<string, string | null>();
    for (const label of catalog?.labels ?? []) groupOf.set(label.id, label.group_id);
    for (const label of catalog?.archivedLabels ?? []) groupOf.set(label.id, label.group_id);
    const byGroup = new Map<string, string[]>();
    for (const id of params.label) {
      const gid = groupOf.get(id) ?? UNGROUPED_LABEL_GROUP_ID;
      const list = byGroup.get(gid) ?? [];
      list.push(id);
      byGroup.set(gid, list);
    }
    for (const ids of byGroup.values()) {
      if (!ids.some(id => assignedIds.has(id))) return false;
    }
  }
  if (params.label_group_by && params.label_bucket !== undefined) {
    const inGroup = assigned.filter(label => label.group_id === params.label_group_by);
    if (params.label_bucket === "none") {
      if (inGroup.length > 0) return false;
    } else if (!inGroup.some(label => label.id === params.label_bucket)) {
      return false;
    }
  }

  return true;
}

export {
  stripLabelQueryParams,
  translateLabelFiltersForTarget,
  type LabelSourcesLookup,
} from "./session-labels-target-query";
