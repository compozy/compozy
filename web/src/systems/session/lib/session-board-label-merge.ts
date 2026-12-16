import type { QueryClient } from "@tanstack/react-query";

import { LOCAL_COMPUTER_ID, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";

import type { ComputerSessionsSource } from "../hooks/use-computer-sessions-sources";
import type { SessionBoardPayload } from "./session-board-contract";
import { sessionCatalogPageQueryOptions } from "./session-catalog-options";
import type { TogetherFlatPageEntry } from "./session-list-together";
import type {
  BoardLabelDropPlan,
  SessionBoardLabelColumnIdentity,
} from "./session-board-label-columns";
import {
  buildSharedLabelFacets,
  findFacetByGroupRef,
  isSessionLabelOwner,
  sourceCatalogKey,
  type SharedLabelFacet,
} from "./session-labels-model";
import {
  buildCommonLabelRankMap,
  commonLabelSortTuple,
  compareCommonLabelSortTuples,
  type CommonLabelSortTuple,
} from "./session-labels-query-model";
import type { SessionLabelRef, SessionLabelSourceCatalog } from "./session-labels-types";
import type { SessionListSort } from "./session-list-preferences";
import { readCachedOfflineRowsForComputer } from "./session-offline-catalog";
import { sessionComputerOf, sessionRowKey } from "./session-row-ref";
import {
  compareSessionThreadSortKeys,
  sessionThreadSortKey,
  type SessionThreadSortKey,
} from "./session-thread-sort";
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

function boardRootSortKey(
  entry: Pick<BoardMergeSourceEntry, "computerId" | "profileId">,
  session: SessionPayload,
  sort: SessionListSort
): SessionThreadSortKey {
  return sessionThreadSortKey(
    {
      owner: session,
      ownerId: session.label_root_id || session.id,
      computerId: entry.computerId,
      profileId: entry.profileId,
    },
    sort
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
    const sessions = sortGroup
      ? (only.sessions as SessionBoardPayload[])
      : only.sessions
          .map(session => ({
            session,
            key: boardRootSortKey(only, session, boardSort),
          }))
          .sort((left, right) => compareSessionThreadSortKeys(left.key, right.key))
          .map(item => item.session as SessionBoardPayload);
    return {
      sessions,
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
    threadKey: SessionThreadSortKey | null;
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
      threadKey: sortGroup ? null : boardRootSortKey(entry, session, boardSort),
    })),
  }));

  const compareRows = (a: KeyedRow, b: KeyedRow): number => {
    if (a.tuple && b.tuple) return compareCommonLabelSortTuples(a.tuple, b.tuple);
    return compareSessionThreadSortKeys(a.threadKey!, b.threadKey!);
  };

  let boundary: KeyedRow | null = null;
  let limiting: { specKey: string; computerId: ComputerId; cursor: string } | null = null;

  for (const item of keyedByEntry) {
    if (!item.entry.hasMore || !item.entry.nextCursor) continue;
    let tail: KeyedRow | null = null;
    for (const row of item.rows) {
      if (!tail || compareRows(row, tail) > 0) tail = row;
    }
    if (!tail) {
      limiting = {
        specKey: item.entry.specKey,
        computerId: item.entry.computerId,
        cursor: item.entry.nextCursor,
      };
      boundary = null;
      break;
    }
    if (!boundary || compareRows(tail, boundary) < 0) {
      boundary = tail;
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

export function boardSourceStatusSummary(
  sources: readonly SessionLabelSourceCatalog[],
  computerFilter?: ComputerId
): {
  errorSources: SessionLabelSourceCatalog[];
  forbiddenSources: SessionLabelSourceCatalog[];
  unsupportedSources: SessionLabelSourceCatalog[];
  offlineSources: SessionLabelSourceCatalog[];
} {
  const scoped =
    computerFilter !== undefined
      ? sources.filter(
          src => normalizeComputerId(src.computerId) === normalizeComputerId(computerFilter)
        )
      : sources;
  return {
    errorSources: scoped.filter(src => src.status === "error"),
    forbiddenSources: scoped.filter(src => src.status === "forbidden"),
    unsupportedSources: scoped.filter(src => src.status === "unsupported"),
    offlineSources: scoped.filter(src => src.status === "offline"),
  };
}

export interface RemoteCreatePendingState {
  card: SessionPayload;
  rootId: string;
  workspaceId: string;
  plan: Extract<BoardLabelDropPlan, { kind: "remote_create" }>;
  createdLabelId?: string;
  createdCatalogRevision?: string;
  error?: string;
}

export interface BoardOwnerUiState {
  ownerKey: string;
  draggingCard: SessionPayload | null;
  hoverColumnKey: string | null;
  pendingCardId: string | null;
  focusMoveCard: { seq: number; cardId: string } | null;
  successFocus: {
    seq: number;
    cardId: string;
    cardComputer: ComputerId;
    targetBucketId: string | null;
    sourceBucketId: string | null;
  } | null;
  boardNotice: { tone: "error" | "status"; text: string } | null;
  remoteCreate: RemoteCreatePendingState | null;
}

export function emptyBoardOwnerUiState(ownerKey: string): BoardOwnerUiState {
  return {
    ownerKey,
    draggingCard: null,
    hoverColumnKey: null,
    pendingCardId: null,
    focusMoveCard: null,
    successFocus: null,
    boardNotice: null,
    remoteCreate: null,
  };
}

export function resolveBoardSourceBucketId(options: {
  card: SessionPayload;
  cardComputer: ComputerId;
  fallbackProfileId: string;
  facet: SharedLabelFacet | undefined;
  columns: readonly SessionBoardLabelColumnIdentity[];
}): string | null {
  const { card, cardComputer, fallbackProfileId, facet, columns } = options;
  const cardSk = sourceCatalogKey(cardComputer, card.profile_name || fallbackProfileId);
  const localGroupId = facet?.bySource.get(cardSk)?.group?.id ?? null;
  const currentInGroup = localGroupId
    ? (card.session_labels ?? []).find(label => label.group_id === localGroupId)
    : undefined;
  if (!currentInGroup) return null;
  const matchedCol = columns.find(
    col => col.bucketId !== null && col.sourceLabelId.get(cardSk) === currentInGroup.id
  );
  return matchedCol?.bucketId ?? currentInGroup.id;
}

export function resolveBoardTargetBucketId(options: {
  card: SessionPayload;
  cardComputer: ComputerId;
  fallbackProfileId: string;
  plan: Exclude<BoardLabelDropPlan, { kind: "noop" | "refuse" | "remote_create" }>;
  columns: readonly SessionBoardLabelColumnIdentity[];
  targetColumn?: SessionBoardLabelColumnIdentity;
}): string | null {
  const { card, cardComputer, fallbackProfileId, plan, columns, targetColumn } = options;
  if (targetColumn !== undefined) return targetColumn.bucketId;
  if (plan.kind === "clear") return null;
  const cardSk = sourceCatalogKey(cardComputer, card.profile_name || fallbackProfileId);
  return (
    columns.find(col => col.bucketId !== null && col.sourceLabelId.get(cardSk) === plan.labelId)
      ?.bucketId ?? plan.labelId
  );
}

export function resolveBoardLabelFacet(options: {
  groupRef: SessionLabelRef | null;
  facets: readonly SharedLabelFacet[];
  together: boolean;
  bandComputerId: ComputerId | undefined;
  sourceCatalog: SessionLabelSourceCatalog | undefined;
  sk: string;
}): SharedLabelFacet | undefined {
  const { groupRef, facets, together, bandComputerId, sourceCatalog, sk } = options;
  if (!groupRef) return undefined;
  const sharedFacet = findFacetByGroupRef(facets, groupRef);
  if (together || bandComputerId === undefined || !sourceCatalog) return sharedFacet;
  const ownGroupId = sharedFacet?.bySource.get(sk)?.group?.id ?? null;
  const ownFacets = buildSharedLabelFacets([sourceCatalog]);
  return (
    (ownGroupId ? ownFacets.find(candidate => candidate.group?.id === ownGroupId) : undefined) ??
    findFacetByGroupRef(ownFacets, groupRef) ??
    sharedFacet
  );
}

export function focusMovedBoardLabelTarget(input: {
  bandComputerId?: ComputerId;
  cardId: string;
  targetBucketId: string | null;
  sourceBucketId: string | null;
}): void {
  const root = input.bandComputerId
    ? (document.querySelector(
        `[data-testid="sessions-board-label-band-${input.bandComputerId}"]`
      ) ?? document)
    : document;
  const destCol = root.querySelector(
    `[data-testid="board-label-column-${input.targetBucketId ?? "none"}"]`
  );
  const movedTarget =
    destCol?.querySelector<HTMLElement>(`[data-testid="board-label-card-move-${input.cardId}"]`) ??
    destCol?.querySelector<HTMLElement>(`[data-testid="session-board-card-${input.cardId}"]`);
  if (movedTarget) {
    movedTarget.focus();
    return;
  }
  const sourceHeading =
    root.querySelector<HTMLElement>(
      `[data-testid="board-label-column-heading-${input.sourceBucketId ?? "none"}"]`
    ) ??
    root.querySelector<HTMLElement>(
      `[data-testid="board-label-column-${input.sourceBucketId ?? "none"}"] header button`
    );
  sourceHeading?.focus();
}

export function isLocalOnlySource(computerId: ComputerId): boolean {
  return normalizeComputerId(computerId) === LOCAL_COMPUTER_ID;
}

export function collectBoardShelfEntries(options: {
  answered: readonly ComputerSessionsSource[];
  slots: readonly {
    source: ComputerSessionsSource;
    filters: SessionListFilters;
    emptyRemoteMatch: boolean;
  }[];
  summary: {
    firstPageTotal: number;
    hasFirstPageTotal: boolean;
    sessionsBySource: Map<ComputerId, SessionBoardPayload[]>;
    lastPageBySource: Map<ComputerId, SessionCatalogPageResponse>;
  };
  queryClient: QueryClient | undefined;
  shelf: "archive" | "later";
}) {
  const { answered, slots, summary, queryClient, shelf } = options;
  const firstSlotsByComputer = new Map<ComputerId, (typeof slots)[number]>();
  for (const slot of slots) {
    if (!firstSlotsByComputer.has(slot.source.key)) firstSlotsByComputer.set(slot.source.key, slot);
  }
  const entries: TogetherFlatPageEntry[] = [];
  let total = summary.firstPageTotal;
  let hasTotal = summary.hasFirstPageTotal;
  for (const source of answered) {
    const slot = firstSlotsByComputer.get(source.key);
    if (!slot || slot.emptyRemoteMatch) continue;
    if (source.read === "offline") {
      const cached = readCachedOfflineRowsForComputer(queryClient, source.key, slot.filters);
      const first = queryClient?.getQueryData(
        sessionCatalogPageQueryOptions(slot.filters, undefined, source.key).queryKey
      );
      const cachedTotal = first?.page.total ?? (shelf === "later" ? source.laterCount : undefined);
      if (cachedTotal !== undefined) {
        hasTotal = true;
        total += cachedTotal;
      }
      entries.push({ source, sessions: cached, hasMore: false, nextCursor: null });
      continue;
    }
    const bucket = summary.sessionsBySource.get(source.key) ?? [];
    const last = summary.lastPageBySource.get(source.key);
    if (shelf === "later" && !last) {
      hasTotal = true;
      total += source.laterCount;
    }
    entries.push({
      source,
      sessions: bucket,
      hasMore: Boolean(last?.page.has_more && last.page.next_cursor),
      nextCursor: last?.page.next_cursor ?? null,
    });
  }
  return { entries, total, hasTotal };
}
