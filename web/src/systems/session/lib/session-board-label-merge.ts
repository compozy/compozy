import type { QueryClient } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";

import type { SessionBoardPayload } from "./session-board-contract";
import {
  findFacetByGroupRef,
  isSessionLabelOwner,
  type SharedLabelFacet,
} from "./session-labels-model";
import {
  buildCommonLabelRankMap,
  commonLabelSortTuple,
  compareCommonLabelSortTuples,
  type CommonLabelSortTuple,
} from "./session-labels-query-model";
import type { SessionLabelRef } from "./session-labels-types";
import type { SessionListSort } from "./session-list-preferences";
import { readCachedOfflineRowsForComputer } from "./session-offline-catalog";
import { sessionComputerOf, sessionRowKey } from "./session-row-ref";
import type { SessionCatalogPageResponse, SessionListFilters, SessionPayload } from "../types";

export interface BoardMergeSourceEntry {
  specKey: string;
  computerId: ComputerId;
  profileId: string;
  sessions: readonly SessionPayload[];
  hasMore: boolean;
  nextCursor: string | null;
}

/**
 * Groups thread-projection rows by explicit `label_root_id`, never promoting rows missing
 * `label_root_id` into synthetic root cards, while preserving all descendants.
 */
export function groupBoardColumnThreadRows(
  sessions: readonly SessionPayload[],
  allowOfflineRootFallback = false
) {
  const roots: SessionPayload[] = [];
  const seenRoots = new Set<string>();
  const childrenByRoot = new Map<string, SessionPayload[]>();
  for (const session of sessions) {
    const cid = sessionComputerOf(session);
    const explicitRootId = session.label_root_id;
    const isStandaloneOfflineRoot =
      allowOfflineRootFallback && !explicitRootId && isSessionLabelOwner(session);
    const rootId = explicitRootId || (isStandaloneOfflineRoot ? session.id : "");
    if (!rootId) continue;
    const rootKey = sessionRowKey({ computerId: cid, sessionId: rootId });
    if (session.id === rootId) {
      if (!seenRoots.has(rootKey)) {
        seenRoots.add(rootKey);
        roots.push(session);
      }
    } else {
      const list = childrenByRoot.get(rootKey) ?? [];
      if (!list.some(item => item.id === session.id)) {
        list.push(session);
        childrenByRoot.set(rootKey, list);
      }
    }
  }
  return { roots, childrenByRoot };
}

function defaultCardTimestamp(session: SessionPayload, sort: SessionListSort): number {
  const iso = sort === "created" ? session.created_at : session.updated_at || session.created_at;
  const ms = Date.parse(iso);
  return Number.isNaN(ms) ? 0 : ms;
}

function compareDefaultBoardRoots(
  left: SessionPayload,
  right: SessionPayload,
  sort: SessionListSort
): number {
  return (
    defaultCardTimestamp(right, sort) - defaultCardTimestamp(left, sort) ||
    right.id.localeCompare(left.id)
  );
}

/**
 * Merges root cards across multiple `(computerId, profileId)` sources in common label sort order
 * (when `sortGroup` is active) or window board sort, truncating past the earliest incomplete source
 * boundary and returning ONLY the limiting source's cursor (ADR-002).
 */
