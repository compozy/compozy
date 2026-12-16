import { readCachedOfflineRowsForComputer } from "../lib/session-offline-catalog";
import { QueryClient, QueryClientContext, useQueries, useQuery } from "@tanstack/react-query";
import { useContext } from "react";

import { isComputerCounted } from "@/systems/computers";
import type { ProfileScopeParams } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import {
  sessionCatalogFirstPageOptions,
  sessionCatalogPageQueryOptions,
} from "../lib/session-catalog-options";
import { sessionCatalogScopedFilters } from "../lib/session-catalog-scope";
import type { LabelSourcesLookup } from "../lib/session-labels-target-query";
import type { SessionLabelViewState } from "../lib/session-labels-types";
import { hasActiveLabelFilters } from "../lib/session-labels-view-state";
import {
  buildComputerPopulationFilters,
  isRemoteSessionScopeDenied,
} from "../lib/session-list-computer-filter";
import type { SessionListShelf } from "../lib/session-list-shelf";
import { isDeniedLabelReadError } from "../lib/session-list-together-availability";
import {
  buildLabelSectionSearchPlan,
  evaluateLabelSectionSearchResult,
} from "../lib/session-section-search-plan";
import {
  resolveTogetherWorkspaceMatchState,
  type TogetherWorkspaceMatchState,
} from "../lib/session-together-frontier";
import type { SessionCatalogPageResponse, SessionListFilters } from "../types";
import { type ComputerSessionsSource } from "./use-computer-sessions-sources";
import {
  useDeniedComputerSource,
  useUnlabeledCatalogDenialStore,
} from "./use-unlabeled-catalog-denial";

const NOOP_QUERY_CLIENT = new QueryClient({
  defaultOptions: { queries: { enabled: false, retry: false } },
});

const DEFAULT_LOCAL_LENS: ProfileScopeParams = { all_profiles: true };

function searchProbeFilters(input: {
  source: ComputerSessionsSource;
  scope: DataScope | null;
  search: string;
  shelf: SessionListShelf;
  showAutomation: boolean;
  filterParams?: SessionListFilters;
  worktreeId?: string;
  localLens: ProfileScopeParams;
}): { filters: SessionListFilters; skip: boolean } {
  const { source, scope, search, shelf, showAutomation, filterParams, worktreeId, localLens } =
    input;
  const population = buildComputerPopulationFilters({
    shelf,
    showAutomation,
    filterParams,
    search,
    worktreeId,
    excludePinned: true,
  });
  const trimmedSearch = search.trim();
  const base: SessionListFilters = {
    ...population,
    ...(trimmedSearch ? { q: trimmedSearch } : {}),
    skip_total: false,
  };
  if (source.isLocal) {
    return {
      filters: sessionCatalogScopedFilters(scope ?? { kind: "all" }, base, localLens),
      skip: false,
    };
  }
  if (scope?.kind === "project") {
    const matched = source.matchedWorkspaceIds ?? [];
    if (matched.length === 0) {
      return { filters: { ...base, all_workspaces: true, all_profiles: true }, skip: true };
    }
    return {
      filters: { ...base, all_workspaces: true, workspace_ids: [...matched], all_profiles: true },
      skip: false,
    };
  }
  return {
    filters: sessionCatalogScopedFilters(scope?.kind === "user" ? scope : { kind: "all" }, base, {
      all_profiles: true,
    }),
    skip: false,
  };
}

/**
 * Resolves search visibility and filtered header count for one Separate computer section:
 * - online sections with 0 matches hide (`Opus 6`, `Astra 15`),
 * - offline sections filter cached rows from the unfiltered cache and hide at 0 matches.
 */
