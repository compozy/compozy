import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
import { infiniteQueryOptions, queryOptions, type QueryClient } from "@tanstack/react-query";
import {
  isRemoteComputerId,
  LOCAL_COMPUTER_ID,
  queryKeyComputerId,
  type ComputerId,
} from "@/lib/computer-scope";

import {
  fetchSessionLabelCatalog,
  fetchSessionRootLabels,
  isSessionLabelUnsupportedError,
  SessionLabelApiError,
  type SessionRootLabelsScope,
} from "../adapters/session-labels-api";
import { sessionKeys } from "./query-keys";
import { patchCatalogRows } from "./session-catalog-patch";
import { REMOTE_SESSION_REFETCH_MS } from "./session-catalog-options";
import type { SessionPayload } from "../types";
import type {
  SessionLabelCatalogResponse,
  SessionLabelPayload,
  SessionRootLabelsResponse,
} from "./session-labels-types";
import {
  cancelCatalogReads,
  invalidateWorkspaceSessionCatalog,
} from "./session-query-invalidation";
import { queryKeyHasScope } from "./session-query-policy";
import { remoteCatalogRefetchInterval } from "./session-remote-catalog-live";

const MAX_VERIFIED_ARCHIVE_PAGES = 500;
const DEFAULT_VERIFIED_ARCHIVE_PAGE_LIMIT = 100;

export interface VerifiedArchivedLabelsSnapshot {
  revision: string;
  labels: SessionLabelPayload[];
}

export interface FetchVerifiedArchivedLabelsOptions {
  profile?: string;
  computerId?: ComputerId;
  /** When supplied, every archived page must match this exact active catalog revision. */
  expectedRevision?: string;
  limit?: number;
}

/**
 * Walks every archived-label page for one `(computer, profile)` owner and confirms that all pages
 * satisfy the archived pagination contract (`_dx.md:26`) at one consistent catalog revision
 * (`_spec.md` §Combined reads #7). Fails closed on missing `page.has_more`, non-archived entries,
 * revision drift, missing cursors, or repeated cursors.
 */
export async function fetchVerifiedArchivedLabels(
  options: FetchVerifiedArchivedLabelsOptions = {},
  signal?: AbortSignal
): Promise<VerifiedArchivedLabelsSnapshot> {
  const normalizedProfile = options.profile?.trim() || undefined;
  const computerId = options.computerId ?? LOCAL_COMPUTER_ID;
  const expectedRevision = options.expectedRevision?.trim() || undefined;
  const limit = Math.min(
    100,
    Math.max(1, Math.trunc(options.limit ?? DEFAULT_VERIFIED_ARCHIVE_PAGE_LIMIT))
  );

  const labels: SessionLabelPayload[] = [];
  const seenIds = new Set<string>();
  const seenCursors = new Set<string>();
  let confirmedRevision: string | null = expectedRevision ?? null;
  let cursor: string | undefined;

  for (let pageIndex = 0; pageIndex < MAX_VERIFIED_ARCHIVE_PAGES; pageIndex += 1) {
    const page = await fetchSessionLabelCatalog(
      {
        ...(normalizedProfile ? { profile: normalizedProfile } : {}),
        archived: true,
        limit,
        ...(cursor ? { cursor } : {}),
      },
      signal,
      computerId
    );
    const pageRevision = page.revision?.trim() ?? "";
    if (!pageRevision) {
      throw new SessionLabelApiError(
        m.session_list_archived_label_catalog_response_omitted_revision(
          {},
          { locale: getLocale() }
        ),
        502,
        undefined,
        { code: "session_labels_unavailable" }
      );
    }
    if (!page.page || typeof page.page.has_more !== "boolean" || !Array.isArray(page.labels)) {
      throw new SessionLabelApiError(
        m.session_list_archived_label_catalog_response_omitted_paging_metadata(
          {},
          { locale: getLocale() }
        ),
        502,
        undefined,
        { code: "session_labels_unavailable" }
      );
    }
    if (confirmedRevision === null) {
      confirmedRevision = pageRevision;
    } else if (pageRevision !== confirmedRevision) {
      throw new SessionLabelApiError(
        m.session_list_label_catalog_changed_while_verifying_archived_labels(
          {},
          { locale: getLocale() }
        ),
        409,
        undefined,
        { code: "session_label_stale", currentRevision: pageRevision }
      );
    }

    for (const label of page.labels) {
      if (label.archived !== true) {
        throw new SessionLabelApiError(
          m.session_list_archived_label_catalog_response_contained_non_archived_entries(
            {},
            { locale: getLocale() }
          ),
          502,
          undefined,
          { code: "session_labels_unavailable" }
        );
      }
      if (!seenIds.has(label.id)) {
        seenIds.add(label.id);
        labels.push(label);
      }
    }

    if (!page.page.has_more) {
      return { revision: confirmedRevision, labels };
    }

    const nextCursor = page.page.next_cursor?.trim() ?? "";
    if (!nextCursor || seenCursors.has(nextCursor)) {
      throw new SessionLabelApiError(
        m.session_list_archived_label_catalog_pagination_did_not_advance(
          {},
          { locale: getLocale() }
        ),
        502,
        undefined,
        { code: "session_labels_unavailable" }
      );
    }
    seenCursors.add(nextCursor);
    cursor = nextCursor;
  }

  throw new SessionLabelApiError(
    m.session_list_archived_label_catalog_exceeded_verification_page_limit(
      {},
      { locale: getLocale() }
    ),
    502,
    undefined,
    { code: "session_labels_unavailable" }
  );
}

