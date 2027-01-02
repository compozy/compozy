import { type Locale, getLocale } from "@compozy/i18n";
import type { SessionListFilters, SessionPayload } from "../types";
import type { SessionListSort } from "./session-list-preferences";
import { sessionListHasPinnedRows } from "./session-list-pinned";
import type { SessionListShelf } from "./session-list-shelf";
import { sessionRowKeyFor } from "./session-row-ref";

/** Page cap for the `Needs you` top tab read (matching the Pinned page cap). */
export const SESSION_LIST_NEEDS_YOU_LIMIT = 100;

export type SessionListTopTab = "needs_you" | "pinned";

/**
 * `Needs you` renders on the active shelf only, and suppresses itself under `Sort by: Attention
 * first` so attention rows sort at the top of each active group without duplicating across tabs.
 */
export function sessionListShowNeedsYouTab(
  shelf: SessionListShelf,
  sort: SessionListSort
): boolean {
  return shelf === "active" && sort !== "attention";
}

/**
 * The paginated `board_column=needs_you` catalog read across both pinned and unpinned active
 * sessions (`US-003` AC-3.2).
 */
export function sessionListNeedsYouFilters(groupFilters: SessionListFilters): SessionListFilters {
  const {
    // Pins and needs-you rows show every agent whatever the placement (#2471).
    instance_threads: _placement,
    pinned: _pinned,
    include_ancestors: _ancestors,
    label_view: _labelView,
    label_sort_group: _labelSortGroup,
    label_sort_order: _labelSortOrder,
    label_group_by: _labelGroupBy,
    label_bucket: _labelBucket,
    ...filters
  } = groupFilters;
  return {
    ...filters,
    board_column: ["needs_you"],
    sort: "attention",
    limit: SESSION_LIST_NEEDS_YOU_LIMIT,
  };
}

export function readHasVisibleRows(
  read:
    | { loading?: boolean; sessions: readonly unknown[]; more?: boolean; failed?: boolean }
    | undefined
): boolean {
  return Boolean(read && !read.loading && (read.sessions.length > 0 || read.more || read.failed));
}

/** Resolves which mutually exclusive top tab is active, or `null` when both are empty. */
export function resolveEffectiveTopTab(
  requested: SessionListTopTab,
  hasNeedsYou: boolean,
  hasPinned: boolean
): SessionListTopTab | null {
  if (!hasNeedsYou && !hasPinned) return null;
  if (requested === "needs_you" && hasNeedsYou) return "needs_you";
  if (requested === "pinned" && hasPinned) return "pinned";
  return hasNeedsYou ? "needs_you" : "pinned";
}

/** Tabular count shown in the `Needs you` tab; omitted while searching. */
export function sessionListNeedsYouCount(
  read: { sessions: readonly SessionPayload[]; more: boolean; total?: number },
  filtering: boolean,
  locale: Locale = getLocale()
): number | string | null {
  if (filtering) return null;
  const loaded = read.sessions.length;
  const number = new Intl.NumberFormat(locale);
  if (read.more && read.total !== undefined && read.total > loaded)
    return number.format(read.total);
  return read.more ? `${number.format(loaded)}+` : loaded;
}

/** True when either top tab (`Needs you` or `Pinned`) holds or is loading rows. */
export function sessionListHasPriorityRows(view: {
  sort?: SessionListSort;
  shelf?: SessionListShelf;
  pinned?: { sessions: readonly unknown[]; loading?: boolean; more?: boolean };
  needsYou?: { sessions: readonly unknown[]; loading?: boolean; more?: boolean };
}): boolean {
  // BR-9: the priority tabs exist only on the active shelf.
  if (view.shelf !== undefined && view.shelf !== "active") return false;
  if (sessionListHasPinnedRows(view)) return true;
  if (view.shelf && view.sort && !sessionListShowNeedsYouTab(view.shelf, view.sort)) return false;
  const needsYou = view.needsYou;
  return Boolean(needsYou?.loading || needsYou?.more) || (needsYou?.sessions.length ?? 0) > 0;
}

/**
 * Row keys deduplicated out of the lower list body while the `Needs you` tab is expanded.
 * Pinned rows are already excluded from the lower body by `pinned: "exclude"`.
 */
export function sessionListActiveTopExcludedKeys(input: {
  collapsed: boolean;
  activeTab: SessionListTopTab | null;
  needsYouSessions: readonly SessionPayload[];
}): ReadonlySet<string> | null {
  if (input.collapsed || input.activeTab !== "needs_you" || input.needsYouSessions.length === 0) {
    return null;
  }
  return new Set(input.needsYouSessions.map(session => sessionRowKeyFor(session)));
}

/**
 * Removes the rows that the expanded `Needs you` tab already shows from the lower list. A child
 * row in the tab leaves its thread, and the thread records it in `childrenInNeedsYou`. An
 * excluded root stays as context while other children remain. A root that is not in the tab
 * always stays, also when the tab shows all of its children.
 */
export function sessionListThreadsWithoutExcluded<
  Thread extends {
    session: SessionPayload;
    childSessions: SessionPayload[];
    childrenInNeedsYou?: boolean;
  },
>(threads: readonly Thread[], excludedRowKeys: ReadonlySet<string> | null): readonly Thread[] {
  if (!excludedRowKeys || excludedRowKeys.size === 0) return threads;
  const visible: Thread[] = [];
  for (const thread of threads) {
    const childSessions = thread.childSessions.filter(
      child => !excludedRowKeys.has(sessionRowKeyFor(child))
    );
    if (excludedRowKeys.has(sessionRowKeyFor(thread.session)) && childSessions.length === 0) {
      continue;
    }
    visible.push(
      childSessions.length === thread.childSessions.length
        ? thread
        : { ...thread, childSessions, childrenInNeedsYou: true }
    );
  }
  return visible;
}
