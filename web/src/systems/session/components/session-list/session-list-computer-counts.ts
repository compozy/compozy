import type { ComputerSessionsSource } from "../../hooks/use-computer-sessions-sources";
import type { useSessionListComputers } from "../../hooks/use-session-list-computers";
import type {
  SessionListTotals as Totals,
  SessionListViewModel,
} from "../../hooks/use-session-list-view";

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
  if (multi?.multiComputerVisible) {
    const { sources } = multi.computerSources;
    return {
      effectiveTotals: aggregateSourcesTotals(sources, view.shelf) ?? view.totals,
      effectiveLaterCount: aggregateLaterCount(sources) ?? view.laterCount,
    };
  }
  return {
    effectiveTotals: scoped ? aggregateSourcesTotals([scoped], view.shelf) : view.totals,
    effectiveLaterCount: scoped?.laterCount ?? view.laterCount,
  };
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
  if (!view.filtering || view.shelf === "pinned") return false;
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
