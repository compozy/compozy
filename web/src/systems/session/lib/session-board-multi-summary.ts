import { type Locale, getLocale } from "@compozy/i18n";
import type { QueryClient } from "@tanstack/react-query";
import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import type { ProfileScopeParams } from "@/systems/profiles";

import type { ComputerSessionsSource } from "../hooks/use-computer-sessions-sources";
import type { SessionBoardPayload } from "./session-board-contract";
import {
  isBoardForbiddenError,
  isLabelConstrainedBoardFilters,
  type BoardSpecFailureState,
} from "./session-board-label-retry";
import { isValidSessionCatalogPageLabelContract } from "./session-catalog-label-contract";
import { sessionCatalogPageQueryOptions } from "./session-catalog-options";
import { isLabeledCatalogDeniedForOfflineFallback } from "./session-labeled-catalog-gate";
import { isUnlabeledCatalogDenied } from "./session-unlabeled-catalog-denial";
import type { LabelSourcesLookup } from "./session-labels-query-model";
import type { SessionRowComputerInfo } from "./session-list-computer";
import type { TogetherFlatPageEntry } from "./session-list-together";
import { readCachedOfflineRowsForComputer } from "./session-offline-catalog";
import { sessionRowKey } from "./session-row-ref";
import {
  isTogetherSourceFrontierKnown,
  validateTogetherCursorChain,
} from "./session-together-frontier";

export { hasLoadingBoardLabelCatalog, reconcileBoardCursorChains } from "./session-board-frontier";
import type { SessionCatalogPageResponse, SessionListFilters } from "../types";

export {
  boardFilterSpecsForSource,
  boardFiltersForSource,
  countParticipatingBoardLabelSources,
  hasBoardLabelConstraints,
  resolveBoardLabelSortContext,
  resolveBoardLabelSortContextForCatalogs,
  type BoardLabelSortContext,
  type BoardSourceFilterSpec,
  type BoardStatusLaneBucket,
} from "./session-board-multi-specs";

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
  error?: unknown;
  isLoading: boolean;
  isFetching: boolean;
  isError: boolean;
  refetch: () => Promise<{
    isError: boolean;
    error?: unknown;
    data?: SessionCatalogPageResponse;
  }>;
}

export interface MultiSlotSummary {
  sessionsBySource: Map<ComputerId, SessionBoardPayload[]>;
  lastPageBySource: Map<ComputerId, SessionCatalogPageResponse>;
  sessionsBySpec: Map<string, SessionBoardPayload[]>;
  lastPageBySpec: Map<string, SessionCatalogPageResponse>;
  pendingHeadSpecs: Set<string>;
  allFrontiersKnown: boolean;
  retryableSlotIndices: number[];
  resetSpecsOnRetry: Set<string>;
  deniedSpecs: Set<string>;
  firstPageTotal: number;
  hasFirstPageTotal: boolean;
  initialLoading: boolean;
  loadingMore: boolean;
  fetching: boolean;
  allInitialFailed: boolean;
  anyFirstFailed: boolean;
  anyMoreFailed: boolean;
}

/**
 * Resolves exact healthy-only totals for label-constrained Status columns and Later/Archive shelves:
 * - Offline cached rows and failed/denied/loading sources are never counted.
 * - Healthy online responding sources contribute their exact `page.total`.
 * - True zero (`{ hasTotal: true, total: 0 }`) is returned only when no eligible source is
 *   loading, offline, failed, denied, or blocked; otherwise unavailable (`{ hasTotal: false }`).
 */
