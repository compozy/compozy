import { readCachedOfflineRowsForComputer } from "../lib/session-offline-catalog";
import { QueryClientContext, useQueries, type QueryClient } from "@tanstack/react-query";
import { useContext, useState } from "react";

import type { ComputerId } from "@/lib/computer-scope";
import type { ProfileScopeParams } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import type { SessionBoardPayload } from "../lib/session-board-contract";
import {
  appendMultiBoardCursor as appendMultiCursor,
  collectLabelSortedBoardEntries,
  resolveMultiBoardPageFailure as resolveMultiBoardFailure,
} from "../lib/session-board-label-merge";
import {
  isValidBoardLabelProjectionPage,
  mergeBoardOrderedEntries,
} from "../lib/session-board-label-query";

export { appendMultiCursor, resolveMultiBoardFailure };
import {
  SESSION_BOARD_PAGE_SIZE,
  SESSION_BOARD_REFETCH_MS,
  sessionCatalogPageQueryOptions,
} from "../lib/session-catalog-options";
import { sessionCatalogScopedFilters } from "../lib/session-catalog-scope";
import { sourceCatalogKey } from "../lib/session-labels-model";
import {
  compileLabelReadForSource,
  stripLabelQueryParams,
  type LabelSourcesLookup,
} from "../lib/session-labels-query-model";
import type { SessionLabelViewState } from "../lib/session-labels-types";
import { hasActiveLabelFilters } from "../lib/session-labels-view-state";
import { sessionListShelfFilters } from "../lib/session-list-shelf";
import { mergeTogetherFlatRows, type TogetherFlatPageEntry } from "../lib/session-list-together";
import { sessionRowKey } from "../lib/session-row-ref";
import type { SessionCatalogPageResponse, SessionListFilters } from "../types";
import { type ComputerSessionsSource } from "./use-computer-sessions-sources";
import type { SessionsBoardShelf } from "./use-sessions-board";

export interface BoardSourceFilterSpec {
  specKey?: string;
  profileId?: string;
  catalogRevision?: string;
  filters: SessionListFilters;
  emptyRemoteMatch: boolean;
}

export interface MultiPageSlot {
  specKey?: string;
  profileId?: string;
  catalogRevision?: string;
  source: ComputerSessionsSource;
  sourceIndex: number;
  filters: SessionListFilters;
  emptyRemoteMatch: boolean;
  cursor: string | undefined;
}

export interface MultiQuerySlotResult {
  data?: SessionCatalogPageResponse;
  isLoading: boolean;
  isFetching: boolean;
  isError: boolean;
  refetch: () => Promise<unknown>;
}

export interface MultiSlotSummary {
  sessionsBySource: Map<ComputerId, SessionBoardPayload[]>;
  lastPageBySource: Map<ComputerId, SessionCatalogPageResponse>;
  sessionsBySpec: Map<string, SessionBoardPayload[]>;
  lastPageBySpec: Map<string, SessionCatalogPageResponse>;
  firstPageTotal: number;
  hasFirstPageTotal: boolean;
  initialLoading: boolean;
  loadingMore: boolean;
  fetching: boolean;
  allInitialFailed: boolean;
  anyFirstFailed: boolean;
  anyMoreFailed: boolean;
}

export function boardFiltersForSource(
  source: ComputerSessionsSource,
  scope: DataScope | null,
  shared: SessionListFilters,
  localLens: ProfileScopeParams
): BoardSourceFilterSpec {
  if (source.isLocal) {
    return {
      specKey: source.key,
      filters: sessionCatalogScopedFilters(scope, shared, localLens),
      emptyRemoteMatch: false,
    };
  }
  const remoteShared = stripLabelQueryParams(shared);
  if (shared.include_labels) remoteShared.include_labels = true;
  if (scope?.kind === "project") {
    const matched = source.matchedWorkspaceIds ?? [];
    if (matched.length === 0) {
      return {
        specKey: source.key,
        filters: { ...remoteShared, all_workspaces: true, all_profiles: true },
        emptyRemoteMatch: true,
      };
    }
    return {
      specKey: source.key,
      filters: {
        ...remoteShared,
        all_workspaces: true,
        all_profiles: true,
        workspace_ids: [...matched],
      },
      emptyRemoteMatch: false,
    };
  }
  return {
    specKey: source.key,
    filters: sessionCatalogScopedFilters(
      scope?.kind === "user" ? scope : { kind: "all" },
      remoteShared,
      {
        all_profiles: true,
      }
    ),
    emptyRemoteMatch: false,
  };
}

