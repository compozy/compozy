import { infiniteQueryOptions, queryOptions } from "@tanstack/react-query";
import { isRemoteComputerId, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import { fetchSessionCatalogPage, fetchSessionFacets } from "../adapters/session-catalog-api";
import { fetchSessionFolders, type SessionLayoutScope } from "../adapters/session-folders-api";
import { fetchWorkspaceLayout } from "../adapters/workspace-layout-api";
import type { SessionCatalogPageResponse, SessionListFilters, SessionPayload } from "../types";
import { sessionKeys } from "./query-keys";
import { shareCatalogData } from "./session-catalog-sharing";
import { normalizeSessionListFilters } from "./session-list-query";
import { remoteCatalogRefetchInterval } from "./session-remote-catalog-live";
import { withSessionsComputer } from "./session-row-ref";

export type OwnedCatalogPage = Omit<SessionCatalogPageResponse, "sessions"> & {
  sessions: SessionPayload[];
};

/** Find a row in either a cursor-addressed page or a mounted infinite query. */
export function sessionFromCatalogPages(
  data: unknown,
  sessionId: string
): SessionPayload | undefined {
  const catalog = data as (Partial<OwnedCatalogPage> & { pages?: OwnedCatalogPage[] }) | undefined;
  if (Array.isArray(catalog?.pages)) {
    for (const page of catalog.pages) {
      const row = sessionFromCatalogPage(page, sessionId);
      if (row) return row;
    }
  }
  return sessionFromCatalogPage(catalog, sessionId);
}

function sessionFromCatalogPage(page: Partial<OwnedCatalogPage> | undefined, id: string) {
  return page?.sessions?.find(row => row.id === id) ?? page?.ancestors?.find(row => row.id === id);
}

/** Refresh interval for remote reads that no live stream covers (Q-C). */
export const REMOTE_SESSION_REFETCH_MS = 15_000;

/** The poll of remote facets and pages: it runs only while the stream of the computer is not live. */
const remoteSessionRefetchInterval = (computerId: ComputerId) =>
  remoteCatalogRefetchInterval(computerId, REMOTE_SESSION_REFETCH_MS);

export function sessionCatalogOptions(
  filters: SessionListFilters = {},
  computerId: ComputerId = LOCAL_COMPUTER_ID
) {
  const normalized = normalizeSessionListFilters({
    ...filters,
    skip_total: filters.skip_total ?? true,
  });
  const remote = isRemoteComputerId(computerId);
  const keys = sessionKeys.forComputer(computerId);
  return infiniteQueryOptions({
    queryKey: keys.catalogPage(normalized),
    queryFn: async ({ pageParam, signal }): Promise<OwnedCatalogPage> => {
      const request = pageParam ? { ...normalized, cursor: pageParam } : normalized;
      const page = remote
        ? await fetchSessionCatalogPage(request, signal, computerId)
        : await fetchSessionCatalogPage(request, signal);
      return remote ? catalogPageForComputer(page, computerId) : page;
    },
    initialPageParam: undefined as string | undefined,
    getNextPageParam: page =>
      page.page.has_more && page.page.next_cursor ? page.page.next_cursor : undefined,
    structuralSharing: shareCatalogData,
    staleTime: 5_000,
    ...(remote ? { refetchInterval: remoteSessionRefetchInterval(computerId) } : {}),
    refetchOnWindowFocus: false,
    retry: false,
  });
}

/** Single-page session catalog query used by multi-computer fan-out (`useQueries`). */
export function sessionCatalogFirstPageOptions(
  filters: SessionListFilters = {},
  computerId: ComputerId = LOCAL_COMPUTER_ID
) {
  return sessionCatalogPageQueryOptions(filters, undefined, computerId);
}

/**
 * One cursor-addressed session catalog page query for multi-computer pagination (`useQueries`).
 * Keyed under `keys.catalogPage(normalized)` so workspace invalidations refresh every loaded page,
 * and polls a remote daemon every 15s while its catalog stream is not live (`Q-C`).
 */
export function sessionCatalogPageQueryOptions(
  filters: SessionListFilters = {},
  cursor?: string,
  computerId: ComputerId = LOCAL_COMPUTER_ID
) {
  const normalized = normalizeSessionListFilters({
    ...filters,
    skip_total: filters.skip_total ?? true,
  });
  const remote = isRemoteComputerId(computerId);
  const keys = sessionKeys.forComputer(computerId);
  const pageTag = cursor ? `cursor:${cursor}` : "first-page";
  return queryOptions({
    queryKey: [...keys.catalogPage(normalized), pageTag] as const,
    queryFn: async ({ signal }): Promise<OwnedCatalogPage> => {
      const request = cursor ? { ...normalized, cursor } : normalized;
      const page = remote
        ? await fetchSessionCatalogPage(request, signal, computerId)
        : await fetchSessionCatalogPage(request, signal);
      return remote ? catalogPageForComputer(page, computerId) : page;
    },
    structuralSharing: shareCatalogData,
    staleTime: 5_000,
    ...(remote ? { refetchInterval: remoteSessionRefetchInterval(computerId) } : {}),
    refetchOnWindowFocus: false,
    retry: false,
  });
}

/** A page of another computer, with its owner on each row. */
export function catalogPageForComputer(
  page: OwnedCatalogPage,
  computerId: ComputerId
): OwnedCatalogPage {
  return {
    ...page,
    sessions: withSessionsComputer(page.sessions, computerId),
    ...(page.ancestors && { ancestors: withSessionsComputer(page.ancestors, computerId) }),
  };
}

export function sessionLaunchPreviewOptions(filters: SessionListFilters) {
  const normalized = normalizeSessionListFilters({ ...filters, skip_total: true });
  return queryOptions({
    queryKey: sessionKeys.launchPreview(normalized),
    queryFn: ({ signal }) => fetchSessionCatalogPage(normalized, signal),
    staleTime: 5_000,
    refetchOnWindowFocus: false,
    retry: false,
  });
}

/**
 * Population counts for one scope. Row-only parameters are stripped from the request and key.
 * `include_labels` only projects labels onto rows: facets carry no rows, and the daemon counts the
 * same population without it. Keeping it would split one scope into two facets reads per wake.
 */
export function sessionFacetsOptions(
  filters: SessionListFilters = {},
  computerId: ComputerId = LOCAL_COMPUTER_ID
) {
  const {
    q: _search,
    badge: _badge,
    attention: _attention,
    limit: _limit,
    skip_total: _skip,
    sort: _sort,
    include_health: _health,
    include_ancestors: _ancestors,
    ancestor_scope: _ancestorScope,
    search_fields: _fields,
    board_column: _column,
    folder: _folder,
    label_sort_group: _labelSortGroup,
    label_sort_order: _labelSortOrder,
    label_bucket: _labelBucket,
    include_labels: _includeLabels,
    ...scope
  } = normalizeSessionListFilters(filters);
  const remote = isRemoteComputerId(computerId);
  const keys = sessionKeys.forComputer(computerId);
  return queryOptions({
    queryKey: [...keys.workspaceLists(scope.workspace_id ?? ""), "facets", scope],
    queryFn: ({ signal }) =>
      remote ? fetchSessionFacets(scope, signal, computerId) : fetchSessionFacets(scope, signal),
    staleTime: 5_000,
    ...(remote ? { refetchInterval: remoteSessionRefetchInterval(computerId) } : {}),
    refetchOnWindowFocus: false,
    retry: false,
  });
}

/** Cards per board column page (`_spec.md` §Assumptions: page size 50). */
export const SESSION_BOARD_PAGE_SIZE = 50;
export const SESSION_BOARD_STALE_MS = 5_000;

/** Visible board surfaces re-read on this interval; TanStack pauses it while the document is hidden. */
export const SESSION_BOARD_REFETCH_MS = 60_000;

/**
 * One board column (or the Archive bar): the catalog filtered by the daemon's
 * `board_column` before pagination. "Load more" accumulates pages without a
 * `maxPages` cap. The key sits under the workspace list family, so the catalog
 * stream's wake re-reads it like every other catalog read.
 */
export function sessionBoardPageOptions(
  filters: SessionListFilters,
  computerId: ComputerId = LOCAL_COMPUTER_ID
) {
  const normalized = normalizeSessionListFilters({ ...filters, limit: SESSION_BOARD_PAGE_SIZE });
  const remote = isRemoteComputerId(computerId);
  const keys = sessionKeys.forComputer(computerId);
  return infiniteQueryOptions({
    queryKey: [...keys.workspaceLists(normalized.workspace_id ?? ""), "board", normalized] as const,
    queryFn: async ({ pageParam, signal }): Promise<OwnedCatalogPage> => {
      const page = remote
        ? await fetchSessionCatalogPage({ ...normalized, cursor: pageParam }, signal, computerId)
        : await fetchSessionCatalogPage({ ...normalized, cursor: pageParam }, signal);
      return remote ? { ...page, sessions: withSessionsComputer(page.sessions, computerId) } : page;
    },
    initialPageParam: undefined as string | undefined,
    getNextPageParam: page =>
      page.page.has_more && page.page.next_cursor ? page.page.next_cursor : undefined,
    structuralSharing: shareCatalogData,
    staleTime: SESSION_BOARD_STALE_MS,
    refetchInterval: remote ? remoteSessionRefetchInterval(computerId) : SESSION_BOARD_REFETCH_MS,
    refetchOnWindowFocus: false,
    retry: false,
  });
}

/** A board column or Archive bar read (`sessionBoardPageOptions`), in any scope or computer. */
export function isSessionBoardQueryKey(queryKey: readonly unknown[]): boolean {
  return (
    queryKey.length >= 6 &&
    queryKey[0] === "computer" &&
    typeof queryKey[1] === "string" &&
    queryKey[2] === "sessions" &&
    queryKey[3] === "list" &&
    queryKey[5] === "board"
  );
}

/** One profile's folders in one workspace, in the operator's manual order. */
export function sessionFoldersOptions(
  scope: SessionLayoutScope,
  computerId: ComputerId = LOCAL_COMPUTER_ID
) {
  const remote = isRemoteComputerId(computerId);
  const keys = sessionKeys.forComputer(computerId);
  return queryOptions({
    queryKey: keys.folders(scope.workspaceId, scope.profile ?? ""),
    queryFn: ({ signal }) =>
      remote ? fetchSessionFolders(scope, signal, computerId) : fetchSessionFolders(scope, signal),
    staleTime: 5_000,
    refetchOnWindowFocus: false,
    retry: false,
  });
}

/** One profile's project folders and placements; empty `profile` resolves the daemon default. */
export function workspaceLayoutOptions(
  profile: string,
  computerId: ComputerId = LOCAL_COMPUTER_ID
) {
  const remote = isRemoteComputerId(computerId);
  const keys = sessionKeys.forComputer(computerId);
  return queryOptions({
    queryKey: keys.workspaceLayout(profile),
    queryFn: ({ signal }) =>
      remote
        ? fetchWorkspaceLayout(profile.trim() || undefined, signal, computerId)
        : fetchWorkspaceLayout(profile.trim() || undefined, signal),
    staleTime: 5_000,
    refetchOnWindowFocus: false,
    retry: false,
  });
}
