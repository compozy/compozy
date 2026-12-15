import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";

import type { SessionPayload } from "../types";
import {
  SESSION_LABEL_MAX_ACTIVE,
  SESSION_LABEL_MAX_GROUPS,
  SESSION_LABEL_MAX_NAME_LENGTH,
  type SessionLabelGroupMode,
  type SessionLabelGroupPayload,
  type SessionLabelPayload,
  type SessionLabelQueryParams,
  type SessionLabelRef,
  type SessionLabelSortKey,
  type SessionLabelSourceCatalog,
  type SessionLabelViewState,
} from "./session-labels-types";
import { sameSessionLabelRef, sessionLabelRefKey } from "./session-labels-view-state";

export const UNGROUPED_LABEL_GROUP_ID = "";

/** Client-side draft comparison key (trim + NFC + lowercase). Cross-computer matching uses server `name_key`. */
export function normalizeLabelDraftKey(name: string): string {
  return name.trim().normalize("NFC").toLowerCase();
}

export function unicodeCodePointCount(value: string): number {
  return [...value.trim().normalize("NFC")].length;
}

export function hasControlCharacters(value: string): boolean {
  for (let index = 0; index < value.length; index++) {
    const code = value.charCodeAt(index);
    if (code < 0x20 || code === 0x7f) return true;
  }
  return false;
}

export function validateLabelName(
  name: string,
  peers: readonly { id: string; name: string; name_key?: string }[],
  editingId?: string
): string {
  const trimmed = name.trim();
  if (!trimmed) return "Enter a name.";
  if (hasControlCharacters(trimmed)) return "Remove control characters from the name.";
  if (unicodeCodePointCount(trimmed) > SESSION_LABEL_MAX_NAME_LENGTH) {
    return `Use ${SESSION_LABEL_MAX_NAME_LENGTH} characters or fewer.`;
  }
  const key = normalizeLabelDraftKey(trimmed);
  if (
    peers.some(peer => {
      if (peer.id === editingId) return false;
      const peerKey = peer.name_key ?? normalizeLabelDraftKey(peer.name);
      return peerKey === key;
    })
  ) {
    return "That name is already in use.";
  }
  return "";
}

export function validateLabelColor(color: string): string {
  return /^#[0-9a-fA-F]{6}$/.test(color.trim()) ? "" : "Enter a six-digit hex color.";
}

export function validateLabelDraft(
  draft: { id?: string; name: string; color: string },
  activeLabels: readonly SessionLabelPayload[]
): string {
  const nameError = validateLabelName(draft.name, activeLabels, draft.id);
  if (nameError) return nameError;
  const colorError = validateLabelColor(draft.color);
  if (colorError) return colorError;
  if (!draft.id && activeLabels.length >= SESSION_LABEL_MAX_ACTIVE) {
    return `Archive a label before adding another. This profile has ${SESSION_LABEL_MAX_ACTIVE} active labels.`;
  }
  return "";
}

export function validateGroupDraft(
  draft: { id?: string; name: string },
  groups: readonly SessionLabelGroupPayload[]
): string {
  const nameError = validateLabelName(draft.name, groups, draft.id);
  if (nameError) return nameError;
  if (!draft.id && groups.length >= SESSION_LABEL_MAX_GROUPS) {
    return `This profile already has ${SESSION_LABEL_MAX_GROUPS} groups.`;
  }
  return "";
}

export function sourceCatalogKey(computerId: ComputerId, profileId: string): string {
  return `${normalizeComputerId(computerId)}\u0000${profileId.trim()}`;
}

/** One option inside a shared label facet, mapped to each participating source's exact label ID. */
export interface SharedLabelChoice {
  /** Anchor ref (first participating source in display order). */
  anchor: SessionLabelRef;
  label: SessionLabelPayload;
  /** Source key (`computerId\0profileId`) -> that source's exact label ID. */
  bySource: Map<
    string,
    {
      computerId: ComputerId;
      computerName: string;
      profileId: string;
      profileName: string;
      label: SessionLabelPayload;
    }
  >;
  archived: boolean;
  ambiguous: boolean;
}

