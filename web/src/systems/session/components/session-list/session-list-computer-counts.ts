import { normalizeComputerId } from "@/lib/computer-scope";

import type { ComputerSessionsSource } from "../../hooks/use-computer-sessions-sources";
import type {
  LabelFacetDeniedEntry,
  LabelFacetFailureEntry,
  MultiComputerLabelFacetsResult,
} from "../../hooks/use-multi-computer-label-facets";
import type { useSessionListComputers } from "../../hooks/use-session-list-computers";
import type {
  SessionListTotals as Totals,
  SessionListViewModel,
} from "../../hooks/use-session-list-view";
import { hasActiveLabelFilters } from "../../lib/session-labels-view-state";
import { sessionListShelfListsAlone } from "../../lib/session-list-shelf";

/** The footer totals and the Later count of a list that shows one or several computers. */
function aggregateSourcesTotals(
  sources: readonly ComputerSessionsSource[],
  shelf: SessionListViewModel["shelf"]
): Totals | undefined {
  if (shelf !== "active") return undefined;
  let answered = false;
  let needsYou = 0;
  let working = 0;
  let idle = 0;
  for (const source of sources) {
    if (source.read !== "ok" && source.read !== "offline") continue;
    const facets = source.facets?.facets;
    if (!facets) continue;
    answered = true;
    needsYou += facets.needs_you;
    working += facets.working;
    idle += facets.idle;
  }
  return answered ? { needsYou, working, idle } : undefined;
}

function aggregateLaterCount(sources: readonly ComputerSessionsSource[]): number | undefined {
  let answered = false;
  let total = 0;
  for (const source of sources) {
    if (source.read !== "ok" && source.read !== "offline") continue;
    if (source.facets === undefined) continue;
    answered = true;
    total += source.laterCount;
  }
  return answered ? total : undefined;
}

export function listComputerCounts(
  view: SessionListViewModel,
  multi: ReturnType<typeof useSessionListComputers> | null,
  scoped: ComputerSessionsSource | null
) {
  const hasLabelFilters = view.labelView !== undefined && hasActiveLabelFilters(view.labelView);

  if (multi?.multiComputerVisible) {
    const { sources } = multi.computerSources;
    const totals = aggregateSourcesTotals(sources, view.shelf);
    const later = aggregateLaterCount(sources);
    // When label filters are active, never fall back to unfiltered local totals or Later count.
    return {
      effectiveTotals: hasLabelFilters ? totals : (totals ?? view.totals),
      effectiveLaterCount: hasLabelFilters ? (later ?? 0) : (later ?? view.laterCount),
    };
  }
  if (scoped) {
    const totals = aggregateSourcesTotals([scoped], view.shelf);
    const later = aggregateLaterCount([scoped]);
    return {
      effectiveTotals: totals,
      effectiveLaterCount: hasLabelFilters ? (later ?? 0) : (later ?? scoped.laterCount),
    };
  }
  return {
    effectiveTotals: view.totals,
    // `useSessionListLaterCount` reads Later without label predicates; suppress unfiltered badge when filtering by label.
    effectiveLaterCount: hasLabelFilters ? 0 : view.laterCount,
  };
}

/**
 * Resolves the `Not counted` attribution names for the active footer scope:
 * - All computers: every uncounted computer or profile.
 * - Scoped remote peer: only entries belonging to that peer (including partial profile gaps).
 */
export function scopedUncountedNames(
  multi: ReturnType<typeof useSessionListComputers> | null,
  scoped: ComputerSessionsSource | null
): readonly string[] | undefined {
  if (!multi) return undefined;
  const computerSources = multi.computerSources as Partial<MultiComputerLabelFacetsResult> &
    ReturnType<typeof useSessionListComputers>["computerSources"];
  if (multi.multiComputerVisible) {
    return computerSources.uncountedNames;
  }
  if (!scoped) return undefined;
  const targetId = normalizeComputerId(scoped.key);
  const names = new Set<string>();
  const prefix = `${scoped.name} (`;
  for (const name of computerSources.uncountedNames) {
    if (name === scoped.name) return [scoped.name];
    if (name.startsWith(prefix)) names.add(name);
  }
  for (const item of computerSources.deniedLabelFacets ?? []) {
    if (normalizeComputerId(item.computerId) !== targetId) continue;
    if (item.computerWide) return [scoped.name];
    names.add(item.name);
  }
  for (const item of computerSources.failedLabelFacets ?? []) {
    if (normalizeComputerId(item.computerId) === targetId) names.add(item.name);
  }
  return names.size > 0 ? [...names] : undefined;
}

