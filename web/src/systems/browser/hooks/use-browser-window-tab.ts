import { useEffect } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { browserQueries } from "../lib/query-options";
import { browserKeys } from "../lib/query-keys";
import { useBrowserTabs } from "./use-browser-tabs";
import type { BrowserWindowOptions } from "./use-browser-window";

export function useSavedTab(app: BrowserWindowOptions, id: string) {
  const client = useQueryClient();
  // A detail GET wakes a saved background tab. Read the shared list first on a cold restore.
  const cached = useQuery({ ...browserQueries.tab(app, id), enabled: false });
  const inspect = !cached.data && !cached.error && !cached.isFetching;
  const pages = useBrowserTabs(app, inspect);
  const listed = pages.tabs.find(page => page.tab_id === id);
  const snapshot =
    listed?.state === "dormant" && pages.dataUpdatedAt > cached.dataUpdatedAt
      ? listed
      : (cached.data ?? listed);
  // Disable the restore list observer before refreshing other windows. A child effect
  // runs first and can refetch the dormant row over a successful detail response.
  const resumed = listed?.state === "dormant" && snapshot?.state === "ready";
  const { workspaceId, profile, computerId } = app;
  useEffect(() => {
    if (resumed)
      void client.invalidateQueries({
        queryKey: browserKeys.tabs({ workspaceId, profile, computerId }),
      });
  }, [client, resumed, workspaceId, profile, computerId]);
  return { cached, inspect, pages, listed, snapshot };
}

export function useLiveTab(app: BrowserWindowOptions, id: string, resuming: boolean) {
  return useQuery({
    ...browserQueries.tab(app, id),
    // Start can already have requested this exact tab before its window mounts.
    refetchOnMount: !resuming,
    retryOnMount: !resuming,
  });
}
