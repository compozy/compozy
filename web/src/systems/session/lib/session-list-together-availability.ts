import type { QueryClient } from "@tanstack/react-query";

import type { DataScope } from "@/systems/workspace";

import type { ComputerSessionsSource } from "../hooks/use-computer-sessions-sources";
import type { SessionCatalogPageResponse, SessionListFilters, SessionPayload } from "../types";
import { isValidSessionCatalogPageLabelContract } from "./session-catalog-label-contract";
import type { SessionLabelSourceCatalog } from "./session-labels-types";
import type { TogetherFlatPageEntry } from "./session-list-together";
import { readCachedOfflineThreadsForComputer } from "./session-offline-catalog";
import {
  areAllTogetherSourceFrontiersKnown,
  validateTogetherCursorChain,
  type TogetherCursorChainPage,
  type TogetherSourceFrontierState,
} from "./session-together-frontier";

/** True when a catalog read error represents revoked/forbidden access (403) rather than a retryable failure. */
export function isDeniedLabelReadError(error: unknown): boolean {
  if (!error || typeof error !== "object") return false;
  if (Reflect.get(error, "status") === 403) return true;
  const code = Reflect.get(error, "code") ?? Reflect.get(error, "labelCode");
  return code === "session_label_forbidden";
}

export interface TogetherLabelSpecFailure {
  kind: "error" | "denied";
}

export interface TogetherLabelQuerySlotState {
  specKey: string;
  cursor: string | undefined;
  filters: SessionListFilters;
  active: boolean;
}

export interface TogetherLabelQueryResultState {
  data?: SessionCatalogPageResponse;
  isError: boolean;
  error?: unknown;
}

export interface TogetherRetryableFailure {
  id: string;
  specKey: string;
  name: string;
  retry: () => void;
}

export interface TogetherDeniedFailure {
  id: string;
  specKey: string;
  name: string;
}

export function isFailedTogetherLabelSlot(
  filters: SessionListFilters,
  query: Pick<TogetherLabelQueryResultState, "data" | "isError"> | undefined
): boolean {
  if (!query) return false;
  if (query.isError) return true;
  return Boolean(query.data && !isValidSessionCatalogPageLabelContract(filters, query.data));
}

/**
 * Reconciles per-profile failure gating for label-constrained Together reads:
 * - Any failed or invalid head/continuation page removes the whole profile (`specKey`) from live
 *   merge/counts and drops its saved continuation cursors so stale rows never leak and failed
 *   cursors never replay.
 * - Healthy sibling profiles on the same computer keep both their rows and continuation cursors.
 * - A failed/denied profile stays gated across stale or manual cache writes (`setQueryData`) and
 *   recovers only when an explicit retry or non-manual network query fetch delivers a valid
 *   page-1 (`cursor: undefined`) response.
 */
export function reconcileTogetherLabelFailures(options: {
  slots: readonly TogetherLabelQuerySlotState[];
  queries: readonly (TogetherLabelQueryResultState | undefined)[];
  previousFailed: Readonly<Record<string, TogetherLabelSpecFailure>>;
  previousBySource: Readonly<Record<string, string[]>>;
}): {
  failed: Record<string, TogetherLabelSpecFailure>;
  bySource: Record<string, string[]>;
  changed: boolean;
} {
  const { slots, queries, previousFailed, previousBySource } = options;
  const activeHeadSpecs = new Set<string>();
  const detectedBySpec = new Map<string, "error" | "denied">();

  for (let index = 0; index < slots.length; index++) {
    const slot = slots[index]!;
    const query = queries[index];
    if (slot.cursor === undefined && slot.active) {
      activeHeadSpecs.add(slot.specKey);
    }
    if (!slot.active || !isFailedTogetherLabelSlot(slot.filters, query)) continue;
    const kind = isDeniedLabelReadError(query?.error) ? "denied" : "error";
    if (detectedBySpec.get(slot.specKey) !== "denied") {
      detectedBySpec.set(slot.specKey, kind);
    }
  }

  const nextFailed: Record<string, TogetherLabelSpecFailure> = {};
  const nextBySource: Record<string, string[]> = { ...previousBySource };
  let changed = false;

  for (const [specKey, entry] of Object.entries(previousFailed)) {
    if (!activeHeadSpecs.has(specKey)) {
      changed = true;
      continue;
    }
    const detected = detectedBySpec.get(specKey);
    const nextKind = detected ?? entry.kind;
    nextFailed[specKey] = entry.kind === nextKind ? entry : { kind: nextKind };
    if (entry.kind !== nextKind) {
      changed = true;
    }
    if (specKey in nextBySource) {
      delete nextBySource[specKey];
      changed = true;
    }
  }

  for (const [specKey, kind] of detectedBySpec) {
    if (specKey in nextFailed) continue;
    nextFailed[specKey] = { kind };
    changed = true;
    if (specKey in nextBySource) {
      delete nextBySource[specKey];
      changed = true;
    }
  }

  return {
    failed: changed ? nextFailed : (previousFailed as Record<string, TogetherLabelSpecFailure>),
    bySource: changed ? nextBySource : (previousBySource as Record<string, string[]>),
    changed,
  };
}

