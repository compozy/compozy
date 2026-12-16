import { apiClientFor, apiRequestFailed, requireResponseData } from "@/lib/api-client";
import type { ComputerId } from "@/lib/computer-scope";
import { throwSessionRequestError } from "./session-api-errors";
import { sessionWorkspacePath } from "./session-workspace-path";

export async function fetchSessionSurfaces(
  workspaceId: string,
  sessionId: string,
  computerId: ComputerId,
  signal?: AbortSignal
) {
  const { data, error, response } = await apiClientFor(computerId).GET(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/surfaces",
    {
      params: { path: { workspace_id: sessionWorkspacePath(workspaceId), session_id: sessionId } },
      signal,
    }
  );
  if (apiRequestFailed(response, error))
    throwSessionRequestError(response, error, "Failed to load surfaces", sessionId);
  return requireResponseData(data, response, "Failed to load surfaces").surfaces;
}

export async function clearSessionSurface(
  workspaceId: string,
  sessionId: string,
  surfaceId: string,
  revision: number,
  computerId: ComputerId
) {
  const { error, response } = await apiClientFor(computerId).POST(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/surfaces/{surface_id}/clear",
    {
      params: {
        path: {
          workspace_id: sessionWorkspacePath(workspaceId),
          session_id: sessionId,
          surface_id: surfaceId,
        },
      },
      body: { expected_revision: revision },
    }
  );
  if (apiRequestFailed(response, error))
    throwSessionRequestError(response, error, "Failed to clear surface", sessionId);
}
