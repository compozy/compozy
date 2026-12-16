import type { QueryClient } from "@tanstack/react-query";

import { isComputerCounted } from "@/systems/computers";
import type { ProfileScopeParams } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import type { ComputerSessionsSource } from "../hooks/use-computer-sessions-sources";
import type { SessionCatalogPageResponse, SessionListFilters, SessionPayload } from "../types";
import { sessionCatalogScopedFilters } from "./session-catalog-scope";
import { sessionListParentId } from "./session-hierarchy";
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

  // Never emit a broad `all_workspaces` spec without `workspace_ids` for a remote project scope
  // (`#703`), or a disabled query could reuse the cached All-projects page key.
  if (
    !source.isLocal &&
    scope.kind === "project" &&
    (!source.matchedWorkspaceIds || source.matchedWorkspaceIds.length === 0)
  ) {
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
            workspace_ids: [...(source.matchedWorkspaceIds ?? [])],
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

function resolveSessionRootId(
  row: SessionPayload,
  byId: ReadonlyMap<string, SessionPayload>
): string {
  if (row.label_root_id) return row.label_root_id;
  let current = row;
  const visited = new Set<string>([current.id]);
  for (;;) {
    const parentId = sessionListParentId(current);
    if (!parentId || visited.has(parentId)) {
      return current.label_root_id ?? current.id;
    }
    visited.add(parentId);
    const parent = byId.get(parentId);
    if (!parent) return parentId;
    current = parent;
  }
}

function countDistinctAuthorizedRoots(
  sessions: readonly SessionPayload[],
  ancestors: readonly SessionPayload[]
): number {
  if (sessions.length === 0) return 0;
  const byId = new Map<string, SessionPayload>();
  for (const row of ancestors) byId.set(row.id, row);
  for (const row of sessions) byId.set(row.id, row);
  const roots = new Set<string>();
  for (const row of sessions) {
    roots.add(resolveSessionRootId(row, byId));
  }
  return roots.size;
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
    if (matchState !== "matched") return { hidden: false, headerCount: null };
    if (!labelSources) return { hidden: false, headerCount: null };
    const offlineCatalogs = computerProfileCatalogs(labelSources, source.key);
    const hasUsableOfflineCatalog = offlineCatalogs.some(
      cat => (cat.status === "offline" || cat.status === "ok") && cat.revision.trim() !== ""
    );
    if (!hasUsableOfflineCatalog) return { hidden: false, headerCount: null };
    const {
      all_profiles: _allProfiles,
      profile: _profile,
      ...offlineBaseFilters
    } = baseSearchFilters;
    const matched = readCachedOfflineLabelMatchesForComputer({
      queryClient,
      computerId: source.key,
      scope,
      matchedWorkspaceIds: source.matchedWorkspaceIds,
      baseFilters: offlineBaseFilters,
      labelView,
      labelSources,
      mode: "list",
    });
    const rootCount = countDistinctAuthorizedRoots(matched.sessions, matched.ancestors);
    const hasUnverifiedOfflineCatalog = offlineCatalogs.some(
      cat =>
        cat.status !== "forbidden" &&
        !((cat.status === "offline" || cat.status === "ok") && cat.revision.trim() !== "")
    );
    if (rootCount === 0 && hasUnverifiedOfflineCatalog) {
      return { hidden: false, headerCount: null };
    }
    return { hidden: rootCount === 0, headerCount: rootCount };
  }

  if (source.read !== "ok") return { hidden: false, headerCount: null };
  if (confirmedEmptyRemoteMatch) return { hidden: true, headerCount: 0 };
  if (matchState !== "matched") return { hidden: false, headerCount: null };
  if (plan.hasIncompleteCatalogs) return { hidden: false, headerCount: null };
  if (plan.specs.length === 0 && plan.impossibleCount > 0) {
    return { hidden: true, headerCount: 0 };
  }
  if (plan.specs.length === 0 || pages.length !== plan.specs.length) {
    return { hidden: false, headerCount: null };
  }

  let total = 0;
  for (const page of pages) {
    if (page.isError || page.data === undefined) {
      return { hidden: false, headerCount: null };
    }
    const pageTotal = page.data.page.total;
    if (typeof pageTotal !== "number" || !Number.isInteger(pageTotal) || pageTotal < 0) {
      return { hidden: false, headerCount: null };
    }
    total += pageTotal;
  }
  return { hidden: total === 0, headerCount: total };
}
