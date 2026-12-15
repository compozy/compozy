import { QueryClientContext, useQueries, type QueryClient } from "@tanstack/react-query";
import { useContext, useState } from "react";

import { useProfileReadScope } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import { sessionCatalogPageQueryOptions } from "../lib/session-catalog-options";
import { sessionCatalogScopedFilters } from "../lib/session-catalog-scope";
import { findFacetByGroupRef, sourceCatalogKey } from "../lib/session-labels-model";
import { compileLabelReadForSource } from "../lib/session-labels-query-model";
import type { SessionLabelSourceCatalog } from "../lib/session-labels-types";
import { hasActiveLabelFilters } from "../lib/session-labels-view-state";
import { computerReadFilters } from "../lib/session-list-filter";
import { sessionListSortParam } from "../lib/session-list-preferences";
import { readCachedOfflineThreadsForComputer } from "../lib/session-offline-catalog";
import { mergeTogetherFlatRows, type TogetherFlatPageEntry } from "../lib/session-list-together";
import { mergeTogetherLabelThreads } from "../lib/session-list-together-labels";
import type { SessionCatalogPageResponse, SessionListFilters, SessionPayload } from "../types";
import type { SessionListViewModel } from "./session-list-view-types";
import type { ComputerSessionsSource } from "./use-computer-sessions-sources";

interface TogetherSourceSpec {
  specKey: string;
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
  scope: DataScope | null
) {
  const buckets = querySpecs.map(spec => ({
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
    if (!page) continue;
    for (const session of page.sessions) {
      if (bucket.seen.has(session.id)) continue;
      bucket.seen.add(session.id);
      bucket.sessions.push(session);
    }
    for (const ancestor of page.ancestors ?? []) {
      bucket.ancestors.set(ancestor.id, ancestor);
    }
    bucket.hasMore = page.page.has_more;
    bucket.nextCursor = page.page.next_cursor ?? null;
  }

  const entries: TogetherFlatPageEntry[] = buckets.map(bucket => {
    if (bucket.source.read === "offline" && !bucket.skip && scope !== null) {
      // Cached ancestors hold a search match in its thread: no detail read reaches the computer.
      const offline = readCachedOfflineThreadsForComputer(
        queryClient,
        bucket.source.key,
        bucket.filters
      );
      return { source: bucket.source, ...offline, hasMore: false, nextCursor: null };
    }
    return {
      source: bucket.source,
      sessions: bucket.sessions,
      ...(bucket.filters.include_ancestors && { ancestors: [...bucket.ancestors.values()] }),
      hasMore: bucket.hasMore,
      nextCursor: bucket.nextCursor,
    };
  });

  return { entries, loadingMore, initialLoading };
}

function togetherFlatFailures(
  sources: readonly ComputerSessionsSource[],
  slots: readonly TogetherPageSlot[],
  queries: readonly TogetherPageResult[],
  scope: DataScope | null
) {
  return sources.flatMap(source => {
    const failedPages = slots.flatMap((slot, index) =>
      slot.source.key === source.key &&
      source.read === "ok" &&
      scope !== null &&
      !slot.emptyRemoteMatch &&
      queries[index]?.isError
        ? [queries[index]!]
        : []
    );
    if (failedPages.length === 0 && source.read !== "failed") return [];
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

/** Reads and advances each computer's catalog independently in the Together list. */
export function useSessionListTogetherFlatPages({
  sources,
  scope,
  view,
}: {
  sources: readonly ComputerSessionsSource[];
  scope: DataScope | null;
  view: Pick<
    SessionListViewModel,
    "sort" | "shelf" | "groupFilters" | "labelView" | "labelSources"
  >;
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
    (hasActiveLabelFilters(labelView) || labelView.sortGroup !== null);
  const baseFilters: SessionListFilters = {
    ...(hasLabelConstraints ? stripLabelParams(view.groupFilters) : view.groupFilters),
    sort: sortParam,
  };
  const filterSignature = JSON.stringify([scope, profile.key, baseFilters, labelView]);
  const [cursorState, setCursorState] = useState<{
    key: string;
    byComputer: Record<string, string[]>;
  }>({ key: "", byComputer: {} });
  const extraCursors = cursorState.key === filterSignature ? cursorState.byComputer : {};

  const answeredSources = sources.filter(
    source => source.read === "ok" || source.read === "offline"
  );
  const querySpecs: TogetherSourceSpec[] = hasLabelConstraints
    ? answeredSources.flatMap(source => {
        const catalogs = labelSources.sources.filter(item => item.computerId === source.key);
        const specs: TogetherSourceSpec[] = [];
        for (const catalog of catalogs) {
          const compiled = compileLabelReadForSource({
            view: labelView,
            facets: labelSources.facets,
            source: catalog,
            mode: "list",
            useCommonSortOrder: true,
          });
          if (compiled.impossible || compiled.blockedByCatalog) continue;
          const base = togetherComputerFilters(source, scope, baseFilters, {
            profile: catalog.profileId,
          });
          const mergedFilters: SessionListFilters = {
            ...base.filters,
            all_profiles: undefined,
            profile: catalog.profileId,
            ...compiled.params,
            sort: compiled.params.label_sort_group ? "label" : sortParam,
          };
          specs.push({
            specKey: sourceCatalogKey(source.key, catalog.profileId),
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
  const slots = buildTogetherPageSlots(querySpecs, extraCursors);
  const queries = useQueries({
    queries: slots.map(slot => ({
      ...sessionCatalogPageQueryOptions(slot.filters, slot.cursor, slot.source.key),
      // The Pinned shelf lists the pins alone: no computer's rows are read (#2136).
      enabled:
        slot.source.read === "ok" &&
        !slot.emptyRemoteMatch &&
        scope !== null &&
        view.shelf !== "pinned",
    })),
  });

  const { entries, loadingMore, initialLoading } = togetherFlatPages(
    querySpecs,
    slots,
    queries,
    queryClient,
    scope
  );

  const labelSortFacet =
    hasLabelConstraints && labelView.sortGroup
      ? findFacetByGroupRef(labelSources.facets, labelView.sortGroup)
      : undefined;
  const { rows, next: nextToLoad } =
    hasLabelConstraints && labelView.sortGroup
      ? mergeTogetherLabelThreads(entries, {
          facet: labelSortFacet,
          sourceOrder: querySpecs.map(spec => spec.specKey),
        })
      : mergeTogetherFlatRows(entries, view.sort);
  const handleLoadMore = () => {
    if (!nextToLoad?.nextCursor || loadingMore) return;
    const matchedSpec =
      querySpecs.find(
        spec => spec.source.key === nextToLoad.computerId && spec.specKey === nextToLoad.computerId
      ) ?? querySpecs.find(spec => spec.source.key === nextToLoad.computerId);
    const cursorKey = matchedSpec?.specKey ?? nextToLoad.computerId;
    const continuation = slots.findIndex(
      slot => slot.specKey === cursorKey && slot.cursor === nextToLoad.nextCursor
    );
    if (continuation !== -1 && queries[continuation]?.isError) {
      void queries[continuation]?.refetch();
      return;
    }
    setCursorState(previous => {
      const base = previous.key === filterSignature ? previous.byComputer : {};
      const existing = base[cursorKey] ?? [];
      if (existing.includes(nextToLoad.nextCursor!)) return previous;
      return {
        key: filterSignature,
        byComputer: {
          ...base,
          [cursorKey]: [...existing, nextToLoad.nextCursor!],
        },
      };
    });
  };

  const failed = togetherFlatFailures(sources, slots, queries, scope);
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
