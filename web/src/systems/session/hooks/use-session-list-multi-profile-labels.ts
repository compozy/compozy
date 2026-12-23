import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import { useQueries } from "@tanstack/react-query";

import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import type { DataScope } from "@/systems/workspace";

import { mergeAlwaysOnProfilePages } from "../lib/always-on-shelf-profile-merge";
import { sessionCatalogPagesRows } from "../lib/session-catalog-ancestors";
import { sessionFacetsOptions } from "../lib/session-catalog-options";
import { sourceCatalogKey } from "../lib/session-labels-model";
import { compileLabelReadForSource } from "../lib/session-labels-query-model";
import { stripLabelQueryParams } from "../lib/session-labels-target-query";
import type { SessionLabelViewState } from "../lib/session-labels-types";
import {
  aggregateMultiProfileCatalogResult,
  aggregateMultiProfileFacets,
  buildMultiProfileCatalogSpecs,
  buildMultiProfileFacetSpecs,
} from "../lib/session-list-multi-profile-labels-helpers";
import {
  computerProfileCatalogs,
  resolveMultiProfileSortContext,
  type SessionFacetsData,
} from "../lib/session-list-multi-profile-merge";
import { sessionListPinnedFilters } from "../lib/session-list-pinned";
import type { SessionListSort } from "../lib/session-list-preferences";
import type { SessionListShelf } from "../lib/session-list-shelf";
import { sessionRowKeyFor } from "../lib/session-row-ref";
import type { SessionListFilters, SessionPayload } from "../types";
import {
  useMultiProfileCursorPages,
  type MultiProfileCursorEntry,
} from "./use-multi-profile-cursor-pages";
import { scopedCatalogFilters, type useSessionCatalog } from "./use-session-catalog";
import type { SessionLabelSourcesModel } from "./use-session-label-sources";
import type { SessionListPinnedRead } from "./use-session-list-pinned-read";

export { computerProfileCatalogs };

export interface MultiProfileLabelOption {
  enabled: boolean;
  labelView: SessionLabelViewState;
  labelSources: SessionLabelSourcesModel;
}

export interface MultiProfileLabelSourceIssue {
  /** Profile identifier on the target computer. */
  id: string;
  /** Exact `sourceCatalogKey(computerId, profileId)` key. */
  specKey: string;
  /** Display name of the profile. */
  name: string;
}

export interface MultiProfileLabelSourceFailure extends MultiProfileLabelSourceIssue {
  /** Rebuilds only this failed profile from page 1 without touching healthy siblings. */
  retry: () => void;
}

export type MultiProfileLabelCatalogResult = ReturnType<typeof useSessionCatalog> & {
  /** Exact sum of server `page.total` across healthy profiles that returned a numeric total. */
  healthyTotal: number | undefined;
  /** True when at least one profile is unavailable so `healthyTotal` is partial. */
  partialTotal: boolean;
  /** Retryable failed per-profile sources (excludes 403 denied profiles). */
  failedProfiles: readonly MultiProfileLabelSourceFailure[];
  /** Denied (403) per-profile sources (no retry). */
  deniedProfiles: readonly MultiProfileLabelSourceIssue[];
  /** Exact `sourceCatalogKey(computerId, profileId)` keys of every unavailable profile. */
  unavailableSpecKeys: ReadonlySet<string>;
};

export interface MultiProfileLabelCatalogInput {
  scope: DataScope | null;
  computerId: ComputerId;
  matchedWorkspaceIds?: readonly string[] | null;
  baseFilters: SessionListFilters;
  sort: SessionListSort;
  shelf: SessionListShelf;
  labelView: SessionLabelViewState | undefined;
  labelSources: SessionLabelSourcesModel | undefined;
  enabled: boolean;
  /** Optional per-profile bucket override (used by `SessionListLabelSectionsBody`). */
  bucketIdBySource?: ReadonlyMap<string, string | null>;
  skipTotal?: boolean;
}

/**
 * Multi-profile label catalog read for one computer: compiles and pages one concrete `{ profile }`
 * query per eligible catalog without sending `all_profiles=true`, merges complete threads in that
 * computer's own order, and advances only the blocking profile cursor on `loadMore`.
 */
