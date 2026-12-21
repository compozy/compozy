import { useEffect } from "react";
import {
  matchQuery,
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
  type QueryClient,
} from "@tanstack/react-query";
import { browserApi } from "../adapters/browser-api";
import type { BrowserScope, BrowserOpenRequest } from "../types";
import { browserQueries } from "../lib/query-options";
import { browserKeys } from "../lib/query-keys";

function refreshCollections(client: QueryClient, scope: BrowserScope) {
  const keys = [
    browserKeys.tabs(scope),
    ...(scope.workspaceId === "global"
      ? []
      : [browserKeys.tabs({ ...scope, workspaceId: "global" })]),
    browserKeys.journal(scope, {}),
    browserKeys.facets(scope),
    browserKeys.recentVisits(scope),
  ];
  return Promise.all(
    keys.map(queryKey => client.invalidateQueries({ queryKey }, { cancelRefetch: false }))
  );
}

// The stream writes control and viewport snapshots to the tab cache. It invalidates
// the same key on sign-in, dialog and gone events. Ordinary GETs do not fan out.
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

export function useBrowserTabs(scope: BrowserScope, enabled = true) {
  const client = useQueryClient();
  useBrowserActivity(scope, enabled);
  const query = useInfiniteQuery({
    ...browserQueries.tabs(scope),
    enabled: enabled && Boolean(scope.workspaceId),
  });
  const { hasNextPage, isFetching, isError, fetchNextPage } = query;
  useEffect(() => {
    if (enabled && hasNextPage && !isFetching && !isError)
      void fetchNextPage({ cancelRefetch: false });
  }, [enabled, hasNextPage, isFetching, isError, fetchNextPage]);
  const creationScope = (owner?: string) =>
    scope.workspaceId === "global" ? { ...scope, workspaceId: owner ?? "@user" } : scope;
  const ownerScope = (id: string) =>
    scope.workspaceId === "global"
      ? {
          ...scope,
          workspaceId:
            query.data?.pages.flatMap(page => page.tabs ?? []).find(tab => tab.tab_id === id)
              ?.workspace_id ?? "",
        }
      : scope;
  const open = useMutation({
    mutationFn: ({
      ownerWorkspaceId,
      ...input
    }: BrowserOpenRequest & { ownerWorkspaceId?: string }) =>
      browserApi.open(creationScope(ownerWorkspaceId), input),
    onSuccess: (result, { ownerWorkspaceId }) => {
      if ("tab_id" in result) {
        client.setQueryData(
          browserKeys.tab(creationScope(ownerWorkspaceId), result.tab_id),
          result
        );
        void refreshCollections(client, scope);
      } else client.setQueryData(browserKeys.engine(scope), result.status);
    },
  });
  const close = useMutation({
    mutationFn: (id: string) => browserApi.close(ownerScope(id), id),
    onSuccess: result => {
      client.removeQueries({ queryKey: browserKeys.tab(ownerScope(result.tab_id), result.tab_id) });
    },
  });
  async function closeBatch(ids: string[]) {
    const pending = ids.values();
    const failed: string[] = [];
    async function next(): Promise<void> {
      const { done, value } = pending.next();
      if (done) return;
      try {
        await close.mutateAsync(value);
      } catch {
        failed.push(value);
      }
      return next();
    }
    await Promise.all(Array.from({ length: Math.min(ids.length, 4) }, next));
    await refreshCollections(client, scope);
    return failed;
  }
  return {
    closeBatch,
    ...query,
    tabs: query.data?.pages.flatMap(page => page.tabs ?? []) ?? [],
    open,
    close,
  };
}

export function useBrowserTab(scope: BrowserScope, tabId: string) {
  return useQuery(browserQueries.tab(scope, tabId));
}
