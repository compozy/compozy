import { useWorktrees } from "@/systems/workspace";
import { useLoopConfig } from "./use-loops";

export function useLoopEditorEnvironment(
  workspaceId: string,
  name: string,
  liveDataEnabled: boolean
) {
  const enabled = Boolean(workspaceId) && liveDataEnabled;
  const config = useLoopConfig(workspaceId, name, enabled);
  const worktrees = useWorktrees(workspaceId, { enabled });
  return { config, worktrees };
}
