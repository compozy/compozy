import type { QueryClient } from "@tanstack/react-query";

import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import type { DataScope } from "@/systems/workspace";

import { scopedCatalogFilters } from "./session-catalog-helpers";
import type { SessionCatalogPageResponse, SessionListFilters, SessionPayload } from "../types";
import { asListContext, sessionCatalogPageRows } from "./session-catalog-ancestors";
import { sessionListParentId } from "./session-hierarchy";
import {
  compileLabelReadForSource,
  matchesOfflineLabelPredicates,
  sourceCatalogKey,
} from "./session-labels-model";
import { stripLabelQueryParams, type LabelSourcesLookup } from "./session-labels-target-query";
import type {
  SessionLabelCatalogResponse,
  SessionLabelSourceCatalog,
  SessionLabelViewState,
} from "./session-labels-types";
import {
  getLabeledCatalogGateStore,
  isLabeledCatalogDeniedForOfflineFallback,
  isLabeledCatalogQuery,
} from "./session-labeled-catalog-gate";
import { isLabelFacetDeniedForOfflineFallback } from "./session-label-facet-denial";
import { isUnlabeledCatalogDenied } from "./session-unlabeled-catalog-denial";
import { sessionKeys } from "./query-keys";
import { matchesOfflineSessionQuery } from "./session-list-computer-filter";
import { normalizeSessionListFilters } from "./session-list-query";
import { sessionRowKeyFor, withSessionComputer } from "./session-row-ref";

function extractCachedSessions(data: unknown): readonly SessionPayload[] {
  if (!data || typeof data !== "object") return [];
  const candidate = data as {
    pages?: readonly SessionCatalogPageResponse[];
    sessions?: SessionPayload[];
    ancestors?: SessionCatalogPageResponse["ancestors"];
  };
  if (Array.isArray(candidate.pages)) {
    return candidate.pages.flatMap(sessionCatalogPageRows);
  }
  if (Array.isArray(candidate.sessions)) {
    return sessionCatalogPageRows({ sessions: candidate.sessions, ancestors: candidate.ancestors });
  }
  return [];
}

/** True when any catalog page for `computerId` holds at least one session in memory (Rule 23). */
export function hasCachedRowsForComputer(
  queryClient: QueryClient,
  computerId: ComputerId
): boolean {
  const keys = sessionKeys.forComputer(computerId);
  const queries = queryClient.getQueriesData({ queryKey: keys.lists() });
  for (const [, data] of queries) {
    if (extractCachedSessions(data).length > 0) return true;
  }
  return false;
}

/**
 * Reads cached rows previously seen for an offline computer from the query cache
 * (deduplicated by session id) and filters them by `search` when non-empty (`R11`).
 */
export function readCachedOfflineRowsForComputer(
  queryClient: QueryClient | undefined,
  computerId: ComputerId,
  filters: SessionListFilters
): SessionPayload[] {
  return readCachedOfflineThreadsForComputer(queryClient, computerId, filters).sessions;
}

/**
 * The cached matches of an offline computer, with the cached ancestors that hold them in their
 * threads. A search match keeps its parent without a detail read the offline computer cannot
 * answer. Ancestors come back as context rows.
 */
