import { useBrowserLoginRequests, useBrowserTabs } from "@/systems/browser";
import { useProfileReadScope } from "@/systems/profiles";
import { focusedWorkspaceSelector, useActiveWorkspace } from "@/systems/workspace";

import { usePaletteInfiniteCatalog } from "./use-palette-infinite-catalog";

export function useBrowserDockBadges(enabled: boolean) {
  const { dataScope, focus, pending } = useActiveWorkspace();
  const workspaceId = pending
    ? ""
    : focusedWorkspaceSelector(dataScope?.kind === "all" ? focus : dataScope);
  const { destination: profile } = useProfileReadScope();
  const scope = { workspaceId, profile };
  const active = enabled && Boolean(workspaceId);
  const catalog = useBrowserTabs(scope, active);
  usePaletteInfiniteCatalog(catalog, active);
  const tabs = active && !catalog.isError && !catalog.hasNextPage ? catalog.tabs : [];
  const { requests } = useBrowserLoginRequests(scope, tabs);
  return {
    browser: tabs.length,
    browserLogins: requests.filter(request => request.status === "pending").length,
  };
}
