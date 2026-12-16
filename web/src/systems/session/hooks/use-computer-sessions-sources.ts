import { QueryClient, QueryClientContext, useQueries, useQuery } from "@tanstack/react-query";
import { useContext, useEffect, useRef } from "react";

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
  residentQueryOptions,
  residentWorkspaceIds,
  resolveProfilesDiscovery,
  sourceWorkspaces,
} from "../lib/computer-sessions-source-helpers";
import { sessionKeys } from "../lib/query-keys";
import { sessionFacetsOptions } from "../lib/session-catalog-options";
import { sessionCatalogScopedFilters } from "../lib/session-catalog-scope";
import {
  buildComputerPopulationFilters,
  isRemoteSessionScopeDenied,
} from "../lib/session-list-computer-filter";
import type { SessionListShelf } from "../lib/session-list-shelf";
import type { SessionListFilters } from "../types";
import { useUnlabeledCatalogDenialStore } from "./use-unlabeled-catalog-denial";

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
          enabled,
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
          enabled: enabled && !options.disableDenialRecoveryProbe,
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

  // Evict stale queries at most once per denial transition (#615). For HTTP 403 denials while the
  // registry stays connected, keep active list/facets/probe queries in place (UnlabeledCatalogDenialStore
  // already purged their data) so removing them never triggers a recreate/refetch loop on rerenders.
  const evictedDenialRef = useRef(new Map<string, string>());
  const deniedSignature = remoteViews
    .flatMap((computer, index) => {
      if (isRemoteSessionScopeDenied(computer)) {
        return [`${computer.id}\u0000registry\u00001`];
      }
      const facetsDenied = isRemoteSessionScopeDenied(computer, remoteFacetsQueries[index]?.error);
      const storeDenied = denialStore?.isDenied(computer.id) === true;
      if (!storeDenied && !facetsDenied) return [];
      const epoch = denialStore?.getLastDeniedEpoch(computer.id) ?? 0;
      return [`${computer.id}\u0000${epoch > 0 ? `store:${epoch}` : "facets"}\u00000`];
    })
    .join("\u0001");
  useEffect(() => {
    const evicted = evictedDenialRef.current;
    const activeIds = new Set<string>();
    if (deniedSignature) {
      for (const entry of deniedSignature.split("\u0001")) {
        const [id, token, registryFlag] = entry.split("\u0000");
        if (!id || !token) continue;
        activeIds.add(id);
        if (evicted.get(id) === token) continue;
        evicted.set(id, token);
        if (registryFlag === "1") {
          queryClient.removeQueries({ queryKey: sessionKeys.forComputer(id).all });
        } else {
          queryClient.removeQueries({
            queryKey: sessionKeys.forComputer(id).all,
            predicate: query => !query.isActive() || query.queryKey[3] !== "list",
          });
        }
      }
    }
    for (const id of evicted.keys()) {
      if (!activeIds.has(id)) evicted.delete(id);
    }
  }, [deniedSignature, queryClient]);

  if (!hasRemoteComputers) {
    return {
      hasRemoteComputers: false,
      local: localView,
      sources: [],
      remoteComputers: [],
      uncountedNames: [],
    };
  }

  const localProfilesDiscovery = resolveProfilesDiscovery({
    query: profileQueries[0],
    includeProfiles,
    offline: false,
    denied: false,
  });

  const localSource = buildLocalSource({
    localView,
    localFacetsQuery,
    registeredWorkspaces,
    profilesDiscovery: localProfilesDiscovery,
    scope,
  });

  const remoteSources = remoteViews.map((computer, index) =>
    buildRemoteSource({
      computer,
      facetsQuery: remoteFacetsQueries[index],
      wsQuery: remoteWorkspaceQueries[index],
      profilesQuery: profileQueries[index + 1],
      includeProfiles,
      scope,
      focusedRepoKey,
      queryClient,
    })
  );

  const sources = [localSource, ...remoteSources].map((source, index) => ({
    ...source,
    residentWorkspaceIds: residentWorkspaceIds(source, residentQueries[index]?.data?.instances),
  }));
  return {
    hasRemoteComputers: true,
    local: localView,
    sources,
    remoteComputers: remoteViews,
    uncountedNames: uncountedComputerNames(sources),
  };
}
