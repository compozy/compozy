import type { QueryClient } from "@tanstack/react-query";

import { isComputerCounted } from "@/systems/computers";
import type { ProfileScopeParams } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import type { ComputerSessionsSource } from "../hooks/use-computer-sessions-sources";
import type { SessionListFilters, SessionCatalogPageResponse } from "../types";
import { sessionCatalogScopedFilters } from "./session-catalog-scope";
import type { SessionLabelViewState } from "./session-labels-types";
import {
  translateLabelFiltersForTarget,
  type LabelSourcesLookup,
} from "./session-labels-target-query";
import { buildComputerPopulationFilters } from "./session-list-computer-filter";
import { computerReadFilters } from "./session-list-filter";
import { computerProfileCatalogs } from "./session-list-multi-profile-merge";
import type { SessionListShelf } from "./session-list-shelf";
import { readCachedOfflineLabelMatchesForComputer } from "./session-offline-catalog";
import type { TogetherWorkspaceMatchState } from "./session-together-frontier";

export interface LabelSectionSearchSpec {
  profileId: string;
  searchFilters: SessionListFilters;
  probeFilters: SessionListFilters;
}

export interface LabelSectionSearchPlan {
  specs: readonly LabelSectionSearchSpec[];
  impossibleCount: number;
  hasIncompleteCatalogs: boolean;
}

/**
 * Compiles per-profile search count and denial-probe specs for a Separate computer section when a
 * label filter is active (`#669`, `_spec.md:220,222`). Every emitted read carries a concrete
 * `profile`, `label_catalog_revision`, translated label predicates, `q`, and project `workspace_ids`
 * — never falling back to an unfiltered `all_profiles` read when catalogs are unavailable.
 */
export function buildLabelSectionSearchPlan(input: {
  source: ComputerSessionsSource;
  scope: DataScope | null;
  localLens: ProfileScopeParams;
  search: string;
  shelf: SessionListShelf;
  showAutomation: boolean;
  filterParams?: SessionListFilters;
  worktreeId?: string;
  labelView: SessionLabelViewState;
  labelSources: LabelSourcesLookup | undefined;
}): LabelSectionSearchPlan {
  const {
    source,
    scope,
    localLens,
    search,
    shelf,
    showAutomation,
    filterParams,
    worktreeId,
    labelView,
    labelSources,
  } = input;

  if (!labelSources || scope === null) {
    return { specs: [], impossibleCount: 0, hasIncompleteCatalogs: true };
  }

  const allCatalogs = computerProfileCatalogs(labelSources, source.key);
  const concreteLocalProfile =
    source.isLocal && "profile" in localLens && localLens.profile ? localLens.profile : null;
  const targetCatalogs = concreteLocalProfile
    ? allCatalogs.filter(catalog => catalog.profileId === concreteLocalProfile)
    : allCatalogs;

  let hasIncompleteCatalogs =
    targetCatalogs.length === 0 ||
    (!source.isLocal && source.profilesStatus !== undefined && source.profilesStatus !== "ok");

  const population = buildComputerPopulationFilters({
    shelf,
    showAutomation,
    filterParams,
    search,
    worktreeId,
    excludePinned: true,
  });
  const trimmedSearch = search.trim();
  const baseFilters: SessionListFilters = computerReadFilters(
    {
      ...population,
      ...(trimmedSearch ? { q: trimmedSearch } : {}),
      skip_total: false,
    },
    source.isLocal
  );
  const filterOnlyLabelView: SessionLabelViewState = {
    ...labelView,
    groupBy: null,
    columnGroup: null,
    sortGroup: null,
  };

  const specs: LabelSectionSearchSpec[] = [];
  let impossibleCount = 0;

  for (const catalog of targetCatalogs) {
    if (catalog.status !== "ok") {
      hasIncompleteCatalogs = true;
      continue;
    }
    const translated = translateLabelFiltersForTarget({
      baseFilters,
      computerId: source.key,
      profileId: catalog.profileId,
      labelView: filterOnlyLabelView,
      labelSources,
      mode: "list",
      isPinnedQuery: false,
    });
    if (translated.impossible) {
      impossibleCount += 1;
      continue;
    }
    if (!translated.enabled || translated.blockedByCatalog) {
      hasIncompleteCatalogs = true;
      continue;
    }
    const scopedFilters: SessionListFilters = source.isLocal
      ? sessionCatalogScopedFilters(scope, translated.filters, {
          ...localLens,
          all_profiles: undefined,
          profile: catalog.profileId,
        })
      : scope.kind === "project"
        ? {
            ...translated.filters,
            all_workspaces: true,
            ...(source.matchedWorkspaceIds?.length
              ? { workspace_ids: [...source.matchedWorkspaceIds] }
              : {}),
            profile: catalog.profileId,
          }
        : sessionCatalogScopedFilters(
            scope.kind === "user" ? scope : { kind: "all" },
            translated.filters,
            { profile: catalog.profileId }
          );
    const { skip_total: _skipTotal, ...probeBase } = scopedFilters;
    specs.push({
      profileId: catalog.profileId,
      searchFilters: scopedFilters,
      probeFilters: { ...probeBase, limit: 1 },
    });
  }

  return { specs, impossibleCount, hasIncompleteCatalogs };
}