export function useMultiProfileLabelCatalog({
  scope,
  computerId,
  matchedWorkspaceIds,
  baseFilters,
  sort,
  shelf,
  labelView,
  labelSources,
  enabled,
  bucketIdBySource,
  skipTotal = true,
}: MultiProfileLabelCatalogInput): MultiProfileLabelCatalogResult {
  const locale = useLocale();

  const normalizedComputer = normalizeComputerId(computerId);
  const catalogs = computerProfileCatalogs(labelSources, normalizedComputer);
  const { computerFacets, computerSortFacet, useCommonSortOrder } = resolveMultiProfileSortContext(
    catalogs,
    labelSources?.facets ?? [],
    normalizedComputer,
    labelView?.sortGroup
  );
  const effectiveFacets = computerFacets.length > 0 ? computerFacets : (labelSources?.facets ?? []);
  const specs = buildMultiProfileCatalogSpecs({
    catalogs,
    normalizedComputer,
    scope,
    matchedWorkspaceIds,
    baseFilters,
    sort,
    shelf,
    labelView,
    labelSources,
    effectiveFacets,
    computerSortFacet,
    useCommonSortOrder,
    bucketIdBySource,
    skipTotal,
  });

  const signature = JSON.stringify(specs.map(spec => [spec.sk, spec.src.revision, spec.filters]));
  const paged = useMultiProfileCursorPages({
    specs,
    signature,
    computerId: normalizedComputer,
    enabled: enabled && scope !== null,
  });

  return aggregateMultiProfileCatalogResult(
    {
      specs,
      paged,
      normalizedComputer,
      computerSortFacet,
      labelView,
      sort,
      enabled,
    },
    locale
  );
}

interface MultiProfileLabelPinnedInput {
  scope: DataScope | null;
  computerId: ComputerId;
  matchedWorkspaceIds?: readonly string[] | null;
  groupFilters: SessionListFilters;
  labelView: SessionLabelViewState | undefined;
  labelSources: SessionLabelSourcesModel | undefined;
  enabled: boolean;
  pending: boolean;
  /** The Always-on shelf reads the agents instead of the pins (#2471). */
  shelf?: SessionListShelf;
  /** The window's sort: the Always-on shelf reads and merges its profiles in it (US-007 AC-2). */
  sort?: SessionListSort;
}

/** One concrete `{ profile }` Pinned read per profile whose label catalog compiles a query. */
function multiProfilePinnedSpecs(input: MultiProfileLabelPinnedInput, computerId: ComputerId) {
  const { scope, matchedWorkspaceIds, groupFilters, labelView, labelSources, shelf, sort } = input;
  const catalogs = computerProfileCatalogs(labelSources, computerId);
  const strippedPinned = sessionListPinnedFilters(stripLabelQueryParams(groupFilters), shelf, sort);
  return catalogs.flatMap(src => {
    if (!labelView || src.status !== "ok") return [];
    const compiled = compileLabelReadForSource({
      view: { ...labelView, sortGroup: null, groupBy: null, columnGroup: null },
      facets: labelSources?.facets ?? [],
      source: src,
      mode: "list",
      useCommonSortOrder: false,
      isPinnedQuery: true,
    });
    if (compiled.impossible || compiled.blockedByCatalog) return [];
    const { scoped, emptyRemoteMatch } = scopedCatalogFilters(
      scope,
      { ...strippedPinned, ...compiled.params },
      { profile: src.profileId },
      computerId,
      matchedWorkspaceIds
    );
    if (emptyRemoteMatch || scope === null) return [];
    return [
      {
        sk: sourceCatalogKey(computerId, src.profileId),
        profileId: src.profileId,
        revision: src.revision,
        filters: scoped,
      },
    ];
  });
}

type MultiProfilePinnedEntry = MultiProfileCursorEntry<
  ReturnType<typeof multiProfilePinnedSpecs>[number]
>;

/**
 * The read's rows and the profile page that continues them. The Always-on shelf merges its
 * profiles in the window's sort; pins keep each profile's Pinned order, profile after profile.
 */