/** One shared group (or standalone bucket when `group === null`) across authorized sources. */
export interface SharedLabelFacet {
  /** Stable UI key derived from typed tuple or qualified source identity. */
  key: string;
  /** Anchor ref for the group (null for standalone Ungrouped). */
  anchor: SessionLabelRef | null;
  group: SessionLabelGroupPayload | null;
  mode: SessionLabelGroupMode | "standalone";
  /** Source key -> that source's exact group definition. */
  bySource: Map<
    string,
    {
      computerId: ComputerId;
      computerName: string;
      profileId: string;
      profileName: string;
      group: SessionLabelGroupPayload | null;
    }
  >;
  /** Ordered choices: local order first, then unseen remote active values, then used archived. */
  options: SharedLabelChoice[];
  /** True when two profiles on the same computer expose matching `(name_key, mode)`. */
  ambiguousOnComputer: boolean;
}

/**
 * Matches definitions across authorized sources following ADR-002 (`_spec.md` §Combined reads):
 * - Groups match by typed tuple `(group.name_key, mode)` across distinct computers.
 * - Active members match by `(groupTuple, label.name_key)` or `(standalone, label.name_key)`.
 * - If one computer exposes multiple profiles with the same group tuple or standalone key,
 *   those entries stay profile-qualified and never merge.
 * - Archived entries always retain source identity and never merge across sources.
 * - Order follows first eligible local source, then remote-only values in source registry order.
 */
