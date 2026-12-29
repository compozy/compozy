import { type Locale } from "@compozy/i18n";
import type { QueryClient } from "@tanstack/react-query";
import type { ComputerId } from "@/lib/computer-scope";
import type { ProfileScopeParams } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import type { ComputerSessionsSource } from "../hooks/use-computer-sessions-sources";
import type { SessionCatalogPageResponse, SessionListFilters, SessionPayload } from "../types";
import type { SessionBoardColumnId, SessionBoardPayload } from "./session-board-contract";
import {
  groupBoardColumnThreadRows,
  type BoardMergeSourceEntry,
} from "./session-board-label-merge";
import { isHeadConfirmedZeroBucket, type HeadBucketStatus } from "./session-board-label-query";
import {
  mergeBoardGateStoreFailures,
  reconcileBoardLabelPagingFailures,
  type BoardReconcileQueryInput,
  type BoardSpecFailureState,
} from "./session-board-label-retry";
import type { TogetherColumnSlot } from "./session-board-multi-specs";
import { isValidSessionCatalogPageLabelContract } from "./session-catalog-label-contract";
import {
  isLabeledCatalogDeniedForOfflineFallback,
  type LabeledCatalogGateStore,
} from "./session-labeled-catalog-gate";
import type { LabelSourcesLookup } from "./session-labels-query-model";
import type { SessionLabelSourceCatalog } from "./session-labels-types";
import type { TogetherFlatPageEntry } from "./session-list-together";
import { readCachedOfflineRowsForComputer } from "./session-offline-catalog";
import {
  hasPendingTogetherDiscovery,
  isTogetherSourceFrontierKnown,
  validateTogetherCursorChain,
  type TogetherCursorChainPage,
} from "./session-together-frontier";
import {
  isUnlabeledCatalogDenied,
  type UnlabeledCatalogDenialStore,
} from "./session-unlabeled-catalog-denial";

/**
 * Returns true when any in-scope online computer still has pending discovery (initial facets /
 * `read === "connecting"`, profiles, project workspaces, or a `"loading"` label catalog),
 * meaning its frontier for a label-constrained Together merge is not yet known (`#414`, `#462`).
 */
export function hasLoadingBoardLabelCatalog(
  sources: readonly ComputerSessionsSource[],
  localLens: ProfileScopeParams,
  labelSources?: LabelSourcesLookup,
  projectScoped = false
): boolean {
  return hasPendingTogetherDiscovery({
    sources,
    localLens,
    labelCatalogs: labelSources?.sources,
    projectScoped,
  });
}

export interface BoardPagingSlotEntry {
  key: string;
  computerId: ComputerId;
  cursor: string | undefined;
  filters: SessionListFilters;
  active: boolean;
  paused?: boolean;
  offline?: boolean;
  labelConstrained: boolean;
}

/**
 * Validates every active multi-page cursor chain (`#417`): when a refreshed predecessor page's
 * `next_cursor` diverges from a loaded continuation slot's request cursor, drops the stale tail
 * and seeds the refreshed `next_cursor` so the chain rebuilds without losing shifted boundary rows.
 */
