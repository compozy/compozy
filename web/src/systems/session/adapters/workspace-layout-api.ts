import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_api";
import {
  apiClientFor,
  apiRequestFailed,
  requireResponseData,
  type ComputerId,
} from "@/lib/api-client";

import type { WorkspaceFolderPayload, WorkspaceLayoutResponse } from "../types";
import { throwSessionRequestError } from "./session-api-errors";

/**
 * The acting profile that owns the project folders; omitted resolves the daemon
 * default. A mutation's `signal` only stops waiting: a write the daemon already
 * accepted still lands.
 */
function profileQuery(profile: string | undefined) {
  return { query: profile ? { profile } : {} };
}

export async function fetchWorkspaceLayout(
  profile: string | undefined,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<WorkspaceLayoutResponse> {
  const { data, error, response } = await apiClientFor(computerId).GET("/api/workspace-folders", {
    params: profileQuery(profile),
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_fetch_project_folders({}, { locale: getLocale() })
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_fetch_project_folders({}, { locale: getLocale() })
  );
}

export async function createWorkspaceFolder(
  profile: string | undefined,
  name: string,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<WorkspaceFolderPayload> {
  const { data, error, response } = await apiClientFor(computerId).POST("/api/workspace-folders", {
    signal,
    params: profileQuery(profile),
    body: { name },
  });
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

export async function renameWorkspaceFolder(
  profile: string | undefined,
  folderId: string,
  name: string,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<WorkspaceFolderPayload> {
  const { data, error, response } = await apiClientFor(computerId).PATCH(
    "/api/workspace-folders/{folder_id}",
    {
      params: { ...profileQuery(profile), path: { folder_id: folderId } },
      body: { name },
      signal,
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

/** Deletes a folder; its projects return to the list. */
export async function deleteWorkspaceFolder(
  profile: string | undefined,
  folderId: string,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<WorkspaceLayoutResponse> {
  const { data, error, response } = await apiClientFor(computerId).DELETE(
    "/api/workspace-folders/{folder_id}",
    {
      params: { ...profileQuery(profile), path: { folder_id: folderId } },
      signal,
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
  );
}

/** Sets the complete folder order; every folder of the profile is listed once. */
export async function reorderWorkspaceFolders(
  profile: string | undefined,
  folderIds: readonly string[],
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<WorkspaceLayoutResponse> {
  const { data, error, response } = await apiClientFor(computerId).PUT(
    "/api/workspace-order/folders",
    {
      signal,
      params: profileQuery(profile),
      body: { folder_ids: [...folderIds] },
    }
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
  );
}

/**
 * Pins `workspaceIds` (project ids or `@user`) in order at the head of one
 * folder, or of the root when `folderId` is null; they move there if needed.
 */
export async function reorderWorkspaces(
  profile: string | undefined,
  folderId: string | null,
  workspaceIds: readonly string[],
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<WorkspaceLayoutResponse> {
  const { data, error, response } = await apiClientFor(computerId).PUT(
    "/api/workspace-order/workspaces",
    {
      signal,
      params: profileQuery(profile),
      body: { workspace_ids: [...workspaceIds], ...(folderId ? { folder_id: folderId } : {}) },
    }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_reorder_projects({}, { locale: getLocale() })
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_reorder_projects({}, { locale: getLocale() })
  );
}

/** Moves a project to the end of a folder, or of the root when `folderId` is null. */
export async function moveWorkspace(
  profile: string | undefined,
  workspaceId: string,
  folderId: string | null,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<WorkspaceLayoutResponse> {
  const { data, error, response } = await apiClientFor(computerId).POST(
    "/api/workspace-order/move",
    {
      signal,
      params: profileQuery(profile),
      body: { workspace_id: workspaceId, ...(folderId ? { folder_id: folderId } : {}) },
    }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_move_project({}, { locale: getLocale() })
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_move_project({}, { locale: getLocale() })
  );
}
