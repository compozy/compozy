import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
import type { SessionCatalogPageResponse, SessionFolderPayload, SessionPayload } from "../types";
import { isSubagentSession } from "./session-hierarchy";
import {
  buildSessionListThreads,
  threadVisibleOrder,
  type SessionThreadModel,
} from "./session-list-threads";
import {
  distinctSessionTargets,
  sessionComputerOf,
  sessionOwnerKeyFor,
  sessionRowKeyFor,
} from "./session-row-ref";
import type { SessionFoldSet, SessionThreadFoldSet } from "./session-sidebar-scope";

/** One folder with the provenance threads it holds on the current page. */
export interface SessionFolderSection {
  folder: SessionFolderPayload;
  threads: SessionThreadModel[];
}

/** The workspace list split into folders on top and the unfoldered root below. */
export interface SessionListSections {
  folders: SessionFolderSection[];
  root: SessionThreadModel[];
}

/**
 * Groups threads by their root session's folder, keeping the served order inside
 * each container. Children follow their parent; they are never foldered alone.
 *
 * While filtering, folders without a matching thread disappear. The archive and
 * Later views show only folders that hold one of their sessions, so an empty
 * folder never reads as archived or parked content.
 */
export function buildSessionListSections(
  threads: readonly SessionThreadModel[],
  folders: readonly SessionFolderPayload[],
  options: {
    filtering: boolean;
    shelved: boolean;
    folderOf?: ReadonlyMap<string, string | null>;
    showFolder?: (folder: string) => boolean;
  }
): SessionListSections {
  const byFolder = new Map<string, SessionThreadModel[]>(folders.map(folder => [folder.id, []]));
  const root: SessionThreadModel[] = [];
  for (const thread of threads) {
    const folderId = options.folderOf?.has(thread.session.id)
      ? (options.folderOf.get(thread.session.id) ?? null)
      : sessionFolderId(thread.session);
    const members = folderId === null ? undefined : byFolder.get(folderId);
    if (members) members.push(thread);
    else root.push(thread);
  }
  const hideEmpty = options.filtering || options.shelved;
  const sections = folders.flatMap(folder => {
    const members = byFolder.get(folder.id) ?? [];
    return hideEmpty && members.length === 0 && !options.showFolder?.(folder.id)
      ? []
      : [{ folder, threads: members }];
  });
  return { folders: sections, root };
}

/** The folder a session sits in, or null for the workspace root. */
export function sessionFolderId(session: SessionPayload): string | null {
  const folderId = session.folder_id?.trim();
  return folderId ? folderId : null;
}

/** Only root user sessions take a place of their own; subagents follow their parent. */
export function sessionHasOwnPlacement(session: SessionPayload): boolean {
  return !isSubagentSession(session);
}

/** Threads on screen, in order: a collapsed folder hides its threads. */
export function sectionsVisibleThreads(
  sections: SessionListSections,
  collapsedFolders: SessionFoldSet,
  forceExpanded: boolean
): SessionThreadModel[] {
  return [
    ...sections.folders.flatMap(section =>
      forceExpanded || !collapsedFolders.has(section.folder.id) ? section.threads : []
    ),
    ...sections.root,
  ];
}

/** Row ids on screen in order across folders and the root. */
export function sectionsVisibleOrder(
  sections: SessionListSections,
  collapsedThreads: SessionThreadFoldSet,
  collapsedFolders: SessionFoldSet,
  forceExpanded: boolean
): string[] {
  return threadVisibleOrder(
    sectionsVisibleThreads(sections, collapsedFolders, forceExpanded),
    collapsedThreads
  );
}

export interface VisibleSessionOrderOptions {
  collapsedThreadIds: SessionThreadFoldSet;
  /** The flat list's folders once loaded; without them the list renders flat. */
  folders?: readonly SessionFolderPayload[];
  folderOf?: ReadonlyMap<string, string | null>;
  /**
   * A grouped list: each group's loaded page in group order, with that group's
   * folders when its own query is one (workspace, profile) pair.
   */
  groups?: ReadonlyArray<{
    key: string;
    sessions: readonly SessionPayload[];
    folders?: readonly SessionFolderPayload[];
    folderOf?: ReadonlyMap<string, string | null>;
  }>;
  collapsedGroupKeys?: SessionFoldSet;
  collapsedFolderIds?: SessionFoldSet;
  /** The list shows the archive or Later rather than the active catalog. */
  shelved?: boolean;
  /** A search is narrowing the list, which opens every folder holding a match. */
  filtering?: boolean;
}

/**
 * Projects the row order the shared session catalog renders for the served
 * sessions. Closed groups, folders, and threads are excluded because the cycle
 * shortcut must never focus a row the operator cannot currently see; a search
 * forces folders open exactly as the list does. An open thread keeps every
 * child, including those behind its "Show N more": landing on one opens or
 * selects it, which shows it.
 */
