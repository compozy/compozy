import { apiClientFor, apiErrorCode, type ComputerId } from "@/lib/api-client";

import { sessionWorkspacePath } from "./session-workspace-path";

export interface NoticeSeenReceipt {
  workspaceId: string;
  sessionId: string;
  noticeId: string;
  computerId?: ComputerId;
}

/** `unsupported`: this computer takes no receipt from here, so no later notice must ask again. */
export type NoticeSeenResult = "sent" | "refused" | "unsupported";

const NO_ROUTE_CODES = new Set(["route_not_found", "route_not_remote"]);

function takesNoReceipt(status: number, error: unknown): boolean {
  // Only the person at the computer can send a receipt, so a remote desktop gets 403 each time.
  if (status === 403 || status === 405 || status === 501) return true;
  if (status !== 404) return false;
  const code = apiErrorCode(error);
  return !code || NO_ROUTE_CODES.has(code);
}

/** Tells the computer that the person saw one notice, so its phone alert can stop. */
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
  return takesNoReceipt(response.status, error) ? "unsupported" : "refused";
}