export function resolveScopedBoardTotal(options: {
  summary: MultiSlotSummary;
  allSources: readonly ComputerSessionsSource[];
  slots: readonly MultiPageSlot[];
  localLens: ProfileScopeParams;
  labelSources?: LabelSourcesLookup;
}): { total: number; hasTotal: boolean } {
  const { summary, allSources, slots, localLens, labelSources } = options;
  if (!summary.allFrontiersKnown) {
    return { total: 0, hasTotal: false };
  }
  if (summary.hasFirstPageTotal) {
    return { total: summary.firstPageTotal, hasTotal: true };
  }
  const hasUnavailableSummary =
    summary.initialLoading ||
    summary.anyFirstFailed ||
    summary.anyMoreFailed ||
    summary.deniedSpecs.size > 0 ||
    summary.resetSpecsOnRetry.size > 0;
  if (hasUnavailableSummary) {
    return { total: 0, hasTotal: false };
  }
  if (allSources.some(src => src.read !== "ok")) {
    return { total: 0, hasTotal: false };
  }
  const concreteLocalProfile =
    "profile" in localLens && localLens.profile ? localLens.profile : null;
  if (!labelSources) {
    return { total: 0, hasTotal: false };
  }
  for (const src of allSources) {
    const catalogs = labelSources.sources.filter(
      cat =>
        cat.computerId === src.key &&
        (!src.isLocal || concreteLocalProfile === null || cat.profileId === concreteLocalProfile)
    );
    if (catalogs.length === 0 || catalogs.some(cat => cat.status !== "ok")) {
      return { total: 0, hasTotal: false };
    }
  }
  const hasPendingOnlineHead = slots.some(
    slot =>
      slot.cursor === undefined &&
      slot.source.read === "ok" &&
      !slot.emptyRemoteMatch &&
      !summary.lastPageBySpec.has(slot.specKey ?? slot.source.key)
  );
  if (hasPendingOnlineHead) {
    return { total: 0, hasTotal: false };
  }
  return { total: 0, hasTotal: true };
}

export function recordBoardColumnProvenance(
  entries: readonly TogetherFlatPageEntry[],
  computerBySessionId: Map<string, SessionRowComputerInfo>
): void {
  for (const entry of entries) {
    if (!isRemoteComputerId(entry.source.key)) continue;
    const info: SessionRowComputerInfo = {
      id: entry.source.key,
      name: entry.source.name,
      platform: entry.source.computer.platform,
      iconKind: entry.source.computer.iconKind,
      offline: entry.source.read === "offline",
    };
    for (const session of entry.sessions) {
      computerBySessionId.set(
        sessionRowKey({ computerId: entry.source.key, sessionId: session.id }),
        info
      );
    }
  }
}

