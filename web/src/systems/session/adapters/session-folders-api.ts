import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_api";
import {
  apiClientFor,
  apiRequestFailed,
  requireResponseData,
  type ComputerId,
} from "@/lib/api-client";

import type { SessionFolderPayload, SessionFoldersResponse } from "../types";
import { throwSessionRequestError } from "./session-api-errors";

/** The workspace and acting profile that own one session layout. */
export interface SessionLayoutScope {
  workspaceId: string;
  profile?: string;
}

function layoutParams(scope: SessionLayoutScope) {
  return {
    path: { workspace_id: scope.workspaceId },
    query: scope.profile ? { profile: scope.profile } : {},
  };
}

export async function fetchSessionFolders(
  scope: SessionLayoutScope,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionFolderPayload[]> {
  const { data, error, response } = await apiClientFor(computerId).GET(
    "/api/workspaces/{workspace_id}/session-folders",
    { params: layoutParams(scope), signal }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_fetch_session_folders({}, { locale: getLocale() })
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_fetch_session_folders({}, { locale: getLocale() })
  ).folders;
}

export async function createSessionFolder(
  scope: SessionLayoutScope,
  name: string,
  computerId?: ComputerId
): Promise<SessionFolderPayload> {
  const { data, error, response } = await apiClientFor(computerId).POST(
    "/api/workspaces/{workspace_id}/session-folders",
    { params: layoutParams(scope), body: { name } }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_create_folder({}, { locale: getLocale() })
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_create_folder({}, { locale: getLocale() })
  ).folder;
}

export async function renameSessionFolder(
  scope: SessionLayoutScope,
  folderId: string,
  name: string,
  computerId?: ComputerId
): Promise<SessionFolderPayload> {
  const { data, error, response } = await apiClientFor(computerId).PATCH(
    "/api/workspaces/{workspace_id}/session-folders/{folder_id}",
    {
      params: {
        ...layoutParams(scope),
        path: { workspace_id: scope.workspaceId, folder_id: folderId },
      },
      body: { name },
    }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_rename_folder({}, { locale: getLocale() })
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_rename_folder({}, { locale: getLocale() })
  ).folder;
}

export async function deleteSessionFolder(
  scope: SessionLayoutScope,
  folderId: string,
  computerId?: ComputerId
): Promise<SessionFoldersResponse["folders"]> {
  const { data, error, response } = await apiClientFor(computerId).DELETE(
    "/api/workspaces/{workspace_id}/session-folders/{folder_id}",
    {
      params: {
        ...layoutParams(scope),
        path: { workspace_id: scope.workspaceId, folder_id: folderId },
      },
    }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_delete_folder({}, { locale: getLocale() })
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_delete_folder({}, { locale: getLocale() })
  ).folders;
}

export async function reorderSessionFolders(
  scope: SessionLayoutScope,
  folderIds: readonly string[],
  computerId?: ComputerId
): Promise<SessionFoldersResponse["folders"]> {
  const { data, error, response } = await apiClientFor(computerId).PUT(
    "/api/workspaces/{workspace_id}/session-order/folders",
    { params: layoutParams(scope), body: { folder_ids: [...folderIds] } }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_reorder_folders({}, { locale: getLocale() })
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_reorder_folders({}, { locale: getLocale() })
  ).folders;
}

/** Pins `sessionIds` in order inside one folder, or the workspace root when `folderId` is null. */
export async function reorderSessions(
  scope: SessionLayoutScope,
  folderId: string | null,
  sessionIds: readonly string[],
  computerId?: ComputerId
): Promise<SessionFoldersResponse["folders"]> {
  const { data, error, response } = await apiClientFor(computerId).PUT(
    "/api/workspaces/{workspace_id}/session-order/sessions",
    {
      params: layoutParams(scope),
      body: { session_ids: [...sessionIds], ...(folderId ? { folder_id: folderId } : {}) },
    }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_reorder_sessions({}, { locale: getLocale() })
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_reorder_sessions({}, { locale: getLocale() })
  ).folders;
}

/**
 * Orders the Pinned section: the listed pinned sessions take the Pinned slots they hold now, in the
 * listed order, and every other pin keeps its slot.
 */
export async function reorderPinnedSessions(
  scope: SessionLayoutScope,
  sessionIds: readonly string[],
  computerId?: ComputerId
): Promise<SessionFoldersResponse["folders"]> {
  const { data, error, response } = await apiClientFor(computerId).PUT(
    "/api/workspaces/{workspace_id}/session-order/sessions",
    { params: layoutParams(scope), body: { pinned: true, session_ids: [...sessionIds] } }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_reorder_pinned_sessions({}, { locale: getLocale() })
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_reorder_pinned_sessions({}, { locale: getLocale() })
  ).folders;
}

/** Moves one session to the end of a folder, or back to the workspace root when `folderId` is null. */
export async function moveSessionToFolder(
  scope: SessionLayoutScope,
  sessionId: string,
  folderId: string | null,
  computerId?: ComputerId
): Promise<SessionFoldersResponse["folders"]> {
  const { data, error, response } = await apiClientFor(computerId).POST(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/move",
    {
      params: {
        ...layoutParams(scope),
        path: { workspace_id: scope.workspaceId, session_id: sessionId },
      },
      body: folderId ? { folder_id: folderId } : {},
    }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_move_session({}, { locale: getLocale() })
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_move_session({}, { locale: getLocale() })
  ).folders;
}
