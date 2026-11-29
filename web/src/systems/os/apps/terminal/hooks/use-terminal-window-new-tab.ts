import { useTerminalProjectDestinations } from "../../../hooks/use-terminal-launcher";
import type { RoutingCoordinator } from "../../../lib/routing-coordinator";
import { terminalNewTabSearch } from "../lib/terminal-new-tab";

/**
 * The window head's New: the project's ready worktrees it offers, and the open
 * that lands the next terminal as the tab right after this window. A remote
 * computer or an all-profiles read offers no worktree.
 */
export function useTerminalWindowNewTab({
  windowId,
  workspaceId,
  coordinator,
  retargetSearch,
  offersWorktrees,
}: {
  windowId: string;
  workspaceId: string;
  coordinator: RoutingCoordinator;
  retargetSearch: Record<string, unknown>;
  offersWorktrees: boolean;
}) {
  const destinations = useTerminalProjectDestinations(
    offersWorktrees ? workspaceId : null
  ).destinations;
  const worktrees = destinations.flatMap(destination =>
    destination.worktreeId === null
      ? []
      : [{ id: destination.worktreeId, label: destination.label, path: destination.path }]
  );
  const openTab = (worktreeId: string | null) => {
    void coordinator.userOpen({
      app: "terminal",
      forceNewInstance: true,
      afterWindowId: windowId,
      route: { pathname: "/terminal", search: terminalNewTabSearch(retargetSearch, worktreeId) },
    });
  };
  return { worktrees, openTab };
}
