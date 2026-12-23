import { useQuery } from "@tanstack/react-query";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { sessionDetailOptions } from "@/systems/session";
import { workspaceDetailOptions, worktreesListOptions } from "@/systems/workspace";

import type { FilesRootRef } from "../adapters/files-api";

/**
 * The root's folder on the disk of its own computer, or null while it is unknown. The reads are
 * the project reads the shell already caches, so an open menu costs nothing new.
 */
export function useRootPath(root: FilesRootRef): string | null {
  const computerId = useCurrentComputerId(root.computerId);
  const { data: workspace } = useQuery(workspaceDetailOptions(root.workspaceId, computerId));
  const sessionId = root.kind === "session" ? root.sessionId : "";
  const { data: session } = useQuery({
    ...sessionDetailOptions(root.workspaceId, sessionId, computerId),
    enabled: sessionId !== "",
    // The session view owns the polling of this read; a path needs one answer.
    refetchInterval: false,
  });
  const worktreeId = root.kind === "session" ? session?.worktree_id : root.worktreeId;
  const { data: worktrees } = useQuery(
    worktreesListOptions(root.workspaceId, Boolean(worktreeId), undefined, computerId)
  );
  if (root.kind === "session" && !session) return null;
  if (worktreeId) {
    return worktrees?.worktrees.find(worktree => worktree.id === worktreeId)?.path ?? null;
  }
  return workspace?.workspace.root_dir ?? null;
}
