import { normalizeComputerId } from "@/lib/computer-scope";
import type { ProfileScopeParams } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import type { ComputerSessionsSource } from "../hooks/use-computer-sessions-sources";
import { SESSION_BOARD_COLUMNS, type SessionBoardColumnId } from "./session-board-contract";
import type { BoardSpecFailureState } from "./session-board-label-retry";
import { SESSION_BOARD_PAGE_SIZE } from "./session-catalog-options";
import { sessionCatalogScopedFilters } from "./session-catalog-scope";
import {
  buildSharedLabelFacets,
  findFacetByGroupRef,
  sourceCatalogKey,
  type SharedLabelFacet,
} from "./session-labels-model";
import {
  compileLabelReadForSource,
  projectSortOrderForSource,
  stripLabelQueryParams,
  type LabelSourcesLookup,
} from "./session-labels-query-model";
import type { SessionLabelSourceCatalog, SessionLabelViewState } from "./session-labels-types";
import { hasActiveLabelFilters } from "./session-labels-view-state";
import { resolveMultiProfileSortContext } from "./session-list-multi-profile-merge";
import type { SessionListFilters } from "../types";

export interface BoardSourceFilterSpec {
  specKey?: string;
  profileId?: string;
  catalogRevision?: string;
  filters: SessionListFilters;
  emptyRemoteMatch: boolean;
}

export interface BoardStatusLaneBucket {
  /** Stable lane key (e.g. facet option anchor key or `"none"`). */
  key: string;
  /** True for the `No <Group>` missing-value lane. */
  isMissing: boolean;
  /** `sourceCatalogKey(computerId, profileId)` -> source's local label ID (or `null` when absent). */
  labelIdBySource: ReadonlyMap<string, string | null>;
}

export function hasBoardLabelConstraints(
  labelView?: SessionLabelViewState,
  bucket?: BoardStatusLaneBucket
): boolean {
  return Boolean(
    bucket !== undefined ||
    (labelView && (hasActiveLabelFilters(labelView) || labelView.sortGroup !== null))
  );
}

export interface BoardLabelSortContext {
  facets: SharedLabelFacet[];
  sortFacet: SharedLabelFacet | undefined;
  useCommonSortOrder: boolean;
}

export function participatingBoardLabelCatalogs(
  answered: readonly ComputerSessionsSource[],
  localLens: ProfileScopeParams,
  labelSources?: LabelSourcesLookup
): SessionLabelSourceCatalog[] {
  if (!labelSources) return [];
  const concreteLocalProfile =
    "profile" in localLens && localLens.profile ? localLens.profile : null;
  const catalogs: SessionLabelSourceCatalog[] = [];
  for (const source of answered) {
    for (const catalog of labelSources.sources) {
      if (catalog.computerId !== source.key) continue;
      if (source.isLocal && concreteLocalProfile && catalog.profileId !== concreteLocalProfile) {
        continue;
      }
      catalogs.push(catalog);
    }
  }
  return catalogs;
}

/**
 * Resolves the effective label sort facet and whether a common `label_sort_order` permutation is
 * required across `catalogs`:
 * - Single computer (peer-scoped, Separate band, or multi-profile local): delegates directly to
 *   `resolveMultiProfileSortContext` so profiles without the sort group never contribute and the
 *   computer never inherits another computer's order (`_spec.md:223`).
 * - Multiple computers (Together): builds shared facets strictly from `catalogs` and enables common
 *   sort order only when more than one participating catalog actually defines `sortGroup`.
 */
export function resolveBoardLabelSortContextForCatalogs(
  catalogs: readonly SessionLabelSourceCatalog[],
  allFacets: readonly SharedLabelFacet[],
  sortGroup: SessionLabelViewState["sortGroup"] | undefined
): BoardLabelSortContext {
  if (!sortGroup || catalogs.length === 0) {
    return { facets: [...allFacets], sortFacet: undefined, useCommonSortOrder: false };
  }
  const computers = new Set(catalogs.map(catalog => normalizeComputerId(catalog.computerId)));
  if (computers.size === 1) {
    const [onlyComputer] = computers;
    const ctx = resolveMultiProfileSortContext(catalogs, allFacets, onlyComputer!, sortGroup);
    return {
      facets: ctx.computerFacets,
      sortFacet: ctx.computerSortFacet,
      useCommonSortOrder: ctx.useCommonSortOrder,
    };
  }
  const scopedFacets = buildSharedLabelFacets(catalogs);
  const directFacet = findFacetByGroupRef(scopedFacets, sortGroup);
  const fallbackAll = findFacetByGroupRef(allFacets, sortGroup);
  const sortFacet =
    directFacet ??
    (fallbackAll?.group && !fallbackAll.ambiguousOnComputer
      ? scopedFacets.find(
          facet =>
            !facet.ambiguousOnComputer &&
            facet.group?.name_key === fallbackAll.group?.name_key &&
            facet.group?.mode === fallbackAll.group?.mode
        )
      : undefined);
  const sourcesWithSortGroup = sortFacet
    ? catalogs.filter(src =>
        sortFacet.bySource.has(sourceCatalogKey(normalizeComputerId(src.computerId), src.profileId))
      ).length
    : 0;
  return {
    facets: scopedFacets,
    sortFacet,
    useCommonSortOrder: sourcesWithSortGroup > 1,
  };
}

