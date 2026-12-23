import { use } from "react";

import type { ComputerId } from "@/lib/computer-scope";
import { useActiveWorkspace } from "@/systems/workspace";

import { OsShellContext } from "../contexts/os-shell-context";
import { filesOpenTarget, filesProjectForOpen } from "../lib/files-open-target";
import { filesWindowOpenersStore } from "../stores/files-window-openers-store";

/**
 * Opens or focuses a named project's Files window: a new window follows the daemon's new-window
 * policy (a tab of the focused window), an existing one is focused. A session that opens it names
 * itself, so Add to chat can go back to it. Null outside the desktop shell, where there is no
 * window to open.
 */
export function useOpenProjectFiles():
  | ((workspaceId: string, computerId?: ComputerId, openerSessionId?: string) => void)
  | null {
  const shell = use(OsShellContext);
  if (shell === null) return null;
  const open = async (workspaceId: string, computerId?: ComputerId, openerSessionId?: string) => {
    const windowId = await shell.coordinator.userOpen(filesOpenTarget(workspaceId, computerId));
    if (!windowId || !openerSessionId) return;
    filesWindowOpenersStore.trigger.openedBySession({
      windowId,
      sessionId: openerSessionId,
      live: Object.keys(shell.manager.getState().windows),
    });
  };
  return (...target) => void open(...target);
}

/**
 * Opens or focuses a project's Files window. Without an explicit project it opens the active
 * one: the focused window's project, else the most recently used project, else the first. Null
 * outside the desktop shell, where there is no window to open.
 */
export function useOpenFilesApp(): ((workspaceId?: string | null) => void) | null {
  const shell = use(OsShellContext);
  const { rememberedWorkspace, workspaces } = useActiveWorkspace();
  if (shell === null) return null;
  const fallback = rememberedWorkspace?.id ?? workspaces[0]?.id ?? null;
  return workspaceId => {
    const state = shell.manager.getState();
    const project = workspaceId ?? filesProjectForOpen(state, fallback);
    void shell.coordinator.userOpen(filesOpenTarget(project));
  };
}