export function readCachedOfflineThreadsForComputer(
  queryClient: QueryClient | undefined,
  computerId: ComputerId,
  filters: SessionListFilters,
  catalogOverride?: SessionLabelSourceCatalog
): { sessions: SessionPayload[]; ancestors: SessionPayload[] } {
  if (!queryClient) return { sessions: [], ancestors: [] };
  const wanted = normalizeSessionListFilters(filters);
  if (
    isLabeledCatalogDeniedForOfflineFallback(queryClient, wanted, computerId) ||
    isLabelFacetDeniedForOfflineFallback(queryClient, wanted, computerId) ||
    isUnlabeledCatalogDenied(queryClient, computerId)
  ) {
    return { sessions: [], ancestors: [] };
  }
  const keys = sessionKeys.forComputer(computerId);
  const queries = queryClient.getQueryCache().findAll({ queryKey: keys.lists() });
  const byId = new Map<string, SessionPayload>();
  const cachedById = new Map<string, SessionPayload>();
  const hasLabelConstraint =
    wanted.unlabeled === true ||
    (wanted.label?.length ?? 0) > 0 ||
    (wanted.exclude_label?.length ?? 0) > 0 ||
    (wanted.without_label_group?.length ?? 0) > 0 ||
    wanted.label_bucket !== undefined;
  const isLabeledOfflineRead = isLabeledCatalogQuery(wanted) || catalogOverride !== undefined;
  const gateStore = isLabeledOfflineRead ? getLabeledCatalogGateStore(queryClient) : null;
  const offlineCatalog =
    catalogOverride ?? readCachedOfflineLabelCatalog(queryClient, computerId, wanted.profile);
  if (hasLabelConstraint && (!offlineCatalog || !offlineCatalog.revision.trim())) {
    return { sessions: [], ancestors: [] };
  }
  const latest = [...queries].sort(
    (left, right) => right.state.dataUpdatedAt - left.state.dataUpdatedAt
  );
  const candidates = new Map<string, { session: SessionPayload; fromExactProfile: boolean }>();
  for (const query of latest) {
    const key = query.queryKey;
    const data = query.state.data;
    const cached = key[6];
    if ((key[5] !== "page" && key[5] !== "board") || !cached || typeof cached !== "object")
      continue;
    const cachedFilters = cached as SessionListFilters;
    if (!compatibleOfflinePopulation(cachedFilters, wanted)) continue;
    // `#842`: offline labeled aggregation ignores pre-denial pages (both labeled and unlabeled
    // `include_labels=true` copies) for any `(computer, profile)` that had a denial transition.
    if (
      gateStore &&
      wanted.profile &&
      !gateStore.isOfflinePageAllowedAfterDenial(
        computerId,
        wanted.profile,
        query.queryHash,
        query.state.dataUpdatedAt
      )
    ) {
      continue;
    }
    const fromExactProfile = Boolean(wanted.profile && cachedFilters.profile === wanted.profile);
    for (const session of extractCachedSessions(data)) {
      if (
        gateStore &&
        !wanted.profile &&
        session.profile_name &&
        !gateStore.isOfflinePageAllowedAfterDenial(
          computerId,
          session.profile_name,
          query.queryHash,
          query.state.dataUpdatedAt
        )
      ) {
        continue;
      }
      if (!cachedById.has(session.id)) {
        cachedById.set(session.id, withSessionComputer(session, computerId));
      }
      if (!candidates.has(session.id) && matchesOfflineSessionQuery(session, wanted.q ?? "")) {
        candidates.set(session.id, {
          session: withSessionComputer(session, computerId),
          fromExactProfile,
        });
      }
    }
  }
  const allowIndependentPinned = wanted.pinned === "only";
  for (const [id, { session, fromExactProfile }] of candidates) {
    if (wanted.profile) {
      if (session.profile_name) {
        if (session.profile_name !== wanted.profile) continue;
      } else if (hasLabelConstraint && !fromExactProfile) {
        continue;
      }
    }
    if (!hasPermittedCachedAncestry(session, cachedById, allowIndependentPinned)) continue;
    if (hasLabelConstraint) {
      const rootId =
        session.label_root_id ?? (!sessionListParentId(session) ? session.id : undefined);
      const rootSession = rootId ? cachedById.get(rootId) : undefined;
      if (!matchesOfflineLabelPredicates(rootSession, wanted, offlineCatalog)) continue;
    }
    byId.set(id, session);
  }
  const sessions = [...byId.values()];
  return { sessions, ancestors: cachedAncestors(sessions, byId, cachedById) };
}

export interface OfflineLabelProfileMatch {
  sourceKey: string;
  profileId: string;
  catalog: SessionLabelSourceCatalog;
  sourceGroupId: string | null;
  missingGroupingAxis: boolean;
  sessions: SessionPayload[];
  ancestors: SessionPayload[];
}

/**
 * Evaluates active label predicates offline per `(computerId, profileId)` using each profile's
 * own cached catalog and revision. Fails closed whenever a profile lacks a cached catalog revision,
 * is blocked, is impossible, or holds rows with unknown `session_labels` membership.
 */