export function visibleSessionOrder(
  sessions: readonly SessionPayload[],
  options: VisibleSessionOrderOptions,
  locale: Locale = getLocale()
): SessionPayload[] {
  const filtering = options.filtering ?? false;
  const ordered = (
    served: readonly SessionPayload[],
    folders: readonly SessionFolderPayload[] | undefined,
    folderOf: ReadonlyMap<string, string | null> | undefined
  ): SessionPayload[] => {
    const threads = buildSessionListThreads(served, "", undefined, locale);
    const visibleThreads = folders
      ? sectionsVisibleThreads(
          buildSessionListSections(threads, folders, {
            filtering,
            folderOf,
            shelved: options.shelved ?? false,
          }),
          options.collapsedFolderIds ?? new Set(),
          filtering
        )
      : threads;
    const byId = new Map(served.map(session => [sessionRowKeyFor(session), session]));
    return threadVisibleOrder(visibleThreads, options.collapsedThreadIds).flatMap(id => {
      const session = byId.get(id);
      return session ? [session] : [];
    });
  };
  if (options.groups) {
    return options.groups.flatMap(group =>
      options.collapsedGroupKeys?.has(group.key)
        ? []
        : ordered(group.sessions, group.folders, group.folderOf)
    );
  }
  return ordered(sessions, options.folders, options.folderOf);
}

/** Moves `id` one step up (-1) or down (+1); returns null at the edge or when absent. */
export function shiftId(ids: readonly string[], id: string, delta: -1 | 1): string[] | null {
  const index = ids.indexOf(id);
  const target = index + delta;
  if (index < 0 || target < 0 || target >= ids.length) return null;
  const next = [...ids];
  next.splice(index, 1);
  next.splice(target, 0, id);
  return next;
}

/**
 * Places `movedId` immediately before or after `targetId`. The moved id may come
 * from another container; it is removed wherever it was and inserted here.
 * Returns null when the drop would not change the order.
 */
export function placeId(
  ids: readonly string[],
  movedId: string,
  targetId: string,
  position: "before" | "after"
): string[] | null {
  if (movedId === targetId) return null;
  const without = ids.filter(id => id !== movedId);
  const targetIndex = without.indexOf(targetId);
  if (targetIndex < 0) return null;
  const next = [...without];
  next.splice(position === "before" ? targetIndex : targetIndex + 1, 0, movedId);
  return next.length === ids.length && next.every((id, index) => id === ids[index]) ? null : next;
}

/** Daemon bound (`store.MaxSessionLayoutOrder`) on one manual or pinned reorder request. */
export const MAX_SESSION_LAYOUT_ORDER = 500;

/**
 * Minimal contiguous slice of `after` whose slots differ from `before`.
 * Because pinned reorder trades slots only among the listed IDs, unchanged prefix/suffix
 * pins need not be sent to the daemon.
 */
export function changedSlotSlice(before: readonly string[], after: readonly string[]): string[] {
  if (before.length !== after.length) return [...after];
  let start = 0;
  while (start < before.length && before[start] === after[start]) start += 1;
  if (start === before.length) return [];
  let end = before.length - 1;
  while (end > start && before[end] === after[end]) end -= 1;
  return after.slice(start, end + 1);
}

/**
 * Breaks a pinned-order permutation (`before` -> `after`) into sequential slot-trade requests
 * that each respect `maxOrder` (`MAX_SESSION_LAYOUT_ORDER`). Unchanged prefix/suffix pins are
 * omitted, and single-pin moves across more than `maxOrder` slots step in chunks of `maxOrder - 1`.
 */
export function pinnedReorderBatches(
  before: readonly string[],
  after: readonly string[],
  maxOrder = MAX_SESSION_LAYOUT_ORDER
): string[][] {
  if (before.length !== after.length || maxOrder < 2) return after.length > 0 ? [[...after]] : [];
  let start = 0;
  while (start < before.length && before[start] === after[start]) start += 1;
  if (start === before.length) return [];
  let end = before.length - 1;
  while (end > start && before[end] === after[end]) end -= 1;
  const cur = before.slice(start, end + 1);
  const target = after.slice(start, end + 1);
  if (cur.length <= maxOrder) return [target];

  const step = maxOrder - 1;
  const batches: string[][] = [];
  // Fast path: one pin dragged down across more than `maxOrder` slots.
  const movedDown =
    target[target.length - 1] === cur[0] && cur.slice(1).every((id, index) => id === target[index]);
  if (movedDown) {
    const moved = cur[0]!;
    const rest = cur.slice(1);
    for (let cursor = 0; cursor < rest.length; cursor += step) {
      const nextCursor = Math.min(rest.length, cursor + step);
      batches.push([...rest.slice(cursor, nextCursor), moved]);
    }
    return batches;
  }

  // Handles one pin dragged up in ceil((n - 1) / (maxOrder - 1)) batches and any general permutation.
  for (let index = 0; index < target.length; index += 1) {
    const wanted = target[index]!;
    let pos = cur.indexOf(wanted);
    while (pos > index) {
      const nextPos = Math.max(index, pos - step);
      const shifted = cur.slice(nextPos, pos);
      batches.push([wanted, ...shifted]);
      cur.splice(pos, 1);
      cur.splice(nextPos, 0, wanted);
      pos = nextPos;
    }
  }
  return batches;
}

