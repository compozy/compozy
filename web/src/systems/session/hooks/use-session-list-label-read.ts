import { useMemo } from "react";

import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import type { ProfileScopeParams } from "@/systems/profiles";

import { sourceCatalogKey } from "../lib/session-labels-model";
import {
  compileLabelReadForSource,
  type CompiledSourceLabelRead,
} from "../lib/session-labels-query-model";
import { hasActiveLabelFilters } from "../lib/session-labels-view-state";
import type { SessionListFilters } from "../types";
import {
  useSessionLabelSources,
  useSessionLabelViewState,
  type SessionLabelSourcesModel,
} from "./use-session-label-sources";

export interface UseSessionListLabelReadInput {
  computerScope: string;
  profileKey: string;
  computerId: ComputerId;
  lens: ProfileScopeParams;
  aggregate: boolean;
  enabled: boolean;
  labelSourcesOverride?: SessionLabelSourcesModel;
}

/**
 * Resolves the active window's label filter/sort/group state, authorized catalogs,
 * and compiled wire parameters for both main list queries and Pinned queries (`_spec.md` §Catalog pipeline).
 */
export function useSessionListLabelRead({
  computerScope,
  profileKey,
  computerId,
  lens,
  aggregate,
  enabled,
  labelSourcesOverride,
}: UseSessionListLabelReadInput) {
  const labelState = useSessionLabelViewState(computerScope, profileKey);
  const ownSources = useSessionLabelSources({ enabled: enabled && !labelSourcesOverride });
  const labelSources = labelSourcesOverride ?? ownSources;

  const { mainCompiled, pinnedCompiled } = useMemo(() => {
    const concreteProfile = !aggregate && "profile" in lens && lens.profile ? lens.profile : null;
    if (!concreteProfile) {
      const base: CompiledSourceLabelRead = {
        impossible: false,
        blockedByCatalog: false,
        params: labelSources.hasAnySupportedSource ? { include_labels: true } : {},
        sourceGroupId: null,
        missingGroupingAxis: false,
        sourceSortGroupId: null,
      };
      return { mainCompiled: base, pinnedCompiled: base };
    }
    const sourceKey = sourceCatalogKey(normalizeComputerId(computerId), concreteProfile);
    const source = labelSources.bySourceKey.get(sourceKey);
    if (!source) {
      const fallback: CompiledSourceLabelRead = {
        impossible: false,
        blockedByCatalog:
          hasActiveLabelFilters(labelState.view) ||
          labelState.view.sortGroup !== null ||
          labelState.view.groupBy !== null,
        params: {},
        sourceGroupId: null,
        missingGroupingAxis: false,
        sourceSortGroupId: null,
      };
      return { mainCompiled: fallback, pinnedCompiled: fallback };
    }
    return {
      mainCompiled: compileLabelReadForSource({
        view: labelState.view,
        facets: labelSources.facets,
        source,
        mode: "list",
        useCommonSortOrder: false,
        isPinnedQuery: false,
      }),
      pinnedCompiled: compileLabelReadForSource({
        view: labelState.view,
        facets: labelSources.facets,
        source,
        mode: "list",
        useCommonSortOrder: false,
        isPinnedQuery: true,
      }),
    };
  }, [aggregate, computerId, labelSources, labelState.view, lens]);

  return {
    labelState,
    labelSources,
    mainCompiled,
    pinnedCompiled,
    hasLabelFilters: hasActiveLabelFilters(labelState.view),
    mergeMainFilters: (filters: SessionListFilters): SessionListFilters => ({
      ...filters,
      ...mainCompiled.params,
    }),
    mergePinnedFilters: (filters: SessionListFilters): SessionListFilters => ({
      ...filters,
      ...pinnedCompiled.params,
    }),
  };
}