export function summarizeMultiQuerySlots(
  slots: readonly MultiPageSlot[],
  queries: readonly MultiQuerySlotResult[],
  activeFailed?: Readonly<Record<string, BoardSpecFailureState>>,
  restartingSpecs?: ReadonlySet<string>,
  locale: Locale = getLocale()
): MultiSlotSummary {
  const sessionsBySpec = new Map<string, SessionBoardPayload[]>();
  const lastPageBySpec = new Map<string, SessionCatalogPageResponse>();
  const computerBySpec = new Map<string, ComputerId>();
  const firstSlotBySpec = new Map<string, number>();
  const seenBySpec = new Map<string, Set<string>>();
  const haltedSpecs = new Set<string>();
  const deniedSpecs = new Set<string>();
  const resetSpecsOnRetry = new Set<string>();
  const retryableSlotSet = new Set<number>();
  const totalBySpec = new Map<string, number>();
  let initialLoading = false;
  let loadingMore = false;
  let fetching = false;
  let anyFirstFailed = false;
  let anyMoreFailed = false;
  let onlineActive = 0;
  let onlineFirstFailed = 0;

  const validPagesBySpec = new Map<
    string,
    Array<{
      slot: MultiPageSlot;
      page: SessionCatalogPageResponse | undefined;
      settled: boolean;
    }>
  >();

  for (let index = 0; index < slots.length; index++) {
    const slot = slots[index]!;
    const query = queries[index];
    const isMore = slot.cursor !== undefined;
    const online = slot.source.read === "ok" && !slot.emptyRemoteMatch;
    if (!online) continue;
    const specKey = slot.specKey ?? slot.source.key;
    computerBySpec.set(specKey, slot.source.key);
    if (!isMore) {
      onlineActive += 1;
      if (!firstSlotBySpec.has(specKey)) firstSlotBySpec.set(specKey, index);
    }
    if (haltedSpecs.has(specKey)) continue;
    if (query?.isFetching) {
      fetching = true;
      if (isMore) loadingMore = true;
    }
    if (query?.isLoading && !isMore) initialLoading = true;
    if (restartingSpecs?.has(specKey)) {
      initialLoading = true;
      fetching = true;
      continue;
    }
    const persistedFailure = activeFailed?.[specKey];
    if (persistedFailure) {
      haltedSpecs.add(specKey);
      validPagesBySpec.delete(specKey);
      sessionsBySpec.delete(specKey);
      lastPageBySpec.delete(specKey);
      totalBySpec.delete(specKey);
      if (persistedFailure.kind === "denied") {
        deniedSpecs.add(specKey);
      } else {
        resetSpecsOnRetry.add(specKey);
        retryableSlotSet.add(firstSlotBySpec.get(specKey) ?? index);
        if (persistedFailure.page1WasFailed) {
          anyFirstFailed = true;
          onlineFirstFailed += 1;
        } else {
          anyMoreFailed = true;
        }
      }
      continue;
    }
    const needsLabelCheck = isLabelConstrainedBoardFilters(slot.filters);
    const denied = Boolean(query?.isError && isBoardForbiddenError(query?.error));
    const keepUnlabeledCachedData =
      !needsLabelCheck && !denied && Boolean(query?.isError) && query?.data !== undefined;
    const page = query?.isError && !keepUnlabeledCachedData ? undefined : query?.data;
    const projectionInvalid =
      page !== undefined &&
      needsLabelCheck &&
      !isValidSessionCatalogPageLabelContract(slot.filters, page, undefined, locale);
    if (keepUnlabeledCachedData) {
      retryableSlotSet.add(index);
      if (isMore) anyMoreFailed = true;
      else anyFirstFailed = true;
    } else if (query?.isError || projectionInvalid) {
      haltedSpecs.add(specKey);
      if (denied || needsLabelCheck || !isMore) {
        validPagesBySpec.delete(specKey);
        sessionsBySpec.delete(specKey);
        lastPageBySpec.delete(specKey);
        totalBySpec.delete(specKey);
        if (denied) deniedSpecs.add(specKey);
        else {
          resetSpecsOnRetry.add(specKey);
          retryableSlotSet.add(firstSlotBySpec.get(specKey) ?? index);
        }
      } else {
        // Unfiltered continuation error keeps earlier validated pages while pausing tail cursors.
        retryableSlotSet.add(index);
      }
      if (!denied) {
        if (isMore) anyMoreFailed = true;
        else {
          anyFirstFailed = true;
          onlineFirstFailed += 1;
        }
      }
      continue;
    }
    const specPages = validPagesBySpec.get(specKey) ?? [];
    specPages.push({ slot, page, settled: page !== undefined });
    validPagesBySpec.set(specKey, specPages);
  }

  for (const [specKey, specPages] of validPagesBySpec) {
    const isConstrained = specPages.some(item => isLabelConstrainedBoardFilters(item.slot.filters));
    const validPageCount = isConstrained
      ? validateTogetherCursorChain(
          specPages.map(item => ({
            cursor: item.slot.cursor,
            settled: item.settled,
            hasMore: Boolean(item.page?.page.has_more && item.page.page.next_cursor),
            nextCursor: item.page?.page.next_cursor?.trim() || null,
          }))
        ).validPageCount
      : specPages.length;
    const specBucket = sessionsBySpec.get(specKey) ?? [];
    const specSeen = seenBySpec.get(specKey) ?? new Set<string>();
    for (let pageIndex = 0; pageIndex < validPageCount; pageIndex++) {
      const item = specPages[pageIndex]!;
      const page = item.page;
      if (!page) continue;
      if (!haltedSpecs.has(specKey)) lastPageBySpec.set(specKey, page);
      if (item.slot.cursor === undefined && page.page.total != null) {
        totalBySpec.set(specKey, page.page.total);
      }
      for (const session of page.sessions) {
        const key = sessionRowKey({ computerId: item.slot.source.key, sessionId: session.id });
        if (!specSeen.has(key)) {
          specSeen.add(key);
          specBucket.push(session as SessionBoardPayload);
        }
      }
    }
    if (specBucket.length > 0 || lastPageBySpec.has(specKey)) {
      sessionsBySpec.set(specKey, specBucket);
      seenBySpec.set(specKey, specSeen);
    }
  }

  const pendingHeadSpecs = new Set<string>();
  for (const [specKey, headIndex] of firstSlotBySpec) {
    const needsLabelCheck = isLabelConstrainedBoardFilters(slots[headIndex]?.filters);
    const known =
      !needsLabelCheck ||
      isTogetherSourceFrontierKnown({
        online: true,
        failed: haltedSpecs.has(specKey),
        hasSettledHead: lastPageBySpec.has(specKey),
      });
    if (!known) {
      pendingHeadSpecs.add(specKey);
      initialLoading = true;
    }
  }

  let firstPageTotal = 0;
  for (const value of totalBySpec.values()) firstPageTotal += value;
  const hasFirstPageTotal = totalBySpec.size > 0;

  const sessionsBySource = new Map<ComputerId, SessionBoardPayload[]>();
  const lastPageBySource = new Map<ComputerId, SessionCatalogPageResponse>();
  const seenKeys = new Set<string>();
  for (const [specKey, rows] of sessionsBySpec) {
    const cid = computerBySpec.get(specKey)!;
    const bucket = sessionsBySource.get(cid) ?? [];
    for (const session of rows) {
      const key = sessionRowKey({ computerId: cid, sessionId: session.id });
      if (!seenKeys.has(key)) {
        seenKeys.add(key);
        bucket.push(session);
      }
    }
    sessionsBySource.set(cid, bucket);
  }
  for (const [specKey, page] of lastPageBySpec) {
    lastPageBySource.set(computerBySpec.get(specKey)!, page);
  }

  return {
    sessionsBySource,
    lastPageBySource,
    sessionsBySpec,
    lastPageBySpec,
    pendingHeadSpecs,
    allFrontiersKnown: pendingHeadSpecs.size === 0,
    retryableSlotIndices: [...retryableSlotSet],
    resetSpecsOnRetry,
    deniedSpecs,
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

export function collectBoardShelfEntries(options: {
  answered: readonly ComputerSessionsSource[];
  slots: readonly {
    specKey?: string;
    profileId?: string;
    catalogRevision?: string;
    source: ComputerSessionsSource;
    filters: SessionListFilters;
    emptyRemoteMatch: boolean;
    cursor?: string;
  }[];
  summary: {
    firstPageTotal: number;
    hasFirstPageTotal: boolean;
    sessionsBySpec: Map<string, SessionBoardPayload[]>;
    lastPageBySpec: Map<string, SessionCatalogPageResponse>;
    deniedSpecs?: ReadonlySet<string>;
  };
  queryClient: QueryClient | undefined;
  shelf: "archive" | "later";
  labelConstrained?: boolean;
}) {
  const { answered, slots, summary, queryClient, shelf, labelConstrained = false } = options;
  const answeredKeys = new Set(answered.map(source => source.key));
  const seenSpecs = new Set<string>();
  const entries: TogetherFlatPageEntry[] = [];
  let total = summary.firstPageTotal;
  let hasTotal = summary.hasFirstPageTotal;
  for (const slot of slots) {
    if (slot.cursor !== undefined || slot.emptyRemoteMatch || !answeredKeys.has(slot.source.key)) {
      continue;
    }
    const specKey = slot.specKey ?? slot.source.key;
    if (seenSpecs.has(specKey)) continue;
    seenSpecs.add(specKey);
    const source = slot.source;
    const denied =
      summary.deniedSpecs?.has(specKey) ||
      (!labelConstrained && isUnlabeledCatalogDenied(queryClient, source.key)) ||
      (source.read === "offline" &&
        (isLabeledCatalogDeniedForOfflineFallback(queryClient, slot.filters, source.key) ||
          isUnlabeledCatalogDenied(queryClient, source.key)));
    if (denied) continue;
    if (source.read === "offline") {
      const cached =
        slot.catalogRevision !== ""
          ? readCachedOfflineRowsForComputer(queryClient, source.key, slot.filters)
          : [];
      if (!labelConstrained) {
        const first = queryClient?.getQueryData(
          sessionCatalogPageQueryOptions(slot.filters, undefined, source.key).queryKey
        );
        const cachedTotal =
          first?.page.total ?? (shelf === "later" ? source.laterCount : undefined);
        if (cachedTotal !== undefined) {
          hasTotal = true;
          total += cachedTotal;
        }
      }
      entries.push({
        sourceKey: specKey,
        profileId: slot.profileId,
        source,
        sessions: cached,
        hasMore: false,
        nextCursor: null,
      });
      continue;
    }
    const bucket = summary.sessionsBySpec.get(specKey) ?? [];
    const last = summary.lastPageBySpec.get(specKey);
    if (!labelConstrained && shelf === "later" && !last) {
      hasTotal = true;
      total += source.laterCount;
    }
    entries.push({
      sourceKey: specKey,
      profileId: slot.profileId,
      source,
      sessions: bucket,
      hasMore: Boolean(last?.page.has_more && last.page.next_cursor),
      nextCursor: last?.page.next_cursor ?? null,
    });
  }
  return { entries, total, hasTotal };
}
