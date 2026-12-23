import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/files";
import {
  apiClient,
  apiClientFor,
  apiErrorCode,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
} from "@/lib/api-client";
import type { OperationResponse } from "@/lib/api-contract";
import type { ComputerId } from "@/lib/computer-scope";
import { apiErrorDetails, remoteRejectionMessage } from "@/lib/remote-error-copy";

export type FileEntriesResponse = OperationResponse<"listSessionFileEntries", 200>;
export type FileEntry = FileEntriesResponse["entries"][number];
export type FileContentResponse = OperationResponse<"readSessionFileContent", 200>;
/** A page URL for one HTML file; anyone who holds it can load the page until it expires. */
export type FilePreviewGrant = OperationResponse<"createFilePreview", 200>["preview"];
export type FileRootPayload = FileEntriesResponse["root"];
export type FileFindResponse = OperationResponse<"findSessionFiles", 200>;
export type FileFindMatch = FileFindResponse["results"][number];
export type FileSearchResponse = OperationResponse<"searchSessionFileContents", 200>;
export type FileSearchFile = FileSearchResponse["files"][number];
export type FileSearchMatch = FileSearchFile["matches"][number];

/** Content search request; `include`/`exclude` are root-relative globs (at most ten each). */
export interface FileSearchParams {
  pattern: string;
  regex: boolean;
  caseSensitive: boolean;
  wholeWord: boolean;
  include: string[];
  exclude: string[];
}

/**
 * Which root a read names. A session's root is its bound worktree, else its project checkout
 * (resolved by the daemon); a workspace root names the checkout or one of its worktrees.
 */
export type FilesRootRef =
  | { kind: "session"; workspaceId: string; sessionId: string; computerId?: ComputerId }
  | { kind: "workspace"; workspaceId: string; worktreeId?: string; computerId?: ComputerId };

/** A failed files read with the daemon's deterministic error code (`file_not_found`, …). */
export class FilesApiError extends Error {
  constructor(
    message: string,
    readonly status: number,
    readonly code: string | null,
    readonly details?: Readonly<Record<string, string>>
  ) {
    super(message);
    this.name = "FilesApiError";
  }
}

export function filesErrorCode(error: unknown): string | null {
  return error instanceof FilesApiError ? error.code : null;
}

function throwFilesError(response: Response, error: unknown, fallback: string): never {
  const code = apiErrorCode(error) ?? null;
  const details = apiErrorDetails(error);
  const message = remoteRejectionMessage(
    code,
    defaultApiErrorMessage(fallback, response, error),
    details,
    getLocale()
  );
  throw new FilesApiError(message, response.status, code, details);
}

/** Lists one directory level of the root; `path` is `""` for the root itself. */
export async function listFileEntries(
  root: FilesRootRef,
  path: string,
  options: { showIgnored: boolean; fresh?: boolean },
  signal?: AbortSignal
): Promise<FileEntriesResponse> {
  const fallback = m.files_couldnt_list_files({}, { locale: getLocale() });
  const query = { ...(path ? { path } : {}), show_ignored: options.showIgnored };
  // A refresh skips the daemon's short-lived status snapshot; expansions reuse it.
  const headers = options.fresh ? { "Cache-Control": "no-cache" } : undefined;
  const client = apiClientFor(root.computerId);
  const result =
    root.kind === "session"
      ? await client.GET("/api/workspaces/{workspace_id}/sessions/{session_id}/files/entries", {
          params: {
            path: { workspace_id: root.workspaceId, session_id: root.sessionId },
            // A session owned by another profile still resolves, as the transcript read does.
            query: { ...query, all_profiles: true },
          },
          headers,
          signal,
        })
      : await client.GET("/api/workspaces/{workspace_id}/files/entries", {
          params: {
            path: { workspace_id: root.workspaceId },
            query: { ...query, ...(root.worktreeId ? { worktree_id: root.worktreeId } : {}) },
          },
          headers,
          signal,
        });
  if (apiRequestFailed(result.response, result.error)) {
    throwFilesError(result.response, result.error, fallback);
  }
  return requireResponseData(result.data, result.response, fallback);
}

/**
 * Reads one file. `reveal` is sent only after the operator chose **Show contents** on a
 * sensitive file; it is never persisted (Business Rule 11).
 */
