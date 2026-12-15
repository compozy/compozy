import { useQueries } from "@tanstack/react-query";

import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import type { ProfileScopeParams } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import { sessionFacetsOptions } from "../lib/session-catalog-options";
import { sessionCatalogScopedFilters } from "../lib/session-catalog-scope";
import {
  translateLabelFiltersForTarget,
  type LabelSourcesLookup,
} from "../lib/session-labels-query-model";
import type { SessionLabelViewState } from "../lib/session-labels-types";
import { hasActiveLabelFilters } from "../lib/session-labels-view-state";
import { buildComputerPopulationFilters } from "../lib/session-list-computer-filter";
import { computerReadFilters } from "../lib/session-list-filter";
import type { SessionListShelf } from "../lib/session-list-shelf";
import type { SessionListFilters } from "../types";
import type {
  ComputerSessionsSource,
  ComputerSessionsSourcesResult,
  SessionCatalogFacetsPayload,
} from "./use-computer-sessions-sources";

type FacetCounts = SessionCatalogFacetsPayload["facets"];

function emptyFacetCounts(): FacetCounts {
  return {
    all: 0,
    working: 0,
    needs_you: 0,
    idle: 0,
    finished: 0,
    terminal_approvals: 0,
    instances_needing_attention: 0,
    board: { needs_you: 0, working: 0, waiting: 0, in_review: 0, done: 0 },
  };
}

function addFacetCounts(target: FacetCounts, next: FacetCounts) {
  target.all += next.all;
  target.working += next.working;
  target.needs_you += next.needs_you;
  target.idle += next.idle;
  target.finished += next.finished;
  target.terminal_approvals += next.terminal_approvals;
  target.instances_needing_attention += next.instances_needing_attention;
  target.board.needs_you += next.board.needs_you;
  target.board.working += next.board.working;
  target.board.waiting += next.board.waiting;
  target.board.in_review += next.board.in_review;
  target.board.done += next.board.done;
}

function emptyFacetsPayload(): SessionCatalogFacetsPayload {
  return {
    facets: emptyFacetCounts(),
    by_workspace: [],
    by_profile: [],
    later: 0,
  };
}

function mergeFacets(
  payloads: readonly SessionCatalogFacetsPayload[]
): SessionCatalogFacetsPayload {
  if (payloads.length === 0) return emptyFacetsPayload();
  if (payloads.length === 1) return payloads[0]!;
  const merged = emptyFacetsPayload();
  const byWorkspace = new Map<string, FacetCounts>();
  const byProfile = new Map<string, FacetCounts>();

  for (const item of payloads) {
    addFacetCounts(merged.facets, item.facets);
    merged.later = (merged.later ?? 0) + (item.later ?? 0);
    for (const row of item.by_workspace ?? []) {
      const existing = byWorkspace.get(row.workspace_id) ?? emptyFacetCounts();
      addFacetCounts(existing, row.facets);
      byWorkspace.set(row.workspace_id, existing);
    }
    for (const row of item.by_profile ?? []) {
      const existing = byProfile.get(row.profile_id) ?? emptyFacetCounts();
      addFacetCounts(existing, row.facets);
      byProfile.set(row.profile_id, existing);
    }
  }
  merged.by_workspace = [...byWorkspace.entries()].map(([workspace_id, facets]) => ({
    workspace_id,
    facets,
  }));
  merged.by_profile = [...byProfile.entries()].map(([profile_id, facets]) => ({
    profile_id,
    facets,
  }));
  return merged;
}

