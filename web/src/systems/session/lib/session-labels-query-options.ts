import { infiniteQueryOptions, queryOptions, type QueryClient } from "@tanstack/react-query";
import { isRemoteComputerId, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";

import {
  fetchSessionLabelCatalog,
  fetchSessionRootLabels,
  type SessionRootLabelsScope,
} from "../adapters/session-labels-api";
import { sessionKeys } from "./query-keys";
import { REMOTE_SESSION_REFETCH_MS } from "./session-catalog-options";
import { invalidateWorkspaceSessionCatalog } from "./session-query-invalidation";

/** Active catalog definitions for one computer and profile. */
export function sessionLabelCatalogOptions(
  profile: string | undefined,
  computerId: ComputerId = LOCAL_COMPUTER_ID
) {
  const normalizedProfile = profile?.trim() ?? "";
  const remote = isRemoteComputerId(computerId);
  const keys = sessionKeys.forComputer(computerId);
  return queryOptions({
    queryKey: keys.labelCatalog(normalizedProfile, false),
    queryFn: ({ signal }) =>
      fetchSessionLabelCatalog(
        normalizedProfile ? { profile: normalizedProfile } : {},
        signal,
        computerId
      ),
    staleTime: 10_000,
    ...(remote ? { refetchInterval: REMOTE_SESSION_REFETCH_MS } : {}),
    refetchOnWindowFocus: false,
    retry: false,
  });
}

/** Bounded infinite pages of archived labels for one computer and profile (`_dx.md` §Catalog). */
export function sessionArchivedLabelsOptions(
  profile: string | undefined,
  computerId: ComputerId = LOCAL_COMPUTER_ID,
  limit = 50
) {
  const normalizedProfile = profile?.trim() ?? "";
  const remote = isRemoteComputerId(computerId);
  const keys = sessionKeys.forComputer(computerId);
  return infiniteQueryOptions({
    queryKey: [...keys.labelCatalog(normalizedProfile, true), limit] as const,
    queryFn: ({ pageParam, signal }) =>
      fetchSessionLabelCatalog(
        {
          ...(normalizedProfile ? { profile: normalizedProfile } : {}),
          archived: true,
          limit,
          ...(pageParam ? { cursor: pageParam } : {}),
        },
        signal,
        computerId
      ),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: page =>
      page.page?.has_more && page.page.next_cursor ? page.page.next_cursor : undefined,
    staleTime: 10_000,
    ...(remote ? { refetchInterval: REMOTE_SESSION_REFETCH_MS } : {}),
    refetchOnWindowFocus: false,
    retry: false,
  });
}

/** Authoritative root label state and revisions for one top-level session. */
export function sessionRootLabelsOptions(
  scope: SessionRootLabelsScope,
  computerId: ComputerId = LOCAL_COMPUTER_ID
) {
  const normalizedProfile = scope.profile?.trim() ?? "";
  const keys = sessionKeys.forComputer(computerId);
  return queryOptions({
    queryKey: keys.rootLabels(scope.workspaceId, scope.sessionId, normalizedProfile),
    queryFn: ({ signal }) => fetchSessionRootLabels(scope, signal, computerId),
    staleTime: 5_000,
    refetchOnWindowFocus: false,
    retry: false,
  });
}

/** Invalidates catalog definitions and affected session lists after a catalog edit. */
export async function invalidateSessionLabelCatalog(
  queryClient: QueryClient,
  profile: string | undefined,
  computerId: ComputerId = LOCAL_COMPUTER_ID
): Promise<void> {
  const keys = sessionKeys.forComputer(computerId);
  const normalizedProfile = profile?.trim() ?? "";
  await Promise.all([
    queryClient.invalidateQueries(
      {
        queryKey: normalizedProfile
          ? keys.labelCatalogForProfile(normalizedProfile)
          : keys.labelCatalogs(),
      },
      { cancelRefetch: false }
    ),
    queryClient.invalidateQueries({ queryKey: keys.lists() }, { cancelRefetch: false }),
  ]);
}

/** Invalidates root label reads and affected workspace/aggregate lists after a root label edit. */
export async function invalidateSessionRootLabels(
  queryClient: QueryClient,
  scope: SessionRootLabelsScope,
  computerId: ComputerId = LOCAL_COMPUTER_ID
): Promise<void> {
  const keys = sessionKeys.forComputer(computerId);
  await Promise.all([
    queryClient.invalidateQueries(
      { queryKey: keys.rootLabelsRoot(scope.workspaceId, scope.sessionId) },
      { cancelRefetch: false }
    ),
    invalidateWorkspaceSessionCatalog(queryClient, scope.workspaceId, computerId),
  ]);
}
