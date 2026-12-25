import {
  infiniteQueryOptions,
  type Query,
  type QueryClient,
  type QueryKey,
} from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";

import { fetchToolArtifactPage } from "../adapters/tool-artifact-api";
import { sessionKeys } from "./query-keys";
import { SESSION_HEAVY_CACHE_POLICY } from "./session-query-policy";

const TOOL_ARTIFACT_PAGE_BYTES = 64 * 1_024;

/**
 * Maximum inactive transcript queries (regular + inherited) retained across switched sessions.
 * Keeps instant warm returns for the most recently visited sessions while capping renderer memory
 * during long multi-session runs (`#2295`).
 */
export const MAX_INACTIVE_TRANSCRIPT_CACHES = 12;

/** Maximum inactive tool-artifact payload queries retained across switched sessions. */
export const MAX_INACTIVE_ARTIFACT_CACHES = 8;

function sameQueryKey(left: QueryKey, right: QueryKey): boolean {
  if (left.length !== right.length) return false;
  for (let index = left.length - 1; index >= 0; index--) {
    if (left[index] !== right[index]) return false;
  }
  return true;
}

function isSessionTranscriptQuery(queryKey: QueryKey): boolean {
  const tail = queryKey.at(-1);
  if (tail !== "transcript" && tail !== "inherited-transcript") return false;
  // Local keys start with ["sessions", ...]; remote keys with ["computer", id, "sessions", ...].
  return queryKey[0] === "sessions" || (queryKey[0] === "computer" && queryKey[2] === "sessions");
}

function isToolArtifactQuery(queryKey: QueryKey): boolean {
  const index = queryKey[0] === "computer" ? 2 : 0;
  return (
    queryKey[index] === "sessions" &&
    queryKey[index + 1] === "workspace" &&
    queryKey[index + 3] === "tool-artifact"
  );
}

function pruneInactiveQueries(
  queryClient: QueryClient | undefined,
  predicate: (queryKey: QueryKey) => boolean,
  limit: number,
  excludeKey?: QueryKey
): number {
  if (!queryClient) return 0;
  const candidates: Query[] = queryClient
    .getQueryCache()
    .findAll({
      type: "inactive",
      predicate: query =>
        query.getObserversCount() === 0 &&
        query.state.fetchStatus !== "fetching" &&
        predicate(query.queryKey) &&
        (!excludeKey || !sameQueryKey(query.queryKey, excludeKey)),
    })
    .sort((left, right) => right.state.dataUpdatedAt - left.state.dataUpdatedAt);
  if (candidates.length <= limit) return 0;
  let removed = 0;
  for (const query of candidates.slice(limit)) {
    queryClient.removeQueries({ queryKey: query.queryKey, exact: true });
    removed += 1;
  }
  return removed;
}

/** Evicts the oldest inactive transcript caches beyond `MAX_INACTIVE_TRANSCRIPT_CACHES`. */
export function pruneInactiveSessionTranscripts(
  queryClient: QueryClient | undefined,
  excludeKey?: QueryKey
): number {
  return pruneInactiveQueries(
    queryClient,
    isSessionTranscriptQuery,
    MAX_INACTIVE_TRANSCRIPT_CACHES,
    excludeKey
  );
}

/** Evicts the oldest inactive tool-artifact caches beyond `MAX_INACTIVE_ARTIFACT_CACHES`. */
export function pruneInactiveToolArtifacts(
  queryClient: QueryClient | undefined,
  excludeKey?: QueryKey
): number {
  return pruneInactiveQueries(
    queryClient,
    isToolArtifactQuery,
    MAX_INACTIVE_ARTIFACT_CACHES,
    excludeKey
  );
}

export function sessionToolArtifactOptions(
  workspace: string,
  artifactURI: string,
  enabled: boolean,
  computerId?: ComputerId
) {
  const queryKey = sessionKeys.forComputer(computerId).toolArtifact(workspace, artifactURI);
  return infiniteQueryOptions({
    queryKey,
    queryFn: async ({ client, pageParam, signal }) => {
      const page = await fetchToolArtifactPage(
        workspace,
        artifactURI,
        pageParam,
        TOOL_ARTIFACT_PAGE_BYTES,
        signal,
        computerId
      );
      if (pageParam === 0) pruneInactiveToolArtifacts(client, queryKey);
      return page;
    },
    initialPageParam: 0,
    getNextPageParam: lastPage => (lastPage.eof ? undefined : lastPage.next_offset),
    staleTime: Number.POSITIVE_INFINITY,
    ...SESSION_HEAVY_CACHE_POLICY,
    enabled: enabled && !!workspace && !!artifactURI,
    retry: false,
  });
}
