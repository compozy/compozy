import { computerApiPath } from "@/lib/api-client";
import type { ComputerId } from "@/lib/computer-scope";
const SESSION_ATTACHMENT_URI_PATTERN = /^compozy:\/\/session-attachments\/([^/?#]+)$/;

export function sessionAttachmentIdFromURI(uri: string): string | null {
  const match = SESSION_ATTACHMENT_URI_PATTERN.exec(uri.trim());
  const attachmentId = match?.[1];
  return attachmentId && attachmentId.length > 0 ? attachmentId : null;
}

/**
 * Resolve a persisted session-attachment URI to the workspace-scoped bytes
 * route. Returns null for anything that is not `compozy://session-attachments/<id>`
 * — including `data:` and external http(s) URLs.
 */
export function sessionAttachmentBytesURL(
  workspaceId: string,
  sessionId: string,
  uri: string,
  computerId?: ComputerId
): string | null {
  const attachmentId = sessionAttachmentIdFromURI(uri);
  const workspace = workspaceId.trim();
  const session = sessionId.trim();
  if (!attachmentId || workspace.length === 0 || session.length === 0) {
    return null;
  }
  return computerApiPath(
    computerId,
    `/api/workspaces/${encodeURIComponent(workspace)}/sessions/${encodeURIComponent(session)}/attachments/${encodeURIComponent(attachmentId)}/bytes`
  );
}

/** Resolve one image reference of a tool output to its immutable bytes route. */
export function sessionToolImageURL(
  workspaceId: string,
  sessionId: string,
  toolCallId: string,
  digest: string,
  computerId?: ComputerId
): string {
  const workspace = workspaceId.trim();
  const query = new URLSearchParams({ tool_call_id: toolCallId });
  if (workspace === "") query.set("all_profiles", "true");
  const scope = workspace === "" ? "/api" : `/api/workspaces/${encodeURIComponent(workspace)}`;
  return computerApiPath(
    computerId,
    `${scope}/sessions/${encodeURIComponent(sessionId)}/transcript/images/${encodeURIComponent(digest)}?${query.toString()}`
  );
}
