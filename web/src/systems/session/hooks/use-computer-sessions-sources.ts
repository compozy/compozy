import { useLocale } from "@compozy/i18n/react";
import { QueryClient, QueryClientContext, useQueries, useQuery } from "@tanstack/react-query";
import { useContext } from "react";

import { LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import { uncountedComputerNames, useComputers, type ComputerRead } from "@/systems/computers";
import type {
  ComputerFixture,
  LocalComputerFixture,
} from "@/systems/computers/mocks/remote-computers-types";
import {
  profilesListOptions,
  useProfilePerProfileScope,
  type ProfileOwner,
  type ProfileScopeParams,
} from "@/systems/profiles";
import {
  computerWorkspacesOptions,
  type DataScope,
  type WorkspacePayload,
} from "@/systems/workspace";

import type { fetchSessionFacets } from "../adapters/session-catalog-api";
import {
  buildLocalSource,
  buildRemoteDenialRecoveryQuerySpec,
  buildRemoteFacetsQuerySpec,
  buildRemoteSource,
  enabledComputerViews,
  resolveProfilesDiscovery,
  sourceWorkspaces,
} from "../lib/computer-sessions-source-helpers";
import { computerReadsAlwaysOnShelf } from "../lib/always-on-shelf";
import {
  residentProfileIds,
  residentQueryOptions,
  residentWorkspaceIds,
} from "../lib/computer-sessions-residents";
import { sessionFacetsOptions } from "../lib/session-catalog-options";
import { sessionCatalogScopedFilters } from "../lib/session-catalog-scope";
import {
  buildComputerPopulationFilters,
  isRemoteSessionScopeDenied,
} from "../lib/session-list-computer-filter";
import type { SessionListShelf } from "../lib/session-list-shelf";
import type { SessionListFilters } from "../types";
import {
  useRemoteSessionEviction,
  useUnlabeledCatalogDenialStore,
} from "./use-unlabeled-catalog-denial";

export type SessionCatalogFacetsPayload = Awaited<ReturnType<typeof fetchSessionFacets>>;

export type ProfilesDiscoveryStatus = "ok" | "loading" | "error" | "forbidden";

export interface ComputerSessionsSource {
  /** `"local"` or the remote computer id. */
  key: ComputerId;
  isLocal: boolean;
  name: string;
  computer: LocalComputerFixture | ComputerFixture;
  read: ComputerRead;
  detail: string;
  /** True when the computer allows folder and session mutations (`F11`). */
  canOperate: boolean;
  /** True when the computer's `+` button may create new sessions (`S12`, `F11`). */
  canCreate: boolean;
  facets: SessionCatalogFacetsPayload | undefined;
  /** Facet session count, or `null` when unknown (`S11`). */
  count: number | null;
  needsYou: number;
  working: number;
  laterCount: number;
  workspaces: readonly WorkspacePayload[];
  workspacesLoading: boolean;
  workspacesError: boolean;
  /** Profiles catalog for this computer when profile discovery is enabled. */
  profiles?: readonly ProfileOwner[];
  /** Real discovery status of `profiles` when `includeProfiles` is enabled. */
  profilesStatus?: ProfilesDiscoveryStatus;
  /** Error message when `profilesStatus` is `"error"` or `"forbidden"`. */
  profilesError?: string;
  /** Retries only the profiles discovery query when `profilesStatus === "error"`. */
  retryProfiles?: () => void;
  residentWorkspaceIds?: readonly string[];
  /** Profiles holding a non-archived always-on agent in the list's scope on this computer. */
  residentProfileIds?: readonly string[];
  /**
   * When the topbar focuses one project (`Q5`), the workspace ids on this computer
   * whose `repository_key` matches that project; `null` under All projects or User.
   */
  matchedWorkspaceIds: readonly string[] | null;
  retry: () => void;
}

export interface ComputerSessionsSourcesResult {
  /** False for one-computer-only accounts, hosted browsers, and phone clients (`S13`, `N6`). */
  hasRemoteComputers: boolean;
  local: LocalComputerFixture;
  /** Enabled computers in section order: this computer first, then registry order (`O4`). */
  sources: readonly ComputerSessionsSource[];
  /** Enabled remote computer views, for pickers and badges. */
  remoteComputers: readonly ComputerFixture[];
  /** Names of computers that did not answer, for `Not counted: <names>` (`R9`). */
  uncountedNames: readonly string[];
}

const NOOP_QUERY_CLIENT = new QueryClient({
  defaultOptions: { queries: { enabled: false, retry: false } },
});

/**
 * One facets + workspace-metadata source per enabled computer: this computer
 * first, then registry order (`O4`). A folded or offline section costs at most
 * one facets read (`C7`); counts and needs-you/working roll-ups always come
 * from facets, never from loaded rows (`C8`, `S11`).
 */
export function useComputerSessionsSources(options: {
  scope: DataScope | null;
  lens: ProfileScopeParams;
  shelf: SessionListShelf;
  showAutomation: boolean;
  /** The Filter's value facets: every computer's counts cover only matches. */
  filterParams?: SessionListFilters;
  search?: string;
  worktreeId?: string;
  population?: Pick<SessionListFilters, "children" | "subagents">;
  includeProfiles?: boolean;
  includeResidents?: boolean;
  workspaces?: readonly WorkspacePayload[];
  enabled?: boolean;
  /** Suppresses the unfiltered `all_profiles` parent denial probe while a label filter is active (`#669`). */
  hasLabelFilter?: boolean;
  /** Disables the parent denial recovery probe for non-view consumers such as the topbar selector (`#689`). */
  disableDenialRecoveryProbe?: boolean;
}): ComputerSessionsSourcesResult {
  const locale = useLocale();

  const contextClient = useContext(QueryClientContext);
  const queryClient = contextClient ?? NOOP_QUERY_CLIENT;
  const { scope, lens, shelf, showAutomation, filterParams, search, worktreeId, population } =
    options;
  const includeProfiles = options.includeProfiles === true || options.includeResidents === true;
  const localProfiles = useProfilePerProfileScope();
  const enabled = (options.enabled ?? true) && contextClient !== undefined;
  const registry = useComputers({ enabled, passive: true });
  const { localView } = registry;
  const remoteViews = enabledComputerViews(registry);
  const hasRemoteComputers = remoteViews.length > 0;
  const denialStore = useUnlabeledCatalogDenialStore(contextClient, enabled && hasRemoteComputers);
  const { workspaces: registeredWorkspaces, focusedRepoKey } = sourceWorkspaces(
    options,
    queryClient,
    hasRemoteComputers
  );

  // A daemon older than `kind=always_on` would answer the Always-on shelf with its whole catalog.
  const readsShelf = (version: string) =>
    shelf !== "always_on" || computerReadsAlwaysOnShelf(version);
  const basePopulation: SessionListFilters = {
    ...buildComputerPopulationFilters({ shelf, showAutomation, filterParams, search, worktreeId }),
    ...population,
  };

  // Register local facets ONLY when remote computers exist so single-computer QueryCache stays clean.
  const localFacetsFilters = sessionCatalogScopedFilters(scope, basePopulation, lens);
  const localFacetsQuery = useQuery(
    {
      ...sessionFacetsOptions(localFacetsFilters, LOCAL_COMPUTER_ID),
      enabled: hasRemoteComputers && enabled && scope !== null,
    },
    queryClient
  );

  // Remote workspace catalogs for name resolution (P1) and repository_key matching (Q5).
  const remoteWorkspaceQueries = useQueries(
    {
      queries: remoteViews.map(computer =>
        computerWorkspacesOptions(computer.id, enabled && computer.status === "connected")
      ),
    },
    queryClient
  );

  // Remote facets reads: remote computers read all of their own profiles (Q4).
  const remoteFacetsQueries = useQueries(
    {
      queries: remoteViews.map((computer, index) =>
        buildRemoteFacetsQuerySpec({
          computer,
          remoteWorkspaces: remoteWorkspaceQueries[index]?.data ?? [],
          focusedRepoKey,
          scope,
          basePopulation,
          enabled: enabled && readsShelf(computer.version),
        })
      ),
    },
    queryClient
  );

  // Keep a lightweight head `/api/sessions` recovery probe mounted while a connected remote
  // computer is denied in `UnlabeledCatalogDenialStore` so an authorized 200 clears denial.
  useQueries(
    {
      queries: remoteViews.map((computer, index) =>
        buildRemoteDenialRecoveryQuerySpec({
          computer,
          remoteWorkspaces: remoteWorkspaceQueries[index]?.data ?? [],
          focusedRepoKey,
          scope,
          basePopulation,
          enabled: enabled && !options.disableDenialRecoveryProbe && readsShelf(computer.version),
          facetsError: remoteFacetsQueries[index]?.error,
          queryClient,
          hasLabelFilter: options.hasLabelFilter,
        })
      ),
    },
    queryClient
  );

  // Per-computer profile discovery catalogs for label reads and Group by Profile.
  const profileOptions: ReturnType<typeof profilesListOptions>[] =
    hasRemoteComputers && includeProfiles
      ? [
          profilesListOptions(enabled),
          ...remoteViews.map(computer =>
            profilesListOptions(
              enabled && computer.status === "connected" && !isRemoteSessionScopeDenied(computer),
              computer.id
            )
          ),
        ]
      : [];
  const profileQueries = useQueries({ queries: profileOptions }, queryClient);

  const residentQueries = useQueries(
    {
      queries: residentQueryOptions({
        enabled: enabled && hasRemoteComputers && options.includeResidents === true,
        remoteViews,
        profiles: profileQueries.map(query => (query.isError ? undefined : query.data)),
        localProfiles,
      }),
    },
    queryClient
  );

  useRemoteSessionEviction(remoteViews, denialStore, remoteFacetsQueries);

  if (!hasRemoteComputers) {
    return {
      hasRemoteComputers: false,
      local: localView,
      sources: [],
      remoteComputers: [],
      uncountedNames: [],
    };
  }

  const localProfilesDiscovery = resolveProfilesDiscovery(
    {
      query: profileQueries[0],
      includeProfiles,
      offline: false,
      denied: false,
    },
    locale
  );

  const localSource = buildLocalSource(
    {
      localView,
      localFacetsQuery,
      registeredWorkspaces,
      profilesDiscovery: localProfilesDiscovery,
      scope,
    },
    locale
  );

  const remoteSources = remoteViews.map((computer, index) =>
    buildRemoteSource(
      {
        computer,
        facetsQuery: remoteFacetsQueries[index],
        wsQuery: remoteWorkspaceQueries[index],
        profilesQuery: profileQueries[index + 1],
        includeProfiles,
        scope,
        focusedRepoKey,
        queryClient,
      },
      locale
    )
  );

  const sources = [localSource, ...remoteSources].map((source, index) => ({
    ...source,
    residentWorkspaceIds: residentWorkspaceIds(source, residentQueries[index]?.data?.instances),
    residentProfileIds: residentProfileIds(source, scope, residentQueries[index]?.data?.instances),
  }));
  return {
    hasRemoteComputers: true,
    local: localView,
    sources,
    remoteComputers: remoteViews,
    uncountedNames: uncountedComputerNames(sources),
  };
}