export function scopeSortFacetToEntries(
  facet: SharedLabelFacet | undefined,
  sourceOrder: readonly string[]
): SharedLabelFacet | undefined {
  if (!facet || sourceOrder.length === 0) return facet;
  const sourceIndexOf = new Map(sourceOrder.map((key, index) => [key, index]));
  const activeChoices = facet.options.filter(choice => !choice.archived);
  const archivedChoices = facet.options.filter(choice => choice.archived);
  const ranked = activeChoices.map((choice, originalIndex) => {
    let firstSourceIndex = Number.MAX_SAFE_INTEGER;
    let firstPosition = Number.MAX_SAFE_INTEGER;
    for (const [sk, entry] of choice.bySource) {
      const idx = sourceIndexOf.get(sk);
      if (idx === undefined) continue;
      if (
        idx < firstSourceIndex ||
        (idx === firstSourceIndex && entry.label.position < firstPosition)
      ) {
        firstSourceIndex = idx;
        firstPosition = entry.label.position;
      }
    }
    return { choice, originalIndex, firstSourceIndex, firstPosition };
  });
  ranked.sort(
    (a, b) =>
      a.firstSourceIndex - b.firstSourceIndex ||
      a.firstPosition - b.firstPosition ||
      a.originalIndex - b.originalIndex
  );
  return {
    ...facet,
    options: [...ranked.map(item => item.choice), ...archivedChoices],
  };
}

export function resolveBoardLabelSortContext(
  answered: readonly ComputerSessionsSource[],
  localLens: ProfileScopeParams,
  labelView?: SessionLabelViewState,
  labelSources?: LabelSourcesLookup
): BoardLabelSortContext {
  const catalogs = participatingBoardLabelCatalogs(answered, localLens, labelSources);
  return resolveBoardLabelSortContextForCatalogs(
    catalogs,
    labelSources?.facets ?? [],
    labelView?.sortGroup
  );
}

export function countParticipatingBoardLabelSources(
  answered: readonly ComputerSessionsSource[],
  localLens: ProfileScopeParams,
  labelSources?: LabelSourcesLookup,
  sortGroup?: SessionLabelViewState["sortGroup"]
): number {
  const catalogs = participatingBoardLabelCatalogs(answered, localLens, labelSources);
  if (!sortGroup || !labelSources) return catalogs.length;
  const { sortFacet } = resolveBoardLabelSortContextForCatalogs(
    catalogs,
    labelSources.facets,
    sortGroup
  );
  if (!sortFacet) return 0;
  return catalogs.filter(src =>
    sortFacet.bySource.has(sourceCatalogKey(normalizeComputerId(src.computerId), src.profileId))
  ).length;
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
 * label filters, label sort, or a Status label swimlane bucket require source-specific IDs and
 * `label_catalog_revision`.
 */
export function boardFilterSpecsForSource(
  source: ComputerSessionsSource,
  scope: DataScope | null,
  shared: SessionListFilters,
  localLens: ProfileScopeParams,
  labelView?: SessionLabelViewState,
  labelSources?: LabelSourcesLookup,
  useCommonSortOrder = false,
  bucket?: BoardStatusLaneBucket,
  sortContext?: BoardLabelSortContext
): BoardSourceFilterSpec[] {
  const hasLabelSort = labelView !== undefined && labelView.sortGroup !== null;
  const hasLabelConstraints = hasBoardLabelConstraints(labelView, bucket);
  const strippedShared = stripLabelQueryParams(shared);
  const baseWithInclude: SessionListFilters =
    labelSources?.hasAnySupportedSource || shared.include_labels
      ? { ...strippedShared, include_labels: true }
      : strippedShared;

  if (!hasLabelConstraints) {
    return [boardFiltersForSource(source, scope, baseWithInclude, localLens)];
  }
  if (!labelSources) return [];

  const resolvedSort: BoardLabelSortContext = hasLabelSort
    ? (sortContext ??
      (useCommonSortOrder
        ? {
            facets: [...labelSources.facets],
            sortFacet: findFacetByGroupRef(labelSources.facets, labelView.sortGroup),
            useCommonSortOrder: true,
          }
        : resolveBoardLabelSortContext([source], localLens, labelView, labelSources)))
    : { facets: [...labelSources.facets], sortFacet: undefined, useCommonSortOrder: false };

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
    const sk = sourceCatalogKey(source.key, catalog.profileId);
    if (bucket && !bucket.labelIdBySource.has(sk)) {
      continue;
    }
    const localBucketId = bucket
      ? bucket.isMissing
        ? null
        : (bucket.labelIdBySource.get(sk) ?? null)
      : undefined;
    if (bucket && !bucket.isMissing && localBucketId === null) {
      continue;
    }
    const compiled = compileLabelReadForSource({
      view: bucket
        ? { ...labelView!, columnGroup: null }
        : { ...labelView!, groupBy: null, columnGroup: null },
      facets: labelSources.facets,
      source: catalog,
      mode: bucket ? "list" : "board",
      useCommonSortOrder: false,
      bucketId: localBucketId,
    });
    if (compiled.impossible || compiled.blockedByCatalog) continue;
    const sortOrder =
      hasLabelSort &&
      resolvedSort.useCommonSortOrder &&
      resolvedSort.sortFacet &&
      compiled.sourceSortGroupId
        ? projectSortOrderForSource(resolvedSort.sortFacet, catalog, compiled.sourceSortGroupId)
        : [];
    const base = boardFiltersForSource(source, scope, strippedShared, {
      profile: catalog.profileId,
    });
    specs.push({
      specKey: sk,
      profileId: catalog.profileId,
      catalogRevision: catalog.revision,
      emptyRemoteMatch: base.emptyRemoteMatch,
      filters: {
        ...base.filters,
        all_profiles: undefined,
        profile: catalog.profileId,
        ...compiled.params,
        ...(sortOrder.length > 0 ? { label_sort_order: sortOrder } : {}),
        label_view: "rows",
        ...(compiled.params.label_sort_group ? { sort: "label" as const } : {}),
      },
    });
  }
  return specs;
}

