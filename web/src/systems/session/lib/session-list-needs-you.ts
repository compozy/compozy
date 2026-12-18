import type { SessionListFilters, SessionPayload } from "../types";
import type { SessionListSort } from "./session-list-preferences";
import { foldsByDefault } from "./session-annotated-fold";
import {
  activeChildSessionsFirst,
  buildSessionTree,
  filterThreadSessions,
} from "./session-hierarchy";
import { buildSessionListThreads } from "./session-list-threads";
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
  read: { sessions: readonly SessionPayload[]; more: boolean },
  filtering: boolean
): number | string | null {
  if (filtering) return null;
  const loaded = buildSessionListThreads(read.sessions, "").length;
  return read.more ? `${Math.max(SESSION_LIST_NEEDS_YOU_LIMIT, loaded)}+` : loaded;
}

/** True when either top tab (`Needs you` or `Pinned`) holds or is loading rows. */
export function sessionListHasPriorityRows(view: {
  sort?: SessionListSort;
  shelf?: SessionListShelf;
  pinned?: { sessions: readonly unknown[]; loading?: boolean; more?: boolean };
  needsYou?: { sessions: readonly unknown[]; loading?: boolean; more?: boolean };
}): boolean {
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
 * Removes the rows that the expanded `Needs you` tab already shows from the lower list, so no row
 * renders twice. A child row in the tab leaves its thread. When the tab shows a root, its other
 * children stay visible as standalone threads: each top child leads its own descendants.
 */
export function sessionListThreadsWithoutExcluded<
  Thread extends {
    session: SessionPayload;
    childSessions: SessionPayload[];
    foldsByDefault?: boolean;
  },
>(threads: readonly Thread[], excludedRowKeys: ReadonlySet<string> | null): readonly Thread[] {
  if (!excludedRowKeys || excludedRowKeys.size === 0) return threads;
  const visible: Thread[] = [];
  for (const thread of threads) {
    const childSessions = thread.childSessions.filter(
      child => !excludedRowKeys.has(sessionRowKeyFor(child))
    );
    if (excludedRowKeys.has(sessionRowKeyFor(thread.session))) {
      visible.push(...promotedChildThreads(thread, childSessions));
      continue;
    }
    visible.push(
      childSessions.length === thread.childSessions.length ? thread : { ...thread, childSessions }
    );
  }
  return visible;
}

/** The remaining children of a root the tab shows, as threads in their original order. */
function promotedChildThreads<
  Thread extends {
    session: SessionPayload;
    childSessions: SessionPayload[];
    foldsByDefault?: boolean;
  },
>(thread: Thread, childSessions: readonly SessionPayload[]): Thread[] {
  if (childSessions.length === 0) return [];
  const tree = buildSessionTree(childSessions);
  return tree.roots.map(root => {
    const descendants = filterThreadSessions(root, tree.childrenByParent, () => true) ?? [];
    return {
      ...thread,
      session: root,
      childSessions: activeChildSessionsFirst(descendants),
      foldsByDefault: foldsByDefault(descendants),
    };
  });
}