/**
 * Expands one computer's board read into per-profile translated filter specs whenever active
 * label filters require source-specific label IDs and `label_catalog_revision`.
 */
export function boardFilterSpecsForSource(
  source: ComputerSessionsSource,
  scope: DataScope | null,
  shared: SessionListFilters,
  localLens: ProfileScopeParams,
  labelView?: SessionLabelViewState,
  labelSources?: LabelSourcesLookup,
  useCommonSortOrder = false
): BoardSourceFilterSpec[] {
  const hasLabelFilters = labelView !== undefined && hasActiveLabelFilters(labelView);
  const hasLabelSort = labelView !== undefined && labelView.sortGroup !== null;
  const hasLabelConstraints = hasLabelFilters || hasLabelSort;
  const strippedShared = stripLabelQueryParams(shared);
  const baseWithInclude: SessionListFilters =
    labelSources?.hasAnySupportedSource || shared.include_labels
      ? { ...strippedShared, include_labels: true }
      : strippedShared;

  if (!hasLabelConstraints) {
    return [boardFiltersForSource(source, scope, baseWithInclude, localLens)];
  }
  if (!labelSources) return [];

  const catalogs = labelSources.sources.filter(item => item.computerId === source.key);
  const specs: BoardSourceFilterSpec[] = [];
  for (const catalog of catalogs) {
    if (
      source.isLocal &&
      "profile" in localLens &&
      localLens.profile &&
      catalog.profileId !== localLens.profile
    ) {
      continue;
    }
    const compiled = compileLabelReadForSource({
      view: { ...labelView, groupBy: null, columnGroup: null },
      facets: labelSources.facets,
      source: catalog,
      mode: "board",
      useCommonSortOrder: hasLabelSort && useCommonSortOrder,
    });
    if (compiled.impossible || compiled.blockedByCatalog) continue;
    const base = boardFiltersForSource(source, scope, strippedShared, {
      profile: catalog.profileId,
    });
    specs.push({
      specKey: sourceCatalogKey(source.key, catalog.profileId),
      profileId: catalog.profileId,
      catalogRevision: catalog.revision,
      emptyRemoteMatch: base.emptyRemoteMatch,
      filters: {
        ...base.filters,
        all_profiles: undefined,
        profile: catalog.profileId,
        ...compiled.params,
        ...(compiled.params.label_sort_group ? { sort: "label" as const } : {}),
      },
    });
  }
  return specs;
}

