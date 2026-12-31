import { useMemo } from "react";

import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import type { ProfileScopeParams } from "@/systems/profiles";

import { sourceCatalogKey } from "../lib/session-labels-model";
import {
  compileLabelReadForSource,
  type CompiledSourceLabelRead,
} from "../lib/session-labels-query-model";
import type { SessionLabelViewState } from "../lib/session-labels-types";
import { hasActiveLabelFilters } from "../lib/session-labels-view-state";
import type { SessionListShelf } from "../lib/session-list-shelf";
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
  /** The list's shelf: the Pinned shelf has no label Sort (the daemon refuses it with pins). */
  shelf?: SessionListShelf;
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
  shelf,
}: UseSessionListLabelReadInput) {
  const storedLabelState = useSessionLabelViewState(computerScope, profileKey);
  // The daemon refuses `pinned=only` with a label sort, so the Pinned shelf reads in the window's
  // sort; the stored label sort is kept for the other shelves.
  const pinnedWithoutSort = shelf === "pinned" && storedLabelState.view.sortGroup !== null;
  const effectiveView = useMemo(
    () =>
      pinnedWithoutSort ? { ...storedLabelState.view, sortGroup: null } : storedLabelState.view,
    [pinnedWithoutSort, storedLabelState.view]
  );
  const labelState =
    effectiveView === storedLabelState.view
      ? storedLabelState
      : {
          ...storedLabelState,
          view: effectiveView,
          // A change made on the Pinned shelf keeps the label sort the other shelves still use.
          setView: (next: SessionLabelViewState) =>
            storedLabelState.setView({ ...next, sortGroup: storedLabelState.view.sortGroup }),
        };
  const ownSources = useSessionLabelSources({
    enabled: enabled && !labelSourcesOverride,
    labelView: {
      include: labelState.view.include,
      exclude: labelState.view.exclude,
      columnGroup: null,
    },
  });
  const labelSources = labelSourcesOverride ?? ownSources;

  const {
    mainCompiled,
    pinnedCompiled,
    resolvedProfile,
    hasLabelConstraint,
    isMultiProfileLabelRead,
  } = useMemo(() => {
    const normalizedComputer = normalizeComputerId(computerId);
    const computerCatalogs = labelSources.sources.filter(
      item => normalizeComputerId(item.computerId) === normalizedComputer
    );
    const concreteProfile =
      !aggregate && "profile" in lens && lens.profile
        ? lens.profile
        : computerCatalogs.length === 1 && computerCatalogs[0]?.profileId
          ? computerCatalogs[0].profileId
          : null;
    const hasConstraint =
      hasActiveLabelFilters(labelState.view) ||
      labelState.view.sortGroup !== null ||
      labelState.view.groupBy !== null;
    if (!concreteProfile) {
      const multiProfile = hasConstraint && (computerCatalogs.length > 1 || aggregate);
      const base: CompiledSourceLabelRead = {
        impossible: false,
        blockedByCatalog: false,
        params: labelSources.hasAnySupportedSource ? { include_labels: true } : {},
        sourceGroupId: null,
        missingGroupingAxis: false,
        sourceSortGroupId: null,
      };
      return {
        mainCompiled: base,
        pinnedCompiled: base,
        resolvedProfile: null,
        hasLabelConstraint: hasConstraint,
        isMultiProfileLabelRead: multiProfile,
      };
    }
    const sourceKey = sourceCatalogKey(normalizedComputer, concreteProfile);
    const source = labelSources.bySourceKey.get(sourceKey);
    if (!source) {
      const fallback: CompiledSourceLabelRead = {
        impossible: false,
        blockedByCatalog: hasConstraint,
        params: {},
        sourceGroupId: null,
        missingGroupingAxis: false,
        sourceSortGroupId: null,
      };
      return {
        mainCompiled: fallback,
        pinnedCompiled: fallback,
        resolvedProfile: concreteProfile,
        hasLabelConstraint: hasConstraint,
        isMultiProfileLabelRead: false,
      };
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
      resolvedProfile: concreteProfile,
      hasLabelConstraint: hasConstraint,
      isMultiProfileLabelRead: false,
    };
  }, [aggregate, computerId, labelSources, labelState.view, lens]);

  return {
    labelState,
    labelSources,
    mainCompiled,
    pinnedCompiled,
    resolvedProfile,
    hasLabelConstraint,
    isMultiProfileLabelRead,
    hasLabelFilters: hasActiveLabelFilters(labelState.view),
    mergeMainFilters: (filters: SessionListFilters): SessionListFilters => ({
      ...filters,
      ...mainCompiled.params,
      ...(mainCompiled.params.label_sort_group ? { sort: "label" as const } : {}),
    }),
    mergePinnedFilters: (filters: SessionListFilters): SessionListFilters => ({
      ...filters,
      ...pinnedCompiled.params,
    }),
  };
}
