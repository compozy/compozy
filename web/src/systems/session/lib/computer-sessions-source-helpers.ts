import * as m from "@compozy/i18n/messages/session_status";
import { QueryClient, type UseQueryResult } from "@tanstack/react-query";

import { agentInstancesOptions } from "@/systems/agent";
import { isRemoteComputerId, LOCAL_COMPUTER_ID } from "@/lib/computer-scope";
import {
  computerCanOperateSessions,
  computerReadDetail,
  isComputerCounted,
  mapComputerRead,
  useComputers,
  type ComputerRead,
} from "@/systems/computers";
import type {
  ComputerFixture,
  LocalComputerFixture,
} from "@/systems/computers/mocks/remote-computers-types";
import {
  useProfilePerProfileScope,
  type ProfileOwner,
  type ProfilePayload,
} from "@/systems/profiles";
import { workspacesListOptions, type DataScope, type WorkspacePayload } from "@/systems/workspace";

import { sessionCatalogPageQueryOptions, sessionFacetsOptions } from "./session-catalog-options";
import { sessionCatalogScopedFilters } from "./session-catalog-scope";
import { computerReadFilters } from "./session-list-filter";
import {
  isRemoteSessionScopeDenied,
  matchRemoteWorkspaceIds,
} from "./session-list-computer-filter";
import { hasCachedRowsForComputer } from "./session-offline-catalog";
import {
  canProbeUnlabeledCatalogRecovery,
  isUnlabeledCatalogDenied,
} from "./session-unlabeled-catalog-denial";
export {
  evictDeniedProfileSessionRows,
  guardDeniedProfileSessionRows,
} from "./session-denied-list-row-cache";
import type { SessionListFilters } from "../types";
import type {
  ComputerSessionsSource,
  ProfilesDiscoveryStatus,
  SessionCatalogFacetsPayload,
} from "../hooks/use-computer-sessions-sources";

export interface ResolvedProfilesDiscovery {
  profiles: ProfileOwner[];
  status: ProfilesDiscoveryStatus | undefined;
  error: string | undefined;
  retry: (() => void) | undefined;
}

export function isProfilesDeniedError(error: unknown): boolean {
  if (!error || typeof error !== "object") return false;
  const status = Reflect.get(error, "status");
  if (status === 403) return true;
  const code = Reflect.get(error, "code");
  return code === "device_revoked" || code === "remote_scope_denied";
}

export function toProfileOwners(rows: readonly ProfilePayload[] | undefined): ProfileOwner[] {
  return (rows ?? []).map(row => ({
    id: row.id,
    name: row.name,
    color: row.color,
    icon: row.icon,
    emoji: row.emoji,
    archived: row.archived_at != null,
  }));
}

/**
 * Resolves the real profile discovery state for one computer without leaking stale cached
 * profiles across failed/denied refreshes or inventing a default profile while loading.
 */
export function resolveProfilesDiscovery(input: {
  query: UseQueryResult<ProfilePayload[]> | undefined;
  includeProfiles: boolean;
  offline: boolean;
  denied: boolean;
}): ResolvedProfilesDiscovery {
  const { query, includeProfiles, offline, denied } = input;
  if (!includeProfiles) {
    return { profiles: [], status: undefined, error: undefined, retry: undefined };
  }
  if (denied) {
    return {
      profiles: [],
      status: "forbidden",
      error: m.session_status_access_to_profiles_is_denied(),
      retry: undefined,
    };
  }
  if (offline) {
    if (query?.isError && isProfilesDeniedError(query.error)) {
      return {
        profiles: [],
        status: "forbidden",
        error:
          query.error instanceof Error
            ? query.error.message
            : m.session_status_access_to_profiles_is_denied(),
        retry: undefined,
      };
    }
    const cached = toProfileOwners(query?.data);
    return {
      profiles: cached,
      status: cached.length > 0 ? "ok" : undefined,
      error: undefined,
      retry: undefined,
    };
  }
  // Check error BEFORE cached data so failed/denied background refreshes never expose stale profiles.
  if (query?.isError) {
    if (isProfilesDeniedError(query.error)) {
      return {
        profiles: [],
        status: "forbidden",
        error:
          query.error instanceof Error
            ? query.error.message
            : m.session_status_access_to_profiles_is_denied(),
        retry: undefined,
      };
    }
    return {
      profiles: [],
      status: "error",
      error:
        query.error instanceof Error
          ? query.error.message
          : m.session_status_failed_to_load_profiles(),
      retry: () => void query.refetch(),
    };
  }
  if (query?.isSuccess && query.data !== undefined) {
    return {
      profiles: toProfileOwners(query.data),
      status: "ok",
      error: undefined,
      retry: () => void query.refetch(),
    };
  }
  return { profiles: [], status: "loading", error: undefined, retry: undefined };
}

