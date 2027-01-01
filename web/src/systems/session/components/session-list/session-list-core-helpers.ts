import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";

import type { ComputerSessionsSource } from "../../hooks/use-computer-sessions-sources";
import type { useSessionListComputers } from "../../hooks/use-session-list-computers";
import type { SessionListViewModel } from "../../hooks/use-session-list-view";
import type { SessionCreateOpenOptions } from "../../lib/session-create-target";
import { hasActiveLabelFilters } from "../../lib/session-labels-view-state";
import { buildSessionListThreads, countThreadSessions } from "../../lib/session-list-threads";
import { listMatchCount } from "./session-list-computer-counts";

type MultiComputerListState = ReturnType<typeof useSessionListComputers>;

/** Which computers the list shows, and where its toolbar creates. */
export function listComputerControls(
  multi: MultiComputerListState | null,
  view: SessionListViewModel
) {
  const multiComputerVisible = multi?.multiComputerVisible === true;
  const scopedRemoteSource = multi?.scopedRemoteSource ?? null;
  const computersLayout = multi?.computersLayout ?? "separate";
  return {
    multiComputerVisible,
    scopedRemoteSource,
    computersLayout,
    isRemoteOrMulti: multiComputerVisible || scopedRemoteSource !== null,
    toolbarComputer:
      scopedRemoteSource?.key ?? (multi?.isScopedToLocal ? LOCAL_COMPUTER_ID : undefined),
    computerLayoutOption:
      multiComputerVisible && view.setComputers
        ? { value: computersLayout, onValueChange: view.setComputers }
        : undefined,
  };
}

export function openToolbarSession(
  open: (options?: SessionCreateOpenOptions) => void,
  computerId: ComputerSessionsSource["key"] | undefined
) {
  if (computerId) open({ computerId });
  else open();
}

/**
 * The header's count across every computer the list shows. On the Pinned and Always-on shelves,
 * several computers or a remote one count from each computer's served totals for the shelf, and no
 * count shows until each computer answers; every other list counts its own rows, as before.
 * A label-grouped Pinned shelf counts its head read's total, and a label-grouped Always-on shelf
 * shows no count; on one local computer, folder partitions count their settled totals.
 */
export function sessionListHeaderCount(
  view: SessionListViewModel,
  pinnedRead: SessionListViewModel["pinned"],
  threads: ReturnType<typeof buildSessionListThreads>,
  filter: string,
  computers: { multi: MultiComputerListState | null; scoped: ComputerSessionsSource | null }
): number | null {
  const { multi, scoped } = computers;
  const groupedShelf = view.shelf === "pinned" || view.shelf === "always_on";
  // Under a label Group by the list's own catalog is a one-row head read, so its rows never count
  // the shelf. Pinned pages rows, and its head total counts them; Always-on totals count threads,
  // which fold nested mains (BR-10), so it shows no count. Section totals are never summed.
  const labelGrouped = groupedShelf && Boolean(view.labelView?.groupBy);
  if (labelGrouped && view.shelf === "always_on") return null;
  if (!groupedShelf || (!multi?.multiComputerVisible && scoped === null)) {
    if (labelGrouped) return settledTotal(view.catalog);
    // A collapsed folder partition keeps its total but lists no rows, so the shelf counts the
    // partitions' totals rather than the rows a fold happens to show.
    if (groupedShelf && view.partitions && view.partitions.size > 0) {
      // An Always-on label filter pages threads, which fold nested mains the shelf lists apart.
      const threadTotals =
        view.shelf === "always_on" && view.labelView && hasActiveLabelFilters(view.labelView);
      return threadTotals ? null : partitionsTotal(view.partitions);
    }
    return sessionListVisibleCount(view, pinnedRead, threads, filter);
  }
  return filter ? null : (listMatchCount(view, pinnedRead, multi, scoped) ?? null);
}

interface CountedRead {
  loading: boolean;
  failed: boolean;
  placeholder: boolean;
  total?: number | undefined;
}

function settledTotal(read: CountedRead | undefined): number | null {
  if (!read || read.loading || read.failed || read.placeholder) return null;
  return read.total ?? null;
}

/** Every partition's settled total, or no count while any one is unsettled. */
function partitionsTotal(partitions: NonNullable<SessionListViewModel["partitions"]>) {
  let total = 0;
  for (const page of partitions.values()) {
    const count = settledTotal(page);
    if (count === null) return null;
    total += count;
  }
  return total;
}

/** The header's count of what the list shows. */
export function sessionListVisibleCount(
  view: SessionListViewModel,
  pinnedRead: SessionListViewModel["pinned"],
  threads: ReturnType<typeof buildSessionListThreads>,
  filter: string
): number | null {
  // BR-9: only the active list reads its pins apart from its rows; every other shelf counts the
  // rows it lists, as the archive does.
  const pinned = view.shelf === "active" ? (pinnedRead?.sessions.length ?? 0) : 0;
  if (view.groupBy === "none") {
    return countThreadSessions(threads) - contextRowCount(view, threads) + pinned;
  }
  if (filter) return null;
  return view.groups.reduce((sum, group) => sum + group.total, pinned);
}

/** Context rows only hold the list's rows: the archive and a filtered list leave them uncounted. */
function contextRowCount(
  view: SessionListViewModel,
  threads: ReturnType<typeof buildSessionListThreads>
): number {
  if (view.shelf !== "archive" && !view.filtering) return 0;
  let count = 0;
  for (const thread of threads) {
    for (const row of [thread.session, ...thread.childSessions]) if (row.listContext) count += 1;
  }
  return count;
}
