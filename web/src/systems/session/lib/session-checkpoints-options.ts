import { infiniteQueryOptions, queryOptions } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";

import {
  listSessionCheckpoints,
  previewSessionRewind,
} from "../adapters/session-rewind-api";
import { sessionKeys } from "./query-keys";

export const DEFAULT_CHECKPOINTS_PAGE_LIMIT = 50;
export const DEFAULT_PREVIEW_FILES_LIMIT = 200;

export function sessionCheckpointsOptions(
  workspaceId: string,
  sessionId: string,
  options: {
    query?: string;
    limit?: number;
    profile?: string;
    computerId?: ComputerId;
    enabled?: boolean;
  } = {}
) {
  const query = options.query?.trim() ?? "";
  const limit = options.limit ?? DEFAULT_CHECKPOINTS_PAGE_LIMIT;
  const computerId = options.computerId;
  return infiniteQueryOptions({
    queryKey: sessionKeys.forComputer(computerId).checkpoints(workspaceId, sessionId, query, limit),
    queryFn: ({ pageParam, signal }) =>
      listSessionCheckpoints(
        workspaceId,
        sessionId,
        {
          ...(query ? { q: query } : {}),
          limit,
          ...(pageParam ? { cursor: pageParam } : {}),
          ...(options.profile ? { profile: options.profile } : {}),
        },
        signal,
        computerId
      ),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: lastPage =>
      lastPage.next_cursor.trim() !== "" ? lastPage.next_cursor : undefined,
    staleTime: 0,
    retry: false,
    enabled: Boolean(workspaceId && sessionId) && (options.enabled ?? true),
  });
}

export function sessionRewindPreviewOptions(
  workspaceId: string,
  sessionId: string,
  messageId: string,
  options: {
    filesLimit?: number;
    profile?: string;
    computerId?: ComputerId;
    enabled?: boolean;
  } = {}
) {
  const computerId = options.computerId;
  const filesLimit = options.filesLimit ?? DEFAULT_PREVIEW_FILES_LIMIT;
  return queryOptions({
    queryKey: sessionKeys.forComputer(computerId).rewindPreview(workspaceId, sessionId, messageId),
    queryFn: ({ signal }) =>
      previewSessionRewind(
        workspaceId,
        sessionId,
        { message_id: messageId, files_limit: filesLimit },
        signal,
        computerId,
        options.profile
      ),
    staleTime: 0,
    gcTime: 0,
    retry: false,
    enabled: Boolean(workspaceId && sessionId && messageId) && (options.enabled ?? true),
  });
}