export function buildRemoteFacetsQuerySpec(input: {
  computer: ComputerFixture;
  remoteWorkspaces: readonly WorkspacePayload[];
  focusedRepoKey: string | null;
  scope: DataScope | null;
  basePopulation: SessionListFilters;
  enabled: boolean;
}) {
  const { remoteFilters, canQuery } = resolveRemotePopulationQuery(input);
  return {
    ...sessionFacetsOptions(remoteFilters, input.computer.id),
    enabled: canQuery,
  };
}

/**
 * Lightweight head `/api/sessions` recovery probe for connected remote computers currently denied
 * in `UnlabeledCatalogDenialStore` so a new authorized 200 head can restore `read: "ok"` even
 * while denied child views unmount their row/column trees (`#563`, `#564`).
 */
export function buildRemoteDenialRecoveryQuerySpec(input: {
  computer: ComputerFixture;
  remoteWorkspaces: readonly WorkspacePayload[];
  focusedRepoKey: string | null;
  scope: DataScope | null;
  basePopulation: SessionListFilters;
  enabled: boolean;
  facetsError?: unknown;
  queryClient: QueryClient;
  hasLabelFilter?: boolean;
}) {
  const { remoteFilters, canQuery } = resolveRemotePopulationQuery(input);
  const probeEnabled =
    canQuery &&
    !input.hasLabelFilter &&
    !isRemoteSessionScopeDenied(input.computer, input.facetsError) &&
    isUnlabeledCatalogDenied(input.queryClient, input.computer.id) &&
    canProbeUnlabeledCatalogRecovery(input.queryClient, input.computer.id);
  return {
    ...sessionCatalogPageQueryOptions({ ...remoteFilters, limit: 1 }, undefined, input.computer.id),
    enabled: probeEnabled,
    retry: false as const,
  };
}

function resolveRemotePopulationQuery(input: {
  computer: ComputerFixture;
  remoteWorkspaces: readonly WorkspacePayload[];
  focusedRepoKey: string | null;
  scope: DataScope | null;
  basePopulation: SessionListFilters;
  enabled: boolean;
}) {
  const { computer, remoteWorkspaces, focusedRepoKey, scope, enabled } = input;
  const basePopulation = computerReadFilters(input.basePopulation, false);
  const matched =
    scope?.kind === "project" ? matchRemoteWorkspaceIds(focusedRepoKey, remoteWorkspaces) : null;
  const remoteFilters: SessionListFilters =
    scope?.kind === "user"
      ? sessionCatalogScopedFilters(scope, basePopulation, { all_profiles: true })
      : scope?.kind === "project"
        ? {
            ...basePopulation,
            all_profiles: true,
            ...(matched && matched.length > 0 ? { workspace_ids: [...matched] } : {}),
          }
        : sessionCatalogScopedFilters({ kind: "all" }, basePopulation, {
            all_profiles: true,
          });
  const canQuery =
    enabled &&
    scope !== null &&
    computer.status === "connected" &&
    !isRemoteSessionScopeDenied(computer) &&
    (scope?.kind !== "project" || (matched !== null && matched.length > 0));
  return { remoteFilters, canQuery };
}