/**
 * Applies a catalog-level optimistic row transform across all accumulated pages and
 * redistributes the result back into the pages preserving each page's length.
 */
export function patchCatalogPages(
  pages: readonly SessionCatalogPageResponse[],
  update: (sessions: readonly SessionPayload[]) => SessionPayload[]
): SessionCatalogPageResponse[] {
  if (pages.length === 0) return [];
  if (pages.length === 1) {
    const page = pages[0]!;
    return [{ ...page, sessions: update(page.sessions) }];
  }
  const updated = update(pages.flatMap(page => page.sessions));
  let offset = 0;
  return pages.map((page, index) => {
    const isLast = index === pages.length - 1;
    const end = isLast ? updated.length : Math.min(updated.length, offset + page.sessions.length);
    const sessions = updated.slice(offset, end);
    offset = end;
    return { ...page, sessions };
  });
}

/**
 * Applies an optimistic layout change to one catalog page: listed sessions take
 * the container's folder and the listed relative order; everything else keeps
 * its place.
 */
export function applySessionOrder(
  sessions: readonly SessionPayload[],
  folderId: string | null,
  orderedIds: readonly string[]
): SessionPayload[] {
  return applySessionSlotOrder(sessions, orderedIds, session => withFolder(session, folderId));
}

/**
 * The listed sessions trade the slots they hold in the page, in the listed order; every other row
 * keeps its slot. A Pinned reorder uses it as is: the daemon trades the pins' Pinned positions the
 * same way, and the rows a pin carries nest under it wherever they sit.
 */
export function applySessionSlotOrder(
  sessions: readonly SessionPayload[],
  orderedIds: readonly string[],
  place: (session: SessionPayload) => SessionPayload = session => session
): SessionPayload[] {
  const rank = new Map(orderedIds.map((id, index) => [id, index]));
  const seen = new Set<string>();
  const slots: number[] = [];
  const moved: SessionPayload[] = [];
  const duplicateIndexes = new Set<number>();
  sessions.forEach((session, index) => {
    if (!rank.has(session.id)) return;
    if (seen.has(session.id)) {
      duplicateIndexes.add(index);
      return;
    }
    seen.add(session.id);
    slots.push(index);
    moved.push(place(session));
  });
  moved.sort((left, right) => (rank.get(left.id) ?? 0) - (rank.get(right.id) ?? 0));
  const next = [...sessions];
  slots.forEach((slot, index) => {
    const session = moved[index];
    if (session) next[slot] = session;
  });
  if (duplicateIndexes.size === 0) return next;
  return next.filter((_session, index) => !duplicateIndexes.has(index));
}

/**
 * Optimistic Manual-sort patch for a bulk move: the listed sessions take the
 * folder and lead its members in the listed order, as the daemon pins them.
 * The root also leads with unplaced sessions the page cannot tell apart, so a
 * move to the root keeps each session's slot and the reread settles the order.
 */
export function applySessionsMovedFirst(
  sessions: readonly SessionPayload[],
  folderId: string | null,
  orderedIds: readonly string[]
): SessionPayload[] {
  if (folderId === null) return applySessionOrder(sessions, folderId, orderedIds);
  const listed = new Set(orderedIds);
  const byId = new Map(sessions.map(session => [session.id, session]));
  const moved = orderedIds.flatMap(id => {
    const session = byId.get(id);
    return session ? [withFolder(session, folderId)] : [];
  });
  const firstMoved = sessions.findIndex(session => listed.has(session.id));
  const rest = sessions.filter(session => !listed.has(session.id));
  const firstMember = rest.findIndex(session => sessionFolderId(session) === folderId);
  const insertAt =
    firstMember >= 0
      ? firstMember
      : sessions.slice(0, Math.max(firstMoved, 0)).filter(session => !listed.has(session.id))
          .length;
  return [...rest.slice(0, insertAt), ...moved, ...rest.slice(insertAt)];
}

