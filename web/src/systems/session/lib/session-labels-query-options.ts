import { infiniteQueryOptions, queryOptions, type QueryClient } from "@tanstack/react-query";
import { isRemoteComputerId, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";

import {
  fetchSessionLabelCatalog,
  fetchSessionRootLabels,
  SessionLabelApiError,
  type SessionRootLabelsScope,
} from "../adapters/session-labels-api";
import { sessionKeys } from "./query-keys";
import { REMOTE_SESSION_REFETCH_MS } from "./session-catalog-options";
import type { SessionLabelPayload, SessionLabelSourceCatalog } from "./session-labels-types";
import { invalidateWorkspaceSessionCatalog } from "./session-query-invalidation";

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
 * belong to a single consistent catalog revision (`_spec.md` §Combined reads #7).
 * Fails closed on revision drift, missing cursors, or repeated cursors so callers never mistake a
 * partial or stale archive read for confirmed absence.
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
        "Archived label catalog response omitted revision.",
        502,
        undefined,
        { code: "session_labels_unavailable" }
      );
    }
    if (confirmedRevision === null) {
      confirmedRevision = pageRevision;
    } else if (pageRevision !== confirmedRevision) {
      throw new SessionLabelApiError(
        "Label catalog changed while verifying archived labels.",
        409,
        undefined,
        { code: "session_label_stale", currentRevision: pageRevision }
      );
    }

    for (const label of page.labels) {
      if (label.archived && !seenIds.has(label.id)) {
        seenIds.add(label.id);
        labels.push(label);
      }
    }

    if (!page.page?.has_more) {
      return { revision: confirmedRevision, labels };
    }

    const nextCursor = page.page.next_cursor?.trim() ?? "";
    if (!nextCursor || seenCursors.has(nextCursor)) {
      throw new SessionLabelApiError(
        "Archived label catalog pagination did not advance.",
        502,
        undefined,
        { code: "session_labels_unavailable" }
      );
    }
    seenCursors.add(nextCursor);
    cursor = nextCursor;
  }

  throw new SessionLabelApiError(
    "Archived label catalog exceeded verification page limit.",
    502,
    undefined,
    { code: "session_labels_unavailable" }
  );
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

/**
 * Complete paginated archived-label verification query bound to a specific active catalog revision.
 * Advancing `catalogRevision` changes the query key so stale archived pages are never reused.
 */
export function sessionVerifiedArchivedLabelsOptions(
  profile: string | undefined,
  computerId: ComputerId = LOCAL_COMPUTER_ID,
  catalogRevision = "",
  limit = DEFAULT_VERIFIED_ARCHIVE_PAGE_LIMIT
) {
  const normalizedProfile = profile?.trim() ?? "";
  const normalizedRevision = catalogRevision.trim();
  const remote = isRemoteComputerId(computerId);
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
    staleTime: 10_000,
    ...(remote ? { refetchInterval: REMOTE_SESSION_REFETCH_MS } : {}),
    refetchOnWindowFocus: false,
    retry: false,
  });
}

/**
 * Imperative preflight helper for board menu/drag confirmation paths: verifies the owner's full
 * paginated archived catalog at `source.revision` (reusing TanStack Query cache when valid) and
 * returns an enriched `SessionLabelSourceCatalog` ready for `planBoardLabelDrop`.
 */
export async function verifyOwnerArchivedCatalog(
  queryClient: QueryClient,
  source: SessionLabelSourceCatalog
): Promise<SessionLabelSourceCatalog> {
  if (source.status !== "ok" || !source.revision) {
    return {
      ...source,
      archivedLabels: undefined,
      archivedLabelsRevision: undefined,
      archivedLabelsStatus: "error",
    };
  }
  try {
    const snapshot = await queryClient.fetchQuery(
      sessionVerifiedArchivedLabelsOptions(
        source.profileId || undefined,
        source.computerId,
        source.revision
      )
    );
    if (snapshot.revision !== source.revision) {
      return {
        ...source,
        archivedLabels: undefined,
        archivedLabelsRevision: undefined,
        archivedLabelsStatus: "error",
      };
    }
    return {
      ...source,
      archivedLabels: snapshot.labels,
      archivedLabelsRevision: snapshot.revision,
      archivedLabelsStatus: "verified",
    };
  } catch (err) {
    if (err instanceof SessionLabelApiError && err.labelCode === "session_label_stale") {
      void invalidateSessionLabelCatalog(
        queryClient,
        source.profileId || undefined,
        source.computerId
      );
    }
    return {
      ...source,
      archivedLabels: undefined,
      archivedLabelsRevision: undefined,
      archivedLabelsStatus: "error",
    };
  }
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