/** Projects per-profile/per-computer availability into retryable failures, denials, and unavailable specKeys. */
export function buildTogetherFlatAvailability<
  TQuery extends {
    data?: SessionCatalogPageResponse;
    isError: boolean;
    refetch: () => Promise<{ data?: SessionCatalogPageResponse; isError: boolean }>;
  },
>(options: {
  sources: readonly ComputerSessionsSource[];
  querySpecs: readonly {
    specKey: string;
    profileId?: string;
    source: ComputerSessionsSource;
    emptyRemoteMatch: boolean;
  }[];
  slots: readonly {
    specKey: string;
    cursor: string | undefined;
    source: ComputerSessionsSource;
    filters: SessionListFilters;
    emptyRemoteMatch: boolean;
  }[];
  queries: readonly TQuery[];
  scope: DataScope | null;
  enabled: boolean;
  includeSourceFailures: boolean;
  hasLabelConstraints: boolean;
  failedSpecs: Readonly<Record<string, TogetherLabelSpecFailure>>;
  onRetrySpec: (
    specKey: string,
    headQuery: TQuery | undefined,
    headFilters: SessionListFilters | undefined
  ) => void;
}): {
  failed: TogetherRetryableFailure[];
  denied: TogetherDeniedFailure[];
  unavailableSpecKeys: ReadonlySet<string>;
} {
  const {
    sources,
    querySpecs,
    slots,
    queries,
    scope,
    enabled,
    includeSourceFailures,
    hasLabelConstraints,
    failedSpecs,
    onRetrySpec,
  } = options;
  if (!enabled) {
    if (!hasLabelConstraints || scope === null) {
      return { failed: [], denied: [], unavailableSpecKeys: new Set<string>() };
    }
    // Preserve recorded per-spec unavailability while a section is folded so collapsing
    // never counts a failed or denied profile again before an authoritative page-1 recovery.
    const unavailable = new Set<string>();
    for (const spec of querySpecs) {
      const entry = failedSpecs[spec.specKey];
      if (
        !spec.emptyRemoteMatch &&
        entry &&
        (spec.source.read === "ok" || (spec.source.read === "offline" && entry.kind === "denied"))
      ) {
        unavailable.add(spec.specKey);
      }
    }
    return { failed: [], denied: [], unavailableSpecKeys: unavailable };
  }

  if (!hasLabelConstraints) {
    const failed: TogetherRetryableFailure[] = [];
    const unavailable = new Set<string>();
    for (const source of sources) {
      const failedPages: TQuery[] = [];
      if (source.read === "ok" && scope !== null) {
        for (let index = 0; index < slots.length; index++) {
          const slot = slots[index]!;
          const query = queries[index];
          if (slot.source.key !== source.key || slot.emptyRemoteMatch) continue;
          if (query && isFailedTogetherLabelSlot(slot.filters, query)) failedPages.push(query);
        }
      }
      if (failedPages.length === 0 && (!includeSourceFailures || source.read !== "failed")) {
        continue;
      }
      unavailable.add(source.key);
      failed.push({
        id: source.key,
        specKey: source.key,
        name: source.name,
        retry:
          failedPages.length > 0
            ? () => {
                for (const page of failedPages) void page.refetch();
              }
            : source.retry,
      });
    }
    return { failed, denied: [], unavailableSpecKeys: unavailable };
  }

  const specCountBySource = new Map<string, number>();
  for (const spec of querySpecs) {
    specCountBySource.set(spec.source.key, (specCountBySource.get(spec.source.key) ?? 0) + 1);
  }
  const headBySpec = new Map<string, { query: TQuery; filters: SessionListFilters }>();
  for (let index = 0; index < slots.length; index++) {
    const slot = slots[index]!;
    if (slot.cursor === undefined && queries[index]) {
      headBySpec.set(slot.specKey, { query: queries[index]!, filters: slot.filters });
    }
  }

  const failed: TogetherRetryableFailure[] = [];
  const denied: TogetherDeniedFailure[] = [];
  const unavailable = new Set<string>();

  for (const source of sources) {
    if (includeSourceFailures && source.read === "failed") {
      unavailable.add(source.key);
      failed.push({
        id: source.key,
        specKey: source.key,
        name: source.name,
        retry: source.retry,
      });
      continue;
    }
    if ((source.read !== "ok" && source.read !== "offline") || scope === null) continue;
    const multiProfile = (specCountBySource.get(source.key) ?? 0) > 1;
    for (const spec of querySpecs) {
      if (spec.source.key !== source.key || spec.emptyRemoteMatch) continue;
      const entry = failedSpecs[spec.specKey];
      if (!entry) continue;
      if (source.read === "offline" && entry.kind !== "denied") continue;
      unavailable.add(spec.specKey);
      const name =
        multiProfile && spec.profileId ? `${source.name} · ${spec.profileId}` : source.name;
      if (entry.kind === "denied") {
        denied.push({ id: spec.specKey, specKey: spec.specKey, name });
        continue;
      }
      const head = headBySpec.get(spec.specKey);
      failed.push({
        id: spec.specKey,
        specKey: spec.specKey,
        name,
        retry: () => onRetrySpec(spec.specKey, head?.query, head?.filters),
      });
    }
  }

  return { failed, denied, unavailableSpecKeys: unavailable };
}