export function summarizeMultiQuerySlots(
  slots: readonly MultiPageSlot[],
  queries: readonly MultiQuerySlotResult[]
): MultiSlotSummary {
  const { sessionsBySource, lastPageBySource, sessionsBySpec, lastPageBySpec } = {
    sessionsBySource: new Map<ComputerId, SessionBoardPayload[]>(),
    lastPageBySource: new Map<ComputerId, SessionCatalogPageResponse>(),
    sessionsBySpec: new Map<string, SessionBoardPayload[]>(),
    lastPageBySpec: new Map<string, SessionCatalogPageResponse>(),
  };
  const seenKeys = new Set<string>();
  const seenBySpec = new Map<string, Set<string>>();
  let firstPageTotal = 0;
  let hasFirstPageTotal = false;
  let initialLoading = false;
  let loadingMore = false;
  let fetching = false;
  let anyFirstFailed = false;
  let anyMoreFailed = false;
  let onlineActive = 0;
  let onlineFirstFailed = 0;

  for (let index = 0; index < slots.length; index++) {
    const slot = slots[index]!;
    const query = queries[index];
    const isMore = slot.cursor !== undefined;
    const online = slot.source.read === "ok" && !slot.emptyRemoteMatch;
    if (!online) continue;
    if (!isMore) onlineActive += 1;
    if (query?.isFetching) {
      fetching = true;
      if (isMore) loadingMore = true;
    }
    if (query?.isLoading && !isMore && online) initialLoading = true;
    const page = query?.data;
    const projectionInvalid =
      page !== undefined &&
      (slot.filters.label_view === "threads" || slot.filters.sort === "label") &&
      !isValidBoardLabelProjectionPage(page, {
        requestedThreads: slot.filters.label_view === "threads",
        requestedLabelSort: slot.filters.sort === "label",
        expectedCatalogRevision: slot.catalogRevision,
      });
    if (query?.isError || projectionInvalid) {
      if (isMore) anyMoreFailed = true;
      else {
        anyFirstFailed = true;
        onlineFirstFailed += 1;
      }
      continue;
    }
    if (!page) continue;
    const specKey = slot.specKey ?? slot.source.key;
    lastPageBySource.set(slot.source.key, page);
    lastPageBySpec.set(specKey, page);
    if (!isMore && page.page.total != null) {
      hasFirstPageTotal = true;
      firstPageTotal += page.page.total;
    }
    const bucket = sessionsBySource.get(slot.source.key) ?? [];
    const specBucket = sessionsBySpec.get(specKey) ?? [];
    const specSeen = seenBySpec.get(specKey) ?? new Set<string>();
    for (const session of page.sessions) {
      const key = sessionRowKey({ computerId: slot.source.key, sessionId: session.id });
      if (!seenKeys.has(key)) {
        seenKeys.add(key);
        bucket.push(session as SessionBoardPayload);
      }
      if (!specSeen.has(key)) {
        specSeen.add(key);
        specBucket.push(session as SessionBoardPayload);
      }
    }
    sessionsBySource.set(slot.source.key, bucket);
    sessionsBySpec.set(specKey, specBucket);
    seenBySpec.set(specKey, specSeen);
  }

  return {
    sessionsBySource,
    lastPageBySource,
    sessionsBySpec,
    lastPageBySpec,
    firstPageTotal,
    hasFirstPageTotal,
    initialLoading,
    loadingMore,
    fetching,
    allInitialFailed: onlineActive > 0 && onlineFirstFailed === onlineActive,
    anyFirstFailed,
    anyMoreFailed,
  };
}

function buildShelfSlots(
  answered: readonly ComputerSessionsSource[],
  scope: DataScope | null,
  shared: SessionListFilters,
  shelfFilters: SessionListFilters,
  localLens: ProfileScopeParams,
  activeCursors: Readonly<Record<string, string[]>>,
  labelView?: SessionLabelViewState,
  labelSources?: LabelSourcesLookup
) {
  const slots: MultiPageSlot[] = [];
  for (let index = 0; index < answered.length; index++) {
    const source = answered[index]!;
    const specs = boardFilterSpecsForSource(
      source,
      scope,
      shared,
      localLens,
      labelView,
      labelSources,
      answered.length > 1
    );
    for (const spec of specs) {
      const filters: SessionListFilters = {
        ...spec.filters,
        ...shelfFilters,
        limit: SESSION_BOARD_PAGE_SIZE,
      };
      const cursorKey = spec.specKey ?? source.key;
      const base = {
        specKey: cursorKey,
        profileId: spec.profileId,
        catalogRevision: spec.catalogRevision,
        source,
        sourceIndex: index,
        emptyRemoteMatch: spec.emptyRemoteMatch,
      };
      slots.push({ ...base, filters: { ...filters, skip_total: false }, cursor: undefined });
      for (const cursor of activeCursors[cursorKey] ?? activeCursors[source.key] ?? []) {
        slots.push({ ...base, filters: { ...filters, skip_total: true }, cursor });
      }
    }
  }
  return slots;
}

