import { QueryClientContext, useQueries, type QueryClient } from "@tanstack/react-query";
import { useContext, useState } from "react";

import { normalizeComputerId } from "@/lib/computer-scope";
import { useProfileReadScope } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import { sessionCatalogPageQueryOptions } from "../lib/session-catalog-options";
import { sessionCatalogScopedFilters } from "../lib/session-catalog-scope";
import {
  findFacetByGroupRef,
  sourceCatalogKey,
  type SharedLabelFacet,
} from "../lib/session-labels-model";
import { compileLabelReadForSource } from "../lib/session-labels-query-model";
import type { SessionLabelSourceCatalog } from "../lib/session-labels-types";
import { hasActiveLabelFilters } from "../lib/session-labels-view-state";
import { computerReadFilters } from "../lib/session-list-filter";
import { sessionListSortParam } from "../lib/session-list-preferences";
import { normalizeSessionListFilters } from "../lib/session-list-query";
import { readCachedOfflineThreadsForComputer } from "../lib/session-offline-catalog";
import {
  mergeTogetherFlatRows,
  mergeTogetherThreadUnits,
  type TogetherFlatPageEntry,
} from "../lib/session-list-together";
import {
  isValidTogetherLabelPage,
  mergeTogetherLabelThreads,
} from "../lib/session-list-together-labels";
import type { SessionCatalogPageResponse, SessionListFilters, SessionPayload } from "../types";
import type { SessionListViewModel } from "./session-list-view-types";
import type { ComputerSessionsSource } from "./use-computer-sessions-sources";

export interface TogetherLabelBucketTarget {
  key: string;
  isMissing: boolean;
  labelIdBySource: ReadonlyMap<string, string | null>;
}

interface TogetherSourceSpec {
  specKey: string;
  profileId?: string;
  source: ComputerSessionsSource;
  filters: SessionListFilters;
  emptyRemoteMatch: boolean;
  labelCatalog?: SessionLabelSourceCatalog;
}

interface TogetherPageSlot extends TogetherSourceSpec {
  sourceIndex: number;
  cursor: string | undefined;
}

function togetherComputerFilters(
  source: ComputerSessionsSource,
  scope: DataScope | null,
  baseFilters: SessionListFilters,
  localLens: ReturnType<typeof useProfileReadScope>["params"]
): { filters: SessionListFilters; emptyRemoteMatch: boolean } {
  if (!source.isLocal) {
    const remoteFilters = computerReadFilters(baseFilters, false);
    if (scope?.kind === "project") {
      const matched = source.matchedWorkspaceIds ?? [];
      if (matched.length === 0) {
        return {
          filters: { ...remoteFilters, all_workspaces: true, all_profiles: true },
          emptyRemoteMatch: true,
        };
      }
      return {
        filters: {
          ...remoteFilters,
          all_workspaces: true,
          workspace_ids: [...matched],
          all_profiles: true,
        },
        emptyRemoteMatch: false,
      };
    }
    return {
      filters: sessionCatalogScopedFilters(
        scope?.kind === "user" ? scope : { kind: "all" },
        remoteFilters,
        { all_profiles: true }
      ),
      emptyRemoteMatch: false,
    };
  }
  return {
    filters: sessionCatalogScopedFilters(scope, baseFilters, localLens),
    emptyRemoteMatch: false,
  };
}

function buildTogetherPageSlots(
  specs: readonly TogetherSourceSpec[],
  extraCursors: Readonly<Record<string, readonly string[]>>
): TogetherPageSlot[] {
  const slots: TogetherPageSlot[] = [];
  for (let index = 0; index < specs.length; index++) {
    const spec = specs[index]!;
    slots.push({ sourceIndex: index, ...spec, cursor: undefined });
    for (const cursor of extraCursors[spec.specKey] ?? []) {
      slots.push({ sourceIndex: index, ...spec, cursor });
    }
  }
  return slots;
}

