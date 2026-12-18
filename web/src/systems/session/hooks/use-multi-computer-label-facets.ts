import { QueryClientContext, useQueries } from "@tanstack/react-query";
import { useContext, useEffect } from "react";

import type { ProfileScopeParams } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import { guardDeniedProfileSessionRows } from "../lib/computer-sessions-source-helpers";
import { sessionFacetsOptions } from "../lib/session-catalog-options";
import type { SessionLabelViewState } from "../lib/session-labels-types";
import { hasActiveLabelFilters } from "../lib/session-labels-view-state";
import {
  buildLabelFacetSpecPlan,
  buildMultiComputerLabelFacetsResult,
  overlayMultiComputerLabelFacets,
  type LabelFacetDeniedEntry,
  type LabelFacetFailureEntry,
  type LabelFacetSourcesLookup,
  type MultiComputerLabelFacetsResult,
} from "../lib/session-multi-computer-label-facets-helpers";
import type { SessionListShelf } from "../lib/session-list-shelf";
import type { SessionListFilters } from "../types";
import type { ComputerSessionsSourcesResult } from "./use-computer-sessions-sources";
import { useLabelFacetDenialStore } from "./use-label-facet-denial";
import { useUnlabeledCatalogDenialStore } from "./use-unlabeled-catalog-denial";

export type { LabelFacetDeniedEntry, LabelFacetFailureEntry, MultiComputerLabelFacetsResult };

/**
 * Overlays per-(computer, profile) label-filtered facet counts onto `ComputerSessionsSourcesResult`
 * whenever label filters are active so Separate section headers, Together project/profile groups,
 * and footer totals sum only exact successful eligible facets, omit offline/failed/denied/stale
 * profiles without falling back to unfiltered totals, and keep true zero distinct from partial reads.
 */
export function useMultiComputerLabelFacets(options: {
  computerSources: ComputerSessionsSourcesResult;
  scope: DataScope | null;
  localLens: ProfileScopeParams;
  shelf: SessionListShelf;
  showAutomation: boolean;
  filterParams: SessionListFilters;
  search?: string;
  worktreeId?: string;
  labelView: SessionLabelViewState | undefined;
  labelSources: LabelFacetSourcesLookup;
}): MultiComputerLabelFacetsResult {
  const queryClient = useContext(QueryClientContext);
  const { computerSources, scope, labelView, labelSources } = options;
  const hasFilters = labelView !== undefined && hasActiveLabelFilters(labelView);
  const active = computerSources.hasRemoteComputers && scope !== null && hasFilters;
  const labelViewActive =
    computerSources.hasRemoteComputers &&
    labelView !== undefined &&
    (hasFilters || labelView.sortGroup !== null || labelView.groupBy !== null);
  const denialStore = useUnlabeledCatalogDenialStore(queryClient, active || labelViewActive);
  const facetDenialStore = useLabelFacetDenialStore(queryClient, active);

  const { catalogsByComputer, specs } = buildLabelFacetSpecPlan({ ...options, active });

  const queryConfigs = specs.map(spec => ({
    ...sessionFacetsOptions(spec.filters, spec.computerId),
    enabled: active && spec.enabled,
  }));
  const queries = useQueries({ queries: queryConfigs });

  const overlay = overlayMultiComputerLabelFacets({
    active,
    labelViewActive,
    computerSources,
    scope,
    labelSources,
    catalogsByComputer,
    specs,
    queryConfigs,
    queries,
    denialStore,
    facetDenialStore,
  });

  useEffect(() => {
    if (!queryClient || !overlay.deniedRowTargets) return;
    return guardDeniedProfileSessionRows(queryClient, overlay.deniedRowTargets);
  }, [overlay.deniedRowTargets, queryClient]);

  return buildMultiComputerLabelFacetsResult({
    active,
    labelViewActive,
    computerSources,
    overlay,
  });
}
