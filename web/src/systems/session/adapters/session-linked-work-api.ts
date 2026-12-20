import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_api";
import type { ComputerId } from "@/lib/computer-scope";
import { apiClientFor, apiRequestFailed, requireResponseData } from "@/lib/api-client";

import type {
  SessionLinkedWorkResponse,
  SessionWorkCandidates,
  SessionWorkLinkRequest,
} from "../lib/session-linked-work";
import { SessionApiError, throwSessionRequestError } from "./session-api-errors";
import { sessionWorkspacePath } from "./session-workspace-path";

/** The pull request belongs to a repository other than this session's project. */
export function isRepositoryMismatch(error: unknown): boolean {
  return error instanceof SessionApiError && error.code === "session_link_repository_mismatch";
}

/** The pull request's head lives in a fork, whose status this repository can't report. */
export function isForkUnsupported(error: unknown): boolean {
  return error instanceof SessionApiError && error.code === "session_link_fork_unsupported";
}

export type SessionLinkCandidateKind = "pull_requests" | "branches";

export interface SessionLinkCandidateQuery {
  q: string;
  kind: SessionLinkCandidateKind;
  page: number;
  limit: number;
}

function linksPath(workspaceId: string, sessionId: string) {
  return { workspace_id: sessionWorkspacePath(workspaceId), session_id: sessionId };
}

/** A write acts as the profile that owns the session, whichever lens is showing it. */
function mutationParams(workspaceId: string, sessionId: string, profile: string) {
  return { path: linksPath(workspaceId, sessionId), query: profile ? { profile } : {} };
}

export async function fetchSessionLinkedWork(
  workspaceId: string,
  sessionId: string,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionLinkedWorkResponse> {
  const fallback = m.session_api_failed_to_read_what_is_linked_to_session(
    {
      session_id: sessionId,
    },
    { locale: getLocale() }
  );
  const { data, error, response } = await apiClientFor(computerId).GET(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/links",
    { params: { path: linksPath(workspaceId, sessionId), query: { all_profiles: true } }, signal }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(response, error, fallback, sessionId);
  }
  return requireResponseData(data, response, fallback);
}

export async function addSessionWorkLink(
  workspaceId: string,
  sessionId: string,
  profile: string,
  body: SessionWorkLinkRequest,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionLinkedWorkResponse> {
  const fallback = m.session_api_couldnt_link_this_to_the_session({}, { locale: getLocale() });
  const { data, error, response } = await apiClientFor(computerId).POST(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/links",
    { params: mutationParams(workspaceId, sessionId, profile), body, signal }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(response, error, fallback, sessionId);
  }
  return requireResponseData(data, response, fallback);
}

export async function removeSessionWorkLink(
  workspaceId: string,
  sessionId: string,
  profile: string,
  body: SessionWorkLinkRequest,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionLinkedWorkResponse> {
  const fallback = m.session_api_couldnt_unlink_this_from_the_session({}, { locale: getLocale() });
  const { data, error, response } = await apiClientFor(computerId).DELETE(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/links",
    { params: mutationParams(workspaceId, sessionId, profile), body, signal }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(response, error, fallback, sessionId);
  }
  return requireResponseData(data, response, fallback);
}

/** Asks the forge again about one item, then answers with the whole list. */
export async function refreshSessionWorkLink(
  workspaceId: string,
  sessionId: string,
  profile: string,
  body: SessionWorkLinkRequest,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionLinkedWorkResponse> {
  const fallback = m.session_api_couldnt_refresh_this({}, { locale: getLocale() });
  const { data, error, response } = await apiClientFor(computerId).POST(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/links/refresh",
    { params: mutationParams(workspaceId, sessionId, profile), body, signal }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(response, error, fallback, sessionId);
  }
  return requireResponseData(data, response, fallback);
}

export async function searchSessionLinkCandidates(
  workspaceId: string,
  sessionId: string,
  { q, kind, page, limit }: SessionLinkCandidateQuery,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionWorkCandidates> {
  const fallback = m.session_api_couldnt_search_this_project({}, { locale: getLocale() });
  const { data, error, response } = await apiClientFor(computerId).GET(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/link-candidates",
    {
      params: {
        path: linksPath(workspaceId, sessionId),
        query: { q, kind, page: String(page), limit: String(limit), all_profiles: true },
      },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(response, error, fallback, sessionId);
  }
  return requireResponseData(data, response, fallback);
}