export function evaluateLabelSectionSearchResult(input: {
  source: ComputerSessionsSource;
  scope: DataScope | null;
  filtering: boolean;
  matchState: TogetherWorkspaceMatchState;
  confirmedEmptyRemoteMatch: boolean;
  plan: LabelSectionSearchPlan;
  queryClient: QueryClient | undefined;
  baseSearchFilters: SessionListFilters;
  labelView: SessionLabelViewState;
  labelSources: LabelSourcesLookup | undefined;
  pages: readonly { isError: boolean; data: SessionCatalogPageResponse | undefined }[];
}): { hidden: boolean; headerCount: number | null } {
  const {
    source,
    scope,
    filtering,
    matchState,
    confirmedEmptyRemoteMatch,
    plan,
    queryClient,
    baseSearchFilters,
    labelView,
    labelSources,
    pages,
  } = input;

  if (!filtering) {
    return {
      hidden: false,
      headerCount: isComputerCounted(source.read) ? source.count : null,
    };
  }
  if (scope === null) return { hidden: false, headerCount: null };

  if (source.read === "offline") {
    if (confirmedEmptyRemoteMatch) return { hidden: true, headerCount: 0 };
    if (!labelSources) return { hidden: false, headerCount: null };
    const matched = readCachedOfflineLabelMatchesForComputer({
      queryClient,
      computerId: source.key,
      scope,
      matchedWorkspaceIds: source.matchedWorkspaceIds,
      baseFilters: baseSearchFilters,
      labelView,
      labelSources,
      mode: "list",
    });
    if (matched.sessions.length === 0 && plan.hasIncompleteCatalogs) {
      return { hidden: false, headerCount: null };
    }
    return { hidden: matched.sessions.length === 0, headerCount: matched.sessions.length };
  }

  if (source.read !== "ok") return { hidden: false, headerCount: null };
  if (matchState === "pending") return { hidden: false, headerCount: null };
  if (confirmedEmptyRemoteMatch) return { hidden: true, headerCount: 0 };
  if (plan.hasIncompleteCatalogs) return { hidden: false, headerCount: null };
  if (plan.specs.length === 0 && plan.impossibleCount > 0) {
    return { hidden: true, headerCount: 0 };
  }
  if (pages.length !== plan.specs.length) return { hidden: false, headerCount: null };

  let total = 0;
  for (const page of pages) {
    if (page.isError || page.data === undefined) {
      return { hidden: false, headerCount: null };
    }
    total += page.data.page.total ?? page.data.sessions.length;
  }
  return { hidden: total === 0, headerCount: total };
}