export function buildLocalSource(input: {
  localView: LocalComputerFixture;
  localFacetsQuery: UseQueryResult<SessionCatalogFacetsPayload> | undefined;
  registeredWorkspaces: readonly WorkspacePayload[];
  profilesDiscovery: ResolvedProfilesDiscovery;
  scope: DataScope | null;
}): ComputerSessionsSource {
  const { localView, localFacetsQuery, registeredWorkspaces, profilesDiscovery, scope } = input;
  const localRead = mapComputerRead({
    status: "connected",
    queryStatus: localFacetsQuery?.status,
    hasCachedRows: localFacetsQuery?.data !== undefined,
    isLocal: true,
  });
  return {
    key: LOCAL_COMPUTER_ID,
    isLocal: true,
    name: localView.name,
    computer: localView,
    read: localRead,
    detail: computerReadDetail(null, localRead, true),
    canOperate: true,
    canCreate: localView.localRunAgents,
    facets: localFacetsQuery?.data,
    count: isComputerCounted(localRead) ? (localFacetsQuery?.data?.facets.all ?? null) : null,
    needsYou: localFacetsQuery?.data?.facets.needs_you ?? 0,
    working: localFacetsQuery?.data?.facets.working ?? 0,
    laterCount: localFacetsQuery?.data?.later ?? 0,
    workspaces: registeredWorkspaces,
    workspacesLoading: false,
    workspacesError: false,
    profiles: profilesDiscovery.profiles,
    profilesStatus: profilesDiscovery.status,
    profilesError: profilesDiscovery.error,
    retryProfiles: profilesDiscovery.retry,
    matchedWorkspaceIds: scope?.kind === "project" ? [scope.workspaceId] : null,
    retry: () => {
      void localFacetsQuery?.refetch();
      if (profilesDiscovery.status === "error") profilesDiscovery.retry?.();
    },
  };
}

function resolveRemoteSourceRead(input: {
  computer: ComputerFixture;
  facetsQuery: UseQueryResult<SessionCatalogFacetsPayload> | undefined;
  hasCached: boolean;
  noRepoMatch: boolean;
  workspacesPending: boolean;
  workspacesFailed: boolean;
}): ComputerRead {
  const { computer, facetsQuery, hasCached, noRepoMatch, workspacesPending, workspacesFailed } =
    input;
  if (computer.status === "connected" && workspacesPending) {
    return workspacesFailed ? "failed" : "connecting";
  }
  if (noRepoMatch) return "ok";
  return mapComputerRead({
    status: computer.status,
    queryStatus: facetsQuery?.status,
    hasCachedRows: hasCached,
    isLocal: false,
  });
}

export function buildRemoteSource(input: {
  computer: ComputerFixture;
  facetsQuery: UseQueryResult<SessionCatalogFacetsPayload> | undefined;
  wsQuery: UseQueryResult<WorkspacePayload[]> | undefined;
  profilesQuery: UseQueryResult<ProfilePayload[]> | undefined;
  includeProfiles: boolean;
  scope: DataScope | null;
  focusedRepoKey: string | null;
  queryClient: QueryClient;
}): ComputerSessionsSource {
  const {
    computer,
    facetsQuery,
    wsQuery,
    profilesQuery,
    includeProfiles,
    scope,
    focusedRepoKey,
    queryClient,
  } = input;
  const workspaces = wsQuery?.data ?? [];
  const matchedWorkspaceIds =
    scope?.kind === "project" ? matchRemoteWorkspaceIds(focusedRepoKey, workspaces) : null;
  const registryDenied = isRemoteSessionScopeDenied(computer);
  const noRepoMatch =
    !registryDenied &&
    computer.status === "connected" &&
    scope?.kind === "project" &&
    wsQuery?.data !== undefined &&
    matchedWorkspaceIds !== null &&
    matchedWorkspaceIds.length === 0;
  const denied =
    registryDenied ||
    (!noRepoMatch &&
      (isRemoteSessionScopeDenied(computer, facetsQuery?.error) ||
        isUnlabeledCatalogDenied(queryClient, computer.id)));
  const facets =
    denied || scope === null || matchedWorkspaceIds?.length === 0 ? undefined : facetsQuery?.data;
  const hasCached =
    !denied && (facets !== undefined || hasCachedRowsForComputer(queryClient, computer.id));
  const read = denied
    ? ("denied" as const)
    : resolveRemoteSourceRead({
        computer,
        facetsQuery,
        hasCached,
        noRepoMatch,
        workspacesPending: scope?.kind === "project" && wsQuery?.data === undefined,
        workspacesFailed: wsQuery?.isError === true,
      });
  const profilesDiscovery = resolveProfilesDiscovery({
    query: profilesQuery,
    includeProfiles,
    offline: read === "offline" || read === "offline_empty" || computer.status !== "connected",
    denied,
  });
  const counted = isComputerCounted(read);
  const count = noRepoMatch ? 0 : counted && facets !== undefined ? facets.facets.all : null;
  const canOperate =
    read === "ok" && computerCanOperateSessions(computer.scopes, !isRemoteComputerId(computer.id));
  return {
    key: computer.id,
    isLocal: false,
    name: computer.name,
    computer,
    read,
    detail: computerReadDetail(computer, read, false),
    canOperate,
    canCreate: canOperate,
    facets,
    count,
    needsYou: noRepoMatch ? 0 : (facets?.facets.needs_you ?? 0),
    working: noRepoMatch ? 0 : (facets?.facets.working ?? 0),
    laterCount: noRepoMatch ? 0 : (facets?.later ?? 0),
    workspaces,
    workspacesLoading: wsQuery?.isLoading ?? false,
    workspacesError: wsQuery?.isError ?? false,
    profiles: profilesDiscovery.profiles,
    profilesStatus: profilesDiscovery.status,
    profilesError: profilesDiscovery.error,
    retryProfiles: profilesDiscovery.retry,
    matchedWorkspaceIds,
    retry: () => {
      if (denied) return;
      void wsQuery?.refetch();
      if (scope !== null && matchedWorkspaceIds?.length !== 0) void facetsQuery?.refetch();
      if (profilesDiscovery.status === "error") profilesDiscovery.retry?.();
    },
  };
}

