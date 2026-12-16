import type { ProfileScopeParams } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import type { ComputerSessionsSource } from "../hooks/use-computer-sessions-sources";
import { SESSION_BOARD_COLUMNS, type SessionBoardColumnId } from "./session-board-contract";
import type { BoardSpecFailureState } from "./session-board-label-retry";
import { SESSION_BOARD_PAGE_SIZE } from "./session-catalog-options";
import { sessionCatalogScopedFilters } from "./session-catalog-scope";
import { sourceCatalogKey } from "./session-labels-model";
import {
  compileLabelReadForSource,
  stripLabelQueryParams,
  type LabelSourcesLookup,
} from "./session-labels-query-model";
import type { SessionLabelViewState } from "./session-labels-types";
import { hasActiveLabelFilters } from "./session-labels-view-state";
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

export function countParticipatingBoardLabelSources(
  answered: readonly ComputerSessionsSource[],
  localLens: ProfileScopeParams,
  labelSources?: LabelSourcesLookup
): number {
  if (!labelSources) return 0;
  const concreteLocalProfile =
    "profile" in localLens && localLens.profile ? localLens.profile : null;
  let total = 0;
  for (const source of answered) {
    for (const catalog of labelSources.sources) {
      if (catalog.computerId !== source.key) continue;
      if (source.isLocal && concreteLocalProfile && catalog.profileId !== concreteLocalProfile) {
        continue;
      }
      total += 1;
    }
  }
  return total;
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
  bucket?: BoardStatusLaneBucket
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
      useCommonSortOrder: hasLabelSort && useCommonSortOrder,
      bucketId: localBucketId,
    });
    if (compiled.impossible || compiled.blockedByCatalog) continue;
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
  const useCommonSortOrder =
    countParticipatingBoardLabelSources(answered, localLens, labelSources) > 1;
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
        useCommonSortOrder,
        bucket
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