/**
 * Selects facet-specific failure/denial notices for the active scope, omitting any `(computer, profile)`
 * source whose label catalog is already non-`"ok"` (already rendered by `SessionLabelSourceNotices`).
 */
export function selectFacetStatusNotices(
  multi: ReturnType<typeof useSessionListComputers> | null,
  scoped: ComputerSessionsSource | null
): {
  failed: readonly LabelFacetFailureEntry[];
  denied: readonly LabelFacetDeniedEntry[];
} {
  if (!multi || (!multi.multiComputerVisible && !scoped)) {
    return { failed: [], denied: [] };
  }
  const computerSources = multi.computerSources as Partial<MultiComputerLabelFacetsResult>;
  const targetId = !multi.multiComputerVisible && scoped ? normalizeComputerId(scoped.key) : null;
  const bySourceKey = multi.multiLabelSources?.bySourceKey;

  const isCatalogAlreadyNotOk = (sourceKey: string): boolean => {
    const catalog = bySourceKey?.get(sourceKey);
    return catalog !== undefined && catalog.status !== "ok";
  };

  const failed = (computerSources.failedLabelFacets ?? []).filter(
    item =>
      (targetId === null || normalizeComputerId(item.computerId) === targetId) &&
      !isCatalogAlreadyNotOk(item.sourceKey)
  );
  const denied = (computerSources.deniedLabelFacets ?? []).filter(
    item =>
      (targetId === null || normalizeComputerId(item.computerId) === targetId) &&
      !isCatalogAlreadyNotOk(item.sourceKey)
  );
  return { failed, denied };
}

/**
 * Whether the Filter matches nothing on every computer in view. Server totals decide: a match the
 * list has not loaded still counts. The Pinned shelf lists pins alone and never says so.
 */
export function filterMatchesNothing(
  view: SessionListViewModel,
  pinnedRead: SessionListViewModel["pinned"],
  multi: ReturnType<typeof useSessionListComputers> | null,
  scoped: ComputerSessionsSource | null
): boolean {
  if (!view.filtering || sessionListShelfListsAlone(view.shelf)) return false;
  return listMatchCount(view, pinnedRead, multi, scoped) === 0;
}

/**
 * How many sessions match the list's filters, from server totals only. A match in a collapsed
 * folder, a group's unread page or another computer still counts, so the list never claims "no
 * match" from the rows it loaded. `undefined` until every read answers: no read ever reads as zero.
 */
export function listMatchCount(
  view: SessionListViewModel,
  pinnedRead: SessionListViewModel["pinned"],
  multi: ReturnType<typeof useSessionListComputers> | null,
  scoped: ComputerSessionsSource | null
): number | undefined {
  // Each computer's facets count its pins too.
  if (multi?.multiComputerVisible) return sourcesMatchCount(multi.computerSources.sources);
  if (scoped) return sourcesMatchCount([scoped]);
  const listed = localMatchCount(view);
  // The local list reads its pins apart from its rows, and a pin read that has not answered
  // never reads as zero.
  if (listed === undefined || pinnedRead?.loading || pinnedRead?.failed) return undefined;
  return listed + (pinnedRead?.sessions.length ?? 0);
}

function localMatchCount(view: SessionListViewModel): number | undefined {
  if (view.groupBy !== "none") {
    if (view.groupsLoading || view.groupsError) return undefined;
    return view.groups.reduce((sum, group) => sum + group.total, 0);
  }
  // Every folder partition reads its total, a collapsed one its count alone.
  const pages = view.partitions ? [...view.partitions.values()] : [];
  if (pages.length > 0) {
    let total = 0;
    for (const page of pages) {
      if (!answeredRead(page) || page.total === undefined) return undefined;
      total += page.total;
    }
    return total;
  }
  const catalog = view.catalog;
  if (!catalog || !answeredRead(catalog)) return undefined;
  return catalog.total;
}

/** A read answered the current filters: not loading, not failed, and not a previous read's rows. */
function answeredRead(read: { loading: boolean; failed: boolean; placeholder: boolean }): boolean {
  return !read.loading && !read.failed && !read.placeholder;
}

/** Every computer in view answered, and its facets name how many sessions match there. */
function sourcesMatchCount(sources: readonly ComputerSessionsSource[]): number | undefined {
  let total = 0;
  for (const source of sources) {
    const all = source.read === "ok" ? source.facets?.facets.all : undefined;
    if (all === undefined) return undefined;
    total += all;
  }
  return total;
}