interface TogetherPageResult {
  data?: SessionCatalogPageResponse;
  isLoading: boolean;
  isError: boolean;
  refetch: () => Promise<unknown>;
}

function togetherFlatPages(
  querySpecs: readonly TogetherSourceSpec[],
  slots: readonly TogetherPageSlot[],
  queries: readonly TogetherPageResult[],
  queryClient: QueryClient | undefined,
  scope: DataScope | null,
  enabled: boolean
) {
  if (!enabled) {
    return { entries: [] as TogetherFlatPageEntry[], loadingMore: false, initialLoading: false };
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
    filters: spec.filters,
    skip: spec.emptyRemoteMatch,
    labelCatalog: spec.labelCatalog,
  }));
  let loadingMore = false;
  let initialLoading = false;

  for (let index = 0; index < slots.length; index++) {
    const slot = slots[index]!;
    const bucket = buckets[slot.sourceIndex]!;
    const query = queries[index];
    if (slot.emptyRemoteMatch || slot.source.read !== "ok" || scope === null) continue;
    if (query?.isLoading) {
      if (slot.cursor) loadingMore = true;
      else initialLoading = true;
    }
    const page = query?.data;
    if (!page || !isValidTogetherLabelPage(slot.filters, page)) continue;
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

  const entries: TogetherFlatPageEntry[] = buckets.map(bucket => {
    const identity = {
      sourceKey: bucket.specKey,
      ...(bucket.profileId !== undefined ? { profileId: bucket.profileId } : {}),
    };
    if (bucket.source.read === "offline" && !bucket.skip && scope !== null) {
      // Cached ancestors hold a search match in its thread: no detail read reaches the computer.
      const offline = readCachedOfflineThreadsForComputer(
        queryClient,
        bucket.source.key,
        bucket.filters
      );
      return { ...identity, source: bucket.source, ...offline, hasMore: false, nextCursor: null };
    }
    return {
      ...identity,
      source: bucket.source,
      sessions: bucket.sessions,
      ...(bucket.filters.include_ancestors && { ancestors: [...bucket.ancestors.values()] }),
      hasMore: bucket.hasMore,
      nextCursor: bucket.nextCursor,
    };
  });

  return { entries, loadingMore, initialLoading };
}

function isFailedTogetherQuery(slot: TogetherPageSlot, query: TogetherPageResult | undefined) {
  if (!query) return false;
  if (query.isError) return true;
  return Boolean(query.data && !isValidTogetherLabelPage(slot.filters, query.data));
}

function togetherFlatFailures(
  sources: readonly ComputerSessionsSource[],
  slots: readonly TogetherPageSlot[],
  queries: readonly TogetherPageResult[],
  scope: DataScope | null,
  enabled: boolean,
  includeSourceFailures: boolean
) {
  if (!enabled) return [];
  return sources.flatMap(source => {
    const failedPages = slots.flatMap((slot, index) =>
      slot.source.key === source.key &&
      source.read === "ok" &&
      scope !== null &&
      !slot.emptyRemoteMatch &&
      isFailedTogetherQuery(slot, queries[index])
        ? [queries[index]!]
        : []
    );
    if (failedPages.length === 0 && (!includeSourceFailures || source.read !== "failed")) return [];
    return [
      {
        id: source.key,
        name: source.name,
        retry:
          failedPages.length > 0
            ? () => {
                for (const page of failedPages) void page.refetch();
              }
            : source.retry,
      },
    ];
  });
}

function stripLabelParams(filters: SessionListFilters): SessionListFilters {
  const rest = { ...filters };
  delete rest.label;
  delete rest.exclude_label;
  delete rest.unlabeled;
  delete rest.without_label_group;
  delete rest.label_sort_group;
  delete rest.label_sort_order;
  delete rest.label_catalog_revision;
  delete rest.label_view;
  delete rest.label_group_by;
  delete rest.label_bucket;
  return rest;
}

