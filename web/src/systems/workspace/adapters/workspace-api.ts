import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/workspace";
import {
  apiClientFor,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
  type ComputerId,
} from "@/lib/api-client";
import type { OperationRequestBody, OperationResponse } from "@/lib/api-contract";

import type { WorkspaceDetailPayload, WorkspacePayload } from "../types";

export type ResolveWorkspaceParams = OperationRequestBody<"resolveWorkspace">;
export type CreateWorkspaceParams = OperationRequestBody<"createWorkspace">;

export class WorkspaceApiError extends Error {
  constructor(
    message: string,
    public readonly status: number,
    public readonly code?: string,
    public readonly blockers: NonNullable<
      OperationResponse<"archiveWorkspace", 409>["blockers"]
    > = []
  ) {
    super(message);
    this.name = "WorkspaceApiError";
  }
}

export async function fetchWorkspaces(
  signal?: AbortSignal,
  archived = false,
  computerId?: ComputerId,
  includeRepository = false
): Promise<WorkspacePayload[]> {
  const { data, error, response } = await apiClientFor(computerId).GET("/api/workspaces", {
    signal,
    params: {
      query: {
        ...(archived ? { archived: true } : {}),
        ...(includeRepository ? { include_repository: true } : {}),
      },
    },
  });
  if (apiRequestFailed(response, error)) {
    throw new WorkspaceApiError(
      defaultApiErrorMessage(
        m.workspace_failed_to_fetch_workspaces({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }

  return requireResponseData(
    data,
    response,
    m.workspace_failed_to_fetch_workspaces({}, { locale: getLocale() })
  ).workspaces;
}

export async function fetchWorkspace(
  workspaceID: string,
  signal?: AbortSignal,
  computerId?: ComputerId,
  profile?: string,
  includeProfileProviders = false
): Promise<WorkspaceDetailPayload> {
  const { data, error, response } = await apiClientFor(computerId).GET("/api/workspaces/{id}", {
    params: {
      path: { id: workspaceID },
      query: {
        // Every web reader takes sessions from the session catalog; here they are megabytes.
        include_sessions: false,
        ...(profile ? { profile } : {}),
        ...(includeProfileProviders ? { include_profile_providers: true } : {}),
      },
    },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw new WorkspaceApiError(
      defaultApiErrorMessage(
        m.workspace_failed_to_fetch_workspace({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }

  return requireResponseData(
    data,
    response,
    m.workspace_failed_to_fetch_workspace({}, { locale: getLocale() })
  );
}

export async function deleteWorkspace(
  workspaceID: string,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<void> {
  const { error, response } = await apiClientFor(computerId).DELETE("/api/workspaces/{id}", {
    params: { path: { id: workspaceID } },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw new WorkspaceApiError(
      defaultApiErrorMessage(
        m.workspace_failed_to_delete_workspace({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
}

/**
 * Registers a workspace with its full configuration in one write.
 *
 * `resolveWorkspace` is the get-or-create path used for a bare directory;
 * this is the create path that also carries name, extra dirs, and defaults.
 */
export async function createWorkspace(
  params: CreateWorkspaceParams,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<WorkspacePayload> {
  const { data, error, response } = await apiClientFor(computerId).POST("/api/workspaces", {
    body: params,
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw new WorkspaceApiError(
      defaultApiErrorMessage(
        m.workspace_failed_to_create_workspace({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }

  return requireResponseData(
    data,
    response,
    m.workspace_failed_to_create_workspace({}, { locale: getLocale() })
  ).workspace;
}

export async function resolveWorkspace(
  params: ResolveWorkspaceParams,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<WorkspacePayload> {
  const { data, error, response } = await apiClientFor(computerId).POST("/api/workspaces/resolve", {
    body: params,
    signal,
  });
  if (apiRequestFailed(response, error)) {
    throw new WorkspaceApiError(
      defaultApiErrorMessage(
        m.workspace_failed_to_resolve_workspace({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }

  return requireResponseData(
    data,
    response,
    m.workspace_failed_to_resolve_workspace({}, { locale: getLocale() })
  ).workspace;
}

export async function setWorkspaceArchived(
  workspaceID: string,
  archived: boolean,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<WorkspacePayload> {
  const path = archived ? "/api/workspaces/{id}/archive" : "/api/workspaces/{id}/unarchive";
  const { data, error, response } = await apiClientFor(computerId).POST(path, {
    signal,
    params: { path: { id: workspaceID } },
  });
  if (apiRequestFailed(response, error)) {
    throw new WorkspaceApiError(
      defaultApiErrorMessage(
        m.workspace_failed_to_update_project({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status,
      error?.code,
      error?.blockers ?? []
    );
  }
  return requireResponseData(
    data,
    response,
    m.workspace_failed_to_update_project({}, { locale: getLocale() })
  ).workspace;
}
