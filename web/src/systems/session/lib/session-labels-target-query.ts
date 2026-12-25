import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";

import type { SessionListFilters } from "../types";
import { sourceCatalogKey, type SharedLabelFacet } from "./session-labels-model";
import { compileLabelReadForSource } from "./session-labels-query-model";
import type { SessionLabelSourceCatalog, SessionLabelViewState } from "./session-labels-types";
import { hasActiveLabelFilters } from "./session-labels-view-state";

/**
 * Removes every source-specific label wire parameter so one computer/profile's IDs and
 * `label_catalog_revision` can never leak unchanged onto another computer or profile (`#32`).
 */
export function stripLabelQueryParams(filters: SessionListFilters): SessionListFilters {
  const rest: SessionListFilters = { ...filters };
  delete rest.include_labels;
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

export interface LabelSourcesLookup {
  facets: readonly SharedLabelFacet[];
  bySourceKey: ReadonlyMap<string, SessionLabelSourceCatalog>;
  sources: readonly SessionLabelSourceCatalog[];
  hasAnySupportedSource: boolean;
}

/**
 * Translates active window label filters/sorts into exact wire parameters for one concrete
 * `(computerId, profileId)` target. When label constraints are active and that target's catalog
 * is not yet loaded, returns `enabled: false` (never falling back to local IDs or broadening).
 */
export function translateLabelFiltersForTarget(options: {
  baseFilters: SessionListFilters;
  computerId: ComputerId;
  profileId: string | undefined;
  labelView: SessionLabelViewState | undefined;
  labelSources: LabelSourcesLookup | undefined;
  mode: "list" | "board";
  isPinnedQuery?: boolean;
  useCommonSortOrder?: boolean;
  /** Preserve `labelView.groupBy` as `label_group_by` for bucket-head reads. */
  includeGroupBy?: boolean;
}): {
  filters: SessionListFilters;
  enabled: boolean;
  impossible: boolean;
  blockedByCatalog: boolean;
  missingGroupingAxis: boolean;
} {
  const {
    baseFilters,
    computerId,
    profileId,
    labelView,
    labelSources,
    mode,
    isPinnedQuery = false,
    useCommonSortOrder = false,
    includeGroupBy = false,
  } = options;
  const stripped = stripLabelQueryParams(baseFilters);
  const hasGroupByConstraint = includeGroupBy && !isPinnedQuery && labelView?.groupBy !== null;
  const hasConstraints =
    labelView !== undefined &&
    (hasActiveLabelFilters(labelView) ||
      (!isPinnedQuery && labelView.sortGroup !== null) ||
      hasGroupByConstraint);

  if (!hasConstraints) {
    const includeLabels =
      labelSources?.hasAnySupportedSource || baseFilters.include_labels === true;
    return {
      filters: includeLabels ? { ...stripped, include_labels: true } : stripped,
      enabled: true,
      impossible: false,
      blockedByCatalog: false,
      missingGroupingAxis: false,
    };
  }

  if (!labelSources || !profileId) {
    return {
      filters: stripped,
      enabled: false,
      impossible: false,
      blockedByCatalog: false,
      missingGroupingAxis: false,
    };
  }
  const catalog = labelSources.bySourceKey.get(
    sourceCatalogKey(normalizeComputerId(computerId), profileId)
  );
  if (!catalog) {
    return {
      filters: stripped,
      enabled: false,
      impossible: false,
      blockedByCatalog: false,
      missingGroupingAxis: false,
    };
  }
  const compiled = compileLabelReadForSource({
    view: isPinnedQuery
      ? { ...labelView, sortGroup: null, groupBy: null, columnGroup: null }
      : { ...labelView, groupBy: includeGroupBy ? labelView.groupBy : null, columnGroup: null },
    facets: labelSources.facets,
    source: catalog,
    mode,
    useCommonSortOrder,
    isPinnedQuery,
  });
  if (compiled.impossible) {
    return {
      filters: stripped,
      enabled: false,
      impossible: true,
      blockedByCatalog: false,
      missingGroupingAxis: compiled.missingGroupingAxis,
    };
  }
  if (compiled.blockedByCatalog) {
    return {
      filters: stripped,
      enabled: false,
      impossible: false,
      blockedByCatalog: true,
      missingGroupingAxis: compiled.missingGroupingAxis,
    };
  }
  return {
    filters: {
      ...stripped,
      ...compiled.params,
      ...(compiled.params.label_sort_group ? { sort: "label" as const } : {}),
    },
    enabled: true,
    impossible: false,
    blockedByCatalog: false,
    missingGroupingAxis: compiled.missingGroupingAxis,
  };
}
