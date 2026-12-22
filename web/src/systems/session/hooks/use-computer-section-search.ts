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
import { sessionListShelfListsAlone, type SessionListShelf } from "../lib/session-list-shelf";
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

interface ComputerSectionSearchInput {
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
}

function prepareComputerSectionSearch(input: ComputerSectionSearchInput) {
  const filtering = input.search.trim() !== "";
  const localLens = input.localLens ?? DEFAULT_LOCAL_LENS;
  const hasLabelFilter = Boolean(input.labelView && hasActiveLabelFilters(input.labelView));
  const probe = searchProbeFilters({ ...input, localLens });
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
  const { skip_total: _skipTotal, ...scopedProbeFilters } = probe.filters;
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
  return {
    filtering,
    hasLabelFilter,
    probe,
    matchState,
    registryDenied,
    confirmedEmptyRemoteMatch,
    scopedProbeFilters,
    labelPlan,
    isConnectedRemote,
  };
}

function deriveSectionSearchQueryGates(params: {
  input: ComputerSectionSearchInput;
  prep: ReturnType<typeof prepareComputerSectionSearch>;
  source: ComputerSessionsSource;
  contextClient: QueryClient | undefined;
  denialStore: ReturnType<typeof useUnlabeledCatalogDenialStore>;
}) {
  const { input, prep, source, contextClient, denialStore } = params;
  const labelProbeEnabled =
    prep.hasLabelFilter &&
    prep.labelPlan !== null &&
    contextClient !== undefined &&
    input.scope !== null &&
    prep.matchState === "matched" &&
    !prep.confirmedEmptyRemoteMatch &&
    !prep.registryDenied &&
    prep.isConnectedRemote &&
    source.read !== "offline" &&
    Boolean(denialStore?.isDenied(input.source.key)) &&
    Boolean(denialStore?.canProbeRecovery(input.source.key));

  const onlineSearchEnabled =
    !prep.hasLabelFilter &&
    prep.filtering &&
    !sessionListShelfListsAlone(input.shelf) &&
    input.scope !== null &&
    source.read === "ok" &&
    prep.matchState === "matched" &&
    !prep.probe.skip &&
    contextClient !== undefined;

  const labelSearchEnabled =
    prep.hasLabelFilter &&
    prep.labelPlan !== null &&
    prep.filtering &&
    !sessionListShelfListsAlone(input.shelf) &&
    input.scope !== null &&
    source.read === "ok" &&
    prep.matchState === "matched" &&
    !prep.confirmedEmptyRemoteMatch &&
    contextClient !== undefined;

  return { labelProbeEnabled, onlineSearchEnabled, labelSearchEnabled };
}

function isSectionSearchDenied(params: {
  confirmedEmptyRemoteMatch: boolean;
  source: ComputerSessionsSource;
  denialStore: ReturnType<typeof useUnlabeledCatalogDenialStore>;
  onlineSearchEnabled: boolean;
  searchQueryError: unknown;
  searchQueryIsError: boolean;
}) {
  const {
    confirmedEmptyRemoteMatch,
    source,
    denialStore,
    onlineSearchEnabled,
    searchQueryError,
    searchQueryIsError,
  } = params;
  return (
    !confirmedEmptyRemoteMatch &&
    (source.read === "denied" ||
      Boolean(denialStore?.isDenied(source.key)) ||
      (onlineSearchEnabled && searchQueryIsError && isDeniedLabelReadError(searchQueryError)))
  );
}

/**
 * Resolves search visibility and filtered header count for one Separate computer section:
 * - online sections with 0 matches hide (`Opus 6`, `Astra 15`),
 * - offline sections filter cached rows from the unfiltered cache and hide at 0 matches.
 */
export function useComputerSectionSearch(input: ComputerSectionSearchInput): {
  hidden: boolean;
  headerCount: number | null;
  source: ComputerSessionsSource;
} {
  const contextClient = useContext(QueryClientContext);
  const denialStore = useUnlabeledCatalogDenialStore(contextClient);
  const prep = prepareComputerSectionSearch(input);
  // Preserve `q` and project `workspace_ids` on the probe so recovery never reads wider than the
  // section view (`#639`), hold both probing and empty suppression while workspaces are pending
  // (`#647`), and disable the wide `all_profiles` probe whenever a label filter is active (`#669`).
  const source = useDeniedComputerSource(
    input.source,
    { ...prep.scopedProbeFilters, limit: 1 },
    {
      probeAllowed: !prep.hasLabelFilter && input.scope !== null && prep.matchState === "matched",
      emptyRemoteMatch: prep.confirmedEmptyRemoteMatch,
    }
  );
  const gates = deriveSectionSearchQueryGates({ input, prep, source, contextClient, denialStore });
  const queryClient = contextClient ?? NOOP_QUERY_CLIENT;
  const labelSpecs = prep.labelPlan?.specs ?? [];

  // Per-profile label-filtered recovery probes when a label filter is active (`#669`).
  useQueries(
    {
      queries: labelSpecs.map(spec => ({
        ...sessionCatalogPageQueryOptions(spec.probeFilters, undefined, input.source.key),
        enabled: gates.labelProbeEnabled,
        retry: false as const,
      })),
    },
    queryClient
  );

  const searchQuery = useQuery(
    {
      ...sessionCatalogFirstPageOptions(prep.probe.filters, source.key),
      enabled: gates.onlineSearchEnabled,
    },
    queryClient
  );

  const labelSearchQueries = useQueries(
    {
      queries: labelSpecs.map(spec => ({
        ...sessionCatalogFirstPageOptions(spec.searchFilters, source.key),
        enabled: gates.labelSearchEnabled,
      })),
    },
    queryClient
  );

  if (
    isSectionSearchDenied({
      confirmedEmptyRemoteMatch: prep.confirmedEmptyRemoteMatch,
      source,
      denialStore,
      onlineSearchEnabled: gates.onlineSearchEnabled,
      searchQueryError: searchQuery.error,
      searchQueryIsError: searchQuery.isError,
    })
  ) {
    return { hidden: false, headerCount: null, source };
  }

  if (prep.hasLabelFilter && input.labelView && prep.labelPlan) {
    return {
      ...evaluateLabelSectionSearchResult({
        source,
        scope: input.scope,
        filtering: prep.filtering,
        matchState: prep.matchState,
        confirmedEmptyRemoteMatch: prep.confirmedEmptyRemoteMatch,
        plan: prep.labelPlan,
        queryClient: contextClient,
        baseSearchFilters: prep.probe.filters,
        labelView: input.labelView,
        labelSources: input.labelSources,
        pages: gates.labelSearchEnabled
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
      filtering: prep.filtering,
      matchState: prep.matchState,
      probe: prep.probe,
      contextClient,
      page: gates.onlineSearchEnabled ? searchQuery.data : undefined,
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