export function isRemoteLabelCatalogKey(key: readonly unknown[]): boolean {
  const computerId = queryKeyComputerId(key);
  return (
    computerId !== null &&
    isRemoteComputerId(computerId) &&
    queryKeyHasScope(key, sessionKeys.forComputer(computerId).labelCatalogs())
  );
}

export function isRemoteLabelCatalogPaused(error: unknown): boolean {
  return (
    isSessionLabelUnsupportedError(error) ||
    (error instanceof SessionLabelApiError && error.code === "computer_not_found")
  );
}

function remoteLabelCatalogInterval(computerId: ComputerId) {
  const interval = remoteCatalogRefetchInterval(computerId, REMOTE_SESSION_REFETCH_MS);
  return (query: Parameters<typeof interval>[0] & { state: { error: Error | null } }) =>
    isRemoteLabelCatalogPaused(query.state.error) ? false : interval(query);
}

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
    refetchInterval: remote ? remoteLabelCatalogInterval(computerId) : undefined,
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
    refetchInterval: remote ? remoteLabelCatalogInterval(computerId) : undefined,
    refetchOnWindowFocus: false,
    retry: false,
  });
}

/**
 * Complete paginated archived-label verification query bound to a specific active catalog revision.
 * Because the query key includes `catalogRevision`, a verified snapshot stays fresh for that
 * revision without periodic polling and automatically re-runs when the revision advances or is
 * explicitly invalidated.
 */
