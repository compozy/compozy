import { useEffect } from "react";
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { browserApi } from "../adapters/browser-api";
import type { BrowserScope, BrowserOpenRequest } from "../types";
import { browserQueries } from "../lib/query-options";
import { browserKeys } from "../lib/query-keys";

export function useBrowserTabs(scope: BrowserScope, enabled = true) {
  const client = useQueryClient();
  const query = useInfiniteQuery({
    ...browserQueries.tabs(scope),
    enabled: enabled && Boolean(scope.workspaceId),
  });
  const { hasNextPage, isFetching, isError, fetchNextPage } = query;
  useEffect(() => {
    if (enabled && hasNextPage && !isFetching && !isError)
      void fetchNextPage({ cancelRefetch: false });
  }, [enabled, hasNextPage, isFetching, isError, fetchNextPage]);
  const refresh = () => client.invalidateQueries({ queryKey: browserKeys.tabs(scope) });
  const open = useMutation({
    mutationFn: (input: BrowserOpenRequest) => browserApi.open(scope, input),
    onSuccess: result => {
      if ("tab_id" in result) client.setQueryData(browserKeys.tab(scope, result.tab_id), result);
      else client.setQueryData(browserKeys.engine(scope), result.status);
      void refresh();
    },
  });
  const closeKey = [...browserKeys.all(scope), "close"];
  const close = useMutation({
    mutationKey: closeKey,
    mutationFn: (id: string) => browserApi.close(scope, id),
    onSuccess: result => {
      client.removeQueries({ queryKey: browserKeys.tab(scope, result.tab_id) });
    },
    onSettled: () => {
      if (client.isMutating({ mutationKey: closeKey }) === 1) void refresh();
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