function multiProfilePinnedRows(
  entries: readonly MultiProfilePinnedEntry[],
  {
    shelf,
    sort,
    computerId,
    locale,
  }: Pick<MultiProfileLabelPinnedInput, "shelf" | "sort"> & {
    computerId: ComputerId;
    locale: Locale;
  }
): { sessions: SessionPayload[]; next: { sk: string; cursor: string } | null } {
  if (shelf === "always_on" && sort) {
    return mergeAlwaysOnProfilePages(
      entries.flatMap(entry =>
        entry.status === "ok"
          ? [
              {
                sk: entry.spec.sk,
                profileId: entry.spec.profileId,
                computerId,
                sessions: sessionCatalogPagesRows(entry.pages),
                nextCursor: entry.nextCursor ?? null,
              },
            ]
          : []
      ),
      sort,
      locale
    );
  }
  const seen = new Set<string>();
  const sessions: SessionPayload[] = [];
  let next: { sk: string; cursor: string } | null = null;
  for (const entry of entries) {
    if (entry.status !== "ok") continue;
    if (!next && entry.nextCursor) next = { sk: entry.spec.sk, cursor: entry.nextCursor };
    for (const row of sessionCatalogPagesRows(entry.pages)) {
      const key = sessionRowKeyFor(row);
      if (!seen.has(key)) {
        seen.add(key);
        sessions.push(row);
      }
    }
  }
  return { sessions, next };
}

/**
 * Per-profile Pinned read for one computer with multiple profiles under label constraints:
 * never sends `all_profiles=true`, pages per-profile cursors with full navigation (`catalog`),
 * preserves subtrees under pins, and keeps healthy siblings visible on partial failure.
 */
export function useMultiProfileLabelPinned(
  input: MultiProfileLabelPinnedInput
): SessionListPinnedRead {
  const { scope, computerId, enabled, pending, shelf, sort } = input;
  const locale = useLocale();
  const normalizedComputer = normalizeComputerId(computerId);
  const specs = multiProfilePinnedSpecs(input, normalizedComputer);

  const signature = JSON.stringify(specs.map(spec => [spec.sk, spec.revision, spec.filters]));
  const paged = useMultiProfileCursorPages({
    specs,
    signature,
    computerId: normalizedComputer,
    enabled: enabled && scope !== null,
  });

  const { sessions, next: nextSource } = multiProfilePinnedRows(paged.entries, {
    shelf,
    sort,
    computerId: normalizedComputer,
    locale,
  });

  const visibleSessions = pending ? [] : sessions;
  const more = nextSource !== null;
  const loadMore = () => {
    if (!enabled || paged.loadingMore || !nextSource) return;
    paged.pushCursor(nextSource.sk, nextSource.cursor);
  };

  return {
    sessions: visibleSessions,
    loading: (paged.loading && sessions.length === 0) || pending,
    failed: paged.retryableFailed,
    more,
    retry: paged.retryFailed,
    catalog: {
      sessions: visibleSessions,
      paging: paged.loadingMore,
      hasMore: more,
      failed: paged.retryableFailed,
      loadMore,
      retry: paged.retryFailed,
    },
  };
}

/**
 * Per-profile facets aggregation for one computer with multiple profiles under label constraints:
 * issues one concrete `{ profile }` facets read per eligible profile without `all_profiles=true`.
 * Excludes denied (403) sources from Retry and surfaces recovery when healthy siblings return 0
 * alongside a retryable profile failure.
 */
export function useMultiProfileLabelFacets({
  baseFilters,
  computerId,
  labelView,
  labelSources,
  enabled,
}: {
  baseFilters: SessionListFilters;
  computerId: ComputerId;
  labelView: SessionLabelViewState | undefined;
  labelSources: SessionLabelSourcesModel | undefined;
  enabled: boolean;
}): {
  data: SessionFacetsData | undefined;
  isLoading: boolean;
  isError: boolean;
  refetch: () => void;
} {
  const normalizedComputer = normalizeComputerId(computerId);
  const catalogs = computerProfileCatalogs(labelSources, normalizedComputer);
  const hasLoadingCatalog = catalogs.some(src => src.status === "loading");
  const okCatalogs = catalogs.filter(src => src.status === "ok");
  const specs = buildMultiProfileFacetSpecs({
    okCatalogs,
    normalizedComputer,
    baseFilters,
    labelView,
    labelSources,
  });
  const queries = useQueries({
    queries: specs.map(spec => ({
      ...sessionFacetsOptions(spec.filters, normalizedComputer),
      enabled,
    })),
  });
  return aggregateMultiProfileFacets({
    enabled,
    queries,
    specsCount: specs.length,
    okCatalogsCount: okCatalogs.length,
    hasLoadingCatalog,
  });
}