function collectShelfEntries(
  answered: readonly ComputerSessionsSource[],
  slots: readonly MultiPageSlot[],
  summary: MultiSlotSummary,
  queryClient: QueryClient | undefined,
  shelf: "archive" | "later"
) {
  const firstSlotsByComputer = new Map<ComputerId, MultiPageSlot>();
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

/**
 * Multi-computer Archive or Later shelf with cursor pagination across answered computers
 * and 15s polling on remote daemons (`Opus 7`, `Opus 12`, `Astra 13`, `Astra 14`).
 */
export function useMultiComputerBoardShelf(
  sources: readonly ComputerSessionsSource[],
  scope: DataScope | null,
  shared: SessionListFilters,
  localLens: ProfileScopeParams,
  shelf: "archive" | "later",
  enabled: boolean,
  labelView?: SessionLabelViewState,
  labelSources?: LabelSourcesLookup
): SessionsBoardShelf | undefined {
  const queryClient = useContext(QueryClientContext);
  const shelfFilters = sessionListShelfFilters(shelf);
  const answered =
    enabled && scope !== null
      ? sources.filter(source => source.read === "ok" || source.read === "offline")
      : [];
  const resetKey = JSON.stringify([
    scope,
    shared,
    localLens,
    shelf,
    labelView,
    labelSources?.sources.map(s => `${s.computerId}:${s.profileId}:${s.revision}:${s.status}`),
  ]);
  const [cursorState, setCursorState] = useState<{
    resetKey: string;
    cursors: Record<string, string[]>;
  }>({ resetKey: "", cursors: {} });
  const activeCursors = cursorState.resetKey === resetKey ? cursorState.cursors : {};

  const slots = buildShelfSlots(
    answered,
    scope,
    shared,
    shelfFilters,
    localLens,
    activeCursors,
    labelView,
    labelSources
  );
  const queries = useQueries({
    queries: slots.map(slot => ({
      ...sessionCatalogPageQueryOptions(slot.filters, slot.cursor, slot.source.key),
      ...(slot.source.isLocal ? { refetchInterval: SESSION_BOARD_REFETCH_MS } : {}),
      enabled: enabled && slot.source.read === "ok" && !slot.emptyRemoteMatch && scope !== null,
    })),
  });
  if (!enabled) return undefined;

  const summary = summarizeMultiQuerySlots(slots, queries);
  const { entries, total, hasTotal } = collectShelfEntries(
    answered,
    slots,
    summary,
    queryClient,
    shelf
  );
  const sort =
    shared.sort === "created" || shared.sort === "attention" ? shared.sort : "last_activity";
  const labelMerge =
    labelView?.sortGroup && labelSources
      ? mergeBoardOrderedEntries({
          entries: collectLabelSortedBoardEntries({
            slots,
            sessionsBySpec: summary.sessionsBySpec,
            lastPageBySpec: summary.lastPageBySpec,
            queryClient,
          }),
          sortGroup: labelView.sortGroup,
          facets: labelSources.facets,
          boardSort: sort,
        })
      : null;
  const flatMerge = labelMerge ? null : mergeTogetherFlatRows(entries, sort);
  const allSessions = labelMerge
    ? labelMerge.sessions
    : flatMerge!.rows.map(row => row.session as SessionBoardPayload);
  const nextBucketKey = labelMerge
    ? (labelMerge.nextTarget?.specKey ?? null)
    : (flatMerge!.next?.computerId ?? null);
  const nextCursor = labelMerge
    ? (labelMerge.nextTarget?.cursor ?? null)
    : (flatMerge!.next?.nextCursor ?? null);
  const failure = resolveMultiBoardFailure(summary, allSessions.length);
  return {
    sessions: allSessions,
    loading: summary.initialLoading && allSessions.length === 0,
    failure,
    retrying: failure !== null && summary.fetching,
    fetching: summary.fetching,
    hasMore: nextBucketKey !== null && nextCursor !== null,
    loadingMore: summary.loadingMore,
    loadMore: () => {
      if (!nextBucketKey || !nextCursor || summary.loadingMore) return;
      setCursorState(prev => appendMultiCursor(prev, resetKey, nextBucketKey, nextCursor));
    },
    retry: () => {
      const online = queries.filter((_, index) => {
        const slot = slots[index];
        return slot?.source.read === "ok" && !slot.emptyRemoteMatch;
      });
      const failed = online.filter(query => query.isError);
      for (const query of failed.length > 0 ? failed : online) void query.refetch();
    },
    total: hasTotal ? total : undefined,
    count: hasTotal ? total : undefined,
  };
}