export function buildSharedLabelFacets(
  sources: readonly SessionLabelSourceCatalog[]
): SharedLabelFacet[] {
  const readySources = sources.filter(
    source => source.status === "ok" || source.status === "offline"
  );

  // Detect intra-computer multi-profile collisions before merging across computers.
  const computerGroupCounts = new Map<string, number>();
  const computerStandaloneCounts = new Map<string, number>();
  for (const source of readySources) {
    const cid = normalizeComputerId(source.computerId);
    const seenGroups = new Set<string>();
    for (const group of source.groups) {
      const gk = `${cid}\u0000${group.name_key}\u0000${group.mode}`;
      if (!seenGroups.has(gk)) {
        seenGroups.add(gk);
        computerGroupCounts.set(gk, (computerGroupCounts.get(gk) ?? 0) + 1);
      }
    }
    const seenStandalone = new Set<string>();
    for (const label of source.labels) {
      if (label.group_id !== null || label.archived) continue;
      const sk = `${cid}\u0000${label.name_key}`;
      if (!seenStandalone.has(sk)) {
        seenStandalone.add(sk);
        computerStandaloneCounts.set(sk, (computerStandaloneCounts.get(sk) ?? 0) + 1);
      }
    }
  }

  const facets: SharedLabelFacet[] = [];
  const facetByKey = new Map<string, SharedLabelFacet>();

  function getOrCreateFacet(
    source: SessionLabelSourceCatalog,
    group: SessionLabelGroupPayload | null
  ): SharedLabelFacet {
    const cid = normalizeComputerId(source.computerId);
    const sk = sourceCatalogKey(cid, source.profileId);
    if (group === null) {
      const key = "standalone";
      let facet = facetByKey.get(key);
      if (!facet) {
        facet = {
          key,
          anchor: null,
          group: null,
          mode: "standalone",
          bySource: new Map(),
          options: [],
          ambiguousOnComputer: false,
        };
        facetByKey.set(key, facet);
        facets.push(facet);
      }
      facet.bySource.set(sk, {
        computerId: cid,
        computerName: source.computerName,
        profileId: source.profileId,
        profileName: source.profileName,
        group: null,
      });
      return facet;
    }

    const collisionKey = `${cid}\u0000${group.name_key}\u0000${group.mode}`;
    const ambiguous = (computerGroupCounts.get(collisionKey) ?? 0) > 1;
    const key = ambiguous
      ? `group:qualified:${sk}:${group.id}`
      : `group:${group.mode}:${group.name_key}`;
    let facet = facetByKey.get(key);
    if (!facet) {
      facet = {
        key,
        anchor: {
          computerId: cid,
          profileId: source.profileId,
          id: group.id,
          fallbackGroupName: group.name,
          fallbackGroupNameKey: group.name_key,
          fallbackGroupMode: group.mode,
        },
        group,
        mode: group.mode,
        bySource: new Map(),
        options: [],
        ambiguousOnComputer: ambiguous,
      };
      facetByKey.set(key, facet);
      facets.push(facet);
    }
    facet.bySource.set(sk, {
      computerId: cid,
      computerName: source.computerName,
      profileId: source.profileId,
      profileName: source.profileName,
      group,
    });
    return facet;
  }

  function addLabelToFacet(
    facet: SharedLabelFacet,
    source: SessionLabelSourceCatalog,
    group: SessionLabelGroupPayload | null,
    label: SessionLabelPayload
  ) {
    const cid = normalizeComputerId(source.computerId);
    const sk = sourceCatalogKey(cid, source.profileId);
    const standaloneAmbiguous =
      group === null &&
      !label.archived &&
      (computerStandaloneCounts.get(`${cid}\u0000${label.name_key}`) ?? 0) > 1;
    const ambiguous = facet.ambiguousOnComputer || standaloneAmbiguous;
    const canShare = !label.archived && !ambiguous;

    const existing = canShare
      ? facet.options.find(
          choice =>
            !choice.archived &&
            !choice.ambiguous &&
            choice.label.name_key === label.name_key &&
            !choice.bySource.has(sk)
        )
      : undefined;

    const entry = {
      computerId: cid,
      computerName: source.computerName,
      profileId: source.profileId,
      profileName: source.profileName,
      label,
    };

    if (existing) {
      existing.bySource.set(sk, entry);
      return;
    }

    const anchor: SessionLabelRef = {
      computerId: cid,
      profileId: source.profileId,
      id: label.id,
      fallbackName: label.name,
      fallbackNameKey: label.name_key,
      fallbackColor: label.color,
      fallbackGroupId: label.group_id,
      ...(group
        ? {
            fallbackGroupName: group.name,
            fallbackGroupNameKey: group.name_key,
            fallbackGroupMode: group.mode,
          }
        : {}),
      ...(label.archived ? { fallbackArchived: true } : {}),
    };
    const bySource = new Map([[sk, entry]]);
    facet.options.push({
      anchor,
      label,
      bySource,
      archived: label.archived,
      ambiguous,
    });
  }

  for (const source of readySources) {
    const sortedGroups = [...source.groups].sort(
      (a, b) => a.position - b.position || a.id.localeCompare(b.id)
    );
    const groupMap = new Map(sortedGroups.map(group => [group.id, group]));
    const allLabels = [
      ...source.labels,
      ...(source.archivedLabels ?? []).filter(
        archived => !source.labels.some(existing => existing.id === archived.id)
      ),
    ];

    for (const group of sortedGroups) {
      const facet = getOrCreateFacet(source, group);
      const members = allLabels
        .filter(label => label.group_id === group.id)
        .sort(
          (a, b) =>
            Number(a.archived) - Number(b.archived) ||
            a.position - b.position ||
            a.id.localeCompare(b.id)
        );
      for (const label of members) {
        addLabelToFacet(facet, source, group, label);
      }
    }

    const standalone = allLabels
      .filter(label => label.group_id === null || !groupMap.has(label.group_id))
      .sort(
        (a, b) =>
          Number(a.archived) - Number(b.archived) ||
          a.position - b.position ||
          a.id.localeCompare(b.id)
      );
    if (standalone.length > 0) {
      const standaloneFacet = getOrCreateFacet(source, null);
      for (const label of standalone) {
        addLabelToFacet(standaloneFacet, source, null, label);
      }
    }
  }

  // Keep active options ahead of archived options within each facet; Ungrouped last.
  for (const facet of facets) {
    const active = facet.options.filter(option => !option.archived);
    const archived = facet.options.filter(option => option.archived);
    facet.options = [...active, ...archived];
  }
  return facets.sort((left, right) => {
    const leftStandalone = left.group === null ? 1 : 0;
    const rightStandalone = right.group === null ? 1 : 0;
    return leftStandalone - rightStandalone;
  });
}