export function readCachedOfflineLabelMatchesForComputer(options: {
  queryClient: QueryClient | undefined;
  computerId: ComputerId;
  scope: DataScope | null;
  matchedWorkspaceIds?: readonly string[] | null;
  baseFilters: SessionListFilters;
  labelView: SessionLabelViewState | undefined;
  labelSources: LabelSourcesLookup | undefined;
  mode?: "list" | "board";
  bucketIdBySource?: ReadonlyMap<string, string | null>;
}): {
  sessions: SessionPayload[];
  ancestors: SessionPayload[];
  byProfile: OfflineLabelProfileMatch[];
} {
  const {
    queryClient,
    computerId,
    scope,
    matchedWorkspaceIds,
    baseFilters,
    labelView,
    labelSources,
    mode = "list",
    bucketIdBySource,
  } = options;
  if (!queryClient || !scope || !labelView || !labelSources) {
    return { sessions: [], ancestors: [], byProfile: [] };
  }
  const normalizedComputer = normalizeComputerId(computerId);
  const {
    all_profiles: _allProfiles,
    profile: _profile,
    ...stripped
  } = stripLabelQueryParams(baseFilters);
  const catalogs = labelSources.sources.filter(
    src => normalizeComputerId(src.computerId) === normalizedComputer
  );
  const byProfile: OfflineLabelProfileMatch[] = [];
  const seenSessions = new Set<string>();
  const seenAncestors = new Set<string>();
  const sessions: SessionPayload[] = [];
  const ancestors: SessionPayload[] = [];

  for (const catalog of catalogs) {
    const usable = catalog.status === "offline" || catalog.status === "ok";
    if (!usable || !catalog.revision.trim()) continue;
    const sk = sourceCatalogKey(normalizedComputer, catalog.profileId);
    if (bucketIdBySource !== undefined && !bucketIdBySource.has(sk)) continue;
    const compiled = compileLabelReadForSource({
      view: { ...labelView, columnGroup: null },
      facets: labelSources.facets,
      source: catalog,
      mode,
      useCommonSortOrder: false,
      isPinnedQuery: false,
      ...(bucketIdBySource !== undefined ? { bucketId: bucketIdBySource.get(sk) } : {}),
    });
    if (compiled.impossible || compiled.blockedByCatalog) continue;
    const { scoped, emptyRemoteMatch } = scopedCatalogFilters(
      scope,
      { ...stripped, ...compiled.params },
      { profile: catalog.profileId },
      normalizedComputer,
      matchedWorkspaceIds
    );
    if (emptyRemoteMatch) continue;
    const matched = readCachedOfflineThreadsForComputer(
      queryClient,
      normalizedComputer,
      scoped,
      catalog
    );
    byProfile.push({
      sourceKey: sk,
      profileId: catalog.profileId,
      catalog,
      sourceGroupId: compiled.sourceGroupId,
      missingGroupingAxis: compiled.missingGroupingAxis,
      sessions: matched.sessions,
      ancestors: matched.ancestors,
    });
    for (const row of matched.sessions) {
      const key = sessionRowKeyFor(row);
      if (!seenSessions.has(key)) {
        seenSessions.add(key);
        sessions.push(row);
      }
    }
    for (const row of matched.ancestors) {
      const key = sessionRowKeyFor(row);
      if (!seenAncestors.has(key) && !seenSessions.has(key)) {
        seenAncestors.add(key);
        ancestors.push(row);
      }
    }
  }

  return { sessions, ancestors, byProfile };
}

/**
 * True when `session` is a root, an independently pinned child being read for the Pinned section,
 * or has a complete cached ancestor chain to its permitted `label_root_id` in `cachedById`.
 * Prevents a child whose root is absent or unpermitted in the offline cache from leaking as an
 * orphan top-level row (UT-008).
 */
function hasPermittedCachedAncestry(
  session: SessionPayload,
  cachedById: ReadonlyMap<string, SessionPayload>,
  allowIndependentPinned: boolean
): boolean {
  const labelRootId = session.label_root_id?.trim();
  if (!labelRootId || labelRootId === session.id) return true;
  if (allowIndependentPinned && Boolean(session.pinned_at)) return true;
  if (!cachedById.has(labelRootId)) return false;
  const visited = new Set<string>([session.id]);
  let parentId = sessionListParentId(session) || labelRootId;
  while (parentId) {
    if (visited.has(parentId)) return false;
    visited.add(parentId);
    const parent = cachedById.get(parentId);
    if (!parent) return false;
    if (parent.id === labelRootId) return true;
    parentId = sessionListParentId(parent);
  }
  return false;
}