function buildContinuationSignature(input: {
  scope: DataScope | null;
  shelf: SessionListViewModel["shelf"];
  sort: SessionListViewModel["sort"];
  hasLabelConstraints: boolean;
  labelBucketKey: string | null;
  querySpecs: readonly TogetherSourceSpec[];
  labelSortFacet: SharedLabelFacet | undefined;
}): string {
  const specs = input.querySpecs.map(spec => ({
    key: spec.specKey,
    read: spec.source.read,
    empty: spec.emptyRemoteMatch,
    filters: normalizeSessionListFilters({
      ...spec.filters,
      skip_total: spec.filters.skip_total ?? true,
    }),
  }));
  let labelOrder: string[][] | null = null;
  if (input.hasLabelConstraints && input.labelSortFacet) {
    labelOrder = [];
    for (const choice of input.labelSortFacet.options) {
      if (choice.archived) continue;
      const entries: string[] = [];
      for (const [sk, entry] of choice.bySource) {
        entries.push(`${sk}\u0000${entry.label.id}`);
      }
      entries.sort();
      labelOrder.push(entries);
    }
  }
  return JSON.stringify([
    input.scope,
    input.shelf,
    input.sort,
    input.hasLabelConstraints,
    input.labelBucketKey,
    specs,
    labelOrder,
  ]);
}

