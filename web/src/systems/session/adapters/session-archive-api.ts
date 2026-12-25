import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_api";
import type { ComputerId } from "@/lib/computer-scope";
import { apiClientFor, apiRequestFailed, requireResponseData } from "@/lib/api-client";

import type { components } from "@compozy/client";

import type { SessionPayload } from "../types";
import type { SessionProcessPolicy } from "./session-processes-api";
import { throwSessionRequestError } from "./session-api-errors";
import { sessionWorkspacePath } from "./session-workspace-path";

/**
 * Archives a session using its explicit owner profile. `stop` lets the daemon
 * stop a live session through the normal stop path before archiving it;
 * `processes` decides whether the processes it left running stop with it.
 */
export async function archiveSession(
  workspaceId: string,
  id: string,
  profile: string,
  signal?: AbortSignal,
  stop = false,
  processes?: SessionProcessPolicy,
  computerId?: ComputerId
): Promise<SessionPayload> {
  const { data, error, response } = await apiClientFor(computerId).POST(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/archive",
    {
      params: {
        path: { workspace_id: sessionWorkspacePath(workspaceId), session_id: id },
        query: {
          profile,
          ...(stop ? { stop: true } : {}),
          ...(processes ? { processes } : {}),
        },
      },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_archive_session_id({ id }, { locale: getLocale() }),
      id
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_archive_session_id({ id }, { locale: getLocale() })
  ).session;
}

/** Archives a session with its child sessions, as the daemon reads the tree. */
export async function archiveSessionTree(
  workspaceId: string,
  id: string,
  profile: string,
  signal?: AbortSignal,
  stop = false,
  processes?: SessionProcessPolicy,
  computerId?: ComputerId
): Promise<SessionPayload> {
  const { data, error, response } = await apiClientFor(computerId).POST(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/archive",
    {
      params: {
        path: { workspace_id: sessionWorkspacePath(workspaceId), session_id: id },
        query: {
          profile,
          with_children: true,
          ...(stop ? { stop: true } : {}),
          ...(processes ? { processes } : {}),
        },
      },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_archive_session_id({ id }, { locale: getLocale() }),
      id
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_archive_session_id({ id }, { locale: getLocale() })
  ).session;
}

/** Deletes a session with its child sessions, as the daemon reads the tree. */
export async function deleteSessionTree(
  workspaceId: string,
  id: string,
  profile: string,
  signal?: AbortSignal,
  processes?: SessionProcessPolicy,
  computerId?: ComputerId
): Promise<void> {
  const { error, response } = await apiClientFor(computerId).DELETE(
    "/api/workspaces/{workspace_id}/sessions/{session_id}",
    {
      params: {
        path: { workspace_id: sessionWorkspacePath(workspaceId), session_id: id },
        query: { profile, with_children: true, ...(processes ? { processes } : {}) },
      },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_delete_session_id({ id }, { locale: getLocale() }),
      id
    );
  }
}

/** Lists every child session, recursively; the paginated catalog cannot answer this. */
export async function listSessionDescendants(
  workspaceId: string,
  id: string,
  profile: string,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionPayload[]> {
  const { data, error, response } = await apiClientFor(computerId).GET(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/descendants",
    {
      params: {
        path: { workspace_id: sessionWorkspacePath(workspaceId), session_id: id },
        query: { profile },
      },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_read_children_of_session_id({ id }, { locale: getLocale() }),
      id
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_read_children_of_session_id({ id }, { locale: getLocale() })
  ).sessions;
}

/** Restores an archived session within its owning workspace and profile. */
export async function unarchiveSession(
  workspaceId: string,
  id: string,
  profile: string,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionPayload> {
  const { data, error, response } = await apiClientFor(computerId).POST(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/unarchive",
    {
      params: {
        path: { workspace_id: sessionWorkspacePath(workspaceId), session_id: id },
        query: { profile },
      },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_unarchive_session_id({ id }, { locale: getLocale() }),
      id
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_unarchive_session_id({ id }, { locale: getLocale() })
  ).session;
}

export type SessionArchiveStoppedResponse = components["schemas"]["SessionArchiveStoppedResponse"];

/** One project, or every project of the profile. */
export type ArchiveStoppedScope = { kind: "project"; workspaceId: string } | { kind: "all" };

/**
 * Archives every eligible stopped thread of the scope in one daemon pass. The report lists each
 * archived thread's session ids, root first, so the caller can undo exactly what it archived.
 */
export async function archiveStoppedSessions(
  profile: string,
  scope: ArchiveStoppedScope,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionArchiveStoppedResponse> {
  const { data, error, response } = await apiClientFor(computerId).POST(
    "/api/sessions/archive-stopped",
    {
      params: { query: { profile } },
      body:
        scope.kind === "all"
          ? { all_workspaces: true, dry_run: false }
          : { workspace_id: scope.workspaceId, dry_run: false },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_archive_stopped_threads({}, { locale: getLocale() })
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_archive_stopped_threads({}, { locale: getLocale() })
  );
}
