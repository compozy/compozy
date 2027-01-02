import { apiClientFor, apiErrorCode, type ComputerId } from "@/lib/api-client";

import { sessionWorkspacePath } from "./session-workspace-path";

export interface NoticeSeenReceipt {
  workspaceId: string;
  sessionId: string;
  noticeId: string;
  computerId?: ComputerId;
}

/**
 * `refused`: the computer did not take this receipt, for example for a session out of reach.
 * `failed`: the computer could not answer, so a later try can succeed.
 * `unsupported`: the computer has no route for receipts, so no later notice must ask again.
 */
export type NoticeSeenResult = "sent" | "refused" | "failed" | "unsupported";

const NO_ROUTE_CODES = new Set(["route_not_found", "route_not_remote"]);

function hasNoRoute(status: number, error: unknown): boolean {
  if (status === 405 || status === 501) return true;
  if (status !== 404) return false;
  const code = apiErrorCode(error);
  return !code || NO_ROUTE_CODES.has(code);
}

/** Tells the computer that the person saw one notice. Its phone alert and "New" marks can leave. */
export async function markSessionNoticeSeen({
  workspaceId,
  sessionId,
  noticeId,
  computerId,
}: NoticeSeenReceipt): Promise<NoticeSeenResult> {
  const { error, response } = await apiClientFor(computerId).POST(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/notices/seen",
    {
      body: { notice_id: noticeId },
      params: {
        path: { workspace_id: sessionWorkspacePath(workspaceId), session_id: sessionId },
      },
    }
  );
  if (response.ok) return "sent";
  if (hasNoRoute(response.status, error)) return "unsupported";
  return response.status >= 500 ? "failed" : "refused";
}