export function useComputerSectionSearch(input: {
  source: ComputerSessionsSource;
  scope: DataScope | null;
  localLens?: ProfileScopeParams;
  search: string;
  shelf: SessionListShelf;
  showAutomation: boolean;
  /** The Filter's value facets: a section's search count covers only matches. */
  filterParams?: SessionListFilters;
  worktreeId?: string;
  labelView?: SessionLabelViewState;
  labelSources?: LabelSourcesLookup;
}): { hidden: boolean; headerCount: number | null; source: ComputerSessionsSource } {
  const contextClient = useContext(QueryClientContext);
  const denialStore = useUnlabeledCatalogDenialStore(contextClient);
  const filtering = input.search.trim() !== "";
  const localLens = input.localLens ?? DEFAULT_LOCAL_LENS;
  const hasLabelFilter = Boolean(input.labelView && hasActiveLabelFilters(input.labelView));
  const probe = searchProbeFilters({
    ...input,
    localLens,
  });
  const matchState = resolveTogetherWorkspaceMatchState(
    input.source,
    input.scope?.kind === "project"
  );
  const registryDenied =
    !input.source.isLocal &&
    "status" in input.source.computer &&
    isRemoteSessionScopeDenied(input.source.computer);
  const confirmedEmptyRemoteMatch =
    !input.source.isLocal &&
    !registryDenied &&
    !input.source.workspacesError &&
    matchState === "confirmed_empty";
  // Preserve `q` and project `workspace_ids` on the probe so recovery never reads wider than the
  // section view (`#639`), hold both probing and empty suppression while workspaces are pending
  // (`#647`), and disable the wide `all_profiles` probe whenever a label filter is active (`#669`).
  const { skip_total: _skipTotal, ...scopedProbeFilters } = probe.filters;
  const source = useDeniedComputerSource(
    input.source,
    { ...scopedProbeFilters, limit: 1 },
    {
      probeAllowed: !hasLabelFilter && input.scope !== null && matchState === "matched",
      emptyRemoteMatch: confirmedEmptyRemoteMatch,
    }
  );
  const labelPlan =
    hasLabelFilter && input.labelView
      ? buildLabelSectionSearchPlan({
          source: input.source,
          scope: input.scope,
          localLens,
          search: input.search,
          shelf: input.shelf,
          showAutomation: input.showAutomation,
          filterParams: input.filterParams,
          worktreeId: input.worktreeId,
          labelView: input.labelView,
          labelSources: input.labelSources,
        })
      : null;

  const isConnectedRemote =
    !input.source.isLocal &&
    "status" in input.source.computer &&
    input.source.computer.status === "connected";
  const labelProbeEnabled =
    hasLabelFilter &&
    labelPlan !== null &&
    contextClient !== undefined &&
    input.scope !== null &&
    matchState === "matched" &&
    !confirmedEmptyRemoteMatch &&
    !registryDenied &&
    isConnectedRemote &&
    source.read !== "offline" &&
    Boolean(denialStore?.isDenied(input.source.key)) &&
    Boolean(denialStore?.canProbeRecovery(input.source.key));

  // Per-profile label-filtered recovery probes when a label filter is active (`#669`).
  useQueries(
    {
      queries: labelPlan
        ? labelPlan.specs.map(spec => ({
            ...sessionCatalogPageQueryOptions(spec.probeFilters, undefined, input.source.key),
            enabled: labelProbeEnabled,
            retry: false as const,
          }))
        : [],
    },
    contextClient ?? NOOP_QUERY_CLIENT
  );

  const onlineSearchEnabled =
    !hasLabelFilter &&
    filtering &&
    input.shelf !== "pinned" &&
    input.scope !== null &&
    source.read === "ok" &&
    matchState === "matched" &&
    !probe.skip &&
    contextClient !== undefined;
  const searchQuery = useQuery(
    {
      ...sessionCatalogFirstPageOptions(probe.filters, source.key),
      enabled: onlineSearchEnabled,
    },
    contextClient ?? NOOP_QUERY_CLIENT
  );

  const labelSearchEnabled =
    hasLabelFilter &&
    labelPlan !== null &&
    filtering &&
    input.shelf !== "pinned" &&
    input.scope !== null &&
    source.read === "ok" &&
    matchState === "matched" &&
    !confirmedEmptyRemoteMatch &&
    contextClient !== undefined;
  const labelSearchQueries = useQueries(
    {
      queries: labelPlan
        ? labelPlan.specs.map(spec => ({
            ...sessionCatalogFirstPageOptions(spec.searchFilters, source.key),
            enabled: labelSearchEnabled,
          }))
        : [],
    },
    contextClient ?? NOOP_QUERY_CLIENT
  );

  const denied =
    !confirmedEmptyRemoteMatch &&
    (source.read === "denied" ||
      Boolean(denialStore?.isDenied(source.key)) ||
      (onlineSearchEnabled && searchQuery.isError && isDeniedLabelReadError(searchQuery.error)));
  if (denied) return { hidden: false, headerCount: null, source };

  if (hasLabelFilter && input.labelView && labelPlan) {
    return {
      ...evaluateLabelSectionSearchResult({
        source,
        scope: input.scope,
        filtering,
        matchState,
        confirmedEmptyRemoteMatch,
        plan: labelPlan,
        queryClient: contextClient,
        baseSearchFilters: probe.filters,
        labelView: input.labelView,
        labelSources: input.labelSources,
        pages: labelSearchEnabled
          ? labelSearchQueries.map(q => ({ isError: q.isError, data: q.data }))
          : [],
      }),
      source,
    };
  }

  return {
    ...computerSectionSearchResult({
      source,
      scope: input.scope,
      filtering,
      matchState,
      probe,
      contextClient,
      page: onlineSearchEnabled ? searchQuery.data : undefined,
    }),
    source,
  };
}

function computerSectionSearchResult({
  source,
  scope,
  filtering,
  matchState,
  probe,
  contextClient,
  page,
}: {
  source: ComputerSessionsSource;
  scope: DataScope | null;
  filtering: boolean;
  matchState: TogetherWorkspaceMatchState;
  probe: ReturnType<typeof searchProbeFilters>;
  contextClient: QueryClient | undefined;
  page: SessionCatalogPageResponse | undefined;
}): { hidden: boolean; headerCount: number | null } {
  if (!filtering) {
    return {
      hidden: false,
      headerCount: isComputerCounted(source.read) ? source.count : null,
    };
  }
  if (scope === null) return { hidden: false, headerCount: null };
  if (source.read === "offline") {
    const matches = probe.skip
      ? []
      : readCachedOfflineRowsForComputer(contextClient, source.key, probe.filters);
    return { hidden: matches.length === 0, headerCount: matches.length };
  }
  if (source.read === "ok") {
    if (matchState === "pending") return { hidden: false, headerCount: null };
    if (probe.skip) return { hidden: true, headerCount: 0 };
    if (page !== undefined) {
      const matched = page.page.total ?? page.sessions.length;
      return { hidden: matched === 0, headerCount: matched };
    }
    return { hidden: source.count === 0, headerCount: source.count };
  }
  return { hidden: false, headerCount: null };
}
