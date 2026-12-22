import { useEffect, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useDocumentVisible } from "@/hooks/use-document-visible";
import { browserQueries } from "../lib/query-options";
import { browserKeys } from "../lib/query-keys";
import type { BrowserTab } from "../types";
import { useBrowserTabs } from "./use-browser-tabs";
import type { BrowserWindowOptions } from "./use-browser-window";

function useResumeSnapshot(current: BrowserTab | undefined, awaitingDetail: boolean) {
  const [dormant, setDormant] = useState<BrowserTab>();
  // A sibling can refresh the list while the daemon reserves this tab. Only a
  // successful detail response can end the dormant attempt, even after an error.
  if (dormant && awaitingDetail) return dormant;
  const next = current?.state === "dormant" ? current : undefined;
  if (dormant !== next) setDormant(next);
  return current;
}

export function useSavedTab(app: BrowserWindowOptions, id: string) {
  const client = useQueryClient();
  // A detail GET wakes a saved background tab. Read the shared list first on a cold restore.
  const cached = useQuery({ ...browserQueries.tab(app, id), enabled: false });
  const inspect = !cached.data && !cached.error && !cached.isFetching;
  const pages = useBrowserTabs(app, inspect);
  const listed = pages.tabs.find(page => page.tab_id === id);
  const latest =
    listed?.state === "dormant" && pages.dataUpdatedAt > cached.dataUpdatedAt
      ? listed
      : (cached.data ?? listed);
  const snapshot = useResumeSnapshot(latest, cached.fetchStatus !== "idle" || cached.isError);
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
  const documentVisible = useDocumentVisible();
  const shown = documentVisible && app.visible !== false;
  const options = browserQueries.tab(app, id);
  return useQuery({
    ...options,
    // A detail GET wakes a sleeping page. Off screen, a change waits until the page shows again.
    enabled: query => options.enabled !== false && (shown || query.state.data === undefined),
    // Start can already have requested this exact tab before its window mounts.
    refetchOnMount: !resuming,
    retryOnMount: !resuming,
  });
}