export function reconcileBoardCursorChains(
  options: {
    slots: readonly Pick<
      BoardPagingSlotEntry,
      "key" | "cursor" | "filters" | "active" | "paused" | "labelConstrained"
    >[];
    queries: readonly ({ data?: SessionCatalogPageResponse; isError: boolean } | undefined)[];
    previousCursors: Readonly<Record<string, string[]>>;
    activeFailed: Readonly<Record<string, BoardSpecFailureState>>;
  },
  locale: Locale
): {
  cursors: Record<string, string[]>;
  validCountByKey: Map<string, number>;
  changed: boolean;
} {
  const { slots, queries, previousCursors, activeFailed } = options;
  const pagesByKey = new Map<string, TogetherCursorChainPage[]>();
  const constrainedByKey = new Map<string, boolean>();
  const paused = new Set<string>();
  for (let index = 0; index < slots.length; index++) {
    const slot = slots[index]!;
    // A folded column can still own a selection. Validate its cached pages without resuming paging.
    if ((!slot.active && !slot.paused) || slot.key in activeFailed) continue;
    if (slot.paused) paused.add(slot.key);
    if (slot.labelConstrained) constrainedByKey.set(slot.key, true);
    const query = queries[index];
    const page = query && (!query.isError || !slot.labelConstrained) ? query.data : undefined;
    const valid =
      page !== undefined &&
      (!slot.labelConstrained ||
        isValidSessionCatalogPageLabelContract(slot.filters, page, undefined, locale));
    const list = pagesByKey.get(slot.key) ?? [];
    list.push({
      cursor: slot.cursor,
      settled: valid,
      hasMore: Boolean(valid && page.page.has_more && page.page.next_cursor),
      nextCursor: valid ? page.page.next_cursor?.trim() || null : null,
    });
    pagesByKey.set(slot.key, list);
  }

  let nextCursors: Record<string, string[]> | null = null;
  const validCountByKey = new Map<string, number>();
  for (const [key, pages] of pagesByKey) {
    if (!constrainedByKey.get(key)) {
      validCountByKey.set(key, pages.length);
      continue;
    }
    const validation = validateTogetherCursorChain(pages);
    validCountByKey.set(key, validation.validPageCount);
    if (paused.has(key) || pages.length <= 1 || !validation.mismatched) continue;
    if (!nextCursors) nextCursors = { ...previousCursors };
    if (validation.nextCursors.length > 0) {
      nextCursors[key] = validation.nextCursors;
    } else {
      delete nextCursors[key];
    }
  }
  return nextCursors
    ? { cursors: nextCursors, validCountByKey, changed: true }
    : {
        cursors: previousCursors as Record<string, string[]>,
        validCountByKey,
        changed: false,
      };
}

/**
 * Runs the unified failure + `LabeledCatalogGateStore` + cursor-chain reconciliation pass shared
 * by Status Together columns, Archive/Later shelves, and Kanban Label Columns (`#340`, `#417`, `#421`).
 */
export function reconcileBoardPagingAndChains(
  options: {
    slotEntries: readonly BoardPagingSlotEntry[];
    queries: readonly BoardReconcileQueryInput[];
    previousFailed: Readonly<Record<string, BoardSpecFailureState>>;
    previousCursors: Readonly<Record<string, string[]>>;
    gateStore: LabeledCatalogGateStore | null;
    unlabeledDenialStore?: UnlabeledCatalogDenialStore | null;
  },
  locale: Locale
) {
  const { slotEntries, queries, previousFailed, previousCursors, gateStore, unlabeledDenialStore } =
    options;
  const headEntries = slotEntries.filter(entry => entry.cursor === undefined);
  const { gatedKeys } = mergeBoardGateStoreFailures({
    localFailed: previousFailed,
    gateStore,
    heads: headEntries,
  });
  const reconciled = reconcileBoardLabelPagingFailures(
    {
      slots: slotEntries,
      queries,
      previousFailed,
      previousCursors,
      gatedKeys,
    },
    locale
  );
  const effectiveMerged = mergeBoardGateStoreFailures({
    localFailed: reconciled.failed,
    gateStore,
    heads: headEntries,
  });
  const effectiveFailed: Record<string, BoardSpecFailureState> = { ...effectiveMerged.failed };
  let cursorsAfterDenial = reconciled.cursors;
  let denialPrunedCursors = false;
  if (unlabeledDenialStore) {
    for (const head of headEntries) {
      if (head.labelConstrained || !unlabeledDenialStore.isDenied(head.computerId)) continue;
      effectiveFailed[head.key] = { kind: "denied", page1WasFailed: true };
      if (head.key in cursorsAfterDenial) {
        if (!denialPrunedCursors) {
          cursorsAfterDenial = { ...cursorsAfterDenial };
          denialPrunedCursors = true;
        }
        delete cursorsAfterDenial[head.key];
      }
    }
  }
  const restartingKeys = effectiveMerged.restartingKeys;
  const chain = reconcileBoardCursorChains(
    {
      slots: slotEntries,
      queries,
      previousCursors: cursorsAfterDenial,
      activeFailed: effectiveFailed,
    },
    locale
  );
  return {
    headEntries,
    localFailed: reconciled.failed,
    effectiveFailed,
    restartingKeys,
    cursors: chain.cursors,
    validCountByKey: chain.validCountByKey,
    changed: reconciled.changed || denialPrunedCursors || chain.changed,
  };
}