/** Reads and advances each computer's catalog independently in the Together list. */
export function useSessionListTogetherFlatPages({
  sources,
  scope,
  view,
  labelBucket,
  enabled = true,
}: {
  sources: readonly ComputerSessionsSource[];
  scope: DataScope | null;
  view: Pick<
    SessionListViewModel,
    "sort" | "shelf" | "groupFilters" | "labelView" | "labelSources"
  >;
  labelBucket?: TogetherLabelBucketTarget;
  enabled?: boolean;
}) {
  const queryClient = useContext(QueryClientContext);
  const profile = useProfileReadScope();
  const sortParam = sessionListSortParam(view.sort, {
    singlePair: false,
    shelved: view.shelf !== "active",
  });
  const labelView = view.labelView;
  const labelSources = view.labelSources;
  const hasLabelConstraints =
    labelView !== undefined &&
    labelSources !== undefined &&
    (hasActiveLabelFilters(labelView) ||
      labelView.sortGroup !== null ||
      labelView.groupBy !== null ||
      labelBucket !== undefined);
  const baseFilters: SessionListFilters = {
    ...(hasLabelConstraints ? stripLabelParams(view.groupFilters) : view.groupFilters),
    sort: sortParam,
  };

  const answeredSources = sources.filter(
    source => source.read === "ok" || source.read === "offline"
  );
  const querySpecs: TogetherSourceSpec[] = hasLabelConstraints
    ? answeredSources.flatMap(source => {
        const sourceId = normalizeComputerId(source.key);
        const catalogs = labelSources.sources.filter(
          item => normalizeComputerId(item.computerId) === sourceId
        );
        const specs: TogetherSourceSpec[] = [];
        for (const catalog of catalogs) {
          const sk = sourceCatalogKey(source.key, catalog.profileId);
          let bucketId: string | null | undefined;
          if (labelBucket) {
            if (labelBucket.isMissing) {
              bucketId = null;
            } else {
              const sourceLabelId = labelBucket.labelIdBySource.get(sk);
              if (!sourceLabelId) continue;
              bucketId = sourceLabelId;
            }
          }
          const compiled = compileLabelReadForSource({
            view: labelView,
            facets: labelSources.facets,
            source: catalog,
            mode: "list",
            useCommonSortOrder: true,
            ...(bucketId !== undefined ? { bucketId } : {}),
          });
          if (compiled.impossible || compiled.blockedByCatalog) continue;
          const base = togetherComputerFilters(source, scope, baseFilters, {
            profile: catalog.profileId,
          });
          const mergedFilters: SessionListFilters = {
            ...base.filters,
            all_profiles: undefined,
            profile: catalog.profileId || undefined,
            ...compiled.params,
            sort: compiled.params.label_sort_group ? "label" : sortParam,
            ...(labelBucket ? { skip_total: false } : {}),
          };
          specs.push({
            specKey: sk,
            profileId: catalog.profileId,
            source,
            filters: mergedFilters,
            emptyRemoteMatch: base.emptyRemoteMatch,
            labelCatalog: catalog,
          });
        }
        return specs;
      })
    : answeredSources.map(source => ({
        specKey: source.key,
        source,
        ...togetherComputerFilters(source, scope, baseFilters, profile.params),
      }));

  const labelSortFacet =
    hasLabelConstraints && labelView.sortGroup
      ? findFacetByGroupRef(labelSources.facets, labelView.sortGroup)
      : undefined;
  const continuationSignature = buildContinuationSignature({
    scope,
    shelf: view.shelf,
    sort: view.sort,
    hasLabelConstraints,
    labelBucketKey: labelBucket?.key ?? null,
    querySpecs,
    labelSortFacet,
  });
  const [cursorState, setCursorState] = useState<{
    key: string;
    bySource: Record<string, string[]>;
  }>({ key: continuationSignature, bySource: {} });
  if (cursorState.key !== continuationSignature) {
    setCursorState({ key: continuationSignature, bySource: {} });
  }
  const extraCursors = cursorState.key === continuationSignature ? cursorState.bySource : {};

  const slots = buildTogetherPageSlots(querySpecs, extraCursors);
  const queries = useQueries({
    queries: slots.map(slot => ({
      ...sessionCatalogPageQueryOptions(slot.filters, slot.cursor, slot.source.key),
      // The Pinned shelf lists the pins alone: no computer's rows are read (#2136).
      enabled:
        enabled &&
        slot.source.read === "ok" &&
        !slot.emptyRemoteMatch &&
        scope !== null &&
        view.shelf !== "pinned",
    })),
  });

  const {
    entries,
    loadingMore,
    initialLoading: pagesInitialLoading,
  } = togetherFlatPages(querySpecs, slots, queries, queryClient, scope, enabled);
  const catalogsLoading =
    enabled &&
    hasLabelConstraints &&
    answeredSources.some(source => {
      if (source.read !== "ok") return false;
      const sourceId = normalizeComputerId(source.key);
      return labelSources.sources.some(
        item => normalizeComputerId(item.computerId) === sourceId && item.status === "loading"
      );
    });
  const initialLoading = pagesInitialLoading || catalogsLoading;

  const { rows, next: nextToLoad } = hasLabelConstraints
    ? labelView.sortGroup
      ? mergeTogetherLabelThreads(entries, {
          facet: labelSortFacet,
          sourceOrder: querySpecs.map(spec => spec.specKey),
        })
      : mergeTogetherThreadUnits(entries, view.sort)
    : mergeTogetherFlatRows(entries, view.sort);
  const handleLoadMore = () => {
    if (!enabled || !nextToLoad?.nextCursor || loadingMore) return;
    const cursorKey = nextToLoad.sourceKey;
    if (!querySpecs.some(spec => spec.specKey === cursorKey)) return;
    const continuation = slots.findIndex(
      slot => slot.specKey === cursorKey && slot.cursor === nextToLoad.nextCursor
    );
    if (continuation !== -1 && isFailedTogetherQuery(slots[continuation]!, queries[continuation])) {
      void queries[continuation]?.refetch();
      return;
    }
    setCursorState(previous => {
      const base = previous.key === continuationSignature ? previous.bySource : {};
      const existing = base[cursorKey] ?? [];
      if (existing.includes(nextToLoad.nextCursor!)) return previous;
      return {
        key: continuationSignature,
        bySource: {
          ...base,
          [cursorKey]: [...existing, nextToLoad.nextCursor!],
        },
      };
    });
  };

  const failed = togetherFlatFailures(sources, slots, queries, scope, enabled, !labelBucket);
  return {
    answeredSources,
    entries,
    rows,
    initialLoading,
    loadingMore,
    nextToLoad,
    handleLoadMore,
    failed,
  };
}
