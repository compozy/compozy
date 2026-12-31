import type { InfiniteData } from "@tanstack/react-query";

import type { SessionListFilters, SessionPayload, SessionsQuery, SessionsResponse } from "../types";

function normalizedText(value: string | undefined): string | undefined {
  const normalized = value?.trim();
  return normalized ? normalized : undefined;
}

function normalizedUniqueSortedIds(values: readonly string[]): string[] {
  const set = new Set<string>();
  for (const id of values) {
    const trimmed = id.trim();
    if (trimmed) set.add(trimmed);
  }
  return [...set].sort();
}

/**
 * The label view a read sends. The daemon refuses `pinned=only` with the thread view, so a grouped
 * Pinned read pages rows and a filter-only one sends no view. The request and the label contract
 * that checks its answer both read the view from here.
 */
export function sessionListWireLabelView(
  filters: Pick<SessionListFilters, "pinned" | "label_view" | "label_group_by">
): SessionListFilters["label_view"] {
  if (filters.pinned !== "only" || filters.label_view !== "threads") return filters.label_view;
  return normalizedText(filters.label_group_by) ? "rows" : undefined;
}

export function normalizeSessionListFilters(filters: SessionListFilters = {}): SessionListFilters {
  const workspaceId = normalizedText(filters.workspace_id);
  const normalized: SessionListFilters = workspaceId
    ? { workspace_id: workspaceId }
    : { all_workspaces: true };
  const agent = normalizedText(filters.agent);
  const search = normalizedText(filters.q);
  // The project filter narrows the aggregate only; sorted so equal filters share a key.
  if (!workspaceId && filters.workspace_ids?.length) {
    normalized.workspace_ids = [...new Set(filters.workspace_ids)].sort();
    if (filters.workspace_match === "is_not") normalized.workspace_match = "is_not";
  }
  // The Filter's facets are population filters applied before the page cut; values sort so
  // equal filters share a key. `is` is the default match, so only `is_not` is sent.
  if (filters.kind?.length) {
    normalized.kind = [...new Set(filters.kind)].sort();
    if (filters.kind_match === "is_not") normalized.kind_match = "is_not";
  }
  if (filters.agents?.length) {
    normalized.agents = [...new Set(filters.agents)].sort();
    if (filters.agents_match === "is_not") normalized.agents_match = "is_not";
  }
  if (filters.model?.length) {
    normalized.model = [...new Set(filters.model)].sort();
    if (filters.model_match === "is_not") normalized.model_match = "is_not";
  }
  // Server-side scoping: a worktree selection filters on the bound worktree id
  // rather than trimming a loaded page client-side.
  const worktree = normalizedText(filters.worktree);

  if (worktree) normalized.worktree = worktree;
  const folder = normalizedText(filters.folder);
  if (folder) normalized.folder = folder;
  if (filters.search_fields !== undefined) normalized.search_fields = filters.search_fields;
  if (filters.skip_total !== undefined) normalized.skip_total = filters.skip_total;
  if (filters.include_ancestors) {
    normalized.include_ancestors = true;
    // `thread` reads every ancestor whatever its state; `matching` is the default.
    if (filters.ancestor_scope === "thread") normalized.ancestor_scope = "thread";
  }
  if (filters.include_health !== undefined) {
    normalized.include_health = filters.include_health;
  }
  if (filters.exclude_instance_main) normalized.exclude_instance_main = true;
  // Always-on placement (#2471): `exclude` and `only` are two catalogs; `include` is the default.
  if (filters.instance_threads === "exclude" || filters.instance_threads === "only") {
    normalized.instance_threads = filters.instance_threads;
  }
  if (filters.exclude_finished_automation) normalized.exclude_finished_automation = true;
  if (filters.exclude_automation) normalized.exclude_automation = true;
  if (filters.state !== undefined) normalized.state = filters.state;
  if (filters.type !== undefined) normalized.type = filters.type;
  if (agent) normalized.agent = agent;
  if (filters.annotation_namespace) normalized.annotation_namespace = filters.annotation_namespace;
  if (filters.annotation_key) normalized.annotation_key = filters.annotation_key;
  const parent = normalizedText(filters.parent);
  const root = normalizedText(filters.root);
  if (parent) normalized.parent = parent;
  if (root) normalized.root = root;
  // Leaving one tree out is a population filter applied before the page cut, so
  // it belongs in the request and the key (the parent picker's candidates).
  const excludeRoot = normalizedText(filters.exclude_root);
  if (excludeRoot) normalized.exclude_root = excludeRoot;
  if (search) normalized.q = search;
  if (filters.resumable !== undefined) normalized.resumable = filters.resumable;
  // Attention scoping is server-side too: the daemon owns the needs-you class
  // and the badge vocabulary. Both are part of the query key, so dropping them
  // here would also collapse distinct queries onto one cache entry.
  if (filters.attention !== undefined) normalized.attention = filters.attention;
  const badge = normalizedText(filters.badge);
  if (badge) normalized.badge = badge;
  if (filters.archive !== undefined) normalized.archive = filters.archive;
  // Later visibility is a population filter too: `only` and the default are two catalogs.
  if (filters.later !== undefined) normalized.later = filters.later;
  // The session list reads pinned sessions apart (`only`) from its groups (`exclude`).
  if (filters.pinned !== undefined) normalized.pinned = filters.pinned;
  // Subagent visibility (ADR-005) is a server-side population filter, so it is
  // part of the request and the key: `exclude` and `include` are two catalogs.
  if (filters.subagents !== undefined) normalized.subagents = filters.subagents;
  // Board columns and child visibility are population filters applied before paging.
  if (filters.board_column?.length) {
    normalized.board_column = [...new Set(filters.board_column)].sort();
  }
  if (filters.children === "exclude") normalized.children = "exclude";
  if (filters.include_labels) normalized.include_labels = true;
  if (filters.label?.length) {
    const ids = normalizedUniqueSortedIds(filters.label);
    if (ids.length > 0) normalized.label = ids;
  }
  if (filters.exclude_label?.length) {
    const ids = normalizedUniqueSortedIds(filters.exclude_label);
    if (ids.length > 0) normalized.exclude_label = ids;
  }
  if (filters.unlabeled) normalized.unlabeled = true;
  if (filters.without_label_group?.length) {
    const ids = normalizedUniqueSortedIds(filters.without_label_group);
    if (ids.length > 0) normalized.without_label_group = ids;
  }
  const labelSortGroup = normalizedText(filters.label_sort_group);
  if (labelSortGroup) normalized.label_sort_group = labelSortGroup;
  const labelCatalogRevision = normalizedText(filters.label_catalog_revision);
  if (labelCatalogRevision) normalized.label_catalog_revision = labelCatalogRevision;
  // Preserve exact requested permutation order for combined-read ranking (`_dx.md` §Combined reads).
  if (filters.label_sort_order?.length) {
    const ordered: string[] = [];
    const seen = new Set<string>();
    for (const id of filters.label_sort_order) {
      const trimmed = id.trim();
      if (!trimmed || seen.has(trimmed)) continue;
      seen.add(trimmed);
      ordered.push(trimmed);
    }
    if (ordered.length > 0) normalized.label_sort_order = ordered;
  }
  if (filters.label_view !== undefined) normalized.label_view = filters.label_view;
  const labelGroupBy = normalizedText(filters.label_group_by);
  if (labelGroupBy) normalized.label_group_by = labelGroupBy;
  const labelBucket = normalizedText(filters.label_bucket);
  if (labelBucket) normalized.label_bucket = labelBucket;
  const wireLabelView = sessionListWireLabelView(filters);
  if (wireLabelView === undefined) delete normalized.label_view;
  else normalized.label_view = wireLabelView;
  if (filters.sort !== undefined) normalized.sort = filters.sort;
  if (filters.limit !== undefined) normalized.limit = filters.limit;
  // Profile scope is part of the request, so it is part of the key: two profiles
  // reading the same workspace are two catalogs, never one shared cache entry.
  if (filters.all_profiles === true) normalized.all_profiles = true;
  else {
    const profile = normalizedText(filters.profile);
    if (profile) normalized.profile = profile;
  }

  return normalized;
}

export function sessionListRequest(filters: SessionListFilters, cursor?: string): SessionsQuery {
  return cursor ? { ...filters, cursor } : filters;
}

export function flattenSessionPages(
  data: InfiniteData<SessionsResponse, unknown> | undefined
): SessionPayload[] | undefined {
  return data?.pages.flatMap(page => page.sessions);
}

export function sessionListTotal(
  data: InfiniteData<SessionsResponse, unknown> | undefined
): number {
  return data?.pages[0]?.page.total ?? 0;
}
