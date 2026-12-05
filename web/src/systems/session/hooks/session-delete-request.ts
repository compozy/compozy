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
 * roster row, so the row leaves with it (deleting the child alone orphans the row). The subagent
 * route takes no tree or process answer: when the operator gave one, the session route deletes the
 * child with it first, and the row delete then removes the row.
 */
export async function deleteSessionTarget(request: SessionDeleteRequest): Promise<void> {
  const { workspaceId, session, processes, tree, computerId } = request;
  const subagentParent = subagentParentOf(session.lineage);
  const answered = tree || processes !== undefined;
  if (
    subagentParent &&
    (await deleteSubagentOfChildSession(
      workspaceId,
      subagentParent,
      session.id,
      session.profile_name,
      isRemoteComputerId(computerId) ? computerId : undefined,
      answered ? () => deleteOnSessionRoute(request) : undefined
    ))
  )
    return;
  await deleteOnSessionRoute(request);
}