export function residentWorkspaceIds(
  source: ComputerSessionsSource,
  instances: readonly { workspace_id: string }[] | undefined
) {
  if (!instances) return undefined;
  const matched = source.matchedWorkspaceIds && new Set(source.matchedWorkspaceIds);
  return instances.flatMap(instance =>
    !matched || matched.has(instance.workspace_id) ? [instance.workspace_id] : []
  );
}

export function residentQueryOptions(input: {
  enabled: boolean;
  remoteViews: readonly ComputerFixture[];
  profiles: readonly (readonly ProfilePayload[] | undefined)[];
  localProfiles: ReturnType<typeof useProfilePerProfileScope>;
}) {
  if (!input.enabled) return [];
  const { key, names } = input.localProfiles;
  return [
    agentInstancesOptions(key, names),
    ...input.remoteViews.map((computer, index) => {
      const names = input.profiles[index + 1]?.map(profile => profile.name) ?? [];
      return {
        ...agentInstancesOptions("remote-all", names, computer.id),
        enabled:
          names.length > 0 &&
          computer.status === "connected" &&
          computer.scopes.includes("settings:write"),
      };
    }),
  ];
}

export function enabledComputerViews(registry: ReturnType<typeof useComputers>): ComputerFixture[] {
  if (!registry.canRead) return [];
  const ids = new Set(registry.enabledComputers.map(computer => computer.id));
  return registry.computerViews.filter(computer => ids.has(computer.id));
}

export function sourceWorkspaces(
  options: { scope: DataScope | null; workspaces?: readonly WorkspacePayload[] },
  queryClient: QueryClient,
  hasRemoteComputers: boolean
) {
  const workspaces =
    options.workspaces ??
    (hasRemoteComputers ? (queryClient.getQueryData(workspacesListOptions().queryKey) ?? []) : []);
  const scope = options.scope;
  const project =
    scope?.kind === "project"
      ? workspaces.find(workspace => workspace.id === scope.workspaceId)
      : undefined;
  return { workspaces, focusedRepoKey: project?.repository_key?.trim() || null };
}

type FacetCounts = SessionCatalogFacetsPayload["facets"];

const FACET_SCALARS = [
  "all",
  "working",
  "needs_you",
  "idle",
  "finished",
  "terminal_approvals",
  "instances_needing_attention",
] as const;
const BOARD_SCALARS = ["needs_you", "working", "waiting", "in_review", "done"] as const;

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
  for (const key of FACET_SCALARS) target[key] += next[key];
  for (const key of BOARD_SCALARS) target.board[key] += next.board[key];
}

export function emptyFacetsPayload(): SessionCatalogFacetsPayload {
  return { facets: emptyFacetCounts(), by_workspace: [], by_profile: [], later: 0 };
}

export function mergeFacets(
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
  merged.by_workspace = [...byWorkspace].map(([workspace_id, facets]) => ({
    workspace_id,
    facets,
  }));
  merged.by_profile = [...byProfile].map(([profile_id, facets]) => ({ profile_id, facets }));
  return merged;
}