function readCachedOfflineLabelCatalog(
  queryClient: QueryClient,
  computerId: ComputerId,
  profile: string | undefined
): SessionLabelSourceCatalog | undefined {
  const keys = sessionKeys.forComputer(computerId);
  const entries = queryClient.getQueriesData<SessionLabelCatalogResponse>({
    queryKey: profile ? keys.labelCatalogForProfile(profile) : keys.labelCatalogs(),
  });
  for (const [, data] of entries) {
    if (!data || !Array.isArray(data.labels)) continue;
    return {
      computerId,
      computerName: computerId,
      profileId: profile ?? "",
      profileName: profile ?? "",
      revision: data.revision,
      groups: data.groups ?? [],
      labels: data.labels,
      status: "offline",
    };
  }
  return undefined;
}

/** Cached ancestors of the matches that did not match themselves, as context rows. */
function cachedAncestors(
  sessions: readonly SessionPayload[],
  matched: ReadonlyMap<string, SessionPayload>,
  cached: ReadonlyMap<string, SessionPayload>
): SessionPayload[] {
  const ancestors = new Map<string, SessionPayload>();
  for (const session of sessions) {
    let parent = cached.get(sessionListParentId(session));
    while (parent && !matched.has(parent.id) && !ancestors.has(parent.id)) {
      ancestors.set(parent.id, asListContext(parent));
      parent = cached.get(sessionListParentId(parent));
    }
  }
  return [...ancestors.values()];
}

function compatibleOfflinePopulation(cached: SessionListFilters, wanted: SessionListFilters) {
  if (cached.q && cached.q !== wanted.q) return false;
  if (wanted.profile && cached.profile !== wanted.profile && !cached.all_profiles) return false;
  if (wanted.folder && cached.folder !== wanted.folder) return false;
  if (wanted.workspace_id && cached.workspace_id !== wanted.workspace_id) return false;
  if (wanted.workspace_ids?.length) {
    const matches = new Set(wanted.workspace_ids);
    const keys = cached.workspace_ids ?? (cached.workspace_id ? [cached.workspace_id] : []);
    if (keys.length === 0 || keys.some(key => !matches.has(key))) return false;
  }
  const population = ({
    q: _query,
    search_fields: _fields,
    sort: _sort,
    limit: _limit,
    include_health: _health,
    include_ancestors: _ancestors,
    ancestor_scope: _ancestorScope,
    skip_total: _total,
    workspace_id: _workspace,
    workspace_ids: _workspaces,
    all_workspaces: _allWorkspaces,
    profile: _profile,
    all_profiles: _allProfiles,
    subagents: _subagents,
    folder: _folder,
    include_labels: _includeLabels,
    label: _label,
    exclude_label: _excludeLabel,
    unlabeled: _unlabeled,
    without_label_group: _withoutLabelGroup,
    label_sort_group: _labelSortGroup,
    label_catalog_revision: _labelCatalogRevision,
    label_sort_order: _labelSortOrder,
    label_view: _labelView,
    label_group_by: _labelGroupBy,
    label_bucket: _labelBucket,
    ...filters
  }: SessionListFilters) => filters;
  if (wanted.subagents === "exclude" && cached.subagents !== "exclude") return false;
  if (wanted.all_profiles && !cached.profile && !cached.all_profiles) return false;
  return (
    JSON.stringify(population(widenedLike(cached, wanted))) === JSON.stringify(population(wanted))
  );
}

/**
 * A search reads every shelf, every worktree and every thread. The rows that the narrower list left
 * in the cache are part of that answer, so its population counts as the wider one.
 */
function widenedLike(cached: SessionListFilters, wanted: SessionListFilters): SessionListFilters {
  if (!wanted.q) return cached;
  return normalizeSessionListFilters({
    ...cached,
    archive: cached.archive ?? (wanted.archive === "include" ? "include" : undefined),
    later: cached.later ?? (wanted.later === "include" ? "include" : undefined),
    worktree: wanted.worktree ? cached.worktree : undefined,
    instance_threads: wanted.instance_threads ? cached.instance_threads : undefined,
  });
}