/**
 * Builds frontier-aware merge entries and root-to-children maps for one Kanban label column pane
 * (`#414`), holding back prefix emission while any participating online source's head is pending.
 */
export function buildBoardLabelColumnMergeEntries(options: {
  sourcePlans: readonly {
    sk: string;
    src: SessionLabelSourceCatalog;
    localBucketId: string | null;
    compiled: { impossible: boolean; blockedByCatalog: boolean };
    scoped: {
      emptyRemoteMatch: boolean;
      workspaceMatchState?: "pending" | "matched" | "confirmed_empty";
    };
  }[];
  scope: DataScope | null;
  collapsed: boolean;
  columnBucketId: string | null;
  activeFailed: Readonly<Record<string, BoardSpecFailureState>>;
  headStatusBySource?: ReadonlyMap<string, HeadBucketStatus>;
  rowsBySource: ReadonlyMap<string, SessionPayload[]>;
  pagingBySource: ReadonlyMap<string, { hasMore: boolean; nextCursor: string | null }>;
  offlineSourcesSeen: ReadonlySet<string>;
}): {
  mergeEntries: BoardMergeSourceEntry[];
  childrenByRoot: Map<string, SessionPayload[]>;
  allFrontiersKnown: boolean;
} {
  const {
    sourcePlans,
    scope,
    collapsed,
    columnBucketId,
    activeFailed,
    headStatusBySource,
    rowsBySource,
    pagingBySource,
    offlineSourcesSeen,
  } = options;
  const childrenByRoot = new Map<string, SessionPayload[]>();
  const mergeEntries: BoardMergeSourceEntry[] = [];
  let allFrontiersKnown = true;

  for (const plan of sourcePlans) {
    const sk = plan.sk;
    const head = headStatusBySource?.get(sk);
    const headConfirmedZero = isHeadConfirmedZeroBucket(
      head,
      plan.localBucketId,
      columnBucketId === null
    );
    const pendingWorkspace = plan.scoped.workspaceMatchState === "pending";
    const online =
      scope !== null &&
      !collapsed &&
      (plan.src.status === "ok" || plan.src.status === "loading") &&
      !plan.compiled.impossible &&
      !plan.scoped.emptyRemoteMatch &&
      (columnBucketId === null ||
        plan.localBucketId !== null ||
        plan.src.status === "loading" ||
        pendingWorkspace) &&
      !headConfirmedZero;
    const failed =
      sk in activeFailed ||
      Boolean(head?.error) ||
      (plan.src.status === "ok" && plan.compiled.blockedByCatalog);
    const frontierKnown = isTogetherSourceFrontierKnown({
      online,
      failed,
      discoveryPending: plan.src.status === "loading" || pendingWorkspace,
      hasSettledHead: pagingBySource.has(sk),
    });
    if (!frontierKnown) {
      allFrontiersKnown = false;
      mergeEntries.push({
        specKey: sk,
        computerId: plan.src.computerId,
        profileId: plan.src.profileId,
        sessions: [],
        hasMore: false,
        nextCursor: null,
        frontierKnown: false,
      });
      continue;
    }
    const raw = rowsBySource.get(sk);
    const paging = pagingBySource.get(sk);
    if (!raw && !paging) continue;
    const grouped = groupBoardColumnThreadRows(raw ?? [], offlineSourcesSeen.has(sk));
    for (const [rootKey, children] of grouped.childrenByRoot) {
      const existing = childrenByRoot.get(rootKey) ?? [];
      for (const child of children) {
        if (!existing.some(item => item.id === child.id)) existing.push(child);
      }
      childrenByRoot.set(rootKey, existing);
    }
    mergeEntries.push({
      specKey: sk,
      computerId: plan.src.computerId,
      profileId: plan.src.profileId,
      sessions: grouped.roots,
      hasMore: paging?.hasMore ?? false,
      nextCursor: paging?.nextCursor ?? null,
      frontierKnown: true,
    });
  }
  if (!allFrontiersKnown) childrenByRoot.clear();
  return { mergeEntries, childrenByRoot, allFrontiersKnown };
}

