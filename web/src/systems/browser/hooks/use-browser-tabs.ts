import { useEffect } from "react";
import { isRemoteComputerId } from "@/lib/computer-scope";
import { useWindowQueryRefresh } from "@/hooks/use-window-query";
import { useSelector } from "@xstate/store-react";
import {
  matchQuery,
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
  type QueryClient,
} from "@tanstack/react-query";
import { browserApi } from "../adapters/browser-api";
import type { BrowserHomeId, BrowserScope, BrowserOpenRequest, BrowserTab } from "../types";
import { browserDesktopBridge } from "../lib/browser-desktop";
import { refreshBrowserCatalog } from "../lib/query-catalog";
import { BROWSER_RECOVERY_INTERVAL_MS, browserQueries } from "../lib/query-options";
import { browserKeys } from "../lib/query-keys";
import { browserTabHidden, browserTabViewStore } from "../stores/browser-tab-view-store";
import { useBrowserCatalogStream } from "./use-browser-catalog-stream";

function refreshCollections(
  client: QueryClient,
  scope: BrowserScope,
  opened?: { workspace_id: string; home_session_id: string }
) {
  const keys = [
    browserKeys.journal(scope, {}),
    browserKeys.facets(scope),
    browserKeys.recentVisits(scope),
  ];
  return Promise.all([
    refreshBrowserCatalog(client, scope, { change: opened }),
    ...keys.map(queryKey => client.invalidateQueries({ queryKey }, { cancelRefetch: false })),
  ]);
}

// Without the catalog stream, the pages on screen are the only live sign of a change. Their
// streams write or invalidate the tab cache on control, sign-in, dialog and gone events.
function subscribeToBrowserActivity(client: QueryClient, scope: BrowserScope) {
  const prefix =
    scope.workspaceId === "global" ? browserKeys.profile(scope) : browserKeys.all(scope);
  let pending: ReturnType<typeof setTimeout> | undefined;
  const stop = client.getQueryCache().subscribe(event => {
    if (event.type !== "updated" || pending !== undefined) return;
    const { action, query } = event;
    if (action.type !== "invalidate" && !(action.type === "success" && action.manual)) return;
    const key = query.queryKey[browserKeys.all(scope).length];
    if ((key !== "tab" && key !== "login") || !matchQuery({ queryKey: prefix }, query)) return;
    pending = setTimeout(() => {
      pending = undefined;
      void refreshCollections(client, scope);
    }, 250);
  });
  return () => {
    stop();
    clearTimeout(pending);
  };
}

function useBrowserActivity({ workspaceId, computerId, profile }: BrowserScope, enabled: boolean) {
  const client = useQueryClient();
  useEffect(() => {
    if (!enabled || !workspaceId) return;
    return subscribeToBrowserActivity(client, { workspaceId, computerId, profile });
  }, [client, workspaceId, computerId, profile, enabled]);
}

/** Every page of one tab list, live while its catalog stream is up. */
export function useBrowserTabPages(scope: BrowserScope, home?: BrowserHomeId, enabled = true) {
  const active = enabled && Boolean(scope.workspaceId);
  const live = useBrowserCatalogStream(scope, { enabled: active });
  const closed = useSelector(browserTabViewStore, state => state.context.closed);
  useBrowserActivity(scope, active && !live);
  const query = useInfiniteQuery({
    ...browserQueries.tabs(scope, home),
    enabled: active,
    refetchInterval: live ? false : BROWSER_RECOVERY_INTERVAL_MS,
    ...useWindowQueryRefresh(),
  });
  const { hasNextPage, isFetching, isError, fetchNextPage } = query;
  useEffect(() => {
    if (active && hasNextPage && !isFetching && !isError)
      void fetchNextPage({ cancelRefetch: false });
  }, [active, hasNextPage, isFetching, isError, fetchNextPage]);
  const tabs: BrowserTab[] = [];
  for (const page of query.data?.pages ?? []) {
    for (const tab of page.tabs ?? []) if (!browserTabHidden(closed, scope, tab)) tabs.push(tab);
  }
  return { ...query, tabs };
}

/** The tabs of the workspace, or of one Browser with `home`, and the command that opens one. */
export function useBrowserTabs(scope: BrowserScope, enabled = true, home?: BrowserHomeId) {
  const client = useQueryClient();
  const pages = useBrowserTabPages(scope, home, enabled);
  const creationScope = (owner?: string) =>
    scope.workspaceId === "global" ? { ...scope, workspaceId: owner ?? "@user" } : scope;
  const open = useMutation({
    mutationFn: ({
      ownerWorkspaceId,
      ...input
    }: BrowserOpenRequest & { ownerWorkspaceId?: string }) => {
      // All projects has no guest host for the owner yet. Reserve the page first. Its selection
      // binds this window to the owner before the desktop asks for a host.
      const reserve =
        scope.workspaceId === "global" &&
        input.reveal &&
        input.runtime !== "headless" &&
        !isRemoteComputerId(scope.computerId) &&
        browserDesktopBridge();
      return browserApi.open(
        creationScope(ownerWorkspaceId),
        reserve ? { ...input, background: true } : input
      );
    },
    onSuccess: (result, { ownerWorkspaceId }) => {
      if ("tab_id" in result) {
        const owner = creationScope(ownerWorkspaceId);
        client.setQueryData(browserKeys.tab(owner, result.tab_id), result);
        void refreshCollections(client, scope, {
          workspace_id: owner.workspaceId,
          home_session_id: result.home_session_id,
        });
      } else client.setQueryData(browserKeys.engine(scope), result.status);
    },
  });
  return { ...pages, open };
}

export function useBrowserTab(scope: BrowserScope, tabId: string) {
  return useQuery(browserQueries.tab(scope, tabId));
}