export interface TogetherColumnSlot {
  columnId: SessionBoardColumnId;
  specKey?: string;
  profileId?: string;
  catalogRevision?: string;
  source: ComputerSessionsSource;
  sourceIndex: number;
  filters: SessionListFilters;
  emptyRemoteMatch: boolean;
  cursor: string | undefined;
}

export function buildTogetherColumnSlots(input: {
  answered: readonly ComputerSessionsSource[];
  scope: DataScope | null;
  shared: SessionListFilters;
  localLens: ProfileScopeParams;
  labelView?: SessionLabelViewState;
  labelSources?: LabelSourcesLookup;
  bucket?: BoardStatusLaneBucket;
  activeCursors: Readonly<Record<string, readonly string[]>>;
  activeFailed: Readonly<Record<string, BoardSpecFailureState>>;
}): TogetherColumnSlot[] {
  const {
    answered,
    scope,
    shared,
    localLens,
    labelView,
    labelSources,
    bucket,
    activeCursors,
    activeFailed,
  } = input;
  const labelConstrained = hasBoardLabelConstraints(labelView, bucket);
  const sortContext = resolveBoardLabelSortContext(answered, localLens, labelView, labelSources);
  const slots: TogetherColumnSlot[] = [];
  for (const column of SESSION_BOARD_COLUMNS) {
    for (let index = 0; index < answered.length; index++) {
      const source = answered[index]!;
      const specs = boardFilterSpecsForSource(
        source,
        scope,
        shared,
        localLens,
        labelView,
        labelSources,
        sortContext.useCommonSortOrder,
        bucket,
        sortContext
      );
      for (const spec of specs) {
        const filters: SessionListFilters = {
          ...spec.filters,
          board_column: [column.id],
          limit: SESSION_BOARD_PAGE_SIZE,
          skip_total: labelConstrained ? false : true,
        };
        const cursorKey = spec.specKey ?? source.key;
        const bucketKey = `${column.id}:${cursorKey}`;
        slots.push({
          columnId: column.id,
          specKey: cursorKey,
          profileId: spec.profileId,
          catalogRevision: spec.catalogRevision,
          source,
          sourceIndex: index,
          filters,
          emptyRemoteMatch: spec.emptyRemoteMatch,
          cursor: undefined,
        });
        if (!(bucketKey in activeFailed)) {
          for (const cursor of activeCursors[bucketKey] ?? []) {
            slots.push({
              columnId: column.id,
              specKey: cursorKey,
              profileId: spec.profileId,
              catalogRevision: spec.catalogRevision,
              source,
              sourceIndex: index,
              filters: { ...filters, skip_total: true },
              emptyRemoteMatch: spec.emptyRemoteMatch,
              cursor,
            });
          }
        }
      }
    }
  }
  return slots;
}
