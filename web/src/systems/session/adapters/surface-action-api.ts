import type { ComputerId } from "@/lib/computer-scope";
import { apiClientFor, apiRequestFailed, requireResponseData } from "@/lib/api-client";

import type { SurfaceActionPayload } from "../types";
import { throwSessionRequestError } from "./session-api-errors";
import { sessionWorkspacePath } from "./session-workspace-path";

/** The A2UI action envelope the renderer sends back to the daemon. */
export interface SurfaceActionEnvelope {
  version: "1.0";
  action: {
    name: string;
    surfaceId: string;
    sourceComponentId: string;
    timestamp: string;
    context: Record<string, unknown>;
    userMessage?: string;
  };
}

export interface SurfaceActionSubmission {
  action: SurfaceActionEnvelope;
  expected_revision: number;
  idempotency_key: string;
}

/**
 * Queues one authenticated surface action. The daemon validates the action
 * against the live surface revision and the existing input queue admits it.
 */
export async function submitSurfaceAction(
  workspaceId: string,
  sessionId: string,
  surfaceId: string,
  submission: SurfaceActionSubmission,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SurfaceActionPayload> {
  const { data, error, response } = await apiClientFor(computerId).POST(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/surfaces/{surface_id}/actions",
    {
      params: {
        path: {
          workspace_id: sessionWorkspacePath(workspaceId),
          session_id: sessionId,
          surface_id: surfaceId,
        },
      },
      body: submission,
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      `Failed to submit surface action "${submission.action.action.name}"`,
      sessionId
    );
  }
  return requireResponseData(
    data,
    response,
    `Failed to submit surface action "${submission.action.action.name}"`
  ).prompt;
}