export interface TogetherFlatSourceSpec {
  specKey: string;
  profileId?: string;
  source: ComputerSessionsSource;
  filters: SessionListFilters;
  emptyRemoteMatch: boolean;
  labelCatalog?: SessionLabelSourceCatalog;
}

export interface TogetherFlatPageSlot extends TogetherFlatSourceSpec {
  sourceIndex: number;
  cursor: string | undefined;
}

export interface TogetherFlatPageResult {
  data?: SessionCatalogPageResponse;
  isLoading: boolean;
  isError: boolean;
  error?: unknown;
  refetch: () => Promise<{ data?: SessionCatalogPageResponse; isError: boolean }>;
}

/**
 * Projects Together page query results into merge entries while enforcing:
 * - Shared source frontier readiness (online pending first pages never look exhausted)
 * - Shared cursor-chain validation (stale continuation tails drop and rebuild from refreshed heads)
 * - Offline cache suppression for gated/denied label selectors
 */
export function buildTogetherFlatPages(options: {
  querySpecs: readonly TogetherFlatSourceSpec[];
  slots: readonly TogetherFlatPageSlot[];
  queries: readonly TogetherFlatPageResult[];
  queryClient: QueryClient | undefined;
  scope: DataScope | null;
  enabled: boolean;
  canReadOnline: boolean;
  catalogsLoading: boolean;
  failedSpecs: Readonly<Record<string, TogetherLabelSpecFailure>>;
}): {
  entries: TogetherFlatPageEntry[];
  loadingMore: boolean;
  initialLoading: boolean;
  frontiersKnown: boolean;
  rebuiltCursors: Record<string, string[]>;
} {
  const {
    querySpecs,
    slots,
    queries,
    queryClient,
    scope,
    enabled,
    canReadOnline,
    catalogsLoading,
    failedSpecs,
  } = options;
  if (!enabled) {
    return {
      entries: [],
      loadingMore: false,
      initialLoading: false,
      frontiersKnown: true,
      rebuiltCursors: {},
    };
  }

  const slotsBySource: {
    slot: TogetherFlatPageSlot;
    query: TogetherFlatPageResult | undefined;
  }[][] = querySpecs.map(() => []);
  for (let index = 0; index < slots.length; index++) {
    const slot = slots[index]!;
    slotsBySource[slot.sourceIndex]?.push({ slot, query: queries[index] });
  }

  const buckets = querySpecs.map(spec => ({
    specKey: spec.specKey,
    profileId: spec.profileId,
    source: spec.source,
    sessions: [] as SessionPayload[],
    ancestors: new Map<string, SessionPayload>(),
    seen: new Set<string>(),
    hasMore: false,
    nextCursor: null as string | null,
    hasSettledHead: false,
    headFailed: false,
    filters: spec.filters,
    skip: spec.emptyRemoteMatch,
    labelCatalog: spec.labelCatalog,
  }));
  let loadingMore = false;
  let initialLoading = false;
  const rebuiltCursors: Record<string, string[]> = {};

  for (let sourceIndex = 0; sourceIndex < buckets.length; sourceIndex++) {
    const bucket = buckets[sourceIndex]!;
    if (
      bucket.skip ||
      bucket.source.read !== "ok" ||
      scope === null ||
      bucket.specKey in failedSpecs
    ) {
      continue;
    }
    const bucketSlots = slotsBySource[sourceIndex] ?? [];
    const head = bucketSlots[0];
    if (head?.query?.isLoading) initialLoading = true;
    if (head?.query?.isError) {
      bucket.headFailed = true;
      continue;
    }

    const chainPages: TogetherCursorChainPage[] = bucketSlots.map(({ slot, query }) => {
      const page = !query?.isError ? query?.data : undefined;
      const settled = Boolean(page && isValidSessionCatalogPageLabelContract(slot.filters, page));
      return {
        cursor: slot.cursor,
        settled,
        hasMore: settled ? Boolean(page!.page.has_more && page!.page.next_cursor) : false,
        nextCursor: settled ? page!.page.next_cursor || null : null,
      };
    });
    const chain = validateTogetherCursorChain(chainPages);
    if (chain.validPageCount > 0) {
      bucket.hasSettledHead = true;
      for (let i = 0; i < chain.validPageCount; i++) {
        const page = bucketSlots[i]!.query!.data!;
        for (const session of page.sessions) {
          if (bucket.seen.has(session.id)) continue;
          bucket.seen.add(session.id);
          bucket.sessions.push(session);
        }
        for (const ancestor of page.ancestors ?? []) {
          bucket.ancestors.set(ancestor.id, ancestor);
        }
        bucket.hasMore = Boolean(page.page.has_more && page.page.next_cursor);
        bucket.nextCursor = page.page.next_cursor || null;
      }
    }
    if (chain.mismatched) {
      rebuiltCursors[bucket.specKey] = chain.nextCursors;
      if (chain.nextCursors.length > 0) loadingMore = true;
    } else if (
      bucketSlots[chain.validPageCount]?.slot.cursor &&
      bucketSlots[chain.validPageCount]?.query?.isLoading
    ) {
      loadingMore = true;
    }
  }

  const frontierStates: TogetherSourceFrontierState[] = buckets.map(bucket => ({
    online: canReadOnline && bucket.source.read === "ok" && !bucket.skip,
    failed: bucket.headFailed || bucket.specKey in failedSpecs,
    hasSettledHead: bucket.hasSettledHead,
  }));
  if (catalogsLoading) {
    frontierStates.push({ online: true, failed: false, hasSettledHead: false });
  }
  const frontiersKnown = areAllTogetherSourceFrontiersKnown(frontierStates);

  const entries: TogetherFlatPageEntry[] = [];
  for (const bucket of buckets) {
    if (bucket.specKey in failedSpecs) continue;
    const identity = {
      sourceKey: bucket.specKey,
      ...(bucket.profileId !== undefined ? { profileId: bucket.profileId } : {}),
    };
    if (bucket.source.read === "offline" && !bucket.skip && scope !== null) {
      // Cached ancestors hold a search match in its thread: no detail read reaches the computer.
      const offline = readCachedOfflineThreadsForComputer(
        queryClient,
        bucket.source.key,
        bucket.filters,
        bucket.labelCatalog
      );
      entries.push({
        ...identity,
        source: bucket.source,
        ...offline,
        hasMore: false,
        nextCursor: null,
      });
      continue;
    }
    entries.push({
      ...identity,
      source: bucket.source,
      sessions: bucket.sessions,
      ...(bucket.filters.include_ancestors && { ancestors: [...bucket.ancestors.values()] }),
      hasMore: bucket.hasMore,
      nextCursor: bucket.nextCursor,
    });
  }

  return {
    entries,
    loadingMore,
    initialLoading: initialLoading || (canReadOnline && !frontiersKnown),
    frontiersKnown,
    rebuiltCursors,
  };
}