export function mergeBoardOrderedEntries(options: {
  entries: readonly BoardMergeSourceEntry[];
  sortGroup: SessionLabelRef | null;
  facets: readonly SharedLabelFacet[];
  boardSort: SessionListSort;
}): {
  sessions: SessionBoardPayload[];
  nextTarget: { specKey: string; computerId: ComputerId; cursor: string } | null;
} {
  const { entries, sortGroup, facets, boardSort } = options;
  if (entries.length === 1) {
    const only = entries[0]!;
    return {
      sessions: only.sessions as SessionBoardPayload[],
      nextTarget:
        only.hasMore && only.nextCursor
          ? { specKey: only.specKey, computerId: only.computerId, cursor: only.nextCursor }
          : null,
    };
  }
  const sortFacet = sortGroup ? findFacetByGroupRef(facets, sortGroup) : undefined;
  const sourceOrder = entries.map(entry => entry.specKey);
  const rankMap = sortGroup ? buildCommonLabelRankMap(sortFacet, sourceOrder) : new Map();

  interface KeyedRow {
    entry: BoardMergeSourceEntry;
    session: SessionPayload;
    tuple: CommonLabelSortTuple | null;
  }

  const keyedByEntry = entries.map((entry, sourceIndex) => ({
    entry,
    rows: entry.sessions.map(session => ({
      entry,
      session,
      tuple: sortGroup
        ? commonLabelSortTuple({
            sortKey: session.label_sort_key,
            session,
            computerId: entry.computerId,
            profileId: entry.profileId,
            rankMap,
            sourceIndex,
          })
        : null,
    })),
  }));

  const compareRows = (a: KeyedRow, b: KeyedRow): number => {
    if (a.tuple && b.tuple) return compareCommonLabelSortTuples(a.tuple, b.tuple);
    return (
      compareDefaultBoardRoots(a.session, b.session, boardSort) ||
      a.entry.specKey.localeCompare(b.entry.specKey)
    );
  };

  let boundary: KeyedRow | null = null;
  let limiting: { specKey: string; computerId: ComputerId; cursor: string } | null = null;

  for (const item of keyedByEntry) {
    if (!item.entry.hasMore || !item.entry.nextCursor) continue;
    const last = item.rows.at(-1);
    if (!last) {
      limiting = {
        specKey: item.entry.specKey,
        computerId: item.entry.computerId,
        cursor: item.entry.nextCursor,
      };
      boundary = null;
      break;
    }
    if (!boundary || compareRows(last, boundary) < 0) {
      boundary = last;
      limiting = {
        specKey: item.entry.specKey,
        computerId: item.entry.computerId,
        cursor: item.entry.nextCursor,
      };
    }
  }

  const all: KeyedRow[] = [];
  const seen = new Set<string>();
  for (const item of keyedByEntry) {
    for (const row of item.rows) {
      const key = sessionRowKey({ computerId: item.entry.computerId, sessionId: row.session.id });
      if (seen.has(key)) continue;
      if (limiting && !boundary) continue;
      if (boundary && compareRows(row, boundary) > 0) continue;
      seen.add(key);
      all.push(row);
    }
  }

  all.sort(compareRows);
  return {
    sessions: all.map(row => row.session as SessionBoardPayload),
    nextTarget: limiting,
  };
}

/** Collects per-spec merge entries from multi-page board slots for label-sorted Status/Shelf reads. */
export function collectLabelSortedBoardEntries(options: {
  slots: readonly {
    specKey?: string;
    profileId?: string;
    catalogRevision?: string;
    source: { key: ComputerId; read: string };
    filters: SessionListFilters;
    emptyRemoteMatch: boolean;
    cursor: string | undefined;
  }[];
  sessionsBySpec: ReadonlyMap<string, SessionBoardPayload[]>;
  lastPageBySpec: ReadonlyMap<string, SessionCatalogPageResponse>;
  queryClient: QueryClient | undefined;
}): BoardMergeSourceEntry[] {
  const { slots, sessionsBySpec, lastPageBySpec, queryClient } = options;
  const seenSpecs = new Set<string>();
  const entries: BoardMergeSourceEntry[] = [];
  for (const slot of slots) {
    const specKey = slot.specKey ?? slot.source.key;
    if (slot.cursor || slot.emptyRemoteMatch || seenSpecs.has(specKey)) continue;
    seenSpecs.add(specKey);
    if (slot.source.read === "offline") {
      const cached =
        slot.catalogRevision !== ""
          ? readCachedOfflineRowsForComputer(queryClient, slot.source.key, slot.filters)
          : [];
      entries.push({
        specKey,
        computerId: slot.source.key,
        profileId: slot.profileId ?? "default",
        sessions: cached,
        hasMore: false,
        nextCursor: null,
      });
      continue;
    }
    const last = lastPageBySpec.get(specKey);
    entries.push({
      specKey,
      computerId: slot.source.key,
      profileId: slot.profileId ?? "default",
      sessions: sessionsBySpec.get(specKey) ?? [],
      hasMore: Boolean(last?.page.has_more && last.page.next_cursor),
      nextCursor: last?.page.next_cursor ?? null,
    });
  }
  return entries;
}

export function resolveMultiBoardPageFailure(
  summary: { allInitialFailed: boolean; anyMoreFailed: boolean; anyFirstFailed: boolean },
  sessionCount: number
): "initial" | "more" | "refresh" | null {
  if (summary.allInitialFailed && sessionCount === 0) return "initial";
  if (summary.anyMoreFailed) return "more";
  if (summary.anyFirstFailed && sessionCount > 0) return "refresh";
  return null;
}

export function appendMultiBoardCursor(
  prev: { resetKey: string; cursors: Record<string, string[]> },
  resetKey: string,
  bucketKey: string,
  cursor: string
): { resetKey: string; cursors: Record<string, string[]> } {
  const base = prev.resetKey === resetKey ? prev.cursors : {};
  const existing = base[bucketKey] ?? [];
  if (existing.includes(cursor)) return prev;
  return { resetKey, cursors: { ...base, [bucketKey]: [...existing, cursor] } };
}