/**
 * Collects per-source or per-spec column entries for Status Together (`useTogetherBoardColumns`),
 * respecting offline denial gates (`#421`) and facet counts.
 */
export function collectTogetherColumnEntries(options: {
  columnId: SessionBoardColumnId;
  labelConstrained: boolean;
  answered: readonly ComputerSessionsSource[];
  firstSlotsByComputer: ReadonlyMap<ComputerId, TogetherColumnSlot>;
  firstSlotsBySpec: ReadonlyMap<string, TogetherColumnSlot>;
  colFailed: Readonly<Record<string, BoardSpecFailureState>>;
  summary: {
    sessionsBySpec: ReadonlyMap<string, SessionBoardPayload[]>;
    lastPageBySpec: ReadonlyMap<string, SessionCatalogPageResponse>;
    sessionsBySource: ReadonlyMap<ComputerId, SessionBoardPayload[]>;
    lastPageBySource: ReadonlyMap<ComputerId, SessionCatalogPageResponse>;
    deniedSpecs?: ReadonlySet<string>;
  };
  queryClient: QueryClient | undefined;
}): { entries: TogetherFlatPageEntry[]; count: number; hasCount: boolean } {
  const {
    columnId,
    labelConstrained,
    answered,
    firstSlotsByComputer,
    firstSlotsBySpec,
    colFailed,
    summary,
    queryClient,
  } = options;
  const entries: TogetherFlatPageEntry[] = [];
  let count = 0;
  let hasCount = false;

  if (labelConstrained) {
    for (const [specKey, slot] of firstSlotsBySpec) {
      const source = slot.source;
      if (source.read === "offline") {
        if (
          specKey in colFailed ||
          isLabeledCatalogDeniedForOfflineFallback(queryClient, slot.filters, source.key)
        ) {
          continue;
        }
        const cached =
          slot.catalogRevision !== ""
            ? readCachedOfflineRowsForComputer(queryClient, source.key, slot.filters)
            : [];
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
      const bucketRows = summary.sessionsBySpec.get(specKey) ?? [];
      const last = summary.lastPageBySpec.get(specKey);
      entries.push({
        sourceKey: specKey,
        profileId: slot.profileId,
        source,
        sessions: bucketRows,
        hasMore: Boolean(last?.page.has_more && last.page.next_cursor),
        nextCursor: last?.page.next_cursor ?? null,
      });
    }
    return { entries, count, hasCount };
  }

  for (const source of answered) {
    const slot = firstSlotsByComputer.get(source.key);
    if (!slot) continue;
    const denied =
      colFailed[source.key]?.kind === "denied" ||
      summary.deniedSpecs?.has(source.key) ||
      isUnlabeledCatalogDenied(queryClient, source.key) ||
      (source.read === "offline" &&
        isLabeledCatalogDeniedForOfflineFallback(queryClient, slot.filters, source.key));
    if (denied) continue;
    // The daemon counts without the search.
    const facetCount = slot.filters.q ? undefined : source.facets?.facets.board?.[columnId];
    if (facetCount !== undefined) {
      hasCount = true;
      count += facetCount;
    }
    if (source.read === "offline") {
      const cached =
        slot.catalogRevision !== ""
          ? readCachedOfflineRowsForComputer(queryClient, source.key, slot.filters)
          : [];
      entries.push({ source, sessions: cached, hasMore: false, nextCursor: null });
      continue;
    }
    const bucket = summary.sessionsBySource.get(source.key) ?? [];
    const last = summary.lastPageBySource.get(source.key);
    entries.push({
      source,
      sessions: bucket,
      hasMore: Boolean(last?.page.has_more && last.page.next_cursor),
      nextCursor: last?.page.next_cursor ?? null,
    });
  }
  return { entries, count, hasCount };
}