export function sessionVerifiedArchivedLabelsOptions(
  profile: string | undefined,
  computerId: ComputerId = LOCAL_COMPUTER_ID,
  catalogRevision = "",
  limit = DEFAULT_VERIFIED_ARCHIVE_PAGE_LIMIT
) {
  const normalizedProfile = profile?.trim() ?? "";
  const normalizedRevision = catalogRevision.trim();
  const keys = sessionKeys.forComputer(computerId);
  return queryOptions({
    queryKey: [
      ...keys.labelCatalog(normalizedProfile, true),
      "verified",
      normalizedRevision,
      limit,
    ] as const,
    queryFn: ({ signal }) =>
      fetchVerifiedArchivedLabels(
        {
          profile: normalizedProfile || undefined,
          computerId,
          expectedRevision: normalizedRevision || undefined,
          limit,
        },
        signal
      ),
    staleTime: Number.POSITIVE_INFINITY,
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

function isStaleLabeledListQuery(
  queryClient: QueryClient,
  keys: ReturnType<typeof sessionKeys.forComputer>,
  queryKey: readonly unknown[],
  editedProfile: string
): boolean {
  for (const part of queryKey) {
    if (!part || typeof part !== "object" || Array.isArray(part)) continue;
    const rev = Reflect.get(part, "label_catalog_revision");
    if (typeof rev !== "string" || rev.length === 0) continue;
    const rawProfile = Reflect.get(part, "profile");
    const queryProfile = typeof rawProfile === "string" ? rawProfile.trim() : "";
    if (editedProfile && queryProfile !== editedProfile) return false;
    const lookupProfile = editedProfile || queryProfile;
    if (!lookupProfile) return false;
    const cached = queryClient.getQueryData<SessionLabelCatalogResponse>(
      keys.labelCatalog(lookupProfile, false)
    );
    return (
      typeof cached?.revision === "string" && cached.revision.length > 0 && rev !== cached.revision
    );
  }
  return false;
}

/** Invalidates catalog definitions and affected session lists after a catalog edit. */
export async function invalidateSessionLabelCatalog(
  queryClient: QueryClient,
  profile: string | undefined,
  computerId: ComputerId = LOCAL_COMPUTER_ID
): Promise<void> {
  const keys = sessionKeys.forComputer(computerId);
  const normalizedProfile = profile?.trim() ?? "";
  const catalogPrefix = normalizedProfile
    ? keys.labelCatalogForProfile(normalizedProfile)
    : keys.labelCatalogs();
  // Refresh the catalog before invalidating lists so active list queries pinned to the superseded
  // catalog revision are marked stale without triggering a 409 revision-conflict storm.
  await Promise.all([
    queryClient.invalidateQueries({
      queryKey: catalogPrefix,
      predicate: query => !query.queryKey.includes("verified"),
    }),
    queryClient.invalidateQueries(
      {
        queryKey: catalogPrefix,
        predicate: query => query.queryKey.includes("verified"),
        refetchType: "none",
      },
      { cancelRefetch: false }
    ),
  ]);
  await Promise.all([
    queryClient.invalidateQueries(
      {
        queryKey: keys.lists(),
        predicate: query =>
          !isStaleLabeledListQuery(queryClient, keys, query.queryKey, normalizedProfile),
      },
      { cancelRefetch: false }
    ),
    queryClient.invalidateQueries(
      {
        queryKey: keys.lists(),
        predicate: query =>
          isStaleLabeledListQuery(queryClient, keys, query.queryKey, normalizedProfile),
        refetchType: "none",
      },
      { cancelRefetch: false }
    ),
  ]);
}

/**
 * The answer names only the IDs of the labels. When the cached catalog does not have one of them,
 * only the reread changes the row.
 */
function withRootLabels(
  queryClient: QueryClient,
  computerId: ComputerId,
  row: SessionPayload,
  { root_id, revision, label_ids }: SessionRootLabelsResponse
): SessionPayload {
  // Only a read with labels has the root of the row.
  if (row.label_root_id !== root_id) return row;
  const catalog = queryClient.getQueryData<SessionLabelCatalogResponse>(
    sessionKeys.forComputer(computerId).labelCatalog(row.profile_name, false)
  );
  const known = new Map(
    [...(catalog?.labels ?? []), ...(row.session_labels ?? [])].map(label => [label.id, label])
  );
  const ids = new Set(label_ids);
  const labels = [...known.values()].filter(({ id }) => ids.has(id));
  if (labels.length !== ids.size) return row;
  return { ...row, session_labels: labels, label_revision: revision };
}

/**
 * Puts the answer of a root label edit in the label reads and on the rows, then rereads the
 * workspace and aggregate lists. It does not wait for the lists, so the next edit does not wait either.
 */
export async function settleSessionRootLabels(
  queryClient: QueryClient,
  scope: SessionRootLabelsScope,
  computerId: ComputerId,
  confirmed: SessionRootLabelsResponse
): Promise<void> {
  const reads = {
    queryKey: sessionKeys
      .forComputer(computerId)
      .rootLabelsRoot(scope.workspaceId, scope.sessionId),
  };
  await queryClient.cancelQueries(reads);
  queryClient.setQueriesData(reads, confirmed);
  void queryClient.invalidateQueries(reads);
  await cancelCatalogReads(queryClient, scope.workspaceId, computerId);
  patchCatalogRows(queryClient, computerId, row =>
    withRootLabels(queryClient, computerId, row, confirmed)
  );
  void invalidateWorkspaceSessionCatalog(queryClient, scope.workspaceId, computerId);
}
