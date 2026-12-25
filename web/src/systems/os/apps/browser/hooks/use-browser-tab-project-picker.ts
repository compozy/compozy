import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/shell_apps";
import { useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";

import { browserQueries, useBrowserTabs, type BrowserScope } from "@/systems/browser";
import { useWindowDataWorkspace, useWorkspaces, USER_SCOPE_SELECTOR } from "@/systems/workspace";

import { useDesktop } from "../../../hooks/use-desktop";
import { useOsShell } from "../../../hooks/use-os-shell";
import { browserWindowInstanceKey } from "../../../lib/browser-window-identity";

type TabLocation = Pick<BrowserScope, "computerId" | "profile">;

function cachedTabWorkspace(
  client: QueryClient,
  scope: TabLocation,
  tabId: string,
  workspaces: readonly { id: string }[]
) {
  const matches = workspaces.filter(({ id }) => {
    const candidate = { ...scope, workspaceId: id };
    const detail = client.getQueryState(browserQueries.tab(candidate, tabId).queryKey);
    const list = client.getQueryState(browserQueries.tabs(candidate).queryKey);
    if (list && list.dataUpdatedAt > (detail?.dataUpdatedAt ?? 0)) {
      return (
        list.status === "success" &&
        list.data?.pages.some(page => page.tabs?.some(tab => tab.tab_id === tabId))
      );
    }
    return detail?.status === "success" && detail.data?.tab_id === tabId;
  });
  return matches.length === 1 ? matches[0]?.id : undefined;
}

export function useBrowserTabProjectPicker(scope: TabLocation, tabId: string) {
  const locale = useLocale();

  const client = useQueryClient();
  const all = useWindowDataWorkspace()?.kind === "all";
  const projects = useWorkspaces({ computerId: scope.computerId, enabled: all });
  const options = [
    ...(projects.data ?? []),
    { id: USER_SCOPE_SELECTOR, name: m.shell_apps_user({}, { locale }) },
  ];
  const [selected, select] = useState("");
  // Only inspect the chosen list. A detail GET could wake a dormant tab.
  const pages = useBrowserTabs({ ...scope, workspaceId: selected }, Boolean(selected));
  const found = !pages.isError && pages.tabs.some(tab => tab.tab_id === tabId);
  const workspace = selected
    ? found
      ? selected
      : undefined
    : projects.data && cachedTabWorkspace(client, scope, tabId, options);

  return {
    workspace,
    options,
    selected,
    select,
    loadingProjects: !all || projects.isLoading,
    findingTab: Boolean(selected) && (pages.isPending || pages.hasNextPage) && !pages.isError,
    retryProjects: projects.isError ? () => void projects.refetch() : undefined,
    retryTabs: pages.isError ? () => void pages.refetch() : undefined,
  };
}

export function useBrowserTabBinding(windowId: string, workspace: string) {
  const { manager } = useOsShell();
  const route = useDesktop(state => state.windows[windowId]?.route);
  const [failed, setFailed] = useState(false);
  const pending = useRef<Promise<boolean> | null>(null);

  useEffect(() => {
    if (!route || failed) return;
    // Effect replays observe the same window command until the operator retries.
    const bound = { ...route, search: { ...route.search, workspace } };
    // The project is part of the window's identity, so binding it names the window again.
    pending.current ??= manager.retargetWindow(
      windowId,
      browserWindowInstanceKey(bound, workspace) ?? workspace,
      bound
    ).completion;
    let active = true;
    void pending.current
      .catch(() => false)
      .then(applied => {
        if (active && !applied) setFailed(true);
      });
    return () => {
      active = false;
    };
  }, [failed, manager, route, windowId, workspace]);

  function retry() {
    pending.current = null;
    setFailed(false);
  }

  return { failed: failed || !route, retry };
}