/** Finds the shared facet owning a group ref (follows anchor ID first, never rebinding deleted IDs). */
export function findFacetByGroupRef(
  facets: readonly SharedLabelFacet[],
  ref: SessionLabelRef | null | undefined
): SharedLabelFacet | undefined {
  if (!ref) return undefined;
  const targetSource = sourceCatalogKey(ref.computerId, ref.profileId);
  for (const facet of facets) {
    if (facet.anchor && sameSessionLabelRef(facet.anchor, ref)) return facet;
    const matched = facet.bySource.get(targetSource);
    if (matched?.group?.id === ref.id) return facet;
  }
  return undefined;
}

/** Finds the shared choice matching a persisted label ref (by exact source ID). */
export function findChoiceByLabelRef(
  facets: readonly SharedLabelFacet[],
  ref: SessionLabelRef
): { facet: SharedLabelFacet; choice: SharedLabelChoice } | undefined {
  const targetSource = sourceCatalogKey(ref.computerId, ref.profileId);
  for (const facet of facets) {
    for (const choice of facet.options) {
      if (sameSessionLabelRef(choice.anchor, ref)) return { facet, choice };
      const matched = choice.bySource.get(targetSource);
      if (matched?.label.id === ref.id) return { facet, choice };
    }
  }
  return undefined;
}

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

  if (!hasAnyLabelConstraint) {
    return {
      impossible: false,
      blockedByCatalog: false,
      params: source.status === "ok" ? { include_labels: true } : {},
      sourceGroupId: null,
      missingGroupingAxis: false,
      sourceSortGroupId: null,
    };
  }

  // An unconfirmed/loading/failed/unsupported catalog never proves absence or allows unfiltered fallback.
  if (source.status !== "ok") {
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

  const includeIds = new Set<string>();
  for (const refs of positiveByFacet.values()) {
    let matchedInGroup = 0;
    for (const ref of refs) {
      const resolved = findChoiceByLabelRef(facets, ref);
      const localMatch = resolved?.choice.bySource.get(sk);
      if (localMatch) {
        includeIds.add(localMatch.label.id);
        matchedInGroup++;
      } else if (
        normalizeComputerId(ref.computerId) === normalizeComputerId(source.computerId) &&
        ref.profileId === source.profileId &&
        source.labels.some(label => label.id === ref.id)
      ) {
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

  // Missing exclusions remove nothing on this source.
  const excludeIds = new Set<string>();
  for (const ref of view.exclude) {
    const resolved = findChoiceByLabelRef(facets, ref);
    const localMatch = resolved?.choice.bySource.get(sk);
    if (localMatch) {
      excludeIds.add(localMatch.label.id);
    } else if (
      normalizeComputerId(ref.computerId) === normalizeComputerId(source.computerId) &&
      ref.profileId === source.profileId &&
      source.labels.some(label => label.id === ref.id)
    ) {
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
  // Append any remaining active label in this source's configured order so permutation is complete.
  const remaining = source.labels
    .filter(label => !label.archived && label.group_id === localGroupId && !seen.has(label.id))
    .sort((a, b) => a.position - b.position || a.id.localeCompare(b.id));
  for (const label of remaining) {
    ordered.push(label.id);
  }
  return ordered;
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
  const parsed = Date.parse(createdIso);
  const createdAtMs = Number.isNaN(parsed) ? 0 : parsed;

  if (!key || key.value_id === null) {
    return {
      valueClass: 2,
      commonRank: Number.MAX_SAFE_INTEGER,
      archivedSourceOrder: Number.MAX_SAFE_INTEGER,
      archivedPosition: Number.MAX_SAFE_INTEGER,
      archivedValueId: "",
      createdAtMs,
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
    left.archivedValueId.localeCompare(right.archivedValueId) ||
    right.createdAtMs - left.createdAtMs ||
    right.rootId.localeCompare(left.rootId) ||
    left.computerId.localeCompare(right.computerId) ||
    left.profileId.localeCompare(right.profileId)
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

  if (params.unlabeled) {
    if (assigned.length > 0) return false;
  }

  if (params.exclude_label?.length) {
    if (params.exclude_label.some(id => assignedIds.has(id))) return false;
  }

  if (params.without_label_group?.length) {
    for (const groupId of params.without_label_group) {
      if (assigned.some(label => label.group_id === groupId)) return false;
    }
  }

  if (params.label?.length) {
    // Partition required IDs by their group in the cached catalog (standalone = null).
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

/** True when a session row is an eligible root target for label editing (`_spec.md` §Ownership). */
export function isSessionLabelOwner(session: SessionPayload): boolean {
  if (session.listContext) return false;
  if (session.label_root_id && session.label_root_id !== session.id) return false;
  if (!session.label_root_id && session.parent_session_id) return false;
  return Array.isArray(session.session_labels) || !session.parent_session_id;
}

/** Orders assigned labels in catalog order (groups by position, then standalone). */
export function orderAssignedLabels(
  labels: readonly SessionLabelPayload[] | undefined,
  groups: readonly SessionLabelGroupPayload[] = []
): SessionLabelPayload[] {
  if (!labels || labels.length === 0) return [];
  const groupPos = new Map(groups.map(group => [group.id, group.position]));
  return [...labels].sort((left, right) => {
    const leftStandalone = left.group_id === null ? 1 : 0;
    const rightStandalone = right.group_id === null ? 1 : 0;
    if (leftStandalone !== rightStandalone) return leftStandalone - rightStandalone;
    const lg =
      left.group_id !== null ? (groupPos.get(left.group_id) ?? Number.MAX_SAFE_INTEGER) : 0;
    const rg =
      right.group_id !== null ? (groupPos.get(right.group_id) ?? Number.MAX_SAFE_INTEGER) : 0;
    if (lg !== rg) return lg - rg;
    return (
      Number(left.archived) - Number(right.archived) ||
      left.position - right.position ||
      left.id.localeCompare(right.id)
    );
  });
}

export function formatSharedGroupTitle(
  facet: SharedLabelFacet,
  allFacets: readonly SharedLabelFacet[]
): string {
  if (!facet.group) return "Ungrouped";
  const sameName = allFacets.some(
    other => other !== facet && other.group && other.group.name_key === facet.group!.name_key
  );
  if (!sameName) return facet.group.name;
  const firstSource = [...facet.bySource.values()][0];
  const modeLabel = facet.group.mode === "single" ? "Single" : "Multiple";
  const parts = [facet.group.name, modeLabel];
  if (facet.ambiguousOnComputer && firstSource) {
    parts.push(`${firstSource.computerName} · ${firstSource.profileName}`);
  } else if (firstSource && facet.bySource.size === 1) {
    parts.push(firstSource.computerName);
  }
  return parts.join(" · ");
}

export function formatSharedChoiceTitle(choice: SharedLabelChoice, multiSource: boolean): string {
  const first = [...choice.bySource.values()][0];
  const parts = [choice.label.name];
  if (choice.archived) parts.push("Archived");
  if (choice.ambiguous && first) {
    parts.push(`${first.computerName} · ${first.profileName}`);
  } else if (multiSource && choice.bySource.size === 1 && first) {
    parts.push(first.computerName);
  }
  return parts.join(" · ");
}
