import type { SessionPayload } from "../types";
import type { SessionPeerAddress } from "./session-peer-computer";

/** The creator of a session. The record stays after the creator is deleted. */
export type SessionStartedByView =
  /** The reader cannot read the creator, so the record has no title and no ID. */
  | { hidden: true }
  | {
      hidden: false;
      sessionId: string;
      workspaceId: string;
      /** The title when it created this session. */
      title: string | null;
      address: SessionPeerAddress;
    };

/** The creator that the daemon recorded, or `null` for a session that no agent started. */
export function sessionStartedBy(
  startedBy: SessionPayload["started_by"]
): SessionStartedByView | null {
  if (!startedBy) return null;
  if (startedBy.hidden) return { hidden: true };
  const sessionId = startedBy.session_id?.trim() ?? "";
  const title = startedBy.title?.trim() || null;
  if (sessionId === "" && title === null) return null;
  return {
    hidden: false,
    sessionId,
    workspaceId: startedBy.workspace_id?.trim() ?? "",
    title,
    address: { computerId: startedBy.computer_id, computerName: startedBy.computer_name },
  };
}