export async function readFileContent(
  root: FilesRootRef,
  path: string,
  options: { reveal: boolean },
  signal?: AbortSignal
): Promise<FileContentResponse> {
  const fallback = m.files_couldnt_read_this_file({}, { locale: getLocale() });
  const query = { path, ...(options.reveal ? { reveal: true } : {}) };
  const client = apiClientFor(root.computerId);
  const result =
    root.kind === "session"
      ? await client.GET("/api/workspaces/{workspace_id}/sessions/{session_id}/files/content", {
          params: {
            path: { workspace_id: root.workspaceId, session_id: root.sessionId },
            query: { ...query, all_profiles: true },
          },
          signal,
        })
      : await client.GET("/api/workspaces/{workspace_id}/files/content", {
          params: {
            path: { workspace_id: root.workspaceId },
            query: { ...query, ...(root.worktreeId ? { worktree_id: root.worktreeId } : {}) },
          },
          signal,
        });
  if (apiRequestFailed(result.response, result.error)) {
    throwFilesError(result.response, result.error, fallback);
  }
  return requireResponseData(result.data, result.response, fallback);
}

/**
 * Creates or renews the page URL of one HTML file. Only the daemon on this computer serves
 * preview pages, so the request never goes to a remote computer.
 */
export async function createFilePreview(
  root: { workspaceId: string; worktreeId?: string },
  path: string,
  options: { allProfiles?: boolean } = {},
  signal?: AbortSignal
): Promise<FilePreviewGrant> {
  const fallback = m.files_couldnt_load_the_preview({}, { locale: getLocale() });
  const query = options.allProfiles ? { all_profiles: true } : {};
  const result = root.worktreeId
    ? await apiClient.POST(
        "/api/workspaces/{workspace_id}/worktrees/{worktree_id}/files/previews",
        {
          params: {
            path: { workspace_id: root.workspaceId, worktree_id: root.worktreeId },
            query,
          },
          body: { path },
          signal,
        }
      )
    : await apiClient.POST("/api/workspaces/{workspace_id}/files/previews", {
        params: { path: { workspace_id: root.workspaceId }, query },
        body: { path },
        signal,
      });
  if (apiRequestFailed(result.response, result.error)) {
    throwFilesError(result.response, result.error, fallback);
  }
  return requireResponseData(result.data, result.response, fallback).preview;
}

/** Ranks the root's paths by fuzzy name match on the daemon (ADR-005); `q` is never empty. */
export async function findFiles(
  root: FilesRootRef,
  q: string,
  signal?: AbortSignal
): Promise<FileFindResponse> {
  const fallback = m.files_couldnt_search_files({}, { locale: getLocale() });
  const client = apiClientFor(root.computerId);
  const result =
    root.kind === "session"
      ? await client.GET("/api/workspaces/{workspace_id}/sessions/{session_id}/files/find", {
          params: {
            path: { workspace_id: root.workspaceId, session_id: root.sessionId },
            query: { q, all_profiles: true },
          },
          signal,
        })
      : await client.GET("/api/workspaces/{workspace_id}/files/find", {
          params: {
            path: { workspace_id: root.workspaceId },
            query: { q, ...(root.worktreeId ? { worktree_id: root.worktreeId } : {}) },
          },
          signal,
        });
  if (apiRequestFailed(result.response, result.error)) {
    throwFilesError(result.response, result.error, fallback);
  }
  return requireResponseData(result.data, result.response, fallback);
}

/** Searches file contents under the root; globs travel as repeated `include`/`exclude`. */
export async function searchFileContents(
  root: FilesRootRef,
  params: FileSearchParams,
  signal?: AbortSignal
): Promise<FileSearchResponse> {
  const fallback = m.files_couldnt_search_file_contents({}, { locale: getLocale() });
  const query = {
    q: params.pattern,
    ...(params.regex ? { regex: true } : {}),
    ...(params.caseSensitive ? { case_sensitive: true } : {}),
    ...(params.wholeWord ? { whole_word: true } : {}),
    ...(params.include.length > 0 ? { include: params.include } : {}),
    ...(params.exclude.length > 0 ? { exclude: params.exclude } : {}),
  };
  const client = apiClientFor(root.computerId);
  const result =
    root.kind === "session"
      ? await client.GET("/api/workspaces/{workspace_id}/sessions/{session_id}/files/search", {
          params: {
            path: { workspace_id: root.workspaceId, session_id: root.sessionId },
            query: { ...query, all_profiles: true },
          },
          signal,
        })
      : await client.GET("/api/workspaces/{workspace_id}/files/search", {
          params: {
            path: { workspace_id: root.workspaceId },
            query: { ...query, ...(root.worktreeId ? { worktree_id: root.worktreeId } : {}) },
          },
          signal,
        });
  if (apiRequestFailed(result.response, result.error)) {
    throwFilesError(result.response, result.error, fallback);
  }
  return requireResponseData(result.data, result.response, fallback);
}
