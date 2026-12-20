import { type Locale, getLocale } from "@compozy/i18n";
import type { QueryClient } from "@tanstack/react-query";

import type { DataScope } from "@/systems/workspace";

import type { ComputerSessionsSource } from "../hooks/use-computer-sessions-sources";
import type { SessionCatalogPageResponse, SessionListFilters, SessionPayload } from "../types";
import { isValidSessionCatalogPageLabelContract } from "./session-catalog-label-contract";
import type { SessionLabelSourceCatalog } from "./session-labels-types";
import type { TogetherFlatPageEntry } from "./session-list-together";
import type { TogetherLabelSpecFailure } from "./session-list-together-availability";
import { readCachedOfflineThreadsForComputer } from "./session-offline-catalog";
import {
  areAllTogetherSourceFrontiersKnown,
  validateTogetherCursorChain,
  type TogetherCursorChainPage,
} from "./session-together-frontier";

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
 * - Shared source frontier readiness for label-constrained reads (pending discovery and pending
 *   first pages never look exhausted; ordinary unfiltered reads keep immediate rendering and
 *   preserve cached rows across transient refetch failures)
 * - Shared cursor-chain validation (stale continuation tails drop and rebuild from refreshed heads)
 * - Offline cache suppression for gated/denied label selectors
 */
export function buildTogetherFlatPages(
  options: {
    querySpecs: readonly TogetherFlatSourceSpec[];
    slots: readonly TogetherFlatPageSlot[];
    queries: readonly TogetherFlatPageResult[];
    queryClient: QueryClient | undefined;
    scope: DataScope | null;
    enabled: boolean;
    canReadOnline: boolean;
    hasLabelConstraints: boolean;
    discoveryPending: boolean;
    failedSpecs: Readonly<Record<string, TogetherLabelSpecFailure>>;
  },
  locale: Locale = getLocale()
): {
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
    hasLabelConstraints,
    discoveryPending,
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
    if (!hasLabelConstraints) {
      // Ordinary unfiltered reads keep main's page-joining behavior (_spec.md:220):
      // join every loaded page without cursor-chain truncation and keep cached data on 503.
      // Access denials (403) are excluded earlier via failedSpecs (_spec.md:225).
      for (const { slot, query } of bucketSlots) {
        if (query?.isLoading) {
          if (slot.cursor) loadingMore = true;
          else initialLoading = true;
        }
        const page = query?.data;
        if (!page) continue;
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
      continue;
    }

    const head = bucketSlots[0];
    if (head?.query?.isLoading) initialLoading = true;
    if (head?.query?.isError) {
      bucket.headFailed = true;
      continue;
    }

    const chainPages: TogetherCursorChainPage[] = bucketSlots.map(({ slot, query }) => {
      const page = query?.isError ? undefined : query?.data;
      const settled = Boolean(
        page && isValidSessionCatalogPageLabelContract(slot.filters, page, undefined, locale)
      );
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

  const frontiersKnown = !hasLabelConstraints
    ? true
    : areAllTogetherSourceFrontiersKnown([
        ...buckets.map(bucket => ({
          online: canReadOnline && bucket.source.read === "ok" && !bucket.skip,
          failed: bucket.headFailed || bucket.specKey in failedSpecs,
          hasSettledHead: bucket.hasSettledHead,
        })),
        ...(discoveryPending
          ? [{ online: true, failed: false, hasSettledHead: false, discoveryPending: true }]
          : []),
      ]);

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
    initialLoading: initialLoading || (hasLabelConstraints && canReadOnline && !frontiersKnown),
    frontiersKnown,
    rebuiltCursors,
  };
}
