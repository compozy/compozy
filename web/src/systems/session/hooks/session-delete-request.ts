import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";

import { deleteSession, deleteSessionTree } from "../adapters/session-api";
import type { SessionProcessPolicy } from "../adapters/session-processes-api";
import { deleteSubagentOfChildSession } from "../adapters/subagent-api";
import type { SessionPayload } from "../types";

/** The parent a subagent child session is delegated from; `null` for every other session. */
export function subagentParentOf(lineage: SessionPayload["lineage"] | undefined): string | null {
  return lineage?.spawn_role === "subagent" && lineage.parent_session_id
    ? lineage.parent_session_id
    : null;
}

export interface SessionDeleteRequest {
  workspaceId: string;
  session: Pick<SessionPayload, "id" | "profile_name" | "lineage">;
  /** Stop or keep the processes the session left running; omitted keeps them. */
  processes?: SessionProcessPolicy;
  /** The confirmation chose to delete the daemon's current tree below the session. */
  tree: boolean;
  computerId?: ComputerId;
}

/** Deletes the session on its own route, with the tree and process answers the operator gave. */
function deleteOnSessionRoute({
  workspaceId,
  session,
  processes,
  tree,
  computerId,
}: SessionDeleteRequest): Promise<void> {
  const remote = isRemoteComputerId(computerId);
  if (tree) {
    return remote
      ? deleteSessionTree(
          workspaceId,
          session.id,
          session.profile_name,
          undefined,
          processes,
          computerId
        )
      : deleteSessionTree(workspaceId, session.id, session.profile_name, undefined, processes);
  }
  // Omitted keeps the processes, the daemon default, so only an answer is sent.
  if (remote) {
    return deleteSession(
      workspaceId,
      session.id,
      session.profile_name,
      undefined,
      processes,
      computerId
    );
  }
  return processes
    ? deleteSession(workspaceId, session.id, session.profile_name, undefined, processes)
    : deleteSession(workspaceId, session.id, session.profile_name);
}

/**
 * Deletes a session the way its confirmation chose. A subagent's child session goes through its
 * roster row with the same tree and process answers, so the row and the child leave in one commit
 * (deleting the child alone orphans the row).
 */
export async function deleteSessionTarget(request: SessionDeleteRequest): Promise<void> {
  const { workspaceId, session, processes, tree, computerId } = request;
  const subagentParent = subagentParentOf(session.lineage);
  if (
    subagentParent &&
    (await deleteSubagentOfChildSession(
      workspaceId,
      subagentParent,
      session.id,
      session.profile_name,
      isRemoteComputerId(computerId) ? computerId : undefined,
      { ...(tree ? { withChildren: true } : {}), ...(processes ? { processes } : {}) }
    ))
  )
    return;
  await deleteOnSessionRoute(request);
}
