import { useEffect, useEffectEvent } from "react";

import { isRemoteComputerId, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import { closeActiveFilesTab } from "@/systems/files";
import { useActiveWorkspace } from "@/systems/workspace";

import { useDesktop } from "../../../hooks/use-desktop";
import { useOsShell } from "../../../hooks/use-os-shell";
import { FILES_APP_PATH, filesAppRoute, matchFilesInstance } from "../../../lib/app-catalog";
import { registerWindowCloseHandler } from "../../../lib/window-close-handlers";

const BARE_FILES_ROUTE = { pathname: FILES_APP_PATH, search: {} } as const;

/** The project one Files window shows, which its route names, and the way to change it. */
export function useFilesWindowProject(windowId: string) {
  const route = useDesktop(state => state.windows[windowId]?.route ?? BARE_FILES_ROUTE);
  const { coordinator } = useOsShell();
  const computerId: ComputerId = normalizeComputerId(
    typeof route.search.computer === "string" ? route.search.computer : undefined
  );
  const isRemote = isRemoteComputerId(computerId);
  const workspaceId = matchFilesInstance(route.pathname);
  const { pending, rememberedWorkspace, workspaces } = useActiveWorkspace({
    enabled: workspaceId === null && !isRemote,
  });
  const rebind = (next: string) =>
    void coordinator.userRetarget(windowId, {
      app: "files",
      instanceKey: isRemote ? `${computerId}:${next}` : next,
      route: filesAppRoute(next, computerId),
    });
  // A Files window opened without a project (an agent `window_open`, or no projects yet) binds
  // to the active project. The window manager owns the binding, so this effect syncs it there.
  const fallback =
    workspaceId === null && !isRemote
      ? (rememberedWorkspace?.id ?? workspaces[0]?.id ?? null)
      : null;
  const bindFallback = useEffectEvent((next: string) => rebind(next));
  useEffect(() => {
    if (fallback !== null) bindFallback(fallback);
  }, [fallback]);
  // The shell owns Cmd/Ctrl+W, and asks the window first.
  useEffect(() => {
    if (workspaceId === null) return;
    return registerWindowCloseHandler(windowId, () => closeActiveFilesTab(workspaceId, computerId));
  }, [windowId, workspaceId, computerId]);
  return {
    computerId,
    /** Null while no project is bound to the window. */
    workspaceId,
    /** A project is on its way to the window. */
    binding: pending || fallback !== null,
    rebind,
  };
}
