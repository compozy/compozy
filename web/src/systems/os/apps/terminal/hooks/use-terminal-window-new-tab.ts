import { useTerminalProjectDestinations } from "../../../hooks/use-terminal-launcher";
import type { RoutingCoordinator } from "../../../lib/routing-coordinator";
import { terminalNewTabSearch } from "../lib/terminal-new-tab";

/**
 * The window head's New: the project's ready worktrees it offers, and the open
 * that lands the next terminal as the tab right after this window. A remote
 * computer reads no worktree. An all-profiles read offers none in New, but the
 * head still names the worktree each terminal runs in.
 */
export function useTerminalWindowNewTab({
  windowId,
  workspaceId,
  coordinator,
  retargetSearch,
  readsWorktrees,
  offersWorktrees,
}: {
  windowId: string;
  workspaceId: string;
  coordinator: RoutingCoordinator;
  retargetSearch: Record<string, unknown>;
  readsWorktrees: boolean;
  offersWorktrees: boolean;
}) {
  const project = useTerminalProjectDestinations(readsWorktrees ? workspaceId : null);
  const worktrees = offersWorktrees
    ? project.destinations.flatMap(destination =>
        destination.worktreeId === null
          ? []
          : [{ id: destination.worktreeId, label: destination.label }]
      )
    : [];
  const openTab = (worktreeId: string | null) => {
    void coordinator.userOpen({
      app: "terminal",
      forceNewInstance: true,
      afterWindowId: windowId,
      route: { pathname: "/terminal", search: terminalNewTabSearch(retargetSearch, worktreeId) },
    });
  };
  return { worktrees, checkouts: project.checkouts, openTab };
}