/** Optimistically moves one session to the end of a folder (or the root). */
export function applySessionMove(
  sessions: readonly SessionPayload[],
  sessionId: string,
  folderId: string | null
): SessionPayload[] {
  const moving = sessions.find(session => session.id === sessionId);
  if (!moving) return [...sessions];
  const rest = sessions.filter(session => session.id !== sessionId);
  let insertAt = rest.length;
  if (folderId) {
    rest.forEach((session, index) => {
      if (sessionFolderId(session) === folderId) insertAt = index + 1;
    });
  }
  const next = [...rest];
  next.splice(insertAt, 0, withFolder(moving, folderId));
  return next;
}

/** Clears membership for every session of a deleted folder. */
export function applyFolderRemoval(
  sessions: readonly SessionPayload[],
  folderId: string
): SessionPayload[] {
  return sessions.map(session =>
    sessionFolderId(session) === folderId ? withFolder(session, null) : session
  );
}

function withFolder(session: SessionPayload, folderId: string | null): SessionPayload {
  if (folderId) return { ...session, folder_id: folderId };
  const { folder_id: _removed, ...rest } = session;
  return rest as SessionPayload;
}

/** Prototype-approved reason when a selection spans two computers (`list-bulk-two-computers`). */
export const getSessionBulkMoveDifferentComputers =
  m.session_list_sessions_on_different_computers_cant_share_a_folder;

/** What a selection can move into a folder. */
export interface SessionBulkMove {
  /**
   * Selected thread roots in on-screen order; selected rows a filter or a fold
   * hides follow in catalog order. Child rows follow their parent and never
   * move on their own, and neither does a subagent whose parent is gone.
   */
  sessions: SessionPayload[];
  /** Distinct owning computers; a folder lives on one computer. */
  computerIds: string[];
  /** Distinct owning profiles; a folder belongs to one profile's layout. */
  profileIds: string[];
}

/** Collects the movable part of a selection in the order the operator sees it. */
export function sessionBulkMove(
  catalog: readonly SessionPayload[],
  selectedIds: ReadonlySet<string>,
  visibleOrder: readonly string[],
  locale: Locale = getLocale()
): SessionBulkMove {
  const rank = new Map(visibleOrder.map((id, index) => [id, index]));
  // Thread roots are computed per computer so colliding session ids never cross-link.
  const byComputer = new Map<string, SessionPayload[]>();
  for (const session of catalog) {
    const computer = sessionComputerOf(session);
    const bucket = byComputer.get(computer) ?? [];
    bucket.push(session);
    byComputer.set(computer, bucket);
  }
  const roots = new Set<string>();
  for (const [computer, items] of byComputer) {
    for (const thread of buildSessionListThreads(
      distinctSessionTargets(items),
      "",
      undefined,
      locale
    )) {
      roots.add(sessionOwnerKeyFor(thread.session, computer));
    }
  }
  const seen = new Set<string>();
  const sessions = catalog
    .flatMap((session, index) => {
      const rowKey = sessionRowKeyFor(session);
      if (
        !selectedIds.has(rowKey) ||
        !roots.has(sessionOwnerKeyFor(session)) ||
        !sessionHasOwnPlacement(session)
      ) {
        return [];
      }
      return [{ session, rank: rank.get(rowKey) ?? visibleOrder.length + index }];
    })
    .sort((left, right) => left.rank - right.rank)
    .flatMap(({ session }) => {
      const key = sessionOwnerKeyFor(session);
      if (seen.has(key)) return [];
      seen.add(key);
      return [session];
    });
  const computerIds = [...new Set(sessions.map(session => sessionComputerOf(session)))];
  const profileIds = [...new Set(sessions.map(session => session.profile_id ?? ""))];
  return { sessions, computerIds, profileIds };
}

/** The sessions a move into `folderId` (null: the root) would change; already-filed ones need no write. */
export function sessionBulkMoveIds(
  sessions: readonly SessionPayload[],
  folderId: string | null
): string[] {
  return sessions.flatMap(session => (sessionFolderId(session) === folderId ? [] : [session.id]));
}

/** Why the selection cannot move into a folder, or null when it can. */
export function sessionBulkMoveBlockedReason(
  move: SessionBulkMove,
  locale: Locale = getLocale()
): string | null {
  if (move.sessions.length === 0)
    return m.session_list_child_sessions_move_with_their_parent({}, { locale });
  if (move.computerIds.length > 1) return getSessionBulkMoveDifferentComputers();
  if (move.profileIds.length > 1)
    return m.session_list_select_sessions_from_one_profile_to_move_them({}, { locale });
  return null;
}

/** "1 session" or "N sessions", for counts in menus, toasts, and the drag preview. */
export function sessionCountLabel(count: number, locale: Locale = getLocale()): string {
  return `${count} ${count === 1 ? m.session_list_session({}, { locale }) : m.session_list_sessions({}, { locale })}`;
}