/**
 * Overlays per-(computer, profile) label-filtered facet counts onto `ComputerSessionsSourcesResult`
 * whenever label filters are active so Separate section headers, Together project groups, and footer
 * totals reflect exact per-computer and merged label counts (and omit offline sources cleanly).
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
  labelSources: LabelSourcesLookup;
}): ComputerSessionsSourcesResult {
  const {
    computerSources,
    scope,
    localLens,
    shelf,
    showAutomation,
    filterParams,
    search,
    worktreeId,
    labelView,
    labelSources,
  } = options;
  const active =
    computerSources.hasRemoteComputers &&
    scope !== null &&
    labelView !== undefined &&
    hasActiveLabelFilters(labelView);
  const labelViewActive =
    computerSources.hasRemoteComputers &&
    labelView !== undefined &&
    (hasActiveLabelFilters(labelView) ||
      labelView.sortGroup !== null ||
      labelView.groupBy !== null);

  const specs: Array<{
    computerId: ComputerId;
    filters: SessionListFilters;
    enabled: boolean;
    impossible: boolean;
  }> = [];

  if (active) {
    const basePopulation = buildComputerPopulationFilters({
      shelf,
      showAutomation,
      filterParams,
      search,
      worktreeId,
    });
    for (const source of computerSources.sources) {
      if (source.read !== "ok") continue;
      const catalogs = labelSources.sources.filter(
        item => normalizeComputerId(item.computerId) === normalizeComputerId(source.key)
      );
      const sourceBase = computerReadFilters(basePopulation, source.isLocal);
      for (const catalog of catalogs) {
        const translated = translateLabelFiltersForTarget({
          baseFilters: sourceBase,
          computerId: source.key,
          profileId: catalog.profileId,
          labelView,
          labelSources,
          mode: "list",
          isPinnedQuery: false,
        });
        const scopedFilters = source.isLocal
          ? sessionCatalogScopedFilters(scope, translated.filters, {
              ...localLens,
              all_profiles: undefined,
              profile: catalog.profileId,
            })
          : scope?.kind === "project"
            ? {
                ...translated.filters,
                all_workspaces: true,
                ...(source.matchedWorkspaceIds?.length
                  ? { workspace_ids: [...source.matchedWorkspaceIds] }
                  : {}),
                profile: catalog.profileId,
              }
            : sessionCatalogScopedFilters(
                scope?.kind === "user" ? scope : { kind: "all" },
                translated.filters,
                { profile: catalog.profileId }
              );
        const noRepoMatch =
          !source.isLocal &&
          scope?.kind === "project" &&
          (source.matchedWorkspaceIds?.length ?? 0) === 0;
        specs.push({
          computerId: source.key,
          filters: scopedFilters,
          enabled: translated.enabled && !noRepoMatch,
          impossible: translated.impossible || noRepoMatch,
        });
      }
    }
  }

  const queries = useQueries({
    queries: specs.map(spec => ({
      ...sessionFacetsOptions(spec.filters, spec.computerId),
      enabled: active && spec.enabled,
    })),
  });

  if (!active && !labelViewActive) return computerSources;

  const offlineUncounted: string[] = [];
  const sources: ComputerSessionsSource[] = computerSources.sources.map(source => {
    if (source.read === "offline") {
      offlineUncounted.push(source.name);
      return {
        ...source,
        facets: undefined,
        count: null,
        needsYou: 0,
        working: 0,
      };
    }
    if (!active || source.read !== "ok") return source;
    const matchedIndices: number[] = [];
    for (let i = 0; i < specs.length; i++) {
      if (specs[i]!.computerId === source.key) matchedIndices.push(i);
    }
    if (matchedIndices.length === 0) return source;
    const payloads: SessionCatalogFacetsPayload[] = [];
    for (const index of matchedIndices) {
      const spec = specs[index]!;
      if (spec.impossible) {
        payloads.push(emptyFacetsPayload());
        continue;
      }
      const data = queries[index]?.data;
      if (!data) return source;
      payloads.push(data);
    }
    const merged = mergeFacets(payloads);
    return {
      ...source,
      facets: merged,
      count: merged.facets.all,
      needsYou: merged.facets.needs_you,
      working: merged.facets.working,
      laterCount: merged.later ?? 0,
    };
  });

  const uncountedNames =
    offlineUncounted.length > 0
      ? [...new Set([...computerSources.uncountedNames, ...offlineUncounted])]
      : computerSources.uncountedNames;

  return {
    ...computerSources,
    sources,
    uncountedNames,
  };
}
