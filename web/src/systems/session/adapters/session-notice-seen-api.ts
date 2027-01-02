import {
  apiErrorCode,
  clientID,
  computerApiBaseUrl,
  daemonFetch,
  type ComputerId,
} from "@/lib/api-client";

import { sessionWorkspacePath } from "./session-workspace-path";

export interface NoticeSeenRequest {
  workspaceId: string;
  sessionId: string;
  noticeId: string;
  computerId?: ComputerId;
}

/** `unsupported`: this computer takes no receipt from here, so no later notice must ask again. */
export type NoticeSeenResult = "sent" | "refused" | "unsupported";

const NO_ROUTE_CODES = new Set(["route_not_found", "route_not_remote"]);

async function takesNoReceipt(response: Response): Promise<boolean> {
  if (response.status === 403 || response.status === 405 || response.status === 501) return true;
  if (response.status !== 404) return false;
  const code = apiErrorCode(await response.json().catch(() => undefined));
  return !code || NO_ROUTE_CODES.has(code);
}

/** Tells the computer that the person saw one notice, so its phone alert can stop. */
export async function markSessionNoticeSeen({
  workspaceId,
  sessionId,
  noticeId,
  computerId,
}: NoticeSeenRequest): Promise<NoticeSeenResult> {
  const workspace = encodeURIComponent(sessionWorkspacePath(workspaceId));
  const session = encodeURIComponent(sessionId);
  const path = `/api/workspaces/${workspace}/sessions/${session}/notices/seen`;
  const response = await daemonFetch(
    new Request(`${computerApiBaseUrl(computerId)}${path}`, {
      method: "POST",
      headers: {
        Accept: "application/json",
        "Content-Type": "application/json",
        "X-Compozy-Client-ID": clientID,
      },
      body: JSON.stringify({ notice_id: noticeId }),
    })
  );
  if (response.ok) return "sent";
  return (await takesNoReceipt(response)) ? "unsupported" : "refused";
}
